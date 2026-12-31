package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-bumbu/http/problemjson"
)

// crossOriginHeaders sets the browser's cross-origin signals on r; an empty
// value leaves the header out.
func crossOriginHeaders(r *http.Request, origin, fetchSite string) {
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if fetchSite != "" {
		r.Header.Set("Sec-Fetch-Site", fetchSite)
	}
}

// assertCrossOriginRefused checks w is the cross-origin 403 problem.
func assertCrossOriginRefused(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("Content-Type = %q, want application/problem+json", ct)
	}
	var body problemjson.Details
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("403 body is not JSON: %s", w.Body.String())
	}
	if got := problemjson.Slug(body.Type); got != "forbidden" {
		t.Errorf("slug = %q, want forbidden", got)
	}
}

// A browser request from another site (scenario 1: XSS on a sibling subdomain
// or another port, both same-site) must not reach an admin route with the
// admin's cookie. Requests without browser signals (curl, the desktop
// player's Rust transport), same-origin ones and the desktop player's own
// origins pass.
func TestCrossOriginCheckOnApiV0(t *testing.T) {
	cases := []struct {
		name      string
		origin    string
		fetchSite string
		refused   bool
	}{
		{"cross-site", "", "cross-site", true},
		{"same-site sibling", "", "same-site", true},
		{"foreign origin without fetch metadata", "https://evil.example", "", true},
		{"null origin", "null", "", true},
		{"same-origin", "", "same-origin", false},
		{"no browser signals", "", "", false},
		{"origin matches host", "http://example.com", "", false},
		{"tauri scheme", "tauri://localhost", "", false},
		{"tauri scheme cross-site", "tauri://localhost", "cross-site", false},
		{"tauri http", "http://tauri.localhost", "", false},
		{"tauri http cross-site", "http://tauri.localhost", "cross-site", false},
		{"tauri https", "https://tauri.localhost", "", false},
		{"tauri https cross-site", "https://tauri.localhost", "cross-site", false},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := newNativeAuthRouter(t)
			_, attach := doLogin(t, h, "alice", "secret")
			login := "carol" + string(rune('a'+i))
			req := jsonRequest(http.MethodPost, "/api/v0/users",
				strings.NewReader(`{"login":"`+login+`","password":"long-enough","role":"admin"}`))
			attach(req)
			crossOriginHeaders(req, tc.origin, tc.fetchSite)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)

			_, err := h.users.GetUserByLogin(login)
			if tc.refused {
				assertCrossOriginRefused(t, w)
				if err == nil {
					t.Error("user was created by a refused request")
				}
				return
			}
			if w.Code != http.StatusCreated {
				t.Fatalf("status = %d, want 201: %s", w.Code, w.Body.String())
			}
			if err != nil {
				t.Errorf("user not created: %v", err)
			}
		})
	}
}

// Login CSRF: a cross-site page must not log the browser into the attacker's
// account. The login route is public, but not exempt from the check.
func TestCrossOriginCheckCoversLogin(t *testing.T) {
	h, _ := newNativeAuthRouter(t)
	req := jsonRequest(http.MethodPost, "/api/v0/auth/login",
		strings.NewReader(`{"username":"alice","password":"secret"}`))
	crossOriginHeaders(req, "https://evil.example", "cross-site")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCrossOriginRefused(t, w)
	if c := w.Result().Cookies(); len(c) != 0 {
		t.Errorf("refused login set cookies: %v", c)
	}
}

// Safe methods change nothing, so a cross-site GET passes.
func TestCrossOriginCheckPassesSafeMethods(t *testing.T) {
	h, _ := newNativeAuthRouter(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v0/me", nil)
	crossOriginHeaders(req, "https://evil.example", "cross-site")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("cross-site GET /me = %d, want 200: %s", w.Code, w.Body.String())
	}
}

// Scenario 2: with auth none no credential guards /api/v0, so any page the
// operator visits could POST to it; the check is what refuses it. Proxy mode
// gets the same check (its auth cookies are SameSite=Lax too).
func TestCrossOriginCheckInEveryAuthMode(t *testing.T) {
	proxy, _ := newProxyAuthRouter(t, nil)
	for _, tc := range []struct {
		name string
		h    *MainAppHandler
		req  *http.Request
	}{
		{"none", newTestRouter(t), jsonRequest(http.MethodPost, "/api/v0/tasks/scan/trigger", strings.NewReader(`{}`))},
		{"proxy", proxy, func() *http.Request {
			r := proxyMintReq("alice")
			r.Header.Set("Content-Type", "application/json")
			return r
		}()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			crossOriginHeaders(tc.req, "https://evil.example", "cross-site")
			w := httptest.NewRecorder()
			tc.h.ServeHTTP(w, tc.req)
			assertCrossOriginRefused(t, w)
		})
	}
}

// In production the 403 is masked like every other problem: status and
// reference only, no detail.
func TestCrossOriginRefusalIsMaskedInProduction(t *testing.T) {
	h := newMaskedTestRouter(t)
	req := jsonRequest(http.MethodPost, "/api/v0/tasks/scan/trigger", strings.NewReader(`{}`))
	req.Header.Set(requestIDHeader, "test-request-id")
	crossOriginHeaders(req, "", "cross-site")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403: %s", w.Code, w.Body.String())
	}
	var body problemjson.Details
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("masked 403 body is not JSON: %s", w.Body.String())
	}
	if body.Detail != "" {
		t.Errorf("detail = %q, want empty under ModeMasked", body.Detail)
	}
	if got := problemjson.Slug(body.Type); got != problemjson.SlugMasked {
		t.Errorf("slug = %q, want %q", got, problemjson.SlugMasked)
	}
	if body.Reference != "test-request-id" {
		t.Errorf("reference = %q, want the Request-Id echoed back", body.Reference)
	}
}
