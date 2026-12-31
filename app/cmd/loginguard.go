package cmd

import (
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/go-bumbu/userauth/service/throttle"
)

// Login guard thresholds. The (login, IP) bucket keeps the library defaults
// (3 free failures, then 2s doubling to a 5-minute cap), the per-account
// backoff aether always had, now scoped to one client so a stranger cannot
// keep the owner out. The per-IP bucket is looser, since a household behind
// one NAT shares it, and forgets after an hour of quiet (the userauth resend
// limiter's reset) so honest typos never pile up for good. The per-login
// bucket is a ceiling against guessing one account from many addresses.
const (
	ipFreeFailures    = 10
	ipForgetAfter     = time.Hour
	loginFreeFailures = 50
)

// Bucket names in the shared login_throttle store (its method column).
const ipMethod = "guard-ip"

func pairMethod(methodID, loginID string) string { return "guard-pair:" + methodID + ":" + loginID }
func loginMethod(methodID string) string         { return "guard-login:" + methodID }

// loginGuard is the native login's brute-force guard: three escalating-delay
// buckets on one store, and an attempt is refused when any of them refuses.
//   - per client IP, across every login: against password spraying;
//   - per (login, IP): the tight backoff, which only that client can trigger;
//   - per login, across every IP: a high ceiling against distributed guessing.
//
// A failure counts in all three. A success clears (login, IP) and per login
// but not per IP, so one valid account cannot reset a spraying address.
type loginGuard struct {
	store   throttle.Store
	trusted []netip.Prefix
	ip      *throttle.Backoff
	pair    *throttle.Backoff
	login   *throttle.Backoff
}

func newLoginGuard(store throttle.Store, trusted []netip.Prefix) *loginGuard {
	return &loginGuard{
		store:   store,
		trusted: trusted,
		ip:      &throttle.Backoff{Store: store, FreeFailures: ipFreeFailures},
		pair:    &throttle.Backoff{Store: store},
		login:   &throttle.Backoff{Store: store, FreeFailures: loginFreeFailures},
	}
}

type guardBucket struct {
	b           *throttle.Backoff
	key, method string
}

// buckets resolves the request's three buckets, after dropping a per-IP
// count that has been quiet for ipForgetAfter.
func (g *loginGuard) buckets(r *http.Request, loginID, methodID string) ([3]guardBucket, error) {
	ip := clientIP(r, g.trusted)
	if err := g.forgetQuietIP(ip); err != nil {
		return [3]guardBucket{}, err
	}
	return [3]guardBucket{
		{g.ip, ip, ipMethod},
		{g.pair, ip, pairMethod(methodID, loginID)},
		{g.login, loginID, loginMethod(methodID)},
	}, nil
}

// forgetQuietIP clears the per-IP count once its last failure is older than
// ipForgetAfter: Backoff itself only forgets on success, which per IP never
// comes.
func (g *loginGuard) forgetQuietIP(ip string) error {
	n, last, err := g.store.Failures(ip, ipMethod)
	if err != nil {
		return fmt.Errorf("login guard: %w", err)
	}
	if n == 0 || time.Since(last) < ipForgetAfter {
		return nil
	}
	if err := g.store.Clear(ip, ipMethod); err != nil {
		return fmt.Errorf("login guard: %w", err)
	}
	return nil
}

func (g *loginGuard) Allow(r *http.Request, loginID, methodID string) (bool, error) {
	bs, err := g.buckets(r, loginID, methodID)
	if err != nil {
		return false, err
	}
	for _, b := range bs {
		ok, _, err := b.b.Allow(b.key, b.method)
		if err != nil {
			return false, fmt.Errorf("login guard: %w", err)
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}

func (g *loginGuard) Fail(r *http.Request, loginID, methodID string) error {
	bs, err := g.buckets(r, loginID, methodID)
	if err != nil {
		return err
	}
	for _, b := range bs {
		if err := b.b.Fail(b.key, b.method); err != nil {
			return fmt.Errorf("login guard: %w", err)
		}
	}
	return nil
}

func (g *loginGuard) Success(r *http.Request, loginID, methodID string) error {
	ip := clientIP(r, g.trusted)
	if err := g.pair.Success(ip, pairMethod(methodID, loginID)); err != nil {
		return fmt.Errorf("login guard: %w", err)
	}
	if err := g.login.Success(loginID, loginMethod(methodID)); err != nil {
		return fmt.Errorf("login guard: %w", err)
	}
	return nil
}

// clientIP is the throttle key for the request's client. Without trusted
// proxies it is the TCP peer. When the peer is a trusted proxy,
// X-Forwarded-For is walked from the right, skipping trusted hops: the first
// untrusted entry is the client (anything left of it is the client's own
// claim). An unparseable entry stops the walk at the last good hop, and a
// chain of trusted hops only ends at its leftmost one. An IPv6 client is
// keyed on its /64, the block one subscriber usually holds whole.
func clientIP(r *http.Request, trusted []netip.Prefix) string {
	peer, ok := parseHop(r.RemoteAddr)
	if !ok {
		return r.RemoteAddr
	}
	client := peer
	if isTrustedProxy(peer, trusted) {
		hops := forwardedHops(r.Header.Values("X-Forwarded-For"))
		for i := len(hops) - 1; i >= 0; i-- {
			addr, ok := parseHop(hops[i])
			if !ok {
				break
			}
			client = addr
			if !isTrustedProxy(addr, trusted) {
				break
			}
		}
	}
	if client.Is6() {
		return netip.PrefixFrom(client, 64).Masked().String()
	}
	return client.String()
}

// forwardedHops flattens every X-Forwarded-For header into one list, client
// side first.
func forwardedHops(values []string) []string {
	var hops []string
	for _, v := range values {
		hops = append(hops, strings.Split(v, ",")...)
	}
	return hops
}

// parseHop reads an address with or without a port, unmapping IPv4-in-IPv6
// and dropping any zone.
func parseHop(s string) (netip.Addr, bool) {
	s = strings.TrimSpace(s)
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().Unmap().WithZone(""), true
	}
	addr, err := netip.ParseAddr(strings.Trim(s, "[]"))
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap().WithZone(""), true
}

func isTrustedProxy(addr netip.Addr, trusted []netip.Prefix) bool {
	for _, p := range trusted {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}
