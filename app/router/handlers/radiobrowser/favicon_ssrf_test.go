package radiobrowser_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aether-music-player/aether-server/internal/radiobrowser"
	"github.com/aether-music-player/aether-server/libs/netguard"
	"github.com/go-bumbu/http/outbound"
	"github.com/go-bumbu/http/problemjson"
	"golang.org/x/time/rate"
)

// faviconFailedDetail is the one answer every failed favicon fetch gets.
const faviconFailedDetail = "Could not fetch the image."

var pngHeader = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// guardedClient is a radiobrowser.Client fetching through netguard as New's
// does, with throttling and retry backoff off. permit stands in for the
// public-address check where a test serves from loopback; nil keeps it.
func guardedClient(permit func(netip.AddrPort) bool) *radiobrowser.Client {
	return &radiobrowser.Client{Doer: outbound.New(outbound.Cfg{
		Service: "radio-browser.info",
		Client:  netguard.NewClient(netguard.Cfg{Permit: permit}),
		Limiter: rate.NewLimiter(rate.Inf, 1),
		Wait:    func(context.Context, time.Duration) error { return nil },
	})}
}

func faviconServer(t *testing.T, status int, body []byte) (*httptest.Server, *int32) {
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

func getFavicon(t *testing.T, c *radiobrowser.Client, favicon string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	newRouter(c).ServeHTTP(w, httptest.NewRequest(http.MethodGet,
		"/radiobrowser/favicon?url="+url.QueryEscape(favicon), nil))
	return w
}

// TestFavicon_RefusesNonPublicAddresses: the favicon proxy never reaches a
// non-public address, on redirects too, and every failure — refused or
// upstream — answers the same body, so it cannot map the server's network.
func TestFavicon_RefusesNonPublicAddresses(t *testing.T) {
	permitAll := func(netip.AddrPort) bool { return true }
	loop, loopHits := faviconServer(t, http.StatusOK, pngHeader)
	target, targetHits := faviconServer(t, http.StatusOK, pngHeader)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/f.png", http.StatusFound)
	}))
	t.Cleanup(front.Close)
	frontPort := serverPort(t, front)
	missing, _ := faviconServer(t, http.StatusNotFound, nil)
	notImage, _ := faviconServer(t, http.StatusOK, []byte("<html></html>"))

	tests := []struct {
		name string
		c    *radiobrowser.Client
		url  string
		hits *int32
	}{
		{"loopback", guardedClient(nil), loop.URL + "/f.png", loopHits},
		{"redirect to loopback", guardedClient(func(ap netip.AddrPort) bool { return ap.Port() == frontPort }),
			front.URL + "/f.png", targetHits},
		{"non-http scheme", guardedClient(nil), "file:///etc/passwd", nil},
		{"upstream 404", guardedClient(permitAll), missing.URL + "/f.png", nil},
		{"not an image", guardedClient(permitAll), notImage.URL + "/f.png", nil},
	}
	var first []byte
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := getFavicon(t, tc.c, tc.url)
			if w.Code != http.StatusBadGateway {
				t.Fatalf("status = %d, want 502: %s", w.Code, w.Body.String())
			}
			var body problemjson.Details
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if problemjson.Slug(body.Type) != "upstream_error" || body.Detail != faviconFailedDetail {
				t.Errorf("unexpected problem: %s", w.Body.String())
			}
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

// TestFavicon_FetchesPermittedAddress: the guarded client still proxies a
// favicon it may reach.
func TestFavicon_FetchesPermittedAddress(t *testing.T) {
	srv, _ := faviconServer(t, http.StatusOK, pngHeader)
	w := getFavicon(t, guardedClient(func(netip.AddrPort) bool { return true }), srv.URL+"/f.png")
	if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), pngHeader) {
		t.Fatalf("status %d: %q", w.Code, w.Body.Bytes())
	}
}
