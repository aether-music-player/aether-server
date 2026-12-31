package cmd

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestNewSessionService pins the session policy: 24h idle, 30 days absolute,
// and remember-me (renew) honoured.
func TestNewSessionService(t *testing.T) {
	sessions, err := newSessionService(openTestDB(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	near := func(got, want time.Time) bool { return got.Sub(want).Abs() < time.Minute }

	tests := []struct {
		name  string
		renew bool
	}{
		{name: "fixed window without remember-me", renew: false},
		{name: "rolling window with remember-me", renew: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Now()
			id, sess, err := sessions.Create("user-1", tc.renew)
			if err != nil {
				t.Fatal(err)
			}
			if sess.Renew != tc.renew {
				t.Errorf("Renew = %v, want %v", sess.Renew, tc.renew)
			}
			if !near(sess.IdleExpiresAt, now.Add(24*time.Hour)) {
				t.Errorf("idle deadline = %v, want about 24h from now", sess.IdleExpiresAt)
			}
			if !near(sess.AbsoluteExpiresAt, now.Add(30*24*time.Hour)) {
				t.Errorf("absolute deadline = %v, want about 30 days from now", sess.AbsoluteExpiresAt)
			}
			if _, ok, err := sessions.Access(id); err != nil || !ok {
				t.Fatalf("Access of a fresh session = ok %v, err %v; want ok", ok, err)
			}
		})
	}
}

// TestNewSessionManager checks the registry-flavour manager builds from the
// keys file and that the cookie it writes at login authenticates the next
// request, while an undecodable cookie (such as an old stateless one) counts
// as no session.
func TestNewSessionManager(t *testing.T) {
	sessions, err := newSessionService(openTestDB(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	m, err := newSessionManager(t.TempDir(), sessions, nil)
	if err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	if err := m.LoginUser(httptest.NewRequest(http.MethodPost, "/", nil), w, "user-1", true); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	for _, c := range w.Result().Cookies() {
		req.AddCookie(c)
	}
	data, err := m.GetSessData(req)
	if err != nil {
		t.Fatal(err)
	}
	if !data.IsAuthenticated || data.UserId != "user-1" || data.SessionID == "" {
		t.Fatalf("session data = %+v, want user-1 authenticated with a server-side session ID", data)
	}

	stale := httptest.NewRequest(http.MethodGet, "/", nil)
	stale.AddCookie(&http.Cookie{Name: "_aether_login", Value: "not-a-session-id"})
	if data, err := m.GetSessData(stale); err != nil || data.IsAuthenticated {
		t.Fatalf("undecodable cookie = %+v, err %v; want anonymous", data, err)
	}
}

func TestLoadSessionKeys(t *testing.T) {
	t.Run("generates and persists keys on first start", func(t *testing.T) {
		dir := t.TempDir()
		hash1, block1, err := loadSessionKeys(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(hash1) != sessionHashKeyLen || len(block1) != sessionBlockKeyLen {
			t.Fatalf("key lengths = %d/%d, want %d/%d", len(hash1), len(block1), sessionHashKeyLen, sessionBlockKeyLen)
		}

		// A second load (server restart) must return the same keys, or every
		// session cookie dies on restart.
		hash2, block2, err := loadSessionKeys(dir)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(hash1, hash2) || !bytes.Equal(block1, block2) {
			t.Error("keys changed across loads; sessions would not survive a restart")
		}
	})

	t.Run("rejects a truncated keys file instead of regenerating", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, sessionKeysFile), []byte("short"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := loadSessionKeys(dir); err == nil {
			t.Fatal("expected an error for a corrupt keys file")
		}
	})
}
