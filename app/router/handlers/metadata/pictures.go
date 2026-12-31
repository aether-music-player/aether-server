package metadata

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/aether-music-player/aether-server/app/router/handlers/problems"
	"github.com/aether-music-player/aether-server/internal/coverart"
	"github.com/aether-music-player/aether-server/internal/dlcache"
	"github.com/aether-music-player/aether-server/internal/imagecache"
	"github.com/aether-music-player/aether-server/internal/imageinfo"
	"github.com/aether-music-player/aether-server/internal/metadataedit"
	"github.com/aether-music-player/aether-server/internal/scanfolder"
	"github.com/aether-music-player/aether-server/internal/tags"
	"github.com/aether-music-player/aether-server/libs/imageconv"
	"github.com/go-bumbu/http/problemjson"
	"github.com/gorilla/mux"
)

// CoverArtClient looks up and downloads album covers from the Cover Art
// Archive. Satisfied by *coverart.Client.
type CoverArtClient interface {
	List(ctx context.Context, releaseMBID, releaseGroupMBID string) ([]coverart.CoverImage, error)
	DownloadImage(ctx context.Context, imageURL string) ([]byte, string, error)
}

// ImagesHandler serves the picture endpoints of the metadata editor: the
// embedded and folder cover-art cells of a track selection, the artist-folder
// image, and the online candidate proxies (Cover Art Archive, artist image
// providers). Every write lands on disk and enqueues a background re-index of
// the touched files; the index is never written directly.
type ImagesHandler struct {
	// Folders is the set of configured scan folders the editor can address.
	Folders *scanfolder.Set
	Reader  tags.Reader
	// Reindex enqueues a background re-index of the files a write touched; nil
	// disables it.
	Reindex Reindexer
	// CoverArt backs the album-cover candidate list and image_url downloads.
	// Optional: nil answers the candidate endpoints with an empty list / 503.
	CoverArt CoverArtClient
	// ArtistImages downloads the online-picked artist portrait for the
	// artist-folder image feature. Optional: nil leaves upload working and makes
	// an online pick answer 503.
	ArtistImages ArtistImageFetcher
	// Downloads memoizes provider image bytes by URL, so the pre-save probe and
	// the save reuse a single download instead of pulling the same rate-limited
	// image twice. Optional: nil disables caching (every probe/save downloads
	// fresh). A cache hit also skips the artist-image SSRF re-list.
	Downloads *dlcache.Cache
	// Images serves display-sized copies of the editor's picture cells, so a
	// grid of thumbnails does not download full-resolution scans. Optional: nil
	// makes every cell serve its original.
	Images *imagecache.Cache
	// Problems writes this handler's application/problem+json error responses.
	Problems *problemjson.Writer
}

// Routes mounts the picture endpoints under an already-subrouted mux.Router.
// Endpoints live beneath /metadata/.
func (h *ImagesHandler) Routes(r *mux.Router) {
	r.Path("/metadata/artist-folder").Methods(http.MethodGet).HandlerFunc(h.artistFolder)
	r.Path("/metadata/artist-image").Methods(http.MethodGet).HandlerFunc(h.artistImage)
	r.Path("/metadata/artist-image/candidate-info").Methods(http.MethodGet).HandlerFunc(h.artistImageCandidateInfo)
	r.Path("/metadata/artist-image").Methods(http.MethodPost).HandlerFunc(h.setArtistImage)
	r.Path("/metadata/artist-image").Methods(http.MethodDelete).HandlerFunc(h.deleteArtistImage)
	r.Path("/metadata/pictures/inventory").Methods(http.MethodPost).HandlerFunc(h.inventory)
	r.Path("/metadata/pictures").Methods(http.MethodPost).HandlerFunc(h.applyPicture)
	r.Path("/metadata/pictures/removals").Methods(http.MethodPost).HandlerFunc(h.removals)
	r.Path(pictureImagePath).Methods(http.MethodGet).HandlerFunc(h.pictureImage)
	r.Path("/metadata/pictures/candidates").Methods(http.MethodGet).HandlerFunc(h.pictureCandidates)
	r.Path("/metadata/pictures/candidate-info").Methods(http.MethodGet).HandlerFunc(h.pictureCandidateInfo)
}

