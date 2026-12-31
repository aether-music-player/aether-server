package cmd

import (
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-bumbu/config"
)

type AppCfg struct {
	Server       serverCfg
	Obs          obsCfg `config:"Observability"`
	Env          Env
	DataDir      string
	Msgs         []Msg
	TaskRunner   TaskRunnerCfg
	ArtistImages ArtistImagesCfg
	Auth         AuthCfg
	Identify     IdentifyCfg
	ScanFolders  []ScanFolderCfg
}

// IdentifyCfg tunes audio identification.
type IdentifyCfg struct {
	// FingerprintWorkers caps how many fpcalc processes run at once across the
	// whole server; 0 means the number of CPUs.
	FingerprintWorkers int
}

// ScanFolderCfg declares one directory to scan for music. Scan folders live
// ONLY in the config file — there is no database row and no API to create one —
// so what gets scanned is exactly what this list says.
//
// FollowSymlinks is a pointer so that an omitted, blank or null key keeps its
// default (true) instead of decoding as false; nil means "not declared".
type ScanFolderCfg struct {
	Name            string
	Path            string
	ExcludePatterns []string
	FollowSymlinks  *bool
}

// Auth method values for AuthCfg.Method.
const (
	AuthMethodNone        = "none"         // no authentication required (current behavior)
	AuthMethodNative      = "native"       // native users stored in the aether DB
	AuthMethodProxyHeader = "proxy-header" // identity headers from a trusted reverse proxy (e.g. Authelia)
)

// AuthCfg selects how users authenticate and seeds the initial admin.
// AdminBootstrap applies to method "native" only; ProxyHeader applies to
// method "proxy-header" only.
type AuthCfg struct {
	Method         string
	AdminBootstrap AdminBootstrapCfg
	ProxyHeader    ProxyHeaderCfg
	LoginThrottle  LoginThrottleCfg
}

// LoginThrottleCfg gates the brute-force backoff on the native login endpoint:
// after failed attempts per client IP, per (login, IP) and per login (see
// loginGuard) an escalating delay is required, making password guessing
// infeasible without locking the account out. It applies to method "native" only (proxy-header delegates login to the
// IdP, "none" has no login). Enabled is a pointer so an omitted, blank or null
// key keeps the default (enabled) rather than decoding as false; set it to
// false to turn the protection off.
type LoginThrottleCfg struct {
	Enabled *bool
}

// enabled reports whether login throttling is on: the default when unset.
func (c LoginThrottleCfg) enabled() bool {
	return c.Enabled == nil || *c.Enabled
}

// AdminBootstrapCfg seeds the initial admin user for method "native". User
// defaults to "admin"; Pw has no default and may be plaintext (at least 8
// characters) or a bcrypt hash (recognized by its "$2" prefix); like every
// config value it can come from config.yaml, env vars
// (AETHER_AUTH_ADMINBOOTSTRAP_PW), or an "@<path>" file reference. The admin
// is only created while the user store is empty (idempotent bootstrap), and
// a native server refuses to start on an empty store without Pw; once seeded,
// Pw is unused, so changing or removing it has no effect.
type AdminBootstrapCfg struct {
	User string
	Pw   string
}

// ProxyHeaderCfg configures the proxy-header auth method: which injected
// headers carry identity, which group grants admin, and which peers are
// allowed to assert identity headers at all. Users are provisioned on first
// sight of a new identity; roles are read live from the groups header, never
// from the DB (the proxy's identity provider is authoritative).
type ProxyHeaderCfg struct {
	// UserHeader carries the authenticated login (Authelia: Remote-User,
	// oauth2-proxy: X-Forwarded-User).
	UserHeader string
	// GroupsHeader carries the comma-separated group list.
	GroupsHeader string
	// AdminGroup is the group whose membership grants the admin role.
	AdminGroup string
	// TrustedProxies are CIDR prefixes allowed to assert identity headers.
	// Empty means every peer is trusted — the deployment alone must guarantee
	// the proxy is the only path in (a loud startup warning reminds of this).
	TrustedProxies []string
}

// isBcryptHash reports whether s looks like a bcrypt hash ($2a$/$2b$/$2y$...).
func isBcryptHash(s string) bool {
	return strings.HasPrefix(s, "$2")
}

type TaskRunnerCfg struct {
	Parallelism    int
	QueueSize      int
	HistorySize    int
	LogDir         string
	TagReadWorkers int
}

