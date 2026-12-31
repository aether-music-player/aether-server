package netguard

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
)

func TestPublic(t *testing.T) {
	tests := []struct {
		addr string
		want bool
	}{
		{"8.8.8.8", true},
		{"1.1.1.1", true},
		{"100.128.0.1", true},
		{"2606:4700:4700::1111", true},
		{"::ffff:8.8.8.8", true},
		{"127.0.0.1", false},
		{"127.8.9.10", false},
		{"::1", false},
		{"10.1.2.3", false},
		{"172.16.0.1", false},
		{"192.168.1.1", false},
		{"169.254.169.254", false},
		{"fe80::1", false},
		{"fc00::1", false},
		{"fd12:3456::1", false},
		{"0.0.0.0", false},
		{"0.1.2.3", false},
		{"::", false},
		{"224.0.0.1", false},
		{"ff02::1", false},
		{"ff01::1", false},
		{"100.64.0.1", false},
		{"100.127.255.254", false},
		{"240.0.0.1", false},
		{"255.255.255.255", false},
		{"::ffff:127.0.0.1", false},
		{"::ffff:10.0.0.1", false},
		{"::ffff:169.254.169.254", false},
	}
	for _, tc := range tests {
		t.Run(tc.addr, func(t *testing.T) {
			if got := Public(netip.MustParseAddr(tc.addr)); got != tc.want {
				t.Errorf("Public(%s) = %v, want %v", tc.addr, got, tc.want)
			}
		})
	}
	if Public(netip.Addr{}) {
		t.Error("the zero Addr must not be public")
	}
}

func TestHostAllowed(t *testing.T) {
	hosts := []string{"example.org", "Archive.ORG."}
	tests := []struct {
		host string
		want bool
	}{
		{"example.org", true},
		{"img.example.org", true},
		{"a.b.example.org", true},
		{"EXAMPLE.org.", true},
		{"archive.org", true},
		{"ia800.us.archive.org", true},
		{"badexample.org", false},
		{"example.org.evil.com", false},
		{"org", false},
		{"", false},
		{"127.0.0.1", false},
	}
	for _, tc := range tests {
		t.Run(tc.host, func(t *testing.T) {
			if got := HostAllowed(tc.host, hosts); got != tc.want {
				t.Errorf("HostAllowed(%q) = %v, want %v", tc.host, got, tc.want)
			}
		})
	}
	if !HostAllowed("anything.example", nil) {
		t.Error("an empty host list must allow any host")
	}
}

func TestCheckURL(t *testing.T) {
	tests := []struct {
		raw   string
		hosts []string
		ok    bool
	}{
		{"https://example.org/a.jpg", []string{"example.org"}, true},
		{"http://cdn.example.org:8080/a.jpg", []string{"example.org"}, true},
		{"https://any.host/a.jpg", nil, true},
		{"ftp://example.org/a.jpg", []string{"example.org"}, false},
		{"file:///etc/passwd", nil, false},
		{"gopher://any.host/", nil, false},
		{"https://other.org/a.jpg", []string{"example.org"}, false},
	}
	for _, tc := range tests {
		t.Run(tc.raw, func(t *testing.T) {
			u, err := url.Parse(tc.raw)
			if err != nil {
				t.Fatal(err)
			}
			err = CheckURL(u, tc.hosts)
			if tc.ok && err != nil {
				t.Fatalf("CheckURL: %v", err)
			}
			if !tc.ok && !errors.Is(err, ErrRefused) {
				t.Fatalf("CheckURL = %v, want ErrRefused", err)
			}
		})
	}
}

// countingServer serves "ok" and counts the requests it gets.
func countingServer(t *testing.T) (*httptest.Server, *int32) {
	t.Helper()
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&hits, 1)
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