const (
	pictureMultipartMemory = 1 << 20  // 1 MiB kept in memory; larger parts spill to temp files
	maxPictureRequestBytes = 12 << 20 // 12 MiB total request cap
	frontCoverType         = tags.FrontCoverType
)

var errPictureSource = errors.New("an image file or image_url is required")

// pictureSlots lists the storage slots a picture may live in, in the editor's
// display/preference order (embedded first). The editor deals exclusively with
// metadata on disk: a picture is either embedded in the song's tags or an art
// file in the album folder. Aether's managed store is NOT an editor concern —
// manual album covers are set through the /rest updateAlbum extension.
var pictureSlots = []string{"embedded", "folder"}

// resolvedPicture is one type+slot cell's current image. Exactly one of
// filePath / data is set when found.
type resolvedPicture struct {
	filePath string // serve this file (folder slot)
	data     []byte // serve these bytes (embedded slot)
}

// requestedType validates the request's picture type against the registry,
// defaulting to Front Cover when absent.
func requestedType(r *http.Request) (metadataedit.PictureType, error) {
	return pictureTypeByIDOrDefault(r.FormValue("type"))
}

// pictureTypeByIDOrDefault validates a picture type ID against the registry,
// defaulting to Front Cover when id is empty. Shared by requestedType
// (the query/form-based endpoints) and removals (a JSON body, which has no
// r.FormValue to read from).
func pictureTypeByIDOrDefault(id string) (metadataedit.PictureType, error) {
	if id == "" {
		id = frontCoverType
	}
	pt, ok := metadataedit.PictureTypeByID(id)
	if !ok {
		return metadataedit.PictureType{}, fmt.Errorf("%w %q", errUnknownType, id)
	}
	return pt, nil
}

type pictureImageDTO struct {
	URL string `json:"url"`
	// ThumbURL requests the same source at inventoryThumbSize — the picture
	// grid's cell size — instead of full fidelity.
	ThumbURL string `json:"thumb_url,omitempty"`
}

type pictureSlotDTO struct {
	Slot   string `json:"slot"` // "embedded" | "folder"
	Detail string `json:"detail,omitempty"`
	// Mixed marks a folder slot whose art is not the same in every directory
	// the album spans (a multi-disc release): one disc folder is missing it or
	// holds a different image. The editor shows the first one and warns that
	// saving overwrites all of them.
	Mixed bool `json:"mixed,omitempty"`
	// PresentCount/TotalCount describe an embedded slot: how many of the
	// selected paths carry this picture type, out of how many were selected.
	// Both are omitted (the zero value) for a folder slot.
	PresentCount int `json:"present_count,omitempty"`
	TotalCount   int `json:"total_count,omitempty"`
	// Image is this cell's ready-to-render URLs. Always populated: inventory
	// only ever lists populated slots, and every populated slot has a
	// representative Source.
	Image pictureImageDTO `json:"image"`
	// Meta is the size/dimensions/format of the slot's representative image
	// (the folder file, or the embedded picture of the first track that has
	// one). nil when it could not be read.
	Meta *imageMetaDTO `json:"meta,omitempty"`
}

type pictureDTO struct {
	Type  string           `json:"type"`
	Slots []pictureSlotDTO `json:"slots"`
}

// pictureImagePath is the picture image endpoint's route, relative to
// wherever Routes is mounted (see the Routes doc comment on ImagesHandler).
// Both Routes (mounting it) and pictureImageRef (building the inventory's
// URLs) reuse this constant so the registered route and the generated URLs
// can never drift apart.
const pictureImagePath = "/metadata/pictures/image"

// inventoryThumbSize is the thumbnail size the picture grid's cells request
// (mirrors PICTURE_CELL_SIZE in PicturesSection.vue): the cells render at
// roughly 160 CSS pixels; 320 keeps them sharp on 2x displays while staying a
// fraction of a full-resolution scan.
const inventoryThumbSize = 320