type ArtistImagesCfg struct {
	FanartApiKey     string
	TheAudioDBApiKey string
}

type Env struct {
	LogLevel   string
	Production bool
}

type serverCfg struct {
	BindIp string
	Port   int
	// TrustedProxies are the CIDR prefixes (a bare IP is one address) of the
	// reverse proxies in front of the server. Only from them is
	// X-Forwarded-For believed when the login throttle keys on the client IP;
	// empty means the TCP peer is the client.
	TrustedProxies []string
	// AllowedHosts are extra host names (or IP literals, no port) the server
	// answers to in auth none, besides localhost, 127.0.0.1, ::1 and BindIp:
	// e.g. its LAN name, or the name a proxy forwards. Any other Host header is
	// refused (DNS rebinding). Ignored in the other auth modes.
	AllowedHosts []string
}

func (c serverCfg) Addr() string {
	return listenAddr(c.BindIp, c.Port)
}

// obsCfg configures the observability server (health, Prometheus metrics).
// Enabled false means the server is never started at all.
type obsCfg struct {
	Enabled bool
	BindIp  string
	Port    int
}

func (c obsCfg) Addr() string {
	return listenAddr(c.BindIp, c.Port)
}

func listenAddr(bindIP string, port int) string {
	if bindIP == "" {
		return ":" + strconv.Itoa(port)
	}
	return bindIP + ":" + strconv.Itoa(port)
}

type Msg struct {
	Level string
	Msg   string
}

const EnvBarPrefix = "AETHER"

// configSearchPaths is where the config file is looked up when no -c flag is
// given, in order of precedence: the working directory, then the packaged
// location used by the deb + systemd unit. Missing files are skipped; if none
// exist the built-in defaults apply.
var configSearchPaths = []string{
	"./config.yaml",
	"/etc/aether/config.yaml",
}

// resolveConfigFile decides which config file to load. An explicit flag value
// is mandatory — a typo must fail loudly rather than silently fall back to
// defaults. Without a flag the search paths are probed and the first existing
// one wins; an empty return means "no config file, use defaults only".
func resolveConfigFile(flagValue string, searchPaths []string) (path string, mandatory bool) {
	if flagValue != "" {
		return flagValue, true
	}
	for _, p := range searchPaths {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, false
		}
	}
	return "", false
}

var defaultCfg = AppCfg{
	DataDir: "./data",
	Server: serverCfg{
		BindIp: "",
		Port:   8075,
	},
	Obs: obsCfg{
		Enabled: false,
		BindIp:  "",
		Port:    9009,
	},
	Env: Env{
		LogLevel:   "info",
		Production: false,
	},
	TaskRunner: TaskRunnerCfg{
		Parallelism:    2,
		QueueSize:      20,
		HistorySize:    50,
		TagReadWorkers: 0,
	},
	ArtistImages: ArtistImagesCfg{
		FanartApiKey:     "",
		TheAudioDBApiKey: "",
	},
	Identify: IdentifyCfg{FingerprintWorkers: 0},
	Auth: AuthCfg{
		Method: AuthMethodNone,
		// No default password: bootstrapAdmin refuses to seed the first
		// admin until one is configured.
		AdminBootstrap: AdminBootstrapCfg{
			User: "admin",
		},
		ProxyHeader: ProxyHeaderCfg{
			UserHeader:   "Remote-User",
			GroupsHeader: "Remote-Groups",
			AdminGroup:   "aether-admin",
		},
	},
}