// redirectServer redirects every request to target.
func redirectServer(t *testing.T, target string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target, http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func port(t *testing.T, srv *httptest.Server) uint16 {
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

func permitAll(netip.AddrPort) bool { return true }

func get(t *testing.T, c *http.Client, u string) error {
	t.Helper()
	resp, err := c.Get(u)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	return nil
}

func TestClientRefusesLoopback(t *testing.T) {
	srv, hits := countingServer(t)
	err := get(t, NewClient(Cfg{}), srv.URL)
	if !errors.Is(err, ErrRefused) {
		t.Fatalf("err = %v, want ErrRefused", err)
	}
	if n := atomic.LoadInt32(hits); n != 0 {
		t.Fatalf("server got %d requests, want 0", n)
	}
}

func TestClientRefusesLocalhostName(t *testing.T) {
	srv, hits := countingServer(t)
	u := "http://localhost:" + strconv.Itoa(int(port(t, srv)))
	if err := get(t, NewClient(Cfg{}), u); !errors.Is(err, ErrRefused) {
		t.Fatalf("err = %v, want ErrRefused", err)
	}
	if n := atomic.LoadInt32(hits); n != 0 {
		t.Fatalf("server got %d requests, want 0", n)
	}
}

func TestClientPermitHookAllowsFetch(t *testing.T) {
	srv, hits := countingServer(t)
	if err := get(t, NewClient(Cfg{Permit: permitAll, Hosts: []string{"127.0.0.1"}}), srv.URL); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if n := atomic.LoadInt32(hits); n != 1 {
		t.Fatalf("server got %d requests, want 1", n)
	}
}

// A redirect is dialled through the same check: a permitted first hop cannot
// bounce the client onto a refused address.
func TestClientRefusesRedirectToRefusedAddress(t *testing.T) {
	target, hits := countingServer(t)
	front := redirectServer(t, target.URL)
	frontPort := port(t, front)
	c := NewClient(Cfg{Permit: func(ap netip.AddrPort) bool { return ap.Port() == frontPort }})
	if err := get(t, c, front.URL); !errors.Is(err, ErrRefused) {
		t.Fatalf("err = %v, want ErrRefused", err)
	}
	if n := atomic.LoadInt32(hits); n != 0 {
		t.Fatalf("redirect target got %d requests, want 0", n)
	}
}

func TestClientRefusesHostOutsideList(t *testing.T) {
	srv, hits := countingServer(t)
	c := NewClient(Cfg{Permit: permitAll, Hosts: []string{"example.org"}})
	if err := get(t, c, srv.URL); !errors.Is(err, ErrRefused) {
		t.Fatalf("err = %v, want ErrRefused", err)
	}
	if n := atomic.LoadInt32(hits); n != 0 {
		t.Fatalf("server got %d requests, want 0", n)
	}
}

func TestClientRefusesRedirectOutsideList(t *testing.T) {
	target, hits := countingServer(t)
	front := redirectServer(t, "http://localhost:"+strconv.Itoa(int(port(t, target))))
	c := NewClient(Cfg{Permit: permitAll, Hosts: []string{"127.0.0.1"}})
	if err := get(t, c, front.URL); !errors.Is(err, ErrRefused) {
		t.Fatalf("err = %v, want ErrRefused", err)
	}
	if n := atomic.LoadInt32(hits); n != 0 {
		t.Fatalf("redirect target got %d requests, want 0", n)
	}
}

func TestClientRefusesNonHTTPScheme(t *testing.T) {
	if err := get(t, NewClient(Cfg{}), "file:///etc/passwd"); !errors.Is(err, ErrRefused) {
		t.Fatalf("err = %v, want ErrRefused", err)
	}
}

func TestClientStopsRedirectLoop(t *testing.T) {
	var loop *httptest.Server
	loop = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, loop.URL, http.StatusFound)
	}))
	defer loop.Close()
	if err := get(t, NewClient(Cfg{Permit: permitAll}), loop.URL); err == nil {
		t.Fatal("want an error for a redirect loop")
	}
}

// An environment proxy would dial on the client's behalf, out of the address
// check's sight.
func TestClientIgnoresProxy(t *testing.T) {
	hc, ok := NewClient(Cfg{}).Transport.(hostCheck)
	if !ok {
		t.Fatalf("transport is %T", NewClient(Cfg{}).Transport)
	}
	tr, ok := hc.next.(*http.Transport)
	if !ok {
		t.Fatalf("inner transport is %T", hc.next)
	}
	if tr.Proxy != nil {
		t.Fatal("the guarded transport must not use a proxy")
	}
}
