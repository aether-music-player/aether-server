package metadata

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/aether-music-player/aether-server/app/router/handlers/problems"
	"github.com/aether-music-player/aether-server/internal/artistimage"
	"github.com/aether-music-player/aether-server/internal/imageinfo"
	"github.com/aether-music-player/aether-server/internal/metadataedit"
	"github.com/aether-music-player/aether-server/internal/pathguard"
	"github.com/aether-music-player/aether-server/libs/imageconv"
)

// ArtistImageFetcher lists and downloads artist portraits from the online image
// providers (fanart.tv / TheAudioDB), keyed by a MusicBrainz artist id. Satisfied
// by *artistimage.Chain. Optional on the handler: nil disables the online source
// for the artist-folder image, leaving upload working.
type ArtistImageFetcher interface {
	List(ctx context.Context, mbid string) ([]artistimage.ImageCandidate, error)
	Download(ctx context.Context, providerName, url string) ([]byte, string, error)
}

// artistImageBase is the folder-picture base name for an artist portrait. It is
// the highest-priority artist-image name (see internal/artistimage folderdetect),
// so it wins over any stray folder.jpg/artistthumb already in the folder.
const artistImageBase = "artist"

var errArtistImageSource = errors.New("an image file or an online pick (mbid + url) is required")

var (
	errArtistImageNotConfigured = errors.New("artist image search is not configured")
	// errURLNotCandidate is the SSRF guard's refusal, kept as a sentinel so
	// downloadArtistPick can map it to 400 even when it surfaces from inside the
	// download cache's load closure.
	errURLNotCandidate = errors.New("url is not among the candidates for this artist")
	errNoArtistImage   = errors.New("no image found for this artist")
)

// artistFolderDTO reports whether the SELECTED folder is an artist folder and, if
// so, the artist name (its own basename) and the artist image it already holds.
type artistFolderDTO struct {
	Eligible     bool   `json:"eligible"`
	Artist       string `json:"artist,omitempty"`
	Path         string `json:"path,omitempty"`
	CurrentImage string `json:"current_image,omitempty"`
	// CurrentImageMeta is the size/dimensions/format of CurrentImage, or nil
	// when the folder holds no artist image.
	CurrentImageMeta *imageMetaDTO `json:"current_image_meta,omitempty"`
}

// artistFolder reports whether the selected folder is an artist folder — one
// whose sub-folders hold albums tagged with an album artist matching the folder's
// own name (metadataedit.IsArtistFolder). This is a pure filesystem+tags question
// (no index), so the editor can offer an artist image for a folder the
// moment it is selected, independent of any track selection.
func (h *ImagesHandler) artistFolder(w http.ResponseWriter, r *http.Request) {
	folder, abs, status, err := resolveFolderRel(h.Folders, r)
	if err != nil {
		h.Problems.Write(w, r, status, codeFor(status), err.Error())
		return
	}
	// Resolve the artist folder from the selected folder — the folder itself, or
	// the nearest ancestor that is an artist folder — so selecting an album, or a
	// disc sub-folder like "CD 1", also finds the artist folder above it.
	dir, ok := metadataedit.ArtistFolderFor(r.Context(), folder.Path, abs, h.Reader)
	if !ok {
		writeJSON(w, http.StatusOK, artistFolderDTO{Eligible: false})
		return
	}
	rel, rerr := filepath.Rel(folder.Path, dir)
	if rerr != nil {
		h.Problems.Write(w, r, http.StatusInternalServerError, "internal", rerr.Error())
		return
	}
	current := ""
	var meta *imageMetaDTO
	// An image that links out of the scan folder is treated as absent: its
	// size and format are not ours to report (AETHER-42 D1).
	if img := artistimage.BestInDir(dir); img != "" && pathguard.Within(folder.Path, img) {
		current = filepath.Base(img)
		if info, ierr := imageinfo.DescribeFile(img); ierr == nil {
			m := toImageMeta(info)
			meta = &m
		}
	}
	writeJSON(w, http.StatusOK, artistFolderDTO{
		Eligible:         true,
		Artist:           filepath.Base(dir),
		Path:             filepath.ToSlash(rel),
		CurrentImage:     current,
		CurrentImageMeta: meta,
	})
}

