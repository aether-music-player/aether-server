package cmd

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	usersHandler "github.com/aether-music-player/aether-server/app/router/handlers/users"
	"github.com/glebarez/sqlite"
	"github.com/go-bumbu/userauth/service/pat"
	patdb "github.com/go-bumbu/userauth/service/pat/store/db"
	"github.com/go-bumbu/userauth/service/user"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// testAdminPw is a bootstrap password that passes the password rule.
const testAdminPw = "admin-password"

func TestHashNewPassword(t *testing.T) {
	if _, err := hashNewPassword("1234567"); !errors.Is(err, usersHandler.ErrPasswordTooShort) {
		t.Errorf("seven characters: expected ErrPasswordTooShort, got %v", err)
	}
	hash, err := hashNewPassword("12345678")
	if err != nil {
		t.Fatal(err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte("12345678")); err != nil {
		t.Errorf("hash does not verify the password: %v", err)
	}
}

// createUser adds a user with a plaintext password by hashing it, standing in
// for the identity service's hash-only CreateUser in tests.
func createUser(t *testing.T, users *user.Service, login, pw string) {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := users.CreateUser(user.Draft{LoginID: login, PasswordHash: string(hash)}); err != nil {
		t.Fatal(err)
	}
}

func openTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), dbFile)), &gorm.Config{
		Logger: gormlogger.Discard,
	})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

// assertAdminGroup checks that the user is a member of exactly the admin group.
func assertAdminGroup(t *testing.T, users *user.Service, id string) {
	t.Helper()
	groups, err := users.GetGroups(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0] != usersHandler.AdminGroup {
		t.Errorf("bootstrapped admin must be in the admin group, got %v", groups)
	}
}

func TestBootstrapAdmin(t *testing.T) {
	t.Run("seeds admin with plaintext password", testBootstrapSeedsPlaintext)
	t.Run("refuses a too-short plaintext password", testBootstrapRefusesShortPassword)
	t.Run("refuses to seed an empty store without a password", testBootstrapRefusesMissingPassword)
	t.Run("needs no password once users exist", testBootstrapNeedsNoPasswordWithUsers)
	t.Run("stores a pre-hashed password as-is", testBootstrapStoresPrehashed)
	t.Run("is a no-op once users exist", testBootstrapNoopWithUsers)
}

