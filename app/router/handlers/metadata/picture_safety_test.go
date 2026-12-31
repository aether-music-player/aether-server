package metadata_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	metaHandler "github.com/aether-music-player/aether-server/app/router/handlers/metadata"
	"github.com/aether-music-player/aether-server/app/router/handlers/problems"
	"github.com/aether-music-player/aether-server/internal/metadataedit"
	"github.com/aether-music-player/aether-server/internal/scanfolder"
	"github.com/gorilla/mux"
)

// The policy every served picture must carry: no MIME sniffing, and a CSP that
// keeps the response from running as a page on the Aether origin.
const wantPictureCSP = "default-src 'none'; sandbox"

var (
	htmlPayload = []byte("<html><body><script>fetch('/api/v0/tokens')</script></body></html>")
	svgPayload  = []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
)

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func symlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

func getPicture(r http.Handler, scanFolder, file, slot string) *httptest.ResponseRecorder {
	q := url.Values{"scan_folder": {scanFolder}, "file": {file}, "slot": {slot}, "type": {"Front Cover"}}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metadata/pictures/image?"+q.Encode(), nil))
	return w
}

func assertSafeImage(t *testing.T, w *httptest.ResponseRecorder, wantType string) {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Content-Type"); got != wantType {
		t.Errorf("Content-Type = %q, want %q", got, wantType)
	}
	if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := w.Header().Get("Content-Security-Policy"); got != wantPictureCSP {
		t.Errorf("Content-Security-Policy = %q, want %q", got, wantPictureCSP)
	}
}

// A folder-slot file is served only when its bytes decode as an image, and then
// with the decoded format's type: the extension decides nothing. HTML and SVG —
// pages that would run script on the Aether origin — answer 404.
func TestPictureImage_ServesOnlyDecodedImages(t *testing.T) {
	root := t.TempDir()
	jpg := jpegBytes(t)
	files := map[string][]byte{
		"evil.html":      htmlPayload,
		"evil.svg":       svgPayload,
		"evil.xhtml":     htmlPayload,
		"fake.png":       htmlPayload,
		"cover.png":      pngBytes,
		"photo.jpg":      jpg,
		"disguised.html": pngBytes,
	}
	for name, data := range files {
		writeFile(t, filepath.Join(root, name), data)
	}
	r, folder := newPictureHandler(t, root, nil)

	tests := []struct {
		file     string
		wantType string // "" means 404
	}{
		{"evil.html", ""},
		{"evil.svg", ""},
		{"evil.xhtml", ""},
		{"fake.png", ""},
		{"cover.png", "image/png"},
		{"photo.jpg", "image/jpeg"},
		{"disguised.html", "image/png"},
	}
	for _, tc := range tests {
		t.Run(tc.file, func(t *testing.T) {
			w := getPicture(r, folder.Name, tc.file, "folder")
			if tc.wantType == "" {
				if w.Code != http.StatusNotFound {
					t.Fatalf("status = %d, want 404 (Content-Type %q)", w.Code, w.Header().Get("Content-Type"))
				}
				return
			}
			assertSafeImage(t, w, tc.wantType)
			if !bytes.Equal(w.Body.Bytes(), files[tc.file]) {
				t.Errorf("served %d bytes, want the %d-byte original", w.Body.Len(), len(files[tc.file]))
			}
		})
	}
}

// Embedded bytes are typed by decoding too: a "picture" whose bytes start with
// <html must not come back as text/html.
func TestPictureImage_EmbeddedServesOnlyDecodedImages(t *testing.T) {
	fx := "../../../../internal/metadataedit/testdata/empty.flac"
	if _, err := os.Stat(fx); err != nil {
		t.Skipf("no fixture at %s: %v", fx, err)
	}
	root := t.TempDir()
	copyFixture(t, fx, filepath.Join(root, "evil.flac"))
	copyFixture(t, fx, filepath.Join(root, "good.flac"))
	if err := metadataedit.WriteEmbeddedPicture(filepath.Join(root, "evil.flac"), "Front Cover", htmlPayload, "image/png"); err != nil {
		t.Fatal(err)
	}
	if err := metadataedit.WriteEmbeddedPicture(filepath.Join(root, "good.flac"), "Front Cover", pngBytes, ""); err != nil {
		t.Fatal(err)
	}
	r, folder := newPictureHandler(t, root, nil)

	if w := getPicture(r, folder.Name, "evil.flac", "embedded"); w.Code != http.StatusNotFound {
		t.Fatalf("embedded HTML: status = %d, want 404 (Content-Type %q)", w.Code, w.Header().Get("Content-Type"))
	}
	assertSafeImage(t, getPicture(r, folder.Name, "good.flac", "embedded"), "image/png")
}

