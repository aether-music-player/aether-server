package metadata_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	metaHandler "github.com/aether-music-player/aether-server/app/router/handlers/metadata"
	"github.com/aether-music-player/aether-server/app/router/handlers/problems"
	"github.com/aether-music-player/aether-server/internal/scanfolder"
	"github.com/go-bumbu/http/problemjson"
	"github.com/gorilla/mux"
)

// newCapHandler wires all three metadata handlers (identify, tags, images) onto
// one router — with a fake Identifier/AlbumIdentifier so identify/identify-album
// reach their paths[] validation instead of short-circuiting on 503 — for
// exercising the per-endpoint path caps across every paths[]-accepting
// endpoint, which now span all three handlers.
func newCapHandler(t *testing.T) (*mux.Router, scanfolder.Folder) {
	t.Helper()
	set, err := scanfolder.NewSet([]scanfolder.Folder{{Name: "Main", Path: t.TempDir(), FollowSymlinks: true}})
	if err != nil {
		t.Fatal(err)
	}
	folder, _ := set.ByName("Main")
	r := mux.NewRouter()
	(&metaHandler.IdentifyHandler{
		Folders:         set,
		Reader:          nullReader{},
		Identifier:      fakeIdentifier{},
		AlbumIdentifier: &fakeAlbumIdentifier{},
		Problems:        problems.New(false),
	}).Routes(r)
	(&metaHandler.TagsHandler{Folders: set, Reader: nullReader{}, Reindex: &fakeReindexer{}, Problems: problems.New(false)}).Routes(r)
	(&metaHandler.ImagesHandler{Folders: set, Reader: nullReader{}, Problems: problems.New(false)}).Routes(r)
	return r, folder
}

// TestCapPerEndpoint pins the per-cost-class path caps: reads (raw-tags,
// inventory, identify-album) 1000, writes (PUT tracks, reindex, removals) 100,
// identify 25. At the cap a request is not refused for its size; one over is a
// 422 with the shared "too many paths in one request" detail.
func TestCapPerEndpoint(t *testing.T) {
	r, folder := newCapHandler(t)
	for _, tc := range []struct {
		method, route string
		cap           int
	}{
		{http.MethodPost, "/metadata/identify", 25},
		{http.MethodPost, "/metadata/identify-album", 1000},
		{http.MethodPost, "/metadata/tracks/raw-tags", 1000},
		{http.MethodPost, "/metadata/pictures/inventory", 1000},
		{http.MethodPut, "/metadata/tracks", 100},
		{http.MethodPost, "/metadata/reindex", 100},
		{http.MethodPost, "/metadata/pictures/removals", 100},
	} {
		send := func(n int) *httptest.ResponseRecorder {
			paths := make([]string, n)
			for i := range paths {
				paths[i] = "album/" + strconv.Itoa(i) + ".flac"
			}
			// Extra keys are ignored by endpoints that do not read them.
			body, err := json.Marshal(map[string]any{
				"scan_folder": folder.Name,
				"paths":       paths,
				"fields":      map[string]any{"title": "x"},
				"type":        "Front Cover",
				"slot":        "embedded",
			})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(tc.method, tc.route, bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			return w
		}
		t.Run(tc.route+"/at-cap", func(t *testing.T) {
			if w := send(tc.cap); w.Code == http.StatusUnprocessableEntity {
				t.Fatalf("%d paths refused with 422: %s", tc.cap, w.Body.String())
			}
		})
		t.Run(tc.route+"/over-cap", func(t *testing.T) {
			w := send(tc.cap + 1)
			if w.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status %d, want 422: %s", w.Code, w.Body.String())
			}
			if ct := w.Header().Get("Content-Type"); ct != "application/problem+json" {
				t.Fatalf("Content-Type = %q, want application/problem+json", ct)
			}
			var got problemjson.ValidationDetails
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.Detail != "too many paths in one request" {
				t.Fatalf("detail = %q", got.Detail)
			}
			if len(got.Errors) == 0 || got.Errors[0].Pointer != "/paths" {
				t.Fatalf("expected a /paths field error, got %+v", got.Errors)
			}
		})
	}
}