// artistImage serves the selected artist folder's current image (the file
// artistimage.Detect would pick), 404 when there is none. It reports the on-disk
// file directly rather than the DB-resolved cover, so the editor previews exactly
// what it manages.
func (h *ImagesHandler) artistImage(w http.ResponseWriter, r *http.Request) {
	folder, abs, status, err := resolveFolderRel(h.Folders, r)
	if err != nil {
		h.Problems.Write(w, r, status, codeFor(status), err.Error())
		return
	}
	// The editor busts this URL explicitly after each change, so no-cache keeps a
	// replaced image from lingering in the browser cache.
	w.Header().Set("Cache-Control", "no-cache")
	setPictureHeaders(w.Header())
	// The image file itself may be a symlink out of the scan folder: refuse it,
	// like every other path the editor touches. Then serve it only when its
	// bytes decode as an image, typed by the decoded format.
	img := artistimage.BestInDir(abs)
	if img == "" || !pathguard.Within(folder.Path, img) || !serveImageFile(w, r, img) {
		http.NotFound(w, r)
	}
}

// artistImageResult is the response of a successful artist-image write.
type artistImageResult struct {
	OK      bool        `json:"ok"`
	Path    string      `json:"path"` // folder-relative path of the written file
	Reindex *reindexRef `json:"reindex,omitempty"`
	// ReindexFailed is true when the write landed but its re-index could not be
	// queued; the index catches up on the next scan.
	ReindexFailed bool `json:"reindex_failed,omitempty"`
}

// setArtistImage writes an artist portrait as artist.jpg, converted to JPEG,
// into the SELECTED folder. The image is either an uploaded file ("image") or
// an online pick ("mbid" + "url") downloaded from the providers. Nothing is
// written to the index: the DB catches up through a targeted re-index of one
// track under the folder, whose reconcile pass detects the file as the
// artist's image (a soft fallback — a managed/DB image still wins).
func (h *ImagesHandler) setArtistImage(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxPictureRequestBytes)
	if err := r.ParseMultipartForm(pictureMultipartMemory); err != nil { //nolint:gosec // G120: body is bounded by http.MaxBytesReader on the previous line
		problems.WriteBodyError(h.Problems, w, r, err, "invalid multipart form")
		return
	}
	if strings.Trim(strings.TrimSpace(r.FormValue("path")), "/") == "" {
		h.Problems.Write(w, r, http.StatusBadRequest, "validation_error", "path required")
		return
	}
	folder, ok := resolveFolder(h.Folders, w, r, r.FormValue("scan_folder"), h.Problems)
	if !ok {
		return
	}
	abs, rerr := metadataedit.ResolveInRoot(folder.Path, r.FormValue("path"))
	if rerr != nil {
		h.Problems.Write(w, r, http.StatusBadRequest, "validation_error", rerr.Error())
		return
	}

	src, status, serr := h.artistImageSource(r)
	if serr != nil {
		// status 0 marks an upstream download failure: let the upstream mapping
		// pick the status and the human message.
		if status == 0 {
			h.Problems.WriteUpstream(w, r, serr, "The image could not be downloaded. Try again in a moment.")
			return
		}
		code := codeFor(status)
		if status == http.StatusServiceUnavailable {
			code = "not_configured"
		}
		h.Problems.Write(w, r, status, code, serr.Error())
		return
	}
	// Like album pictures, a portrait is always written as a JPEG.
	data, cerr := imageconv.ToJPEG(src)
	if cerr != nil {
		writeConversionError(w, r, h.Problems, cerr)
		return
	}

	written, werr := metadataedit.WriteFolderPicture(abs, artistImageBase, "jpg", data)
	if werr != nil {
		h.Problems.Write(w, r, http.StatusInternalServerError, "internal", werr.Error())
		return
	}
	rel, _ := filepath.Rel(folder.Path, written)

	rx, failed := h.reindexArtistFolder(r, folder.Name, abs)
	writeJSON(w, http.StatusOK, artistImageResult{
		OK:            true,
		Path:          filepath.ToSlash(rel),
		Reindex:       rx,
		ReindexFailed: failed,
	})
}

// deleteArtistImage removes the selected folder's current artist image (the file
// the serve endpoint returns), 404 when there is none, then enqueues a re-index
// so the scanner's reconcile clears (or re-detects) artist.ImagePath.
func (h *ImagesHandler) deleteArtistImage(w http.ResponseWriter, r *http.Request) {
	folder, abs, status, err := resolveFolderRel(h.Folders, r)
	if err != nil {
		h.Problems.Write(w, r, status, codeFor(status), err.Error())
		return
	}
	img := artistimage.BestInDir(abs)
	if img == "" {
		http.NotFound(w, r)
		return
	}
	if rerr := os.Remove(img); rerr != nil { //nolint:gosec // G703: img is BestInDir of a folder confined to the scan folder root by ResolveInRoot
		h.Problems.Write(w, r, http.StatusInternalServerError, "internal", rerr.Error())
		return
	}
	out := map[string]any{"ok": true}
	rx, failed := h.reindexArtistFolder(r, folder.Name, abs)
	addReindexOutcome(out, rx, failed)
	writeJSON(w, http.StatusOK, out)
}

