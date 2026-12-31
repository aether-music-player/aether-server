package cmd

import (
	"errors"
	"fmt"
	"log/slog"

	usersHandler "github.com/aether-music-player/aether-server/app/router/handlers/users"
	"github.com/go-bumbu/userauth/auth/cookieauth"
	"github.com/go-bumbu/userauth/auth/headerauth"
	loginflow "github.com/go-bumbu/userauth/flow/login"
	"github.com/go-bumbu/userauth/service/password"
	"github.com/go-bumbu/userauth/service/pat"
	patdb "github.com/go-bumbu/userauth/service/pat/store/db"
	"github.com/go-bumbu/userauth/service/session"
	"github.com/go-bumbu/userauth/service/throttle"
	throttledb "github.com/go-bumbu/userauth/service/throttle/store/db"
	"github.com/go-bumbu/userauth/service/user"
	userdb "github.com/go-bumbu/userauth/service/user/store/db"
	"gorm.io/gorm"
)

// bcryptDifficulty is the shared cost for all password hashes aether creates
// (admin bootstrap, CLI hash/reset, users API). It is also the password
// service's cost, so a hash it upgrades on login lands at the same value.
const bcryptDifficulty = usersHandler.BcryptDifficulty

// newUserStore builds the native identity service on the shared aether DB.
// purgers are the satellite stores Delete cascades into (e.g. the PAT store),
// so removing a user removes what is keyed on their canonical ID; the CLI,
// which never deletes, passes none.
//
// sessions is the server-side session registry, or nil where there is none
// (proxy mode). When set, a password change and a disable end every session
// of the user (OnCredentialChange) and a delete removes them (OnDelete).
func newUserStore(db *gorm.DB, l *slog.Logger, sessions *session.Service, purgers ...user.Purger) (*user.Service, error) {
	store, err := userdb.New(db)
	if err != nil {
		return nil, err
	}
	var revokers []user.SessionRevoker
	if sessions != nil {
		// Only a non-nil service goes in: a typed nil inside these interface
		// slices would panic on the first password change.
		revokers = append(revokers, sessions)
		purgers = append(purgers, sessions)
	}
	return user.NewService(store, user.Opts{
		DefaultEnabled:     true,
		OnDelete:           purgers,
		OnCredentialChange: revokers,
		Logger:             l,
	})
}

// errAdminPasswordRequired refuses to seed the first admin without an explicit
// password: there is no default, so a fresh server never ships a known
// credential.
var errAdminPasswordRequired = errors.New("no users exist yet and no admin password is configured: " +
	"set AETHER_AUTH_ADMINBOOTSTRAP_PW (or Auth.AdminBootstrap.Pw in the config) to the first admin's " +
	"password, at least 8 characters, or to a bcrypt hash from `aether user hash`")

// bootstrapAdmin seeds the initial admin from config. It relies on
// Service.Bootstrap being idempotent: the admin is only created while the store
// has no users at all, so it is safe to call on every startup and stale config
// never resurrects deleted accounts. The configured password may be a bcrypt
// hash (e.g. produced by `aether user hash`) instead of plaintext; a plaintext
// value must pass the shared password rule and is hashed here, since the
// identity service only stores hashes. An empty store with no password is
// refused (errAdminPasswordRequired) rather than seeded with a default. Once
// users exist the configured password is not used, so it is neither required,
// checked nor hashed.
func bootstrapAdmin(users *user.Service, cfg AuthCfg) (bool, error) {
	if cfg.AdminBootstrap.User == "" {
		// Nothing to seed: an operator who configured no admin gets an empty
		// store rather than a boot failure on an empty login ID.
		return false, nil
	}
	empty, err := users.IsEmpty()
	if err != nil {
		return false, fmt.Errorf("bootstrap admin user: %w", err)
	}
	if !empty {
		return false, nil
	}
	if cfg.AdminBootstrap.Pw == "" {
		return false, errAdminPasswordRequired
	}
	hash := cfg.AdminBootstrap.Pw
	if !isBcryptHash(hash) {
		h, err := hashNewPassword(hash)
		if err != nil {
			return false, fmt.Errorf("admin bootstrap password (Auth.AdminBootstrap.Pw): %w", err)
		}
		hash = h
	}
	enabled := true
	seeded, err := users.Bootstrap(user.Draft{
		LoginID:      cfg.AdminBootstrap.User,
		PasswordHash: hash,
		Enabled:      &enabled,
		Groups:       []string{usersHandler.AdminGroup},
	})
	if err != nil {
		return false, fmt.Errorf("bootstrap admin user: %w", err)
	}
	return seeded, nil
}