// A thumbnail request for bytes that do not decode falls back to the original,
// which must then be refused like any other non-image.
func TestPictureImage_ThumbFallbackRefusesNonImage(t *testing.T) {
	srv, folder, _ := pictureImageServer(t, htmlPayload)
	for _, size := range []string{"160", ""} {
		resp, _ := fetchPicture(t, pictureImageURL(srv, folder, size))
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("size=%q: status = %d, want 404 (Content-Type %q)", size, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
	}
}

// symlinkedRoot builds a scan folder holding links out of it: out.png (a file
// link), outdir (a directory link) and, for the artist-image endpoints,
// Artist/artist.jpg pointing at an image outside.
func symlinkedRoot(t *testing.T) (root, outside string) {
	t.Helper()
	outside = t.TempDir()
	writeFile(t, filepath.Join(outside, "secret.png"), pngBytes)
	writeFile(t, filepath.Join(outside, "artist.jpg"), jpegBytes(t))
	writeFile(t, filepath.Join(outside, "01.flac"), []byte("audio"))
	root = t.TempDir()
	symlinkOrSkip(t, filepath.Join(outside, "secret.png"), filepath.Join(root, "out.png"))
	symlinkOrSkip(t, outside, filepath.Join(root, "outdir"))
	mkAlbumTrack(t, root, "Artist", "Album")
	symlinkOrSkip(t, filepath.Join(outside, "artist.jpg"), filepath.Join(root, "Artist", "artist.jpg"))
	return root, outside
}

// D1: the metadata editor refuses a symlink that leaves the scan root, for
// reads and for writes, whatever the folder's FollowSymlinks says. A file
// reference out of the root is a bad reference (400), like a `..` one.
func TestPictureImage_RefusesSymlinkOutOfRoot(t *testing.T) {
	root, _ := symlinkedRoot(t)
	r, folder := newPictureHandler(t, root, nil)
	for _, file := range []string{"out.png", "outdir/secret.png"} {
		if w := getPicture(r, folder.Name, file, "folder"); w.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", file, w.Code)
		}
	}
}

func TestApplyPicture_RefusesSymlinkOutOfRoot(t *testing.T) {
	root, outside := symlinkedRoot(t)
	r, folder := newPictureHandler(t, root, nil)
	body, ct := buildPictureForm(t, folder.Name, "folder", "Back Cover", []string{"outdir/01.flac"}, "x.png", pngBytes)
	if w := postPicture(t, r, body, ct); w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(outside, "back.jpg")); !os.IsNotExist(err) {
		t.Fatalf("a picture was written outside the scan root (stat err %v)", err)
	}
}

