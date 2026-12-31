package router

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/aether-music-player/aether-server/internal/model"
	"github.com/aether-music-player/aether-server/internal/scanfolder"
	"github.com/aether-music-player/aether-server/internal/store"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// assertSecurityHeaders checks the three headers SecurityHeaders sets on every
// response, CSP included.
func assertSecurityHeaders(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	want := map[string]string{
		"Content-Security-Policy": "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
			"img-src 'self' data: blob: http: https:; media-src 'self' blob: http: https:; connect-src 'self'; " +
			"object-src 'none'; base-uri 'self'; frame-ancestors 'none'",
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "strict-origin-when-cross-origin",
	}
	for name, value := range want {
		if got := w.Header().Get(name); got != value {
			t.Errorf("%s = %q, want %q", name, got, value)
		}
	}
}

// Every response carries the headers — the SPA, /api/v0, /rest and the mux's
// own 405 answer, which a gorilla r.Use middleware never sees.
func TestSecurityHeadersOnEveryResponse(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Migrate(db); err != nil {
		t.Fatal(err)
	}
	h, err := New(Cfg{Store: store.New(db), DataDir: t.TempDir(), AuthMethod: "none"})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		method string
		target string
		status int // 0: any
	}{
		{name: "spa document", method: http.MethodGet, target: "/"},
		{name: "spa deep link", method: http.MethodGet, target: "/library/1"},
		{name: "api v0", method: http.MethodGet, target: "/api/v0/me"},
		{name: "rest", method: http.MethodGet, target: "/rest/ping.view?f=json"},
		{name: "mux 405", method: http.MethodDelete, target: "/no/such/route", status: http.StatusMethodNotAllowed},
		// GET always matches the SPA catch-all, so a 404 is a handler's.
		{name: "api v0 404", method: http.MethodGet, target: "/api/v0/libraries/999", status: http.StatusNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.target, nil))
			if tc.status != 0 && w.Code != tc.status {
				t.Fatalf("%s %s = %d, want %d", tc.method, tc.target, w.Code, tc.status)
			}
			assertSecurityHeaders(t, w)
		})
	}
}

// A handler that sets a stricter policy of its own keeps it: the middleware
// sets its headers before the handler runs, so the handler's Set wins.
func TestSecurityHeadersHandlerOverrideWins(t *testing.T) {
	h := SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
	if got := w.Header().Get("Content-Security-Policy"); got != "default-src 'none'; sandbox" {
		t.Errorf("Content-Security-Policy = %q, want the handler's own", got)
	}
	if got := w.Header().Values("Content-Security-Policy"); len(got) != 1 {
		t.Errorf("Content-Security-Policy sent %d times, want once: %q", len(got), got)
	}
}

// The metadata editor's picture responses keep their sandbox CSP through the
// full router (AETHER-42), instead of the SPA's looser one.
func TestSecurityHeadersKeepPictureCSP(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "Artist"), 0o750); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Artist", "cover.png"), buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	h, _ := newNativeAuthRouter(t, func(t *testing.T, cfg *Cfg, _ *gorm.DB) {
		t.Helper()
		set, err := scanfolder.NewSet([]scanfolder.Folder{{Name: "Music", Path: root}})
		if err != nil {
			t.Fatal(err)
		}
		cfg.ScanFolders = set
		cfg.TagReader = noopTagReader{}
	})
	_, attach := doLogin(t, h, "alice", "secret")

	q := url.Values{"scan_folder": {"Music"}, "slot": {"folder"}, "file": {"Artist/cover.png"}}
	req := httptest.NewRequest(http.MethodGet, "/api/v0/metadata/pictures/image?"+q.Encode(), nil)
	attach(req)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GET picture = %d, want 200: %s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Content-Type"); got != "image/png" {
		t.Errorf("Content-Type = %q, want image/png", got)
	}
	if got := w.Header().Values("Content-Security-Policy"); len(got) != 1 || got[0] != "default-src 'none'; sandbox" {
		t.Errorf("Content-Security-Policy = %q, want only the picture sandbox policy", got)
	}
	if got := w.Header().Get("Referrer-Policy"); got != "strict-origin-when-cross-origin" {
		t.Errorf("Referrer-Policy = %q, want strict-origin-when-cross-origin", got)
	}
}
