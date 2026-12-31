package cmd

import (
	"crypto/rand"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	authHandler "github.com/aether-music-player/aether-server/app/router/handlers/auth"
	"github.com/go-bumbu/userauth/auth/cookieauth"
	"github.com/go-bumbu/userauth/service/session"
	sessiondb "github.com/go-bumbu/userauth/service/session/store/db"
	"gorm.io/gorm"
)

// Session policy for the native auth mode. Without "remember me" a session
// lasts sessionIdle from login, fixed. With it, activity renews the rolling
// sessionIdle window until sessionAbsolute forces a re-login. A user holds at
// most maxSessionsPerUser sessions; a new login evicts the oldest.
//
// sessionAbsolute must stay at or below 30 days: the session-ID cookie's
// signature (securecookie) stops validating after 30 days whatever the
// registry says.
const (
	sessionIdle        = 24 * time.Hour
	sessionAbsolute    = 30 * 24 * time.Hour
	maxSessionsPerUser = 10
)

// sessionKeysFile holds the securecookie hash+block keys under DataDir, which
// sign and encrypt the session-ID cookie. Persisting them keeps sessions valid
// across server restarts.
const sessionKeysFile = "session.keys"

const (
	sessionHashKeyLen  = 64
	sessionBlockKeyLen = 32
)

// loadSessionKeys returns the cookie hash and block keys from dataDir,
// generating and persisting fresh ones on first start. A file of the wrong
// size is an error, not silently regenerated: overwriting would log every
// user out and hide whatever corrupted it.
func loadSessionKeys(dataDir string) (hashKey, blockKey []byte, err error) {
	path := filepath.Join(dataDir, sessionKeysFile)
	keys, err := os.ReadFile(path) //nolint:gosec // path is built from the validated DataDir
	if err == nil {
		if len(keys) != sessionHashKeyLen+sessionBlockKeyLen {
			return nil, nil, fmt.Errorf("session keys file %s has %d bytes, want %d; delete it to regenerate (logs everyone out)",
				path, len(keys), sessionHashKeyLen+sessionBlockKeyLen)
		}
		return keys[:sessionHashKeyLen], keys[sessionHashKeyLen:], nil
	}
	if !os.IsNotExist(err) {
		return nil, nil, fmt.Errorf("read session keys: %w", err)
	}

	keys = make([]byte, sessionHashKeyLen+sessionBlockKeyLen)
	if _, err := rand.Read(keys); err != nil {
		return nil, nil, fmt.Errorf("generate session keys: %w", err)
	}
	if err := os.WriteFile(path, keys, 0o600); err != nil {
		return nil, nil, fmt.Errorf("write session keys: %w", err)
	}
	return keys[:sessionHashKeyLen], keys[sessionHashKeyLen:], nil
}

// newSessionService builds the server-side session registry on the shared
// aether DB. sessiondb.New migrates its own user_sessions table, like the
// other userauth stores. AllowRenew is on so the login payload's sessionRenew
// ("remember me") opts a session into rolling renewal. l may be nil.
func newSessionService(db *gorm.DB, l *slog.Logger) (*session.Service, error) {
	store, err := sessiondb.New(db)
	if err != nil {
		return nil, fmt.Errorf("session store: %w", err)
	}
	sessions, err := session.NewService(store, session.Opts{
		IdleTimeout:     sessionIdle,
		AbsoluteTimeout: sessionAbsolute,
		AllowRenew:      true,
		MaxPerUser:      maxSessionsPerUser,
		Logger:          l,
	})
	if err != nil {
		return nil, fmt.Errorf("session service: %w", err)
	}
	return sessions, nil
}

// newSessionManager builds the cookie session manager used to guard /api/v0
// in native mode, in the registry flavour: the cookie carries only a signed,
// encrypted session ID and reg owns the session, so it can be revoked. The
// time windows are reg's (newSessionService). Lax keeps the cookie off
// cross-site requests (CSRF) while allowing normal navigation. The manager
// always marks the cookie Secure; the auth handler drops that on plain HTTP.
func newSessionManager(dataDir string, reg cookieauth.Registry, l *slog.Logger) (*cookieauth.Manager, error) {
	hashKey, blockKey, err := loadSessionKeys(dataDir)
	if err != nil {
		return nil, err
	}
	return cookieauth.New(cookieauth.Cfg{
		Registry:   reg,
		HashKey:    hashKey,
		BlockKey:   blockKey,
		SameSite:   http.SameSiteLaxMode,
		CookieName: authHandler.SessionCookieName,
		Logger:     l,
	})
}
