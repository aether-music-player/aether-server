package cmd

import (
	"slices"
	"strings"
	"testing"
)

func TestNormalizeHost(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{in: "music.lan", want: "music.lan"},
		{in: " Music.Example. ", want: "music.example"},
		{in: "192.168.1.10", want: "192.168.1.10"},
		{in: "::1", want: "::1"},
		{in: "[fe80::1]", want: "fe80::1"},
		{in: "[::1]", want: "::1"},
		// IPv6 literals are stored canonical (RFC 5952), the spelling a
		// browser sends, whatever form the config typed.
		{in: "fe80:0::1", want: "fe80::1"},
		{in: "[FE80:0:0:0:0:0:0:1]", want: "fe80::1"},
		{in: "0:0:0:0:0:0:0:1", want: "::1"},
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			got, err := normalizeHost(tc.in)
			if err != nil {
				t.Fatalf("normalizeHost(%q): %v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("normalizeHost(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestNormalizeHostRefuses(t *testing.T) {
	for _, in := range []string{"", "  ", ".", "host:8075", "[::1]:8075", "http://x", "*.x", "a/b", "[music.lan]", "fe80::zz", "user@host"} {
		t.Run(in, func(t *testing.T) {
			if got, err := normalizeHost(in); err == nil {
				t.Fatalf("normalizeHost(%q) = %q, want an error", in, got)
			}
		})
	}
}

func TestAllowedHostsBadEntryFailsConfigLoad(t *testing.T) {
	body := "Auth:\n  Method: \"none\"\nServer:\n  AllowedHosts: [\"music.lan:8075\"]\n"
	_, err := getAppCfg(writeCfg(t, body), true)
	if err == nil {
		t.Fatal("expected an error for a host with a port, got nil")
	}
	if !strings.Contains(err.Error(), "Server.AllowedHosts") {
		t.Fatalf("error should name Server.AllowedHosts, got: %v", err)
	}
}

// In auth none the Host check gets the loopback names, the bind address and
// the configured entries, normalised and without duplicates.
func TestAllowedHostsInAuthNone(t *testing.T) {
	body := "Auth:\n  Method: \"none\"\nServer:\n  BindIp: \"192.168.1.10\"\n" +
		"  AllowedHosts: [\"Music.LAN.\", \"localhost\", \"192.168.1.10\", \"[fe80::1]\"]\n"
	cfg, err := getAppCfg(writeCfg(t, body), true)
	if err != nil {
		t.Fatalf("getAppCfg: %v", err)
	}
	got := cfg.allowedHosts()
	want := []string{"localhost", "127.0.0.1", "::1", "192.168.1.10", "music.lan", "fe80::1"}
	if !slices.Equal(got, want) {
		t.Fatalf("allowedHosts() = %q, want %q", got, want)
	}
}

// An IPv6 BindIp and AllowedHosts entry reach the Host check canonical, so a
// non-canonical spelling in the config still matches what a browser sends.
func TestAllowedHostsCanonicalIPv6(t *testing.T) {
	body := "Auth:\n  Method: \"none\"\nServer:\n  BindIp: \"FE80:0:0::2\"\n" +
		"  AllowedHosts: [\"fe80:0::1\", \"[fe80::2]\"]\n"
	cfg, err := getAppCfg(writeCfg(t, body), true)
	if err != nil {
		t.Fatalf("getAppCfg: %v", err)
	}
	got := cfg.allowedHosts()
	want := []string{"localhost", "127.0.0.1", "::1", "fe80::2", "fe80::1"}
	if !slices.Equal(got, want) {
		t.Fatalf("allowedHosts() = %q, want %q", got, want)
	}
}

// The default none-mode config (no BindIp, no AllowedHosts) still gets a
// non-empty list: an empty one would switch the Host check off.
func TestAllowedHostsDefaultAuthNone(t *testing.T) {
	cfg, err := getAppCfg(writeCfg(t, "Auth:\n  Method: \"none\"\n"), true)
	if err != nil {
		t.Fatalf("getAppCfg: %v", err)
	}
	want := []string{"localhost", "127.0.0.1", "::1"}
	if got := cfg.allowedHosts(); !slices.Equal(got, want) {
		t.Fatalf("allowedHosts() = %q, want %q", got, want)
	}
}

func TestAllowedHostsIgnoredOutsideAuthNone(t *testing.T) {
	for _, method := range []string{AuthMethodNative, AuthMethodProxyHeader} {
		t.Run(method, func(t *testing.T) {
			body := "Auth:\n  Method: \"" + method + "\"\nServer:\n  AllowedHosts: [\"music.lan\"]\n"
			cfg, err := getAppCfg(writeCfg(t, body), true)
			if err != nil {
				t.Fatalf("getAppCfg: %v", err)
			}
			if got := cfg.allowedHosts(); got != nil {
				t.Fatalf("allowedHosts() = %q, want nil", got)
			}
		})
	}
}