func TestUpdateTracks_RefusesSymlinkOutOfRoot(t *testing.T) {
	root, _ := symlinkedRoot(t)
	set, err := scanfolder.NewSet([]scanfolder.Folder{{Name: "Main", Path: root, FollowSymlinks: true}})
	if err != nil {
		t.Fatal(err)
	}
	r := mux.NewRouter()
	(&metaHandler.TagsHandler{Folders: set, Reader: nullReader{}, Problems: problems.New(false)}).Routes(r)
	payload := `{"scan_folder":"Main","paths":["outdir/01.flac"],"fields":{"title":"x"}}`
	req := httptest.NewRequest(http.MethodPut, "/metadata/tracks", bytes.NewBufferString(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", w.Code, w.Body.String())
	}
}

func TestArtistImage_RefusesSymlinkOutOfRoot(t *testing.T) {
	root, outside := symlinkedRoot(t)
	r, folder := newArtistImageHandler(t, root, nullReader{}, nil, nil)

	// The artist image itself links out of the root.
	if w := reqArtistImage(t, r, http.MethodGet, folder.Name, "Artist"); w.Code != http.StatusNotFound {
		t.Errorf("GET via file link: status = %d, want 404", w.Code)
	}
	// The selected folder links out of the root.
	if w := reqArtistImage(t, r, http.MethodGet, folder.Name, "outdir"); w.Code != http.StatusBadRequest {
		t.Errorf("GET via dir link: status = %d, want 400", w.Code)
	}
	if w := reqArtistImage(t, r, http.MethodDelete, folder.Name, "outdir"); w.Code != http.StatusBadRequest {
		t.Errorf("DELETE via dir link: status = %d, want 400", w.Code)
	}
	if _, err := os.Stat(filepath.Join(outside, "artist.jpg")); err != nil {
		t.Fatalf("the artist image outside the root was touched: %v", err)
	}
}

// An artist image that links out of the root is treated as absent by the
// artist-folder report: no filename, and no size or format of the outside file.
func TestArtistFolder_IgnoresImageOutOfRoot(t *testing.T) {
	root, _ := symlinkedRoot(t)
	r, folder := newArtistImageHandler(t, root, taggedReader{"Artist"}, nil, nil)
	w, body := fetchArtistFolder(t, r, folder.Name, "Artist")
	if w.Code != http.StatusOK || !body.Eligible {
		t.Fatalf("status = %d, body %+v, want 200 eligible", w.Code, body)
	}
	if body.CurrentImage != "" || body.CurrentImageMeta != nil {
		t.Errorf("out-of-root image reported: current_image %q, meta %+v", body.CurrentImage, body.CurrentImageMeta)
	}
}

// An artist image that is a symlink staying inside the root is still
// described: the pathguard check refuses only links that leave it (AETHER-79).
func TestArtistFolder_DescribesSymlinkInsideRoot(t *testing.T) {
	root := t.TempDir()
	mkAlbumTrack(t, root, "Artist", "Album")
	target := filepath.Join(root, "Artist", "Album", "portrait.jpg")
	writeFile(t, target, jpegBytes(t))
	symlinkOrSkip(t, target, filepath.Join(root, "Artist", "artist.jpg"))
	r, folder := newArtistImageHandler(t, root, taggedReader{"Artist"}, nil, nil)
	w, body := fetchArtistFolder(t, r, folder.Name, "Artist")
	if w.Code != http.StatusOK || !body.Eligible {
		t.Fatalf("status = %d, body %+v, want 200 eligible", w.Code, body)
	}
	if body.CurrentImage != "artist.jpg" || body.CurrentImageMeta == nil {
		t.Errorf("in-root image not described: current_image %q, meta %+v", body.CurrentImage, body.CurrentImageMeta)
	}
}

// D5: artist.jpg holding HTML or SVG bytes is not an image, so it answers 404.
func TestArtistImage_RefusesNonImage(t *testing.T) {
	for name, data := range map[string][]byte{"html": htmlPayload, "svg": svgPayload} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			mkAlbumTrack(t, root, "Artist", "Album")
			writeFile(t, filepath.Join(root, "Artist", "artist.jpg"), data)
			r, folder := newArtistImageHandler(t, root, nullReader{}, nil, nil)
			w := reqArtistImage(t, r, http.MethodGet, folder.Name, "Artist")
			if w.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404 (Content-Type %q)", w.Code, w.Header().Get("Content-Type"))
			}
		})
	}
}

// The artist image carries the same response policy as album pictures.
func TestArtistImage_SetsSafetyHeaders(t *testing.T) {
	root := t.TempDir()
	mkAlbumTrack(t, root, "Artist", "Album")
	writeFile(t, filepath.Join(root, "Artist", "artist.jpg"), jpegBytes(t))
	r, folder := newArtistImageHandler(t, root, nullReader{}, nil, nil)
	assertSafeImage(t, reqArtistImage(t, r, http.MethodGet, folder.Name, "Artist"), "image/jpeg")
}