// pictureImageRef builds one present slot's ready-to-render image URLs from
// its representative Source. The URLs are mount-relative — no scheme/host,
// and never a hard-coded /api/v0 prefix — so the handler stays agnostic to
// whatever prefix it is mounted under (e.g. a future API version bump); the SPA
// prepends apiClient.defaults.baseURL when rendering (see serverPictureUrl in
// PicturesSection.vue).
func pictureImageRef(scanFolder string, src metadataedit.Source) pictureImageDTO {
	q := src.Values()
	q.Set("scan_folder", scanFolder)
	imgURL := pictureImagePath + "?" + q.Encode()
	q.Set("size", strconv.Itoa(inventoryThumbSize))
	thumbURL := pictureImagePath + "?" + q.Encode()
	return pictureImageDTO{URL: imgURL, ThumbURL: thumbURL}
}

// inventory reports, for every registry type present somewhere in the
// selection, which slots hold it and the ready-to-render URL of each
// populated cell. The selection is exactly paths[] — the user's selected
// tracks — carried in the request body rather than the URL: this is the
// endpoint the production 431 was reported against (a large multi-disc
// selection, as a repeated ?paths= query param, overflowed the forward_auth
// proxy's header buffer). Embedded presence is counted over paths[]; folder
// art is resolved across the distinct directories paths[] spans.
func (h *ImagesHandler) inventory(w http.ResponseWriter, r *http.Request) {
	folder, sel, ok := decodeSelection(h.Folders, w, r, h.Problems, maxReadPaths)
	if !ok {
		return
	}
	// decodeSelection already guarantees sel.Paths is non-empty (or it would
	// have failed above with errNoSelection), and ResolveAlbum only ever
	// errors on an empty selection, so this cannot fail here.
	al, _ := metadataedit.ResolveAlbum(folder.Path, sel.Paths)

	matrix := al.Matrix(r.Context(), h.Reader)
	out := make([]pictureDTO, 0, len(matrix))
	for _, ts := range matrix {
		slots := make([]pictureSlotDTO, 0, len(ts.Slots))
		for _, sl := range ts.Slots {
			slots = append(slots, pictureSlotDTO{
				Slot:         sl.Slot,
				Detail:       sl.Detail, // "" for embedded, the filename for folder
				Mixed:        sl.Mixed,
				PresentCount: sl.PresentCount,
				TotalCount:   sl.TotalCount,
				Image:        pictureImageRef(folder.Name, sl.Source),
				Meta:         slotMeta(al, sl.Source),
			})
		}
		out = append(out, pictureDTO{Type: ts.Type.ID, Slots: slots})
	}
	writeJSON(w, http.StatusOK, map[string]any{"pictures": out})
}

// slotMeta describes a slot's representative image — the embedded picture's
// bytes, or the folder art file — via the same Source the inventory hands the
// image endpoint. nil when the source cannot be opened or read.
func slotMeta(al metadataedit.Album, s metadataedit.Source) *imageMetaDTO {
	data, filePath, _, err := al.Open(s)
	if err != nil {
		return nil
	}
	if filePath != "" {
		info, derr := imageinfo.DescribeFile(filePath)
		if derr != nil {
			return nil
		}
		m := toImageMeta(info)
		return &m
	}
	m := toImageMeta(imageinfo.Describe(data))
	return &m
}

