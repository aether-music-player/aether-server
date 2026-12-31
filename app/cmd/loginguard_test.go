package cmd

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/go-bumbu/userauth/service/throttle/store/memory"
)

const pwMethod = "password"

// loginReq is a login submission from the given peer address.
func loginReq(remote string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/api/v0/auth/login", nil)
	r.RemoteAddr = remote
	return r
}

func mustAllow(t *testing.T, g *loginGuard, r *http.Request, login string, want bool) {
	t.Helper()
	ok, err := g.Allow(r, login, pwMethod)
	if err != nil {
		t.Fatal(err)
	}
	if ok != want {
		t.Fatalf("Allow(%q from %s) = %v, want %v", login, r.RemoteAddr, ok, want)
	}
}

func mustFail(t *testing.T, g *loginGuard, r *http.Request, login string) {
	t.Helper()
	if err := g.Fail(r, login, pwMethod); err != nil {
		t.Fatal(err)
	}
}

func TestLoginGuardPerIPThrottlesSpraying(t *testing.T) {
	g := newLoginGuard(memory.New(), nil)
	a, b := loginReq("192.0.2.1:1000"), loginReq("192.0.2.2:1000")
	for i := 0; i < ipFreeFailures; i++ {
		login := "user" + strconv.Itoa(i)
		mustAllow(t, g, a, login, true)
		mustFail(t, g, a, login)
	}
	mustAllow(t, g, a, "fresh", false)
	mustAllow(t, g, b, "fresh", true)
}

func TestLoginGuardPairDoesNotLockOutOtherIPs(t *testing.T) {
	g := newLoginGuard(memory.New(), nil)
	a, b := loginReq("192.0.2.1:1000"), loginReq("192.0.2.2:1000")
	for i := 0; i < 3; i++ {
		mustFail(t, g, a, "alice")
	}
	mustAllow(t, g, a, "alice", false)
	mustAllow(t, g, b, "alice", true)
	mustAllow(t, g, a, "bob", true)
}

func TestLoginGuardPerLoginCeilingAcrossIPs(t *testing.T) {
	g := newLoginGuard(memory.New(), nil)
	for i := 0; i < loginFreeFailures; i++ {
		r := loginReq("198.51.100." + strconv.Itoa(i+1) + ":1000")
		mustAllow(t, g, r, "alice", true)
		mustFail(t, g, r, "alice")
	}
	fresh := loginReq("203.0.113.9:1000")
	mustAllow(t, g, fresh, "alice", false)
	mustAllow(t, g, fresh, "bob", true)
}

func TestLoginGuardPerIPForgetsAfterQuietWindow(t *testing.T) {
	store := memory.New()
	g := newLoginGuard(store, nil)
	r := loginReq("192.0.2.1:1000")
	ip := clientIP(r, nil)

	stale := time.Now().Add(-ipForgetAfter - time.Minute)
	for i := 0; i < ipFreeFailures+5; i++ {
		if err := store.AddFailure(ip, ipMethod, stale); err != nil {
			t.Fatal(err)
		}
	}
	mustAllow(t, g, r, "alice", true)
	if n, _, _ := store.Failures(ip, ipMethod); n != 0 {
		t.Fatalf("stale per-IP count = %d, want 0 after the quiet window", n)
	}

	// Inside the window the count stands: a fresh failure lands on top of it
	// and the next attempt waits.
	recent := time.Now().Add(-ipForgetAfter + time.Minute)
	for i := 0; i < ipFreeFailures; i++ {
		if err := store.AddFailure(ip, ipMethod, recent); err != nil {
			t.Fatal(err)
		}
	}
	mustAllow(t, g, r, "alice", true)
	mustFail(t, g, r, "alice")
	if n, _, _ := store.Failures(ip, ipMethod); n != ipFreeFailures+1 {
		t.Fatalf("per-IP count = %d inside the window, want %d", n, ipFreeFailures+1)
	}
	mustAllow(t, g, r, "bob", false)
}