func testBootstrapSeedsPlaintext(t *testing.T) {
	users, err := newUserStore(openTestDB(t), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg := AuthCfg{Method: AuthMethodNative, AdminBootstrap: AdminBootstrapCfg{User: "admin", Pw: testAdminPw}}

	seeded, err := bootstrapAdmin(users, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !seeded {
		t.Fatal("expected first bootstrap to seed the store")
	}
	usr, err := users.GetUserByLogin("admin")
	if err != nil {
		t.Fatal(err)
	}
	if !usr.Enabled {
		t.Error("bootstrapped admin should be enabled")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(usr.HashPw), []byte(testAdminPw)); err != nil {
		t.Errorf("stored hash does not verify the configured password: %v", err)
	}
	assertAdminGroup(t, users, usr.ID)
}

func testBootstrapRefusesShortPassword(t *testing.T) {
	users, err := newUserStore(openTestDB(t), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg := AuthCfg{Method: AuthMethodNative, AdminBootstrap: AdminBootstrapCfg{User: "admin", Pw: "admin"}}

	seeded, err := bootstrapAdmin(users, cfg)
	if !errors.Is(err, usersHandler.ErrPasswordTooShort) {
		t.Fatalf("expected ErrPasswordTooShort, got %v", err)
	}
	if seeded {
		t.Error("a refused bootstrap must not report a seeded store")
	}
	if _, err := users.GetUserByLogin("admin"); err == nil {
		t.Error("a refused bootstrap must not create the admin")
	}
}

func testBootstrapRefusesMissingPassword(t *testing.T) {
	users, err := newUserStore(openTestDB(t), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg := AuthCfg{Method: AuthMethodNative, AdminBootstrap: AdminBootstrapCfg{User: "admin"}}

	seeded, err := bootstrapAdmin(users, cfg)
	if !errors.Is(err, errAdminPasswordRequired) {
		t.Fatalf("expected errAdminPasswordRequired, got %v", err)
	}
	if !strings.Contains(err.Error(), "AETHER_AUTH_ADMINBOOTSTRAP_PW") {
		t.Errorf("the error must name the env var to set, got %q", err)
	}
	if seeded {
		t.Error("a refused bootstrap must not report a seeded store")
	}
	if empty, err := users.IsEmpty(); err != nil || !empty {
		t.Errorf("a refused bootstrap must leave the store empty (empty=%v, err=%v)", empty, err)
	}
}

func testBootstrapNeedsNoPasswordWithUsers(t *testing.T) {
	users, err := newUserStore(openTestDB(t), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	createUser(t, users, "someone", "pw")
	cfg := AuthCfg{Method: AuthMethodNative, AdminBootstrap: AdminBootstrapCfg{User: "admin"}}

	seeded, err := bootstrapAdmin(users, cfg)
	if err != nil {
		t.Fatalf("a seeded store must start without a bootstrap password, got %v", err)
	}
	if seeded {
		t.Error("bootstrap must be a no-op while any user exists")
	}
}

func testBootstrapStoresPrehashed(t *testing.T) {
	users, err := newUserStore(openTestDB(t), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("s3cret"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	cfg := AuthCfg{Method: AuthMethodNative, AdminBootstrap: AdminBootstrapCfg{User: "admin", Pw: string(hash)}}

	if _, err := bootstrapAdmin(users, cfg); err != nil {
		t.Fatal(err)
	}
	usr, err := users.GetUserByLogin("admin")
	if err != nil {
		t.Fatal(err)
	}
	if usr.HashPw != string(hash) {
		t.Errorf("pre-hashed password was not stored verbatim: got %q", usr.HashPw)
	}
}

func testBootstrapNoopWithUsers(t *testing.T) {
	users, err := newUserStore(openTestDB(t), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg := AuthCfg{Method: AuthMethodNative, AdminBootstrap: AdminBootstrapCfg{User: "admin", Pw: testAdminPw}}
	if _, err := bootstrapAdmin(users, cfg); err != nil {
		t.Fatal(err)
	}
	// deleting the seeded admin and re-bootstrapping must not resurrect it
	// once another user exists
	createUser(t, users, "other", "pw")
	admin, err := users.GetUserByLogin("admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := users.Delete(admin.ID); err != nil {
		t.Fatal(err)
	}

	seeded, err := bootstrapAdmin(users, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if seeded {
		t.Error("bootstrap must be a no-op while any user exists")
	}
	if _, err := users.GetUserByLogin("admin"); err == nil {
		t.Error("deleted admin must not be resurrected")
	}
}

// TestSetupAuthLoginThrottle checks that the LoginThrottle config flag governs
// whether setupAuth wires a brute-force guard for native login.
func TestSetupAuthLoginThrottle(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	baseCfg := func() AuthCfg {
		return AuthCfg{Method: AuthMethodNative, AdminBootstrap: AdminBootstrapCfg{User: "admin", Pw: testAdminPw}}
	}

	t.Run("native startup on an empty store fails without a password", func(t *testing.T) {
		cfg := baseCfg()
		cfg.AdminBootstrap.Pw = ""
		db := openTestDB(t)
		if _, err := setupAuth(db, t.TempDir(), cfg, nil, logger); !errors.Is(err, errAdminPasswordRequired) {
			t.Fatalf("expected errAdminPasswordRequired, got %v", err)
		}
		users, err := newUserStore(db, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := users.GetUserByLogin("admin"); err == nil {
			t.Error("no admin may be created without a password")
		}
	})

	t.Run("enabled by default", func(t *testing.T) {
		deps, err := setupAuth(openTestDB(t), t.TempDir(), baseCfg(), nil, logger)
		if err != nil {
			t.Fatal(err)
		}
		if deps.LoginGuard == nil {
			t.Fatal("login throttle defaults to on, want a non-nil guard")
		}
		if deps.SessionRegistry == nil {
			t.Fatal("native mode must run the server-side session registry")
		}
		if deps.PATStore == nil {
			t.Fatal("native mode must hand the router the PAT store a password change purges")
		}
	})

	t.Run("guard keys on the client behind Server.TrustedProxies", func(t *testing.T) {
		deps, err := setupAuth(openTestDB(t), t.TempDir(), baseCfg(), []string{"10.0.0.1"}, logger)
		if err != nil {
			t.Fatal(err)
		}
		g, ok := deps.LoginGuard.(*loginGuard)
		if !ok {
			t.Fatalf("LoginGuard is %T, want *loginGuard", deps.LoginGuard)
		}
		r := loginReq("10.0.0.1:1000")
		r.Header.Set("X-Forwarded-For", "203.0.113.7")
		if got := clientIP(r, g.trusted); got != "203.0.113.7" {
			t.Fatalf("client IP = %q, want the forwarded client", got)
		}
	})

	t.Run("disabled by config", func(t *testing.T) {
		cfg := baseCfg()
		off := false
		cfg.LoginThrottle.Enabled = &off
		deps, err := setupAuth(openTestDB(t), t.TempDir(), cfg, nil, logger)
		if err != nil {
			t.Fatal(err)
		}
		if deps.LoginGuard != nil {
			t.Fatal("login throttle disabled by config, want a nil guard")
		}
	})
}

func TestResetUserPassword(t *testing.T) {
	dataDir := t.TempDir()
	users, db := usersAt(t, dataDir)
	createUser(t, users, "alice", "old-pw")
	cfg := AppCfg{DataDir: dataDir}

	t.Run("updates the password of an existing user", func(t *testing.T) {
		if err := resetUserPassword(cfg, "alice", "new-password"); err != nil {
			t.Fatal(err)
		}
		usr, err := users.GetUserByLogin("alice")
		if err != nil {
			t.Fatal(err)
		}
		if err := bcrypt.CompareHashAndPassword([]byte(usr.HashPw), []byte("new-password")); err != nil {
			t.Errorf("new password does not verify: %v", err)
		}
	})

	t.Run("ends every session of the user", func(t *testing.T) {
		sessions, err := newSessionService(db, nil)
		if err != nil {
			t.Fatal(err)
		}
		usr, err := users.GetUserByLogin("alice")
		if err != nil {
			t.Fatal(err)
		}
		sessionID, _, err := sessions.Create(usr.ID, true)
		if err != nil {
			t.Fatal(err)
		}

		if err := resetUserPassword(cfg, "alice", "another-password"); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := sessions.Access(sessionID); err != nil || ok {
			t.Errorf("session after a CLI reset: ok %v, err %v; want it ended", ok, err)
		}
	})

	t.Run("refuses a too-short password", func(t *testing.T) {
		err := resetUserPassword(cfg, "alice", "1234567")
		if !errors.Is(err, usersHandler.ErrPasswordTooShort) {
			t.Fatalf("expected ErrPasswordTooShort, got %v", err)
		}
		usr, err := users.GetUserByLogin("alice")
		if err != nil {
			t.Fatal(err)
		}
		if err := bcrypt.CompareHashAndPassword([]byte(usr.HashPw), []byte("another-password")); err != nil {
			t.Errorf("a refused reset must leave the password unchanged: %v", err)
		}
	})

	t.Run("fails for a missing user", func(t *testing.T) {
		err := resetUserPassword(cfg, "nobody", "long-enough")
		if err == nil || !strings.Contains(err.Error(), "not found") {
			t.Errorf("expected a not-found error, got %v", err)
		}
	})

	t.Run("fails when the database does not exist", func(t *testing.T) {
		err := resetUserPassword(AppCfg{DataDir: t.TempDir()}, "alice", "long-enough")
		if err == nil || !strings.Contains(err.Error(), "database not found") {
			t.Errorf("expected a database-not-found error, got %v", err)
		}
	})
}

// A CLI reset removes every PAT of the user, as the server's password changes do.
func TestResetUserPasswordRemovesPATs(t *testing.T) {
	dataDir := t.TempDir()
	users, db := usersAt(t, dataDir)
	createUser(t, users, "alice", "old-pw")
	usr, err := users.GetUserByLogin("alice")
	if err != nil {
		t.Fatal(err)
	}
	pats, err := patdb.New(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := pats.Insert(pat.TokenRecord{TokenID: "tok0000001", UserID: usr.ID, Name: "phone", SecretHash: "x", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}

	if err := resetUserPassword(AppCfg{DataDir: dataDir}, "alice", "new-password"); err != nil {
		t.Fatal(err)
	}
	recs, err := pats.ListByUser(usr.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 0 {
		t.Errorf("PATs after a CLI reset: %d, want none", len(recs))
	}
}

// usersAt opens a fresh identity store on a DB in dataDir, created by openDB
// at the path the CLI commands expect (dbPath), and returns that DB too.
func usersAt(t *testing.T, dataDir string) (*user.Service, *gorm.DB) {
	t.Helper()
	db, err := openDB(dataDir, gormlogger.Discard)
	if err != nil {
		t.Fatal(err)
	}
	users, err := newUserStore(db, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return users, db
}

func TestCreateNativeUser(t *testing.T) {
	dataDir := t.TempDir()
	users, _ := usersAt(t, dataDir)
	cfg := AppCfg{DataDir: dataDir}

	t.Run("creates a regular user", func(t *testing.T) {
		if err := createNativeUser(cfg, "alice", "pw-alice", false); err != nil {
			t.Fatal(err)
		}
		usr, err := users.GetUserByLogin("alice")
		if err != nil {
			t.Fatal(err)
		}
		if !usr.Enabled {
			t.Error("new user should be enabled")
		}
		if err := bcrypt.CompareHashAndPassword([]byte(usr.HashPw), []byte("pw-alice")); err != nil {
			t.Errorf("password does not verify: %v", err)
		}
		role, err := usersHandler.RoleOf(users, usr.ID)
		if err != nil {
			t.Fatal(err)
		}
		if role != usersHandler.RoleUser {
			t.Errorf("role = %q, want %q", role, usersHandler.RoleUser)
		}
	})

	t.Run("creates an admin with --admin", func(t *testing.T) {
		if err := createNativeUser(cfg, "boss", "pw-boss-1", true); err != nil {
			t.Fatal(err)
		}
		usr, err := users.GetUserByLogin("boss")
		if err != nil {
			t.Fatal(err)
		}
		assertAdminGroup(t, users, usr.ID)
	})

	t.Run("rejects a token-shaped login", func(t *testing.T) {
		err := createNativeUser(cfg, "abcde12345", "long-enough", false)
		if err == nil || !strings.Contains(err.Error(), "token id") {
			t.Errorf("expected a token-shaped-login rejection, got %v", err)
		}
	})

	t.Run("rejects a too-short password", func(t *testing.T) {
		err := createNativeUser(cfg, "carol", "1234567", false)
		if !errors.Is(err, usersHandler.ErrPasswordTooShort) {
			t.Fatalf("expected ErrPasswordTooShort, got %v", err)
		}
		if _, err := users.GetUserByLogin("carol"); err == nil {
			t.Error("a refused create must not add the user")
		}
	})

	t.Run("rejects a duplicate login", func(t *testing.T) {
		err := createNativeUser(cfg, "alice", "again-and-again", false)
		if err == nil || !strings.Contains(err.Error(), "already exists") {
			t.Errorf("expected a duplicate-login error, got %v", err)
		}
	})

	t.Run("fails when the database does not exist", func(t *testing.T) {
		err := createNativeUser(AppCfg{DataDir: t.TempDir()}, "x", "long-enough", false)
		if err == nil || !strings.Contains(err.Error(), "database not found") {
			t.Errorf("expected a database-not-found error, got %v", err)
		}
	})
}

func TestListNativeUsers(t *testing.T) {
	dataDir := t.TempDir()
	users, _ := usersAt(t, dataDir)
	cfg := AppCfg{DataDir: dataDir}

	createUser(t, users, "alice", "pw")
	if err := createNativeUser(cfg, "boss", "pw-boss-1", true); err != nil {
		t.Fatal(err)
	}

	lines, err := listNativeUsers(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 {
		t.Fatalf("want 2 users, got %d: %+v", len(lines), lines)
	}
	byLogin := map[string]userLine{}
	for _, l := range lines {
		byLogin[l.Login] = l
	}
	if got := byLogin["alice"]; got.Role != usersHandler.RoleUser || !got.Enabled {
		t.Errorf("alice = %+v, want role user, enabled", got)
	}
	if got := byLogin["boss"]; got.Role != usersHandler.RoleAdmin {
		t.Errorf("boss role = %q, want %q", got.Role, usersHandler.RoleAdmin)
	}
}

func TestSetUserRole(t *testing.T) {
	dataDir := t.TempDir()
	users, _ := usersAt(t, dataDir)
	cfg := AppCfg{DataDir: dataDir}

	createUser(t, users, "alice", "pw")
	if err := createNativeUser(cfg, "boss", "pw-boss-1", true); err != nil {
		t.Fatal(err)
	}

	t.Run("promotes a user to admin", func(t *testing.T) {
		if err := setUserRole(cfg, "alice", "admin"); err != nil {
			t.Fatal(err)
		}
		usr, err := users.GetUserByLogin("alice")
		if err != nil {
			t.Fatal(err)
		}
		assertAdminGroup(t, users, usr.ID)
	})

	t.Run("demotes an admin to user", func(t *testing.T) {
		if err := setUserRole(cfg, "alice", "user"); err != nil {
			t.Fatal(err)
		}
		usr, err := users.GetUserByLogin("alice")
		if err != nil {
			t.Fatal(err)
		}
		role, err := usersHandler.RoleOf(users, usr.ID)
		if err != nil {
			t.Fatal(err)
		}
		if role != usersHandler.RoleUser {
			t.Errorf("role = %q, want %q", role, usersHandler.RoleUser)
		}
	})

	t.Run("refuses to demote the last admin", func(t *testing.T) {
		// boss is now the only enabled admin.
		err := setUserRole(cfg, "boss", "user")
		if err == nil || !strings.Contains(err.Error(), "last admin") {
			t.Errorf("expected a last-admin refusal, got %v", err)
		}
	})

	t.Run("rejects an invalid role", func(t *testing.T) {
		if err := setUserRole(cfg, "alice", "superuser"); err == nil {
			t.Error("expected an invalid-role error")
		}
	})

	t.Run("fails for a missing user", func(t *testing.T) {
		err := setUserRole(cfg, "nobody", "admin")
		if err == nil || !strings.Contains(err.Error(), "not found") {
			t.Errorf("expected a not-found error, got %v", err)
		}
	})
}

// loadAuthCfg writes a minimal config file and loads it through getAppCfg, so
// every case below exercises the real validation path rather than a struct
// literal.
func loadAuthCfg(t *testing.T, yaml string) (AppCfg, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	return getAppCfg(path, true)
}

func TestAuthConfigValidation(t *testing.T) {
	load := loadAuthCfg

	t.Run("defaults to none with login admin and no password", func(t *testing.T) {
		cfg, err := load(t, "DataDir: ./data\n")
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Auth.Method != AuthMethodNone {
			t.Errorf("default method = %q, want %q", cfg.Auth.Method, AuthMethodNone)
		}
		if cfg.Auth.AdminBootstrap.User != "admin" || cfg.Auth.AdminBootstrap.Pw != "" {
			t.Errorf("default admin = %q:%q, want login admin with no password",
				cfg.Auth.AdminBootstrap.User, cfg.Auth.AdminBootstrap.Pw)
		}
	})

	t.Run("accepts native and normalizes case", func(t *testing.T) {
		cfg, err := load(t, "Auth:\n  Method: Native\n")
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Auth.Method != AuthMethodNative {
			t.Errorf("method = %q, want %q", cfg.Auth.Method, AuthMethodNative)
		}
	})

	t.Run("rejects unknown method", func(t *testing.T) {
		_, err := load(t, "Auth:\n  Method: ldap\n")
		if err == nil || !strings.Contains(err.Error(), "invalid auth method") {
			t.Errorf("expected invalid-method error, got %v", err)
		}
	})

	// The password is only needed to seed an empty store, which bootstrapAdmin
	// checks; a native config without one loads.
	t.Run("native loads without an admin password", func(t *testing.T) {
		cfg, err := load(t, "Auth:\n  Method: native\n  AdminBootstrap:\n    Pw: \" \"\n")
		if err != nil {
			t.Fatalf("native config without a password: %v", err)
		}
		if cfg.Auth.AdminBootstrap.Pw != "" {
			t.Errorf("blank Pw = %q, want it trimmed to empty", cfg.Auth.AdminBootstrap.Pw)
		}
	})

	t.Run("native requires an admin login", func(t *testing.T) {
		_, err := load(t, "Auth:\n  Method: native\n  AdminBootstrap:\n    User: \" \"\n")
		if err == nil || !strings.Contains(err.Error(), "AdminBootstrap.User") {
			t.Errorf("expected AdminBootstrap.User error, got %v", err)
		}
	})
}

func TestProxyHeaderConfigValidation(t *testing.T) {
	load := loadAuthCfg

	t.Run("accepts proxy-header with header defaults", func(t *testing.T) {
		cfg, err := load(t, "Auth:\n  Method: proxy-header\n")
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Auth.Method != AuthMethodProxyHeader {
			t.Errorf("method = %q, want %q", cfg.Auth.Method, AuthMethodProxyHeader)
		}
		ph := cfg.Auth.ProxyHeader
		if ph.UserHeader != "Remote-User" || ph.GroupsHeader != "Remote-Groups" || ph.AdminGroup != "aether-admin" {
			t.Errorf("proxy header defaults = %+v, want Remote-User/Remote-Groups/aether-admin", ph)
		}
	})

	t.Run("proxy-header does not require admin credentials", func(t *testing.T) {
		_, err := load(t, "Auth:\n  Method: proxy-header\n  AdminBootstrap:\n    User: \" \"\n    Pw: \" \"\n")
		if err != nil {
			t.Errorf("proxy-header with blank admin credentials: %v", err)
		}
	})

	t.Run("proxy-header accepts CIDRs and bare IPs", func(t *testing.T) {
		cfg, err := load(t, "Auth:\n  Method: proxy-header\n  ProxyHeader:\n    TrustedProxies:\n      - 10.0.0.0/8\n      - 192.168.1.5\n")
		if err != nil {
			t.Fatal(err)
		}
		prefixes, err := parseTrustedProxies(cfg.Auth.ProxyHeader.TrustedProxies)
		if err != nil {
			t.Fatal(err)
		}
		if len(prefixes) != 2 || prefixes[0].String() != "10.0.0.0/8" || prefixes[1].String() != "192.168.1.5/32" {
			t.Errorf("parsed prefixes = %v, want [10.0.0.0/8 192.168.1.5/32]", prefixes)
		}
	})

	t.Run("proxy-header rejects malformed trusted proxies", func(t *testing.T) {
		_, err := load(t, "Auth:\n  Method: proxy-header\n  ProxyHeader:\n    TrustedProxies:\n      - not-a-cidr\n")
		if err == nil || !strings.Contains(err.Error(), "invalid trusted proxy") {
			t.Errorf("expected trusted-proxy error, got %v", err)
		}
	})

	t.Run("proxy-header requires a user header", func(t *testing.T) {
		_, err := load(t, "Auth:\n  Method: proxy-header\n  ProxyHeader:\n    UserHeader: \" \"\n")
		if err == nil || !strings.Contains(err.Error(), "UserHeader") {
			t.Errorf("expected UserHeader error, got %v", err)
		}
	})
}