// pictureImage serves the bytes of one resolved Source: the single
// representative file an inventory cell already picked (pictureImageRef). It
// never re-resolves an album selection — a Source addresses exactly one
// file, so this stays a bounded, header-safe GET even for a deep multi-disc
// path. 404 when the source cannot be opened (a stale link: the embedded
// picture was removed, or the folder file no longer exists); 422 on a type
// or slot value that fails validation (well-formed but invalid); 400 on a
// missing slot or a bad file reference (one out of the scan folder, a
// symlink leaving it included). 404 too when the bytes do not decode as a
// served image format (jpeg/png/gif/webp/bmp): the Content-Type comes from the
// decoded format, never the file name, and every response carries nosniff and
// a CSP that forbids running it as a page.
func (h *ImagesHandler) pictureImage(w http.ResponseWriter, r *http.Request) {
	// path is absent from this endpoint's query (see the Routes doc comment);
	// resolveFolderRel tolerates that (an empty path resolves to the scan
	// folder root itself), so it is reused here purely for the scan_folder
	// lookup.
	folder, _, status, err := resolveFolderRel(h.Folders, r)
	if err != nil {
		h.Problems.Write(w, r, status, codeFor(status), err.Error())
		return
	}
	pt, terr := requestedType(r)
	if terr != nil {
		h.Problems.WriteValidation(w, r, terr.Error(), problemjson.FieldError{Pointer: "/type", Detail: terr.Error()})
		return
	}
	slot := r.URL.Query().Get("slot")
	if slot == "" {
		h.Problems.Write(w, r, http.StatusBadRequest, "validation_error", "slot is required")
		return
	}
	if !validSlot(slot) {
		h.Problems.WriteValidation(w, r, errUnknownSlot.Error(), problemjson.FieldError{Pointer: "/slot", Detail: errUnknownSlot.Error()})
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	setPictureHeaders(w.Header())

	_, src, derr := metadataedit.DecodeSource(folder.Path, r.URL.Query())
	if derr != nil {
		h.Problems.Write(w, r, http.StatusBadRequest, "validation_error", derr.Error())
		return
	}
	// type/slot go through the registry validation above (which, unlike
	// DecodeSource's raw query read, defaults an omitted type to Front
	// Cover); this keeps that default working for the one field that has one.
	src.TypeID = pt.ID
	src.Slot = slot

	data, filePath, fingerprint, operr := metadataedit.OpenSource(folder.Path, src)
	if operr != nil {
		http.NotFound(w, r)
		return
	}

	// A strong ETag off the resolved content lets a client that already has
	// this exact image skip the download entirely, and retires the old ?t=
	// cache-bust hack's reason for existing (a bust value still works — it is
	// just another query param the server ignores).
	w.Header().Set("ETag", `"`+fingerprint+`"`)
	if match := r.Header.Get("If-None-Match"); match != "" && strings.Contains(match, fingerprint) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	rp := resolvedPicture{filePath: filePath, data: data}

	// A size means "this is a grid thumbnail" — serve an optimized derivative.
	// Without one the original is served verbatim, because the editor also
	// fetches this URL to copy an image into another slot, and a copy must carry
	// the full-fidelity bytes rather than a downscaled re-encode.
	if size := requestedPictureSize(r); size > 0 && h.Images != nil {
		if h.servePictureThumb(w, r, pt, slot, rp, fingerprint, size) {
			return
		}
	}

	// Only bytes that decode as an image are served, typed by their decoded
	// format: a file named .html or .svg, or embedded bytes that are really a
	// page, would otherwise run as one on the Aether origin. Anything else is
	// a 404, which also says nothing about what the file holds.
	served := false
	if rp.filePath != "" {
		served = serveImageFile(w, r, rp.filePath)
	} else {
		served = serveImageBytes(w, rp.data)
	}
	if !served {
		http.NotFound(w, r)
	}
}

// maxPictureThumbSize caps the thumbnail size a client can ask for; larger
// requests are served at the cap rather than rendered on demand.
const maxPictureThumbSize = 1024

// requestedPictureSize parses the optional size parameter, clamped to the cap.
// Zero means "no thumbnail requested".
func requestedPictureSize(r *http.Request) int {
	raw := r.URL.Query().Get("size")
	if raw == "" {
		return 0
	}
	size, err := strconv.Atoi(raw)
	if err != nil || size <= 0 {
		return 0
	}
	return min(size, maxPictureThumbSize)
}

// servePictureThumb serves a cached, display-sized copy of the resolved picture.
// It reports false when no derivative could be produced (an undecodable or
// unreadable source), leaving the caller to serve the original.
func (h *ImagesHandler) servePictureThumb(
	w http.ResponseWriter, r *http.Request, pt metadataedit.PictureType, slot string, rp resolvedPicture, fingerprint string, size int,
) bool {
	// Keyed by the picture's identity — type and slot — under a kind of its own,
	// so editor thumbnails never collide with the covers served by /rest.
	name := pt.FileBase + "_" + slot
	load := loadFuncFor(rp)
	if load == nil {
		return false
	}
	format := imagecache.FormatForAccept(r.Header.Get("Accept"))
	path, err := h.Images.Path(r.Context(), imagecache.Request{
		Kind:        pictureThumbKind,
		Key:         pictureThumbKey(rp),
		Name:        name,
		Size:        size,
		Format:      format,
		Fingerprint: fingerprint,
		Load:        load,
	})
	if err != nil {
		return false
	}
	f, err := os.Open(path) //nolint:gosec // G304: path is built by the image cache from a validated kind/key, never from the request
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	w.Header().Set("Content-Type", format.ContentType())
	w.Header().Set("Vary", "Accept")
	// A zero modtime omits Last-Modified: Cache-Control is already no-cache and
	// the editor busts the URL explicitly after every change.
	http.ServeContent(w, r, filepath.Base(path), time.Time{}, f)
	return true
}

// pictureThumbKind files editor thumbnails apart from the entity covers the
// music API caches. Defined once in internal/metadataedit so the prune task's
// age-sweep and this handler cannot disagree on the directory.
const pictureThumbKind = metadataedit.EditorThumbCacheKind

// pictureThumbKey identifies the source image the thumbnail is built from. A
// file gets a hash of its path; embedded bytes get a hash of the bytes, since
// they have no path of their own.
func pictureThumbKey(rp resolvedPicture) string {
	if rp.filePath != "" {
		sum := sha256.Sum256([]byte(rp.filePath))
		return hex.EncodeToString(sum[:8])
	}
	sum := sha256.Sum256(rp.data)
	return hex.EncodeToString(sum[:8])
}

// loadFuncFor returns rp's lazy byte loader for the image cache, or nil when
// it holds neither a readable file nor bytes.
func loadFuncFor(rp resolvedPicture) func() ([]byte, error) {
	if rp.filePath != "" {
		path := rp.filePath
		return func() ([]byte, error) { return os.ReadFile(path) } //nolint:gosec // G304: path comes from the picture resolver (album directory), never from the request
	}
	if len(rp.data) > 0 {
		data := rp.data
		return func() ([]byte, error) { return data, nil }
	}
	return nil
}

func validSlot(slot string) bool {
	for _, s := range pictureSlots {
		if s == slot {
			return true
		}
	}
	return false
}

type applyPictureResult struct {
	OK      bool        `json:"ok"`
	Slot    string      `json:"slot"`
	Type    string      `json:"type"`
	Reindex *reindexRef `json:"reindex,omitempty"`
	// ReindexFailed is true when the write landed but its re-index could not be
	// queued; the index catches up on the next scan.
	ReindexFailed bool `json:"reindex_failed,omitempty"`
}

// applyPicture saves an image of one picture type to one slot: an art file in
// the album folder ("folder") or embedded in the tags of the given tracks
// ("embedded"). The image source is either an uploaded file part ("image") or a
// Cover Art Archive URL ("image_url").
func (h *ImagesHandler) applyPicture(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxPictureRequestBytes)
	if err := r.ParseMultipartForm(pictureMultipartMemory); err != nil { //nolint:gosec // G120: body is bounded by http.MaxBytesReader on the previous line
		problems.WriteBodyError(h.Problems, w, r, err, "invalid multipart form")
		return
	}
	name := r.FormValue("scan_folder")
	slot := r.FormValue("slot")
	if slot == "" {
		h.Problems.Write(w, r, http.StatusBadRequest, "validation_error", "slot is required")
		return
	}
	if !validSlot(slot) {
		h.Problems.WriteValidation(w, r, errUnknownSlot.Error(), problemjson.FieldError{Pointer: "/slot", Detail: errUnknownSlot.Error()})
		return
	}
	pt, terr := requestedType(r)
	if terr != nil {
		h.Problems.WriteValidation(w, r, terr.Error(), problemjson.FieldError{Pointer: "/type", Detail: terr.Error()})
		return
	}
	// applyPicture reads paths[] from a multipart form rather than a JSON body,
	// but the bound and the folder lookup are the shared ones (checkPaths /
	// resolveFolder) so they can never drift from the JSON-body endpoints.
	paths := r.Form["paths"]
	if !checkPaths(w, r, paths, 1, maxWritePaths, h.Problems) {
		return
	}
	folder, ok := resolveFolder(h.Folders, w, r, name, h.Problems)
	if !ok {
		return
	}

	src, status, err := h.pictureImageSource(r)
	if err != nil {
		// status 0 marks a failed image_url download.
		if status == 0 {
			writeFetchFailed(w, r, h.Problems, r.FormValue("image_url"), err)
			return
		}
		h.Problems.Write(w, r, status, codeFor(status), err.Error())
		return
	}
	// Every picture the editor saves is a JPEG, whatever it came in as.
	data, cerr := imageconv.ToJPEG(src)
	if cerr != nil {
		writeConversionError(w, r, h.Problems, cerr)
		return
	}

	// applyPicture's own per-path validation predates ResolveAlbum and stays
	// strict, unlike the read/delete endpoints above: a save must not
	// silently write fewer files than the caller asked for. ResolveAlbum
	// itself is lenient — it skips an unresolvable entry rather than failing
	// the whole call — so that leniency is not relied on here.
	for _, p := range paths {
		if _, rerr := metadataedit.ResolveInRoot(folder.Path, p); rerr != nil {
			h.Problems.Write(w, r, http.StatusBadRequest, "validation_error", rerr.Error())
			return
		}
	}
	// Every paths[] entry already resolved individually above, and paths is
	// non-empty (checked earlier), so ResolveAlbum — which only ever errors
	// on an empty selection — cannot fail here.
	al, _ := metadataedit.ResolveAlbum(folder.Path, paths)

	if status, serr := h.savePictureToSlot(slot, pt, al, data); serr != nil {
		h.Problems.Write(w, r, status, codeFor(status), serr.Error())
		return
	}

	// Enqueue a re-index of the folder's tracks: a folder write changes which
	// image the album should serve (reconcile redetects album.CoverPath), and
	// an embedded write changed the tracks' tags directly. Both go through the
	// same background job now — the folder/embedded distinction no longer
	// matters for how re-indexing runs.
	rx, failed := enqueueReindex(r.Context(), h.Reindex, folder.Name, al.Tracks())
	writeJSON(w, http.StatusOK, applyPictureResult{OK: true, Slot: slot, Type: pt.ID, Reindex: rx, ReindexFailed: failed})
}