// getAppCfg loads the configuration. An empty file means "defaults + env only".
// mandatory makes a missing file an error — used when the path came from -c.
func getAppCfg(file string, mandatory bool) (AppCfg, error) {
	configMsg := []Msg{}
	cfg := AppCfg{}
	opts := []any{
		config.Defaults{Item: defaultCfg},
		config.EnvFile{Path: ".env", Mandatory: false},
	}
	if file != "" {
		opts = append(opts, config.CfgFile{Path: file, Mandatory: mandatory})
	}
	opts = append(opts,
		config.EnvVar{Prefix: EnvBarPrefix},
		config.Unmarshal{Item: &cfg},
		config.Writer{Fn: func(level, msg string) {
			if level == config.InfoLevel {
				configMsg = append(configMsg, Msg{Level: "info", Msg: msg})
			}
			if level == config.DebugLevel {
				configMsg = append(configMsg, Msg{Level: "debug", Msg: msg})
			}
		}},
	)
	_, err := config.Load(opts...)
	cfg.Msgs = configMsg
	if err != nil {
		return cfg, err
	}

	absPath, err := filepath.Abs(cfg.DataDir)
	if err != nil {
		return cfg, fmt.Errorf("failed to get absolute path: %w", err)
	}
	cfg.DataDir = absPath

	// API keys may be loaded from files (config value "@<path>"); file content
	// is returned verbatim, so trim surrounding whitespace/newlines.
	cfg.ArtistImages.FanartApiKey = strings.TrimSpace(cfg.ArtistImages.FanartApiKey)
	cfg.ArtistImages.TheAudioDBApiKey = strings.TrimSpace(cfg.ArtistImages.TheAudioDBApiKey)

	if _, err := scanFolderSet(cfg.ScanFolders); err != nil {
		return cfg, err
	}
	if err := checkServerCfg(&cfg.Server); err != nil {
		return cfg, err
	}

	cfg.Auth.Method = strings.ToLower(strings.TrimSpace(cfg.Auth.Method))
	if cfg.Auth.Method != AuthMethodNone && cfg.Auth.Method != AuthMethodNative &&
		cfg.Auth.Method != AuthMethodProxyHeader {
		return cfg, fmt.Errorf("invalid auth method %q: must be %q, %q or %q",
			cfg.Auth.Method, AuthMethodNone, AuthMethodNative, AuthMethodProxyHeader)
	}
	cfg.Auth.AdminBootstrap.User = strings.TrimSpace(cfg.Auth.AdminBootstrap.User)
	cfg.Auth.AdminBootstrap.Pw = strings.TrimSpace(cfg.Auth.AdminBootstrap.Pw)
	if cfg.Auth.Method == AuthMethodNative {
		if cfg.Auth.AdminBootstrap.User == "" {
			return cfg, fmt.Errorf("auth method %q requires AdminBootstrap.User", AuthMethodNative)
		}
		// Pw is checked by bootstrapAdmin, and only while the user store is
		// empty: a seeded server runs without it.
	}
	if cfg.Auth.Method == AuthMethodProxyHeader {
		ph := &cfg.Auth.ProxyHeader
		ph.UserHeader = strings.TrimSpace(ph.UserHeader)
		ph.GroupsHeader = strings.TrimSpace(ph.GroupsHeader)
		ph.AdminGroup = strings.TrimSpace(ph.AdminGroup)
		if ph.UserHeader == "" {
			return cfg, fmt.Errorf("auth method %q requires ProxyHeader.UserHeader", AuthMethodProxyHeader)
		}
		if ph.AdminGroup == "" {
			return cfg, fmt.Errorf("auth method %q requires ProxyHeader.AdminGroup", AuthMethodProxyHeader)
		}
		if _, err := parseTrustedProxies(ph.TrustedProxies); err != nil {
			return cfg, err
		}
	}

	// Auth "none" is unauthenticated, so the server must not listen on every
	// interface: an unset BindIp resolves to loopback (a fresh install stays on
	// localhost instead of serving the LAN), an explicit wildcard is refused,
	// and a specific address — e.g. a LAN interface an auth proxy on another
	// host reaches — is allowed. The authenticated modes protect the surface
	// themselves and keep the default all-interfaces behavior.
	if cfg.Auth.Method == AuthMethodNone {
		switch bind := strings.TrimSpace(cfg.Server.BindIp); {
		case bind == "":
			cfg.Server.BindIp = "127.0.0.1"
		case isWildcardBind(bind):
			return cfg, fmt.Errorf("auth method %q must not bind to all interfaces "+
				"(BindIp %q is a wildcard address): set a specific address (e.g. 127.0.0.1, "+
				"or a LAN interface reachable by your auth proxy) or use auth method %q/%q",
				AuthMethodNone, bind, AuthMethodNative, AuthMethodProxyHeader)
		default:
			cfg.Server.BindIp = bind
		}
	}

	return cfg, nil
}

// isWildcardBind reports whether s is an unspecified ("all interfaces") IP
// literal — 0.0.0.0, ::, or their bracketed/expanded forms. A non-IP string
// (e.g. a hostname) is not a wildcard; it is left to fail at listen time.
func isWildcardBind(s string) bool {
	addr, err := netip.ParseAddr(strings.Trim(s, "[]"))
	if err != nil {
		return false
	}
	return addr.IsUnspecified()
}