// nativeAuth is what setupNativeAuth builds; all nil outside native mode.
type nativeAuth struct {
	users     *user.Service
	passwords *password.Service
	sessions  *cookieauth.Manager
	registry  *session.Service
	tokens    *pat.Service
	pats      *patdb.Store
}

// setupNativeAuth creates the identity, password and session services, seeds
// the initial admin and builds the cookie session manager when the auth method
// is native, returning them for the router (users CRUD, login endpoints,
// /api/v0 session guard). With auth method "none" it returns the zero value —
// nothing auth-related is created at all.
func setupNativeAuth(db *gorm.DB, dataDir string, cfg AuthCfg, l *slog.Logger) (nativeAuth, error) {
	if cfg.Method != AuthMethodNative {
		return nativeAuth{}, nil
	}
	patStore, err := patdb.New(db)
	if err != nil {
		return nativeAuth{}, fmt.Errorf("token store: %w", err)
	}
	registry, err := newSessionService(db, l)
	if err != nil {
		return nativeAuth{}, err
	}
	users, err := newUserStore(db, l, registry, patStore)
	if err != nil {
		return nativeAuth{}, fmt.Errorf("user store: %w", err)
	}
	passwords, err := password.NewService(password.Opts{Cost: bcryptDifficulty, Rehash: users, Logger: l})
	if err != nil {
		return nativeAuth{}, fmt.Errorf("password service: %w", err)
	}
	seeded, err := bootstrapAdmin(users, cfg)
	if err != nil {
		return nativeAuth{}, err
	}
	if seeded {
		l.Info("seeded initial admin user",
			slog.String("component", "startup"), slog.String("user", cfg.AdminBootstrap.User))
	}
	sessions, err := newSessionManager(dataDir, registry, l)
	if err != nil {
		return nativeAuth{}, fmt.Errorf("session manager: %w", err)
	}
	tokens, err := newTokenService(patStore, users, dataDir, l)
	if err != nil {
		return nativeAuth{}, err
	}
	return nativeAuth{users: users, passwords: passwords, sessions: sessions, registry: registry, tokens: tokens, pats: patStore}, nil
}

// authDeps is everything the router needs to enforce the configured auth
// method. Exactly one mode's fields are populated (or none, for method "none"):
// Sessions, SessionRegistry, PATStore and Passwords are native-only, HeaderAuth
// proxy-only, and Users/Tokens are the shared halves both authenticated modes
// build.
type authDeps struct {
	Users     *user.Service
	Passwords *password.Service
	Sessions  *cookieauth.Manager
	// SessionRegistry is the server-side store behind Sessions; it lists and
	// revokes a user's sessions.
	SessionRegistry *session.Service
	Tokens          *pat.Service
	// PATStore is the store behind Tokens in native mode; a password change
	// removes every PAT of the user through it.
	PATStore   *patdb.Store
	HeaderAuth *headerauth.HeaderHandler
	LoginGuard loginflow.Guard
	Reauth     *throttle.Backoff
}

// setupAuth builds the auth dependencies for whichever method is configured.
// Both setups are consulted because each is a no-op outside its own mode; the
// method then decides which one's stores win. trustedProxies is
// Server.TrustedProxies, which tells the login throttle whose X-Forwarded-For
// to believe.
func setupAuth(db *gorm.DB, dataDir string, cfg AuthCfg, trustedProxies []string, l *slog.Logger) (authDeps, error) {
	native, err := setupNativeAuth(db, dataDir, cfg, l)
	if err != nil {
		return authDeps{}, err
	}
	proxyUsers, proxyTokens, headerAuth, err := setupProxyAuth(db, dataDir, cfg, l)
	if err != nil {
		return authDeps{}, err
	}
	users, tokens := native.users, native.tokens
	if cfg.Method == AuthMethodProxyHeader {
		users, tokens = proxyUsers, proxyTokens
	}
	deps := authDeps{
		Users:           users,
		Passwords:       native.passwords,
		Sessions:        native.sessions,
		SessionRegistry: native.registry,
		Tokens:          tokens,
		PATStore:        native.pats,
		HeaderAuth:      headerAuth,
	}
	// Brute-force backoff applies to native only: proxy-header delegates
	// credentials to the IdP and "none" has none. The login guard is opt-in
	// (LoginThrottle config); the change-password re-auth is always throttled
	// — it is exactly the "unthrottled re-auth prompt" a password oracle needs,
	// so it is not left to configuration.
	if cfg.Method == AuthMethodNative {
		if cfg.LoginThrottle.enabled() {
			guard, err := newLoginThrottle(db, trustedProxies)
			if err != nil {
				return authDeps{}, err
			}
			deps.LoginGuard = guard
		}
		reauth, err := newReauthThrottle(db)
		if err != nil {
			return authDeps{}, err
		}
		deps.Reauth = reauth
	}
	return deps, nil
}

