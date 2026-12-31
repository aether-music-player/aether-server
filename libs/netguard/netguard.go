// Package netguard builds HTTP clients that fetch user-supplied URLs without
// reaching into the network they run on: they refuse to connect to loopback,
// private, link-local and other non-public addresses, checked on the address
// actually dialled after DNS resolution (so a public name that resolves to a
// private address is refused too), on the first request and on every
// redirect. A client can further be limited to a list of hosts.
package netguard

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// ErrRefused is wrapped by every error a guarded client returns for a
// destination it will not fetch.
var ErrRefused = errors.New("netguard: destination refused")

// maxRedirects matches net/http's default redirect limit.
const maxRedirects = 10

// Cfg configures NewClient.
type Cfg struct {
	// Hosts, when not empty, limits the client to these hosts and their
	// subdomains ("example.org" allows example.org and img.example.org), on
	// the first request and on every redirect. Empty allows any host.
	Hosts []string
	// Timeout bounds a whole request, redirects included. Zero means none.
	Timeout time.Duration
	// Permit reports whether the client may connect to an address. Nil
	// permits only public addresses (see Public). Meant for tests that serve
	// from loopback.
	Permit func(netip.AddrPort) bool
}

// NewClient returns an HTTP client that fetches only http and https URLs on
// the hosts cfg allows, and connects only to the addresses cfg permits. It
// never uses a proxy, so a proxy from the environment cannot bypass the
// address check.
func NewClient(cfg Cfg) *http.Client {
	permit := cfg.Permit
	if permit == nil {
		permit = func(ap netip.AddrPort) bool { return Public(ap.Addr()) }
	}
	dialer := &net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   control(permit),
	}
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
	hosts := append([]string(nil), cfg.Hosts...)
	return &http.Client{
		Timeout:   cfg.Timeout,
		Transport: hostCheck{next: transport, hosts: hosts},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("stopped after %d redirects", maxRedirects)
			}
			return CheckURL(req.URL, hosts)
		},
	}
}

// control is the dialer hook that sees the resolved address of every
// connection the client opens.
func control(permit func(netip.AddrPort) bool) func(string, string, syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return fmt.Errorf("%w: unparsable address %q: %v", ErrRefused, address, err)
		}
		ap = netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
		if !permit(ap) {
			return fmt.Errorf("%w: %s is not a public address", ErrRefused, ap)
		}
		return nil
	}
}

// hostCheck refuses a request whose URL CheckURL refuses before it reaches the
// network.
type hostCheck struct {
	next  http.RoundTripper
	hosts []string
}

func (h hostCheck) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := CheckURL(req.URL, h.hosts); err != nil {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, err
	}
	return h.next.RoundTrip(req)
}

// CheckURL returns an error wrapping ErrRefused unless u is an http or https
// URL on one of hosts or their subdomains. Empty hosts allows any host.
func CheckURL(u *url.URL, hosts []string) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("%w: scheme %q is not http or https", ErrRefused, u.Scheme)
	}
	if !HostAllowed(u.Hostname(), hosts) {
		return fmt.Errorf("%w: host %q is not allowed", ErrRefused, u.Hostname())
	}
	return nil
}

// HostAllowed reports whether host is one of hosts or a subdomain of one,
// ignoring case and a trailing dot. Empty hosts allows any host.
func HostAllowed(host string, hosts []string) bool {
	if len(hosts) == 0 {
		return true
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" {
		return false
	}
	for _, h := range hosts {
		h = strings.ToLower(strings.TrimSuffix(h, "."))
		if h != "" && (host == h || strings.HasSuffix(host, "."+h)) {
			return true
		}
	}
	return false
}

// blockedPrefixes are the non-public ranges the netip predicates in Public do
// not cover.
var blockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),     // "this network"; Linux routes it to the host
	netip.MustParsePrefix("100.64.0.0/10"), // carrier-grade NAT shared space
	netip.MustParsePrefix("240.0.0.0/4"),   // reserved, and the broadcast address
}

// Public reports whether addr is a public unicast address: not loopback,
// private, link-local, unspecified, multicast, carrier-grade NAT or reserved.
// An IPv4-mapped IPv6 address is judged as the IPv4 address it carries.
func Public(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsValid() || addr.IsLoopback() || addr.IsPrivate() || addr.IsUnspecified() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() ||
		addr.IsInterfaceLocalMulticast() || addr.IsMulticast() {
		return false
	}
	for _, p := range blockedPrefixes {
		if p.Contains(addr) {
			return false
		}
	}
	return true
}