func TestLoginGuardSuccessKeepsPerIPBucket(t *testing.T) {
	store := memory.New()
	g := newLoginGuard(store, nil)
	r := loginReq("192.0.2.1:1000")
	ip := clientIP(r, nil)
	for i := 0; i < 3; i++ {
		mustFail(t, g, r, "alice")
	}
	if err := g.Success(r, "alice", pwMethod); err != nil {
		t.Fatal(err)
	}
	if n, _, _ := store.Failures(ip, pairMethod(pwMethod, "alice")); n != 0 {
		t.Errorf("(login, IP) count = %d after success, want 0", n)
	}
	if n, _, _ := store.Failures("alice", loginMethod(pwMethod)); n != 0 {
		t.Errorf("per-login count = %d after success, want 0", n)
	}
	if n, _, _ := store.Failures(ip, ipMethod); n != 3 {
		t.Errorf("per-IP count = %d after success, want 3 (kept)", n)
	}
}

func TestClientIP(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("::1/128")}
	tests := map[string]struct {
		remote  string
		xff     []string
		trusted []netip.Prefix
		want    string
	}{
		"no proxies configured ignores XFF":  {remote: "10.0.0.5:1", xff: []string{"203.0.113.7"}, want: "10.0.0.5"},
		"untrusted peer ignores XFF":         {remote: "192.0.2.1:1", xff: []string{"203.0.113.7"}, trusted: trusted, want: "192.0.2.1"},
		"trusted peer, client from XFF":      {remote: "10.0.0.5:1", xff: []string{"203.0.113.7"}, trusted: trusted, want: "203.0.113.7"},
		"spoofed leftmost entry is skipped":  {remote: "10.0.0.5:1", xff: []string{"1.1.1.1, 203.0.113.7"}, trusted: trusted, want: "203.0.113.7"},
		"trusted hops skipped from right":    {remote: "10.0.0.5:1", xff: []string{"1.1.1.1, 203.0.113.7", "10.0.0.9"}, trusted: trusted, want: "203.0.113.7"},
		"all hops trusted uses leftmost":     {remote: "10.0.0.5:1", xff: []string{"10.0.0.8, 10.0.0.9"}, trusted: trusted, want: "10.0.0.8"},
		"garbage stops at the last good hop": {remote: "10.0.0.5:1", xff: []string{"1.1.1.1, nonsense, 10.0.0.9"}, trusted: trusted, want: "10.0.0.9"},
		"trusted peer without XFF":           {remote: "10.0.0.5:1", trusted: trusted, want: "10.0.0.5"},
		"IPv6 loopback proxy":                {remote: "[::1]:1", xff: []string{"203.0.113.7"}, trusted: trusted, want: "203.0.113.7"},
		"IPv6 client keyed on its /64":       {remote: "[2001:db8:1:2:aaaa::1]:1", want: "2001:db8:1:2::/64"},
		"IPv4-mapped IPv6 unmapped":          {remote: "[::ffff:192.0.2.1]:1", want: "192.0.2.1"},
		"unparseable peer used verbatim":     {remote: "pipe", want: "pipe"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			r := loginReq(tc.remote)
			for _, v := range tc.xff {
				r.Header.Add("X-Forwarded-For", v)
			}
			if got := clientIP(r, tc.trusted); got != tc.want {
				t.Fatalf("clientIP = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestLoginGuardHonoursXFFFromTrustedProxy checks the guard buckets a proxied
// request on the forwarded client, not on the proxy.
func TestLoginGuardHonoursXFFFromTrustedProxy(t *testing.T) {
	g := newLoginGuard(memory.New(), []netip.Prefix{netip.MustParsePrefix("10.0.0.1/32")})
	viaProxy := func(client string) *http.Request {
		r := loginReq("10.0.0.1:1000")
		r.Header.Set("X-Forwarded-For", client)
		return r
	}
	for i := 0; i < ipFreeFailures; i++ {
		mustFail(t, g, viaProxy("203.0.113.7"), "user"+strconv.Itoa(i))
	}
	mustAllow(t, g, viaProxy("203.0.113.7"), "fresh", false)
	mustAllow(t, g, viaProxy("203.0.113.8"), "fresh", true)
}