// newLoginThrottle builds the login guard (per IP, per (login, IP), per login;
// see loginGuard) on the shared aether DB (persistent so the state survives
// restarts and cannot be reset by crashing the server).
func newLoginThrottle(db *gorm.DB, trustedProxies []string) (loginflow.Guard, error) {
	trusted, err := parseTrustedProxies(trustedProxies)
	if err != nil {
		return nil, fmt.Errorf("login throttle: %w", err)
	}
	store, err := throttledb.New(db)
	if err != nil {
		return nil, fmt.Errorf("login throttle store: %w", err)
	}
	return newLoginGuard(store, trusted), nil
}

// newReauthThrottle builds the per-user backoff for change-password
// re-verification on the shared aether DB (persistent, like the login
// throttle). Its own throttle bucket ("reauth", set by the auth handler) keeps
// it independent of the login backoff. Library escalating-delay defaults.
func newReauthThrottle(db *gorm.DB) (*throttle.Backoff, error) {
	store, err := throttledb.New(db)
	if err != nil {
		return nil, fmt.Errorf("reauth throttle store: %w", err)
	}
	return &throttle.Backoff{Store: store}, nil
}

// newTokenService builds the PAT service on the shared token store — the same
// token layer in every authenticated mode (docs/agents/authentication.md). The
// cipher enables recoverable (user+token) PATs; hash-only apikey PATs work
// without it.
func newTokenService(patStore *patdb.Store, users *user.Service, dataDir string, l *slog.Logger) (*pat.Service, error) {
	cipher, err := loadPATCipher(dataDir)
	if err != nil {
		return nil, fmt.Errorf("pat cipher: %w", err)
	}
	tokens, err := pat.NewService(patStore, users, pat.Opts{Prefix: "aether", Cipher: cipher, Logger: l})
	if err != nil {
		return nil, fmt.Errorf("token service: %w", err)
	}
	return tokens, nil
}

// setupProxyAuth creates the pieces for the proxy-header mode: the same identity
// service and PAT service as native (users are provisioned on first sight of a
// new identity, so no admin bootstrap and no password service) plus the header
// handler that validates proxy-injected identity. No session manager — the
// proxy owns the session.
func setupProxyAuth(db *gorm.DB, dataDir string, cfg AuthCfg, l *slog.Logger) (*user.Service, *pat.Service, *headerauth.HeaderHandler, error) {
	if cfg.Method != AuthMethodProxyHeader {
		return nil, nil, nil, nil
	}
	patStore, err := patdb.New(db)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("token store: %w", err)
	}
	users, err := newUserStore(db, l, nil, patStore) // the proxy owns the session
	if err != nil {
		return nil, nil, nil, fmt.Errorf("user store: %w", err)
	}
	tokens, err := newTokenService(patStore, users, dataDir, l)
	if err != nil {
		return nil, nil, nil, err
	}
	trusted, err := parseTrustedProxies(cfg.ProxyHeader.TrustedProxies)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(trusted) == 0 {
		l.Warn("proxy-header auth with no TrustedProxies configured: every peer may assert identity headers; "+
			"the deployment MUST guarantee aether is unreachable except through the authenticating proxy",
			slog.String("component", "startup"))
	}
	headerAuth := headerauth.New(headerauth.Cfg{
		UserHeader:     cfg.ProxyHeader.UserHeader,
		GroupsHeader:   cfg.ProxyHeader.GroupsHeader,
		ParseGroups:    true,
		TrustedProxies: trusted,
		Logger:         l,
	})
	return users, tokens, headerAuth, nil
}
