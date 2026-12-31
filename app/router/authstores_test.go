package router

import (
	"testing"
	"time"

	authHandler "github.com/aether-music-player/aether-server/app/router/handlers/auth"
	"github.com/go-bumbu/userauth"
	"github.com/go-bumbu/userauth/auth/cookieauth"
	"github.com/go-bumbu/userauth/service/password"
	"github.com/go-bumbu/userauth/service/pat"
	patdb "github.com/go-bumbu/userauth/service/pat/store/db"
	"github.com/go-bumbu/userauth/service/session"
	sessiondb "github.com/go-bumbu/userauth/service/session/store/db"
	"github.com/go-bumbu/userauth/service/user"
	userdb "github.com/go-bumbu/userauth/service/user/store/db"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// testAuthStores is what newTestAuthStores builds.
type testAuthStores struct {
	users     *user.Service
	passwords *password.Service
	tokens    *pat.Service
	// pats is the store behind tokens; router.Cfg.PATStore takes it.
	pats *patdb.Store
	// registry is the server-side session store; newTestSessions turns it
	// into the cookie manager the router takes.
	registry *session.Service
}

// newTestAuthStores builds the identity, password, PAT and session services
// on db the way production wires them (userauth v0.8.0), for router tests: a
// password change or a disable ends the user's sessions, and a delete removes
// them with the user's PATs. cipher may be nil, restricting the PAT service to
// hash-only tokens. Passwords are hashed at bcrypt.MinCost to keep the suite
// fast.
func newTestAuthStores(t *testing.T, db *gorm.DB, cipher pat.SecretCipher) testAuthStores {
	t.Helper()
	userStore, err := userdb.New(db)
	if err != nil {
		t.Fatal(err)
	}
	patStore, err := patdb.New(db)
	if err != nil {
		t.Fatal(err)
	}
	sessionStore, err := sessiondb.New(db)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := session.NewService(sessionStore, session.Opts{
		IdleTimeout:     time.Hour,
		AbsoluteTimeout: 24 * time.Hour,
		AllowRenew:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	users, err := user.NewService(userStore, user.Opts{
		DefaultEnabled:     true,
		OnDelete:           []user.Purger{patStore, registry},
		OnCredentialChange: []user.SessionRevoker{registry},
	})
	if err != nil {
		t.Fatal(err)
	}
	passwords, err := password.NewService(password.Opts{Cost: bcrypt.MinCost, Rehash: users})
	if err != nil {
		t.Fatal(err)
	}
	tokens, err := pat.NewService(patStore, users, pat.Opts{Prefix: "aether", Cipher: cipher})
	if err != nil {
		t.Fatal(err)
	}
	return testAuthStores{users: users, passwords: passwords, tokens: tokens, pats: patStore, registry: registry}
}

// newTestSessions builds the registry-flavour cookie manager production runs,
// over reg, with a fixed key and aether's cookie name.
func newTestSessions(t *testing.T, reg cookieauth.Registry) *cookieauth.Manager {
	t.Helper()
	sessions, err := cookieauth.New(cookieauth.Cfg{
		Registry:   reg,
		HashKey:    make([]byte, 64),
		CookieName: authHandler.SessionCookieName,
	})
	if err != nil {
		t.Fatal(err)
	}
	return sessions
}

// mkTestUser creates an enabled user with a plaintext password (hashed at
// MinCost) and optional group memberships, returning the created record.
func mkTestUser(t *testing.T, users *user.Service, login, pw string, groups ...string) userauth.User {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	enabled := true
	u, err := users.CreateUser(user.Draft{LoginID: login, PasswordHash: string(hash), Enabled: &enabled, Groups: groups})
	if err != nil {
		t.Fatal(err)
	}
	return u
}
