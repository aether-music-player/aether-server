package router

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-bumbu/http/problemjson"
)

// assertUnsupportedMediaType checks w is the 415 problem.
func assertUnsupportedMediaType(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("status = %d, want 415: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("Content-Type = %q, want application/problem+json", ct)
	}
	var body problemjson.Details
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("415 body is not JSON: %s", w.Body.String())
	}
	if got := problemjson.Slug(body.Type); got != "unsupported_media_type" {
		t.Errorf("slug = %q, want unsupported_media_type", got)
	}
}

// A text/plain body needs no CORS preflight, so a cross-site form or fetch can
// send one; /api/v0 only accepts a body labelled application/json.
func TestApiV0RequiresJSONBody(t *testing.T) {
	cases := []struct {
		name        string
		contentType string // "-" leaves the header out
		chunked     bool
		want        int
	}{
		{"text/plain", "text/plain", false, http.StatusUnsupportedMediaType},
		{"no content type", "-", false, http.StatusUnsupportedMediaType},
		{"form urlencoded", "application/x-www-form-urlencoded", false, http.StatusUnsupportedMediaType},
		{"multipart", "multipart/form-data; boundary=x", false, http.StatusUnsupportedMediaType},
		{"json suffix type", "application/merge-patch+json", false, http.StatusUnsupportedMediaType},
		{"malformed", "application/json; =", false, http.StatusUnsupportedMediaType},
		{"json", "application/json", false, http.StatusCreated},
		{"json with charset", "application/json; charset=utf-8", false, http.StatusCreated},
		{"json upper case", "Application/JSON", false, http.StatusCreated},
		{"chunked text/plain", "text/plain", true, http.StatusUnsupportedMediaType},
		{"chunked json", "application/json", true, http.StatusCreated},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := newNativeAuthRouter(t)
			_, attach := doLogin(t, h, "alice", "secret")
			login := "carol" + string(rune('a'+i))
			var body io.Reader = strings.NewReader(`{"login":"` + login + `","password":"long-enough"}`)
			if tc.chunked {
				body = io.NopCloser(body) // unknown length: ContentLength -1
			}
			req := httptest.NewRequest(http.MethodPost, "/api/v0/users", body)
			if tc.contentType != "-" {
				req.Header.Set("Content-Type", tc.contentType)
			}
			attach(req)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)

			_, err := h.users.GetUserByLogin(login)
			if tc.want == http.StatusUnsupportedMediaType {
				assertUnsupportedMediaType(t, w)
				if err == nil {
					t.Error("user was created by a refused request")
				}
				return
			}
			if w.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", w.Code, tc.want, w.Body.String())
			}
			if err != nil {
				t.Errorf("user not created: %v", err)
			}
		})
	}
}

// Closing the text/plain login CSRF holds even on a browser that sends no
// Sec-Fetch-Site: the login form post is refused before the flow runs.
func TestLoginRequiresJSONBody(t *testing.T) {
	h, _ := newNativeAuthRouter(t)
	req := httptest.NewRequest(http.MethodPost, "/api/v0/auth/login",
		strings.NewReader(`{"username":"alice","password":"secret"}`))
	req.Header.Set("Content-Type", "text/plain")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertUnsupportedMediaType(t, w)
	if c := w.Result().Cookies(); len(c) != 0 {
		t.Errorf("refused login set cookies: %v", c)
	}
}

// A request without a body carries no Content-Type and needs none.
func TestBodylessApiV0RequestsPass(t *testing.T) {
	h, _ := newNativeAuthRouter(t, withTaskRunner)
	_, attach := doLogin(t, h, "alice", "secret")

	req := httptest.NewRequest(http.MethodPost, "/api/v0/tasks/executions/no-such-run/cancel", nil)
	attach(req)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code == http.StatusUnsupportedMediaType {
		t.Fatalf("bodyless cancel = 415, want it to reach the handler: %s", w.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/v0/auth/logout", nil)
	attach(req)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("bodyless logout = %d, want 200: %s", w.Code, w.Body.String())
	}
}

// The two /api/v0 uploads parse multipart only, so they take nothing else.
func TestApiV0UploadsRequireMultipart(t *testing.T) {
	h := newScanFolderRouter(t, t.TempDir())
	_, attach := doLogin(t, h, "alice", "secret")
	for _, path := range apiV0UploadPaths {
		t.Run(path, func(t *testing.T) {
			body, contentType := imageForm(t, map[string]string{}, noisePNG(t, 2, 2))
			req := httptest.NewRequest(http.MethodPost, path, body)
			req.Header.Set("Content-Type", contentType)
			attach(req)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code == http.StatusUnsupportedMediaType {
				t.Fatalf("multipart upload = 415, want it to reach the handler: %s", w.Body.String())
			}

			req = jsonRequest(http.MethodPost, path, bytes.NewReader([]byte(`{}`)))
			attach(req)
			w = httptest.NewRecorder()
			h.ServeHTTP(w, req)
			assertUnsupportedMediaType(t, w)
		})
	}
}

// A plain-text 415 from any handler gets the same slug the middleware writes.
func TestBareUnsupportedMediaTypeGetsItsSlug(t *testing.T) {
	h := newTestRouter(t)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/v0/nope", nil)
	h.jsonErrorEnvelope(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "wrong type", http.StatusUnsupportedMediaType)
	})).ServeHTTP(w, r)
	assertUnsupportedMediaType(t, w)
}

// /rest is untouched: Subsonic clients send forms and query strings, and its
// errors stay in the Subsonic envelope.
func TestRestBodiesAreNotTypeChecked(t *testing.T) {
	h := newNoAuthRestRouter(t)
	req := httptest.NewRequest(http.MethodPost, "/rest/createPlaylist.view?f=json&name=x",
		strings.NewReader("anything"))
	req.Header.Set("Content-Type", "text/plain")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); strings.Contains(ct, "problem") {
		t.Errorf("Content-Type = %q, want the Subsonic envelope", ct)
	}
}
