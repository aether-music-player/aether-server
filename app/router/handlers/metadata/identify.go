package metadata

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"runtime/debug"
	"sync"

	"github.com/aether-music-player/aether-server/app/router/handlers/problems"
	"github.com/aether-music-player/aether-server/internal/identify"
	"github.com/aether-music-player/aether-server/internal/metadataedit"
	"github.com/aether-music-player/aether-server/internal/scanfolder"
	"github.com/aether-music-player/aether-server/internal/tags"
	"github.com/aether-music-player/aether-server/libs/acoustid"
	"github.com/go-bumbu/http/problemjson"
	"github.com/gorilla/mux"
)

// IdentifyService resolves an audio file to MusicBrainz recording candidates
// by acoustic fingerprint. Satisfied by *identify.Identifier. A nil service on
// the handler means identification is unavailable (fpcalc or the AcoustID key
// is missing) — the capabilities endpoint reports it and identify returns 503.
type IdentifyService interface {
	IdentifyFile(ctx context.Context, absPath string) ([]acoustid.Recording, error)
}

// defaultIdentifyUnavailableReason is used when identification is off but the
// application did not say why, so the UI never has to invent an explanation.
const defaultIdentifyUnavailableReason = "audio identification is not available on this server"

// IdentifyHandler serves the acoustic-identification endpoints of the metadata
// editor: per-file identify, album identify, and the capabilities probe that
// reports whether identification is available. It reads files (Reader, for the
// album-identify ranking hints) and resolves selections against the configured
// scan folders, but never writes — so it carries no reindexer.
type IdentifyHandler struct {
	// Folders is the set of configured scan folders the editor can address.
	Folders *scanfolder.Set
	Reader  tags.Reader
	// Identifier is optional: nil disables the identify endpoint and is
	// reported through /metadata/capabilities.
	Identifier IdentifyService
	// IdentifyUnavailableReason explains, in user-facing terms, why Identifier
	// is nil (missing fpcalc binary, missing AcoustID key, ...). Surfaced
	// through /metadata/capabilities so the UI can say what is missing instead
	// of silently hiding the feature. Ignored when Identifier is set.
	IdentifyUnavailableReason string
	// AlbumIdentifier maps a multi-file selection onto one release. Optional:
	// nil makes /metadata/identify-album answer 503, exactly as a nil
	// Identifier does for /metadata/identify.
	AlbumIdentifier AlbumIdentifyService
	// Problems writes this handler's application/problem+json error responses.
	Problems *problemjson.Writer
}

// Routes mounts the identify endpoints under an already-subrouted mux.Router.
// Endpoints live beneath /metadata/.
func (h *IdentifyHandler) Routes(r *mux.Router) {
	r.Path("/metadata/capabilities").Methods(http.MethodGet).HandlerFunc(h.capabilities)
	r.Path("/metadata/identify").Methods(http.MethodPost).HandlerFunc(h.identify)
	r.Path("/metadata/identify-album").Methods(http.MethodPost).HandlerFunc(h.identifyAlbum)
}

func (h *IdentifyHandler) capabilities(w http.ResponseWriter, _ *http.Request) {
	body := map[string]any{
		"identify": h.Identifier != nil,
		"limits": map[string]int{
			"read_paths":     maxReadPaths,
			"write_paths":    maxWritePaths,
			"identify_paths": maxIdentifyPaths,
		},
	}
	if h.Identifier == nil {
		reason := h.IdentifyUnavailableReason
		if reason == "" {
			reason = defaultIdentifyUnavailableReason
		}
		body["identify_unavailable_reason"] = reason
	}
	writeJSON(w, http.StatusOK, body)
}

type identifyRequest struct {
	ScanFolder string   `json:"scan_folder"`
	Paths      []string `json:"paths"`
}

type identifyArtistDTO struct {
	Name string `json:"name"`
	MBID string `json:"mbid"`
}

type identifyReleaseDTO struct {
	ReleaseMBID      string `json:"release_mbid"`
	ReleaseGroupMBID string `json:"release_group_mbid"`
	Album            string `json:"album"`
	Year             int    `json:"year"`
	TrackNumber      int    `json:"track_number"`
	DiscNumber       int    `json:"disc_number"`
}