// savePictureToSlot writes the JPEG bytes to the requested slot, returning
// an HTTP status + error on failure (0, nil on success). Both slots are on
// disk; the DB catches up through the caller's re-index, which re-reads the
// tags and re-detects the album's cover file.
func (h *ImagesHandler) savePictureToSlot(slot string, pt metadataedit.PictureType, al metadataedit.Album, jpg []byte) (int, error) {
	switch slot {
	case "folder":
		// An album can span several directories (a multi-disc release laid out
		// as CD 1/, CD 2/): write the same art file into each of them, so every
		// disc folder carries the album's picture. The write removes a
		// <base> file in any other format, so an old cover.png goes away.
		for _, dir := range al.Dirs() {
			if _, err := metadataedit.WriteFolderPicture(dir, pt.FileBase, "jpg", jpg); err != nil {
				return http.StatusInternalServerError, err
			}
		}
	case "embedded":
		for _, abs := range al.Tracks() {
			if err := metadataedit.WriteEmbeddedPicture(abs, pt.ID, jpg, "image/jpeg"); err != nil {
				return http.StatusInternalServerError, err
			}
		}
	}
	return 0, nil
}

// removals clears one type+slot cell across the selection: POST, not
// DELETE-with-body, so the client never has to attach a body to a DELETE verb
// (see docs/superpowers/specs/2026-08-22-metadata-picture-api-header-safe-redesign.md).
// Folder removal fans out across every directory the selection spans
// (mirroring the save fan-out for a multi-disc album); embedded removal
// targets exactly the selected tracks. Clearing an already-empty cell still
// answers {ok:true} — removing a file that is not there, or a picture a
// track never had, is a no-op, not an error.
func (h *ImagesHandler) removals(w http.ResponseWriter, r *http.Request) {
	folder, sel, ok := decodeSelection(h.Folders, w, r, h.Problems, maxWritePaths)
	if !ok {
		return
	}
	pt, terr := pictureTypeByIDOrDefault(sel.Type)
	if terr != nil {
		h.Problems.WriteValidation(w, r, terr.Error(), problemjson.FieldError{Pointer: "/type", Detail: terr.Error()})
		return
	}
	if sel.Slot == "" {
		h.Problems.Write(w, r, http.StatusBadRequest, "validation_error", "slot is required")
		return
	}
	if !validSlot(sel.Slot) {
		h.Problems.WriteValidation(w, r, errUnknownSlot.Error(), problemjson.FieldError{Pointer: "/slot", Detail: errUnknownSlot.Error()})
		return
	}
	// Resolved once: this is both the selection the removal acts on and the
	// set handed to the post-removal re-index, so the two can never disagree.
	// decodeSelection already guarantees sel.Paths is non-empty (or it would
	// have failed above with errNoSelection), and ResolveAlbum only ever
	// errors on an empty selection, so this cannot fail here.
	al, _ := metadataedit.ResolveAlbum(folder.Path, sel.Paths)
	switch sel.Slot {
	case "folder":
		// Mirrors the save fan-out: the art was written into every directory the
		// album spans, so remove it from each of them.
		if derr := al.DeleteFolderPicture(pt); derr != nil {
			h.Problems.Write(w, r, http.StatusInternalServerError, "internal", derr.Error())
			return
		}
	case "embedded":
		for _, trackAbs := range al.Tracks() {
			if werr := metadataedit.DeleteEmbeddedPicture(trackAbs, pt.ID); werr != nil {
				h.Problems.Write(w, r, http.StatusInternalServerError, "internal", werr.Error())
				return
			}
		}
	}
	out := map[string]any{"ok": true}
	rx, failed := enqueueReindex(r.Context(), h.Reindex, folder.Name, al.Tracks())
	addReindexOutcome(out, rx, failed)
	writeJSON(w, http.StatusOK, out)
}

