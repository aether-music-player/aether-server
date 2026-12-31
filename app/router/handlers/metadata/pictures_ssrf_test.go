package metadata_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aether-music-player/aether-server/internal/coverart"
	"github.com/aether-music-player/aether-server/libs/netguard"
	"github.com/go-bumbu/http/outbound"
	"github.com/go-bumbu/http/problemjson"
	"golang.org/x/time/rate"
)

// fetchFailedDetail is the one answer every failed image fetch gets, so the
// answer tells nothing about what sits behind a URL.
const fetchFailedDetail = "Could not fetch the image."

// guardedCoverArt is a coverart.Client fetching through netguard as New's does,
// with throttling and retry backoff off. hosts and permit stand in for
// coverart.Hosts and the public-address check where a test serves from
// loopback.
func guardedCoverArt(hosts []string, permit func(netip.AddrPort) bool) *coverart.Client {
	return &coverart.Client{
		BaseURL: "https://coverartarchive.org",
		Doer: outbound.New(outbound.Cfg{
			Service: "Cover Art Archive",
			Client:  netguard.NewClient(netguard.Cfg{Hosts: hosts, Permit: permit}),
			Limiter: rate.NewLimiter(rate.Inf, 1),
			Wait:    func(context.Context, time.Duration) error { return nil },
		}),
	}
}

func permitAll(netip.AddrPort) bool { return true }

// imageServer serves body with status and counts its requests.
func imageServer(t *testing.T, status int, body []byte) (*httptest.Server, *int32) {
	t.Helper()
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func serverPort(t *testing.T, srv *httptest.Server) uint16 {
	t.Helper()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	p, err := strconv.ParseUint(u.Port(), 10, 16)
	if err != nil {
		t.Fatal(err)
	}
	return uint16(p)
}

// assertFetchFailed checks w is the generic 502 a failed image fetch answers.
func assertFetchFailed(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if w.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502: %s", w.Code, w.Body.String())
	}
	var body problemjson.Details
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode problem: %v (%s)", err, w.Body.String())
	}
	if got := problemjson.Slug(body.Type); got != "upstream_error" {
		t.Errorf("code = %q, want upstream_error", got)
	}
	if body.Detail != fetchFailedDetail {
		t.Errorf("detail = %q, want %q", body.Detail, fetchFailedDetail)
	}
}

type fetchCase struct {
	name string
	ca   *coverart.Client
	url  string
	hits *int32 // requests that must not reach a server; nil when none can
}

// refusedFetchCases are image URLs a picture endpoint must not fetch, and
// fetches that fail upstream, which must answer exactly like them.
func refusedFetchCases(t *testing.T) []fetchCase {
	t.Helper()
	loop, loopHits := imageServer(t, http.StatusOK, pngBytes)
	target, targetHits := imageServer(t, http.StatusOK, pngBytes)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/cover.png", http.StatusFound)
	}))
	t.Cleanup(front.Close)
	frontPort := serverPort(t, front)
	missing, _ := imageServer(t, http.StatusNotFound, nil)
	broken, _ := imageServer(t, http.StatusInternalServerError, nil)
	loopback := []string{"127.0.0.1"}

	return []fetchCase{
		{"loopback host", guardedCoverArt(coverart.Hosts, nil), loop.URL + "/cover.png", loopHits},
		{"loopback address on an allowed host", guardedCoverArt(loopback, nil), loop.URL + "/cover.png", loopHits},
		{"host off the list", guardedCoverArt(coverart.Hosts, permitAll), "https://example.com/cover.png", nil},
		{"non-http scheme", guardedCoverArt(coverart.Hosts, permitAll), "file:///etc/passwd", nil},
		{"redirect to loopback", guardedCoverArt(loopback,
			func(ap netip.AddrPort) bool { return ap.Port() == frontPort }), front.URL + "/cover.png", targetHits},
		{"upstream 404", guardedCoverArt(loopback, permitAll), missing.URL + "/cover.png", nil},
		{"upstream 500", guardedCoverArt(loopback, permitAll), broken.URL + "/cover.png", nil},
	}
}

// TestPictureCandidateInfo_RefusesUnsafeURLs: the probe fetches only from the
// archive's hosts and public addresses, on redirects too, and every failure
// answers the same body, so the probe cannot map the server's network.
func TestPictureCandidateInfo_RefusesUnsafeURLs(t *testing.T) {
	var first []byte
	for _, tc := range refusedFetchCases(t) {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := newPictureHandler(t, t.TempDir(), tc.ca)
			w, _ := fetchPictureCandidateInfo(t, r, tc.url)
			assertFetchFailed(t, w)
			if tc.hits != nil && atomic.LoadInt32(tc.hits) != 0 {
				t.Errorf("a refused server got %d requests", atomic.LoadInt32(tc.hits))
			}
			if first == nil {
				first = w.Body.Bytes()
			} else if !bytes.Equal(w.Body.Bytes(), first) {
				t.Errorf("answer differs:\n got %s\nwant %s", w.Body.Bytes(), first)
			}
		})
	}
}

// TestPictureCandidateInfo_FetchesAllowedHost: the guarded client still fetches
// from a host on the list.
func TestPictureCandidateInfo_FetchesAllowedHost(t *testing.T) {
	srv, hits := imageServer(t, http.StatusOK, pngBytes)
	r, _ := newPictureHandler(t, t.TempDir(), guardedCoverArt([]string{"127.0.0.1"}, permitAll))
	w, m := fetchPictureCandidateInfo(t, r, srv.URL+"/cover.png")
	if w.Code != http.StatusOK || m == nil || m.Width != 1 {
		t.Fatalf("status %d, meta %+v: %s", w.Code, m, w.Body.String())
	}
	if atomic.LoadInt32(hits) != 1 {
		t.Fatalf("server got %d requests, want 1", atomic.LoadInt32(hits))
	}
}

// TestApplyPicture_RefusesUnsafeImageURL: a save's image_url goes through the
// same guard and answers the same body for every failure.
func TestApplyPicture_RefusesUnsafeImageURL(t *testing.T) {
	var first []byte
	for _, tc := range refusedFetchCases(t) {
		t.Run(tc.name, func(t *testing.T) {
			r, folder := newPictureHandler(t, t.TempDir(), tc.ca)
			var buf bytes.Buffer
			mw := multipart.NewWriter(&buf)
			_ = mw.WriteField("scan_folder", folder.Name)
			_ = mw.WriteField("slot", "folder")
			_ = mw.WriteField("paths", "album/01.flac")
			_ = mw.WriteField("image_url", tc.url)
			_ = mw.Close()
			req := httptest.NewRequest("POST", "/metadata/pictures", &buf)
			req.Header.Set("Content-Type", mw.FormDataContentType())
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			assertFetchFailed(t, w)
			if tc.hits != nil && atomic.LoadInt32(tc.hits) != 0 {
				t.Errorf("a refused server got %d requests", atomic.LoadInt32(tc.hits))
			}
			if first == nil {
				first = w.Body.Bytes()
			} else if !bytes.Equal(w.Body.Bytes(), first) {
				t.Errorf("answer differs:\n got %s\nwant %s", w.Body.Bytes(), first)
			}
		})
	}
}