type identifyCandidateDTO struct {
	Score         float64              `json:"score"`
	RecordingMBID string               `json:"recording_mbid"`
	Title         string               `json:"title"`
	Artists       []identifyArtistDTO  `json:"artists"`
	Releases      []identifyReleaseDTO `json:"releases"`
}

type identifyResultDTO struct {
	Path       string                 `json:"path"`
	Candidates []identifyCandidateDTO `json:"candidates"`
	// Error is one of identify's fixed sentences, never a Go error: this body is
	// rendered verbatim and a raw error would leak server paths and fpcalc's
	// stderr. ErrorKind says which sentence and what the user can do about it.
	Error     string `json:"error,omitempty"`
	ErrorKind string `json:"error_kind,omitempty"`
}

// failedRow is the result row for a path that produced no identification.
func failedRow(path string, kind identify.Kind) identifyResultDTO {
	return identifyResultDTO{
		Path: path, Candidates: []identifyCandidateDTO{},
		Error: identify.Reason(kind), ErrorKind: string(kind),
	}
}

func (h *IdentifyHandler) identify(w http.ResponseWriter, r *http.Request) {
	if h.Identifier == nil {
		reason := h.IdentifyUnavailableReason
		if reason == "" {
			reason = defaultIdentifyUnavailableReason
		}
		h.Problems.Write(w, r, http.StatusServiceUnavailable, "identify_unavailable", reason)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxSelectionBodyBytes)
	var body identifyRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		problems.WriteBodyError(h.Problems, w, r, err, "invalid JSON")
		return
	}
	folder, ok := resolveSelection(h.Folders, w, r, body.ScanFolder, body.Paths, 1, maxIdentifyPaths, h.Problems)
	if !ok {
		return
	}

	// One goroutine per path (at most maxIdentifyPaths). That is safe for the
	// server: the fpcalc client holds a server-wide slot limit
	// (Identify.FingerprintWorkers) that bounds the CPU-bound runs, and the
	// AcoustID client rate-limits lookups. Each goroutine writes only its own
	// index, so results keep the request order. Per-path errors are reported
	// per row, not as a request failure.
	results := make([]identifyResultDTO, len(body.Paths))
	var wg sync.WaitGroup
	for i, p := range body.Paths {
		abs, rerr := metadataedit.ResolveInRoot(folder.Path, p)
		if rerr != nil {
			results[i] = failedRow(p, identify.KindPath)
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			// This goroutine runs outside net/http's per-request recover, so a
			// panic here would crash the server. Turn it into this path's failure.
			defer func() {
				if v := recover(); v != nil {
					slog.Error("identify panicked", "path", p, "panic", v, "stack", string(debug.Stack()))
					results[i] = failedRow(p, identify.KindFingerprint)
				}
			}()
			recs, ierr := h.Identifier.IdentifyFile(r.Context(), abs)
			if ierr != nil {
				results[i] = failedRow(p, identify.FailureKind(ierr))
				return
			}
			results[i] = identifyResultDTO{Path: p, Candidates: toCandidateDTOs(recs)}
		}()
	}
	wg.Wait()
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

func toCandidateDTOs(recs []acoustid.Recording) []identifyCandidateDTO {
	out := make([]identifyCandidateDTO, 0, len(recs))
	for _, rec := range recs {
		c := identifyCandidateDTO{
			Score:         rec.Score,
			RecordingMBID: rec.MBID,
			Title:         rec.Title,
			Artists:       make([]identifyArtistDTO, 0, len(rec.Artists)),
			Releases:      make([]identifyReleaseDTO, 0, len(rec.Release)),
		}
		for _, a := range rec.Artists {
			c.Artists = append(c.Artists, identifyArtistDTO{Name: a.Name, MBID: a.MBID})
		}
		for _, rel := range rec.Release {
			c.Releases = append(c.Releases, identifyReleaseDTO{
				ReleaseMBID:      rel.MBID,
				ReleaseGroupMBID: rel.ReleaseGroupMBID,
				Album:            rel.Title,
				Year:             rel.Year,
				TrackNumber:      rel.TrackNumber,
				DiscNumber:       rel.DiscNumber,
			})
		}
		out = append(out, c)
	}
	return out
}