type pictureCandidateDTO struct {
	ID       string   `json:"id"`
	ThumbURL string   `json:"thumbUrl"`
	ImageURL string   `json:"imageUrl"`
	IsFront  bool     `json:"isFront"`
	Types    []string `json:"types"`
	Comment  string   `json:"comment"`
}

// pictureCandidates proxies the Cover Art Archive listing for a release (and
// optional release-group) MBID.
func (h *ImagesHandler) pictureCandidates(w http.ResponseWriter, r *http.Request) {
	mbid := r.URL.Query().Get("mbid")
	releaseGroup := r.URL.Query().Get("release_group")
	if mbid == "" && releaseGroup == "" {
		h.Problems.Write(w, r, http.StatusBadRequest, "validation_error", "mbid or release_group is required")
		return
	}
	if h.CoverArt == nil {
		writeJSON(w, http.StatusOK, []pictureCandidateDTO{})
		return
	}
	imgs, err := h.CoverArt.List(r.Context(), mbid, releaseGroup)
	if err != nil {
		h.Problems.WriteUpstream(w, r, err, "Cover art could not be loaded right now. Try again in a moment.")
		return
	}
	out := make([]pictureCandidateDTO, 0, len(imgs))
	for _, img := range imgs {
		out = append(out, pictureCandidateDTO{
			ID:       img.ID,
			ThumbURL: img.ThumbURL,
			ImageURL: img.ImageURL,
			IsFront:  img.IsFront,
			Types:    img.Types,
			Comment:  img.Comment,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// pictureCandidateInfo downloads a Cover Art Archive candidate and reports the
// size, dimensions and format of the JPEG a save would write, so the editor can
// show what an online pick will write before the user saves. It mirrors the
// write's image_url download and conversion; nothing is persisted.
func (h *ImagesHandler) pictureCandidateInfo(w http.ResponseWriter, r *http.Request) {
	imgURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if imgURL == "" {
		h.Problems.Write(w, r, http.StatusBadRequest, "validation_error", "url is required")
		return
	}
	if h.CoverArt == nil {
		h.Problems.Write(w, r, http.StatusServiceUnavailable, "not_configured", "cover art search is not configured")
		return
	}
	data, derr := h.Downloads.GetOrLoad(imgURL, func() ([]byte, error) {
		b, _, err := h.CoverArt.DownloadImage(r.Context(), imgURL)
		return b, err
	})
	if derr != nil {
		writeFetchFailed(w, r, h.Problems, imgURL, derr)
		return
	}
	if len(data) == 0 {
		h.Problems.Write(w, r, http.StatusNotFound, "not_found", "no image found")
		return
	}
	writeJPEGMeta(w, r, h.Problems, data)
}

// fetchFailedDetail is the one answer every failed Cover Art Archive image
// fetch gets — a refused URL (off the archive's hosts, or leading to a
// non-public address) and an upstream failure alike — so the answer cannot be
// used to map hosts and ports behind the server.
const fetchFailedDetail = "Could not fetch the image."

// writeFetchFailed logs why fetching imgURL failed and answers the generic 502.
func writeFetchFailed(w http.ResponseWriter, r *http.Request, p *problemjson.Writer, imgURL string, err error) {
	slog.Warn("image fetch failed", "url", imgURL, "err", err)
	p.Write(w, r, http.StatusBadGateway, "upstream_error", fetchFailedDetail)
}

// writeJPEGMeta answers a candidate-info probe: the meta of data once
// converted to JPEG, or the status a save of data would answer with.
func writeJPEGMeta(w http.ResponseWriter, r *http.Request, p *problemjson.Writer, data []byte) {
	jpg, err := imageconv.ToJPEG(data)
	if err != nil {
		writeConversionError(w, r, p, err)
		return
	}
	writeJSON(w, http.StatusOK, toImageMeta(imageinfo.Describe(jpg)))
}

// writeConversionError answers an imageconv.ToJPEG failure. Input that is not
// a readable image, or is too large, is the caller's to fix: a 400 with a plain
// detail the editor shows as is, not the library's wording. Anything else is
// a 500.
func writeConversionError(w http.ResponseWriter, r *http.Request, p *problemjson.Writer, err error) {
	switch {
	case errors.Is(err, imageconv.ErrUndecodable):
		p.Write(w, r, http.StatusBadRequest, codeFor(http.StatusBadRequest), "The file is not an image the server can read.")
	case errors.Is(err, imageconv.ErrTooLarge):
		p.Write(w, r, http.StatusBadRequest, codeFor(http.StatusBadRequest),
			fmt.Sprintf("The image is too large (over %d megapixels).", imageconv.MaxPixels/1_000_000))
	default:
		p.Write(w, r, http.StatusInternalServerError, "internal", err.Error())
	}
}

// pictureImageSource returns the image bytes from either an uploaded "image"
// file part or a downloaded "image_url", as they came: the caller converts.
//
// status is the HTTP status to answer with on failure; a zero status alongside
// a non-nil err means the image_url download failed, which the caller answers
// with writeFetchFailed.
func (h *ImagesHandler) pictureImageSource(r *http.Request) (data []byte, status int, err error) {
	if file, _, ferr := r.FormFile("image"); ferr == nil {
		defer func() { _ = file.Close() }()
		data, rerr := io.ReadAll(io.LimitReader(file, maxPictureRequestBytes))
		if rerr != nil {
			return nil, http.StatusBadRequest, rerr
		}
		return data, 0, nil
	}
	if url := r.FormValue("image_url"); url != "" {
		if h.CoverArt == nil {
			return nil, http.StatusBadRequest, errPictureSource
		}
		data, derr := h.Downloads.GetOrLoad(url, func() ([]byte, error) {
			b, _, err := h.CoverArt.DownloadImage(r.Context(), url)
			return b, err
		})
		if derr != nil {
			return nil, 0, derr
		}
		return data, 0, nil
	}
	return nil, http.StatusBadRequest, errPictureSource
}
