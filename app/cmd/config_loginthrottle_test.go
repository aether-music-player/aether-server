package cmd

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// parseTrustedProxies unmaps IPv4-mapped IPv6 entries, as clientIP unmaps the
// peer it checks against them; a mapped entry otherwise never matches.
func TestParseTrustedProxiesUnmaps(t *testing.T) {
	for in, want := range map[string]string{
		"10.0.0.0/8":          "10.0.0.0/8",
		"192.168.1.5":         "192.168.1.5/32",
		"::1":                 "::1/128",
		"fd00::/8":            "fd00::/8",
		"::ffff:10.0.0.1":     "10.0.0.1/32",
		"::ffff:10.0.0.0/104": "10.0.0.0/8",
		"::ffff:0.0.0.0/96":   "0.0.0.0/0",
		"::ffff:10.0.0.0/80":  "::ffff:10.0.0.0/80", // wider than the mapped range: left as written
		" ::ffff:172.16.0.9 ": "172.16.0.9/32",
	} {
		got, err := parseTrustedProxies([]string{in})
		if err != nil {
			t.Fatalf("parseTrustedProxies(%q): %v", in, err)
		}
		if len(got) != 1 || got[0].String() != want {
			t.Errorf("parseTrustedProxies(%q) = %v, want %s", in, got, want)
		}
	}
}

// A mapped single-address entry trusts the peer it names: the client is read
// from its X-Forwarded-For.
func TestClientIPTrustsMappedProxyEntry(t *testing.T) {
	trusted, err := parseTrustedProxies([]string{"::ffff:10.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/v0/auth/login", nil)
	r.RemoteAddr = "10.0.0.1:4321"
	r.Header.Set("X-Forwarded-For", "203.0.113.9")
	if got := clientIP(r, trusted); got != "203.0.113.9" {
		t.Errorf("clientIP = %q, want 203.0.113.9", got)
	}
}

// LoginThrottle.Enabled defaults to on: only an explicit false turns the
// brute-force guard off. An omitted, blank or null key must keep the default,
// so the check goes through the real loader, not a hand-built AuthCfg.
func TestLoginThrottleEnabledFromConfig(t *testing.T) {
	const native = "Auth:\n  Method: \"native\"\n  AdminBootstrap:\n    User: \"admin\"\n    Pw: \"admin-password\"\n"
	for name, tc := range map[string]struct {
		body string
		want bool
	}{
		"omitted":        {body: native, want: true},
		"blank":          {body: native + "  LoginThrottle:\n    Enabled:\n", want: true},
		"null":           {body: native + "  LoginThrottle:\n    Enabled: ~\n", want: true},
		"explicit true":  {body: native + "  LoginThrottle:\n    Enabled: true\n", want: true},
		"explicit false": {body: native + "  LoginThrottle:\n    Enabled: false\n", want: false},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := getAppCfg(writeCfg(t, tc.body), true)
			if err != nil {
				t.Fatalf("getAppCfg: %v", err)
			}
			if got := cfg.Auth.LoginThrottle.enabled(); got != tc.want {
				t.Fatalf("LoginThrottle enabled = %v, want %v", got, tc.want)
			}
		})
	}
}

// Server.TrustedProxies is read from the config file and a bad entry fails
// startup, whatever the auth method.
func TestServerTrustedProxiesFromConfig(t *testing.T) {
	const base = "Auth:\n  Method: \"native\"\n  AdminBootstrap:\n    User: \"admin\"\n"
	cfg, err := getAppCfg(writeCfg(t, base+"Server:\n  TrustedProxies: [\"10.0.0.0/8\", \"::1\"]\n"), true)
	if err != nil {
		t.Fatalf("getAppCfg: %v", err)
	}
	if got := cfg.Server.TrustedProxies; len(got) != 2 || got[0] != "10.0.0.0/8" || got[1] != "::1" {
		t.Fatalf("TrustedProxies = %v", got)
	}
	if _, err := getAppCfg(writeCfg(t, base+"Server:\n  TrustedProxies: [\"not-an-ip\"]\n"), true); err == nil {
		t.Fatal("an invalid Server.TrustedProxies entry must fail config load")
	}
}