// reindexArtistFolder enqueues a re-index of one representative track under
// the artist folder, which is enough for the scanner's reconcile to re-probe
// the artist and pick up (or drop) the folder image — without re-indexing the
// whole discography. Returns (nil, false) when re-indexing is disabled or the
// folder has no readable track; failed is true when the enqueue was refused.
func (h *ImagesHandler) reindexArtistFolder(r *http.Request, scanFolder string, absDir string) (*reindexRef, bool) {
	p, ok := metadataedit.FirstAudioPath(absDir, h.Reader)
	if !ok {
		return nil, false
	}
	return enqueueReindex(r.Context(), h.Reindex, scanFolder, []string{p})
}

// artistImageSource returns the image bytes, as they came, from either an
// uploaded "image" file part or an online pick ("mbid" + "url") downloaded from
// the providers. status is the HTTP status to answer with on failure; a zero
// status with a non-nil err means the failure came from an external host, mapped
// through writeUpstreamErr.
func (h *ImagesHandler) artistImageSource(r *http.Request) (data []byte, status int, err error) {
	if file, _, ferr := r.FormFile("image"); ferr == nil {
		defer func() { _ = file.Close() }()
		b, rerr := io.ReadAll(io.LimitReader(file, maxPictureRequestBytes))
		if rerr != nil {
			return nil, http.StatusBadRequest, rerr
		}
		return b, 0, nil
	}
	mbid := strings.TrimSpace(r.FormValue("mbid"))
	imgURL := strings.TrimSpace(r.FormValue("url"))
	if mbid == "" || imgURL == "" {
		return nil, http.StatusBadRequest, errArtistImageSource
	}
	return h.downloadArtistPick(r.Context(), mbid, imgURL)
}

// downloadArtistPick downloads an online artist-image pick — an MBID plus a
// candidate URL — through the provider chain. It re-lists the MBID's candidates
// and refuses any URL not among them (SSRF guard), so only a provider-offered
// image is ever fetched from an arbitrary host. Shared by the write and the
// pre-save metadata probe. A zero status with a non-nil err marks an upstream
// download failure for writeUpstreamErr.
func (h *ImagesHandler) downloadArtistPick(ctx context.Context, mbid, imgURL string) (data []byte, status int, err error) {
	if h.ArtistImages == nil {
		return nil, http.StatusServiceUnavailable, errArtistImageNotConfigured
	}
	// The list + SSRF validation + download run inside the cache's load closure,
	// so a repeat pick (probe then save) served from cache skips the re-list too.
	// The key includes the MBID, not just the URL: a URL is only ever cached
	// after it was validated as a candidate for THIS artist, so a cache hit can
	// never serve it for a different artist that never offered it.
	b, derr := h.Downloads.GetOrLoad(mbid+"\x00"+imgURL, func() ([]byte, error) {
		cands, lerr := h.ArtistImages.List(ctx, mbid)
		if lerr != nil {
			return nil, lerr
		}
		for _, c := range cands {
			if c.FullURL == imgURL {
				data, _, err := h.ArtistImages.Download(ctx, c.Provider, imgURL)
				return data, err
			}
		}
		return nil, errURLNotCandidate
	})
	if derr != nil {
		if errors.Is(derr, errURLNotCandidate) {
			return nil, http.StatusBadRequest, derr
		}
		return nil, 0, derr
	}
	if len(b) == 0 {
		return nil, http.StatusNotFound, errNoArtistImage
	}
	return b, 0, nil
}

// artistImageCandidateInfo downloads a candidate artist portrait — an MBID plus
// a provider-offered URL — and reports the size, dimensions and format of the
// JPEG a save would write, so the editor can show what an online pick will
// write before the user saves. It uses the same SSRF-guarded download and
// conversion as the write; nothing is persisted.
func (h *ImagesHandler) artistImageCandidateInfo(w http.ResponseWriter, r *http.Request) {
	mbid := strings.TrimSpace(r.URL.Query().Get("mbid"))
	imgURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if mbid == "" || imgURL == "" {
		h.Problems.Write(w, r, http.StatusBadRequest, "validation_error", "mbid and url are required")
		return
	}
	data, status, err := h.downloadArtistPick(r.Context(), mbid, imgURL)
	if err != nil {
		if status == 0 {
			h.Problems.WriteUpstream(w, r, err, "The image could not be downloaded. Try again in a moment.")
			return
		}
		code := codeFor(status)
		if status == http.StatusServiceUnavailable {
			code = "not_configured"
		}
		h.Problems.Write(w, r, status, code, err.Error())
		return
	}
	writeJPEGMeta(w, r, h.Problems, data)
}
