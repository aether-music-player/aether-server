package router

import (
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/aether-music-player/aether-server/app/router/handlers/subsonic"
	"github.com/go-bumbu/http/problemjson"
)

// hostGuard answers only requests whose Host header names one of hosts, the
// none-mode defence against DNS rebinding: a page whose name an attacker
// re-points at 127.0.0.1 reaches the server with its own name as Host, and in
// auth none no credential would stop it. Like limitBody it wraps the whole
// router, so no route escapes it.
//
// A refused request gets 421 host_not_allowed problem+json, or under /rest the
// Subsonic error envelope (HTTP 200, code 0), as clients expect of /rest.
func hostGuard(pw *problemjson.Writer, hosts []string, next http.Handler) http.Handler {
	allowed := make(map[string]bool, len(hosts))
	for _, h := range hosts {
		allowed[normalizeRequestHost(h)] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := requestHost(r)
		if host != "" && allowed[host] {
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/rest/") {
			subsonic.WriteHostNotAllowed(w)
			return
		}
		pw.Write(w, r, http.StatusMisdirectedRequest, "host_not_allowed",
			"host "+host+" is not in Server.AllowedHosts")
	})
}

// requestHost is r.Host without its port, in the form hostGuard compares.
func requestHost(r *http.Request) string {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return normalizeRequestHost(host)
}

// normalizeRequestHost lowercases h, drops IPv6 brackets and one trailing dot,
// and writes an IPv6 literal in its canonical form, so MUSIC.LAN., [::1] and
// [fe80:0::1] match music.lan, ::1 and fe80::1.
func normalizeRequestHost(h string) string {
	h = strings.TrimPrefix(strings.TrimSuffix(h, "]"), "[")
	h = strings.TrimSuffix(strings.ToLower(h), ".")
	if strings.Contains(h, ":") {
		if addr, err := netip.ParseAddr(h); err == nil && addr.Is6() {
			h = addr.String()
		}
	}
	return h
}
