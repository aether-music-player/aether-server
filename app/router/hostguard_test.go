package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aether-music-player/aether-server/internal/model"
	"github.com/aether-music-player/aether-server/internal/store"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// newHostGuardRouter builds a none-mode router with a store (so /rest is
// mounted) and the given Host list.
func newHostGuardRouter(t *testing.T, hosts []string) *MainAppHandler {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Migrate(db); err != nil {
		t.Fatal(err)
	}
	h, err := New(Cfg{Store: store.New(db), DataDir: t.TempDir(), AuthMethod: "none", AllowedHosts: hosts})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// In auth none the router answers only to the listed hosts: a DNS-rebound
// name pointing at 127.0.0.1 is refused before any handler runs.
func TestHostGuard(t *testing.T) {
	h := newHostGuardRouter(t, []string{"localhost", "127.0.0.1", "::1", "192.168.1.10", "music.lan", "fe80::1"})

	allowed := []string{"localhost:8075", "localhost", "127.0.0.1", "127.0.0.1:8075", "[::1]:8075", "[::1]",
		"192.168.1.10:8075", "MUSIC.LAN.", "music.lan", "Music.Lan:443",
		// An IPv6 literal matches in any spelling.
		"[fe80::1]:8075", "[FE80:0::1]", "[0:0:0:0:0:0:0:1]:8075"}
	for _, host := range allowed {
		t.Run("allowed "+host, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/api/v0/health", nil)
			r.Host = host
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
			}
		})
	}

	refused := []string{"evil.example", "evil.example:8075", "127.0.0.1.nip.io", "localhost.evil.example", ""}
	for _, host := range refused {
		t.Run("refused api "+host, func(t *testing.T) {
			for _, target := range []string{"/api/v0/health", "/"} {
				r := httptest.NewRequest(http.MethodGet, target, nil)
				r.Host = host
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != http.StatusMisdirectedRequest {
					t.Fatalf("%s: status = %d, want 421: %s", target, w.Code, w.Body.String())
				}
				if ct := w.Header().Get("Content-Type"); ct != "application/problem+json" {
					t.Fatalf("%s: Content-Type = %q, want application/problem+json", target, ct)
				}
				var body struct {
					Type string `json:"type"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
					t.Fatalf("%s: decode: %v", target, err)
				}
				if body.Type != "https://aether.local/probs/host_not_allowed" {
					t.Fatalf("%s: type = %q, want the host_not_allowed slug", target, body.Type)
				}
				assertSecurityHeaders(t, w)
			}
		})
		t.Run("refused rest "+host, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/rest/ping.view?f=json", nil)
			r.Host = host
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 (Subsonic envelope): %s", w.Code, w.Body.String())
			}
			var env struct {
				Resp struct {
					Status string `json:"status"`
					Error  struct {
						Code int `json:"code"`
					} `json:"error"`
				} `json:"subsonic-response"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
				t.Fatalf("decode: %v: %s", err, w.Body.String())
			}
			if env.Resp.Status != "failed" || env.Resp.Error.Code != 0 {
				t.Fatalf("envelope = %+v, want failed with code 0", env.Resp)
			}
		})
	}
}

// Without AllowedHosts (the authenticated modes) there is no Host check.
func TestHostGuardOffWithoutAllowedHosts(t *testing.T) {
	h := newHostGuardRouter(t, nil)
	r := httptest.NewRequest(http.MethodGet, "/api/v0/health", nil)
	r.Host = "evil.example"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
}
