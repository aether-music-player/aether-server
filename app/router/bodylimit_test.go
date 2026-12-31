package router

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aether-music-player/aether-server/internal/model"
	"github.com/aether-music-player/aether-server/internal/scanfolder"
	"github.com/aether-music-player/aether-server/internal/store"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

const twoMiB = 2 << 20

// countingReader stands in for a request body and records whether anything
// read it.
type countingReader struct{ n int }

func (c *countingReader) Read(p []byte) (int, error) {
	c.n += len(p)
	return len(p), nil
}

// problemType decodes a problem+json body's type URI.
func problemType(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var p struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatalf("decoding the problem body: %v: %s", err, w.Body.String())
	}
	return p.Type
}

// subsonicError decodes a /rest envelope and returns its status and error.
func subsonicError(t *testing.T, w *httptest.ResponseRecorder) (status string, code int, msg string) {
	t.Helper()
	var body struct {
		SubsonicResponse struct {
			Status string `json:"status"`
			Error  struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		} `json:"subsonic-response"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decoding the envelope: %v: %s", err, w.Body.String())
	}
	r := body.SubsonicResponse
	return r.Status, r.Error.Code, r.Error.Message
}

// A declared body over 1 MiB is refused before anyone reads it — the
// unauthenticated login and logout included, which decode before they know who
// is asking.
func TestOversizedBodyIsRefusedUnread(t *testing.T) {
	doc := specDoc(t)
	h, _ := newNativeAuthRouter(t)
	for _, tc := range []struct{ operationID, target string }{
		{"logout", "/api/v0/auth/logout"},
		{"login", "/api/v0/auth/login"},
	} {
		target := tc.target
		t.Run(target, func(t *testing.T) {
			body := &countingReader{}
			req := httptest.NewRequest(http.MethodPost, target, body)
			req.ContentLength = twoMiB
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)

			if w.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("POST %s with 2 MiB = %d, want 413: %s", target, w.Code, w.Body.String())
			}
			if got := problemType(t, w); got != "https://aether.local/probs/payload_too_large" {
				t.Errorf("type = %q, want payload_too_large", got)
			}
			assertJSONResponse(t, doc, tc.operationID, http.StatusRequestEntityTooLarge, w)
			if body.n != 0 {
				t.Errorf("read %d bytes of the body, want none", body.n)
			}
		})
	}
}

// A chunked body declares no length, so the limit trips while the handler
// decodes it; the handler answers 413 too.
func TestChunkedOversizedBodyIsRefused(t *testing.T) {
	h, _ := newNativeAuthRouter(t)
	_, attach := doLogin(t, h, "alice", "secret")
	huge := `{"tokenId":"` + strings.Repeat("a", twoMiB) + `"}`
	for _, tc := range []struct{ method, target string }{
		{http.MethodPost, "/api/v0/auth/logout"},
		{http.MethodPut, "/api/v0/auth/password"},
		{http.MethodPost, "/api/v0/auth/tokens"},
	} {
		method, target := tc.method, tc.target
		t.Run(target, func(t *testing.T) {
			req := httptest.NewRequest(method, target, io.NopCloser(strings.NewReader(huge)))
			req.ContentLength = -1
			req.Header.Set("Content-Type", "application/json")
			attach(req)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)

			if w.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("chunked %s %s with 2 MiB = %d, want 413: %s", method, target, w.Code, w.Body.String())
			}
			if got := problemType(t, w); got != "https://aether.local/probs/payload_too_large" {
				t.Errorf("type = %q, want payload_too_large", got)
			}
		})
	}
}

// newNoAuthRestRouter builds an auth-"none" router with a store, so /rest is
// mounted and every caller is its admin.
func newNoAuthRestRouter(t *testing.T) *MainAppHandler {
	t.Helper()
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
	return h
}

// /rest keeps its envelope for an oversized body: HTTP 200, status failed,
// error code 0 — Subsonic clients read any other status as a transport failure.
func TestRestOversizedBodyGetsEnvelope(t *testing.T) {
	h := newNoAuthRestRouter(t)
	body := &countingReader{}
	req := httptest.NewRequest(http.MethodPost, "/rest/ping.view?f=json", body)
	req.ContentLength = twoMiB
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("HTTP status = %d, want 200", w.Code)
	}
	status, code, msg := subsonicError(t, w)
	if status != "failed" || code != 0 || msg != "request body too large" {
		t.Fatalf("envelope = %s/%d/%q, want failed/0/\"request body too large\"", status, code, msg)
	}
	if body.n != 0 {
		t.Errorf("read %d bytes of the body, want none", body.n)
	}
}

// multipartFiller builds a multipart body whose only part is a size-byte file
// named "filler": past the global limit, and missing every field the upload
// handlers need, so the handler's own validation answers.
func multipartFiller(t *testing.T, size int) (*bytes.Buffer, string) {
	t.Helper()
	body := &bytes.Buffer{}
	form := multipart.NewWriter(body)
	part, err := form.CreateFormFile("filler", "filler.bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(make([]byte, size)); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	return body, form.FormDataContentType()
}

// Every /rest upload route skips the global limit: a 2 MiB form reaches the
// handler, which answers for the missing id (code 10), not for the size.
func TestRestUploadRoutesSkipTheGlobalLimit(t *testing.T) {
	h := newNoAuthRestRouter(t)
	for _, name := range restUploadEndpoints {
		for _, target := range []string{"/rest/" + name, "/rest/" + name + ".view"} {
			t.Run(target, func(t *testing.T) {
				body, contentType := multipartFiller(t, twoMiB)
				req := httptest.NewRequest(http.MethodPost, target+"?f=json", body)
				req.Header.Set("Content-Type", contentType)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)

				status, code, msg := subsonicError(t, w)
				if status != "failed" || code != 10 {
					t.Fatalf("envelope = %s/%d/%q, want the handler's missing-parameter error 10", status, code, msg)
				}
			})
		}
	}
}

// noisePNG encodes an uncompressed, opaque w×h PNG: its size on the wire is
// about 3·w·h bytes.
func noisePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{uint8(x * 7), uint8(y * 13), uint8(x * y), 255})
		}
	}
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// newScanFolderRouter builds a native-auth router whose one scan folder,
// "Music", is root, holding Album/a.flac.
func newScanFolderRouter(t *testing.T, root string) *MainAppHandler {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "Album"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Album", "a.flac"), []byte("audio"), 0o600); err != nil {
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
	return h
}

// imageForm builds a multipart body with fields and img as the "image" part.
func imageForm(t *testing.T, fields map[string]string, img []byte) (*bytes.Buffer, string) {
	t.Helper()
	body := &bytes.Buffer{}
	form := multipart.NewWriter(body)
	for k, v := range fields {
		if err := form.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	part, err := form.CreateFormFile("image", "cover.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(img); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	return body, form.FormDataContentType()
}

// The metadata editor's picture upload keeps its own 12 MiB cap: a 10 MiB
// image saves.
func TestPictureUploadOverTheGlobalLimitSaves(t *testing.T) {
	root := t.TempDir()
	h := newScanFolderRouter(t, root)
	_, attach := doLogin(t, h, "alice", "secret")

	img := noisePNG(t, 1900, 1900)
	if len(img) < 10<<20 {
		t.Fatalf("image is %d bytes, want at least 10 MiB", len(img))
	}
	body, contentType := imageForm(t, map[string]string{"scan_folder": "Music", "slot": "folder", "paths": "Album/a.flac"}, img)
	req := httptest.NewRequest(http.MethodPost, "/api/v0/metadata/pictures", body)
	req.Header.Set("Content-Type", contentType)
	attach(req)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("POST /metadata/pictures with 10 MiB = %d, want 200: %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "Album", "cover.jpg")); err != nil {
		t.Fatalf("the picture was not saved: %v", err)
	}
}

// The artist-image upload is an upload route too: a 2 MiB portrait saves.
func TestArtistImageUploadOverTheGlobalLimitSaves(t *testing.T) {
	root := t.TempDir()
	h := newScanFolderRouter(t, root)
	_, attach := doLogin(t, h, "alice", "secret")

	img := noisePNG(t, 850, 850)
	if len(img) <= twoMiB {
		t.Fatalf("image is %d bytes, want over 2 MiB", len(img))
	}
	body, contentType := imageForm(t, map[string]string{"scan_folder": "Music", "path": "Album"}, img)
	req := httptest.NewRequest(http.MethodPost, "/api/v0/metadata/artist-image", body)
	req.Header.Set("Content-Type", contentType)
	attach(req)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("POST /metadata/artist-image with 2 MiB = %d, want 200: %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "Album", "artist.jpg")); err != nil {
		t.Fatalf("the portrait was not saved: %v", err)
	}
}

// boundedReader serves a body from r and counts the bytes handed out.
type boundedReader struct {
	r io.Reader
	n int
}

func (b *boundedReader) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	b.n += n
	return n, err
}

// The login handler is go-bumbu/userauth's: it answers a chunked oversized
// body with 400 "invalid JSON body", not 413, but still reads no more than the
// 1 MiB cap (http.MaxBytesReader reads at most one byte past it).
func TestChunkedOversizedLoginIsRefusedBounded(t *testing.T) {
	h, _ := newNativeAuthRouter(t)
	body := &boundedReader{r: strings.NewReader(`{"username":"` + strings.Repeat("a", twoMiB) + `","password":"x"}`)}
	req := httptest.NewRequest(http.MethodPost, "/api/v0/auth/login", io.NopCloser(body))
	req.ContentLength = -1
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("chunked POST /auth/login with 2 MiB = %d, want 400: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "invalid JSON body") {
		t.Errorf("body = %s, want \"invalid JSON body\"", w.Body.String())
	}
	if body.n > maxBodyBytes+1 {
		t.Errorf("read %d bytes of the body, want at most %d", body.n, maxBodyBytes+1)
	}
}

// Only POST makes a /rest upload endpoint an upload route: any other method
// gets the global cap, answered with the envelope, code 0, unread (D6).
func TestRestUploadEndpointNonPostGetsTheGlobalLimit(t *testing.T) {
	h := newNoAuthRestRouter(t)
	for _, method := range []string{http.MethodPut, http.MethodGet} {
		t.Run(method, func(t *testing.T) {
			body := &countingReader{}
			req := httptest.NewRequest(method, "/rest/updateAlbum.view?f=json", body)
			req.ContentLength = twoMiB
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)

			if w.Code != http.StatusOK {
				t.Fatalf("HTTP status = %d, want 200", w.Code)
			}
			status, code, msg := subsonicError(t, w)
			if status != "failed" || code != 0 || msg != "request body too large" {
				t.Fatalf("envelope = %s/%d/%q, want failed/0/\"request body too large\"", status, code, msg)
			}
			if body.n != 0 {
				t.Errorf("read %d bytes of the body, want none", body.n)
			}
		})
	}
}