// checkServerCfg validates the Server lists at config load: TrustedProxies
// must parse, and every AllowedHosts entry is normalised in place (see
// normalizeHost) or refused.
func checkServerCfg(s *serverCfg) error {
	if _, err := parseTrustedProxies(s.TrustedProxies); err != nil {
		return fmt.Errorf("config Server.TrustedProxies: %w", err)
	}
	for i, h := range s.AllowedHosts {
		host, err := normalizeHost(h)
		if err != nil {
			return fmt.Errorf("config Server.AllowedHosts: %w", err)
		}
		s.AllowedHosts[i] = host
	}
	return nil
}

// normalizeHost turns an AllowedHosts entry into the form the Host check
// compares: trimmed, lowercase, IPv6 brackets and one trailing dot dropped, an
// IPv6 literal in its canonical form (fe80:0::1 becomes fe80::1). It
// refuses an empty entry, a scheme, a path, a wildcard, user info and a port:
// the entries are exact host names and IP literals.
func normalizeHost(s string) (string, error) {
	h := strings.ToLower(strings.TrimSpace(s))
	if strings.ContainsAny(h, "/*@") {
		return "", fmt.Errorf("invalid host %q: want a bare host name or IP literal", s)
	}
	if _, _, err := net.SplitHostPort(h); err == nil {
		return "", fmt.Errorf("invalid host %q: must not carry a port", s)
	}
	bracketed := strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]")
	if bracketed {
		h = h[1 : len(h)-1]
	}
	h = strings.TrimSuffix(h, ".")
	if h == "" {
		return "", fmt.Errorf("invalid host %q: empty", s)
	}
	if bracketed || strings.Contains(h, ":") {
		addr, err := netip.ParseAddr(h)
		if err != nil || !addr.Is6() {
			return "", fmt.Errorf("invalid host %q: want a bare host name or IP literal", s)
		}
		h = addr.String()
	}
	return h, nil
}

// allowedHosts is the Host check's list: in auth none the loopback names, the
// bind address and Server.AllowedHosts, de-duplicated; nil in the other modes,
// where the session cookie or the proxy protects the surface and the router
// skips the check. Never empty in auth none, which would switch the check off.
func (c AppCfg) allowedHosts() []string {
	if c.Auth.Method != AuthMethodNone {
		return nil
	}
	hosts := []string{"localhost", "127.0.0.1", "::1"}
	if bind, err := normalizeHost(c.Server.BindIp); err == nil {
		hosts = append(hosts, bind)
	}
	hosts = append(hosts, c.Server.AllowedHosts...)
	out := hosts[:0]
	seen := make(map[string]bool, len(hosts))
	for _, h := range hosts {
		if !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	return out
}

// parseTrustedProxies parses the configured CIDR list. A bare IP is accepted
// as a single-address prefix (192.168.1.5 == 192.168.1.5/32). An IPv4-mapped
// IPv6 entry is unmapped, since the peers checked against the list are
// (clientIP, headerauth): ::ffff:10.0.0.1 is 10.0.0.1/32.
func parseTrustedProxies(cidrs []string) ([]netip.Prefix, error) {
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, c := range cidrs {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if !strings.Contains(c, "/") {
			addr, err := netip.ParseAddr(c)
			if err != nil {
				return nil, fmt.Errorf("invalid trusted proxy %q: %w", c, err)
			}
			addr = addr.Unmap()
			out = append(out, netip.PrefixFrom(addr, addr.BitLen()))
			continue
		}
		p, err := netip.ParsePrefix(c)
		if err != nil {
			return nil, fmt.Errorf("invalid trusted proxy %q: %w", c, err)
		}
		out = append(out, unmapPrefix(p))
	}
	return out, nil
}

// unmapPrefix turns a prefix inside the IPv4-mapped range ::ffff:0:0/96 into
// its IPv4 form, dropping the 96 mapped bits. A wider prefix also covers plain
// IPv6 addresses and stays as written.
func unmapPrefix(p netip.Prefix) netip.Prefix {
	const mappedBits = 96
	if !p.Addr().Is4In6() || p.Bits() < mappedBits {
		return p
	}
	return netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-mappedBits).Masked()
}
