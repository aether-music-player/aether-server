package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	authHandler "github.com/aether-music-player/aether-server/app/router/handlers/auth"
)

// statusWith sends one request with attach's cookies and returns the status.
func statusWith(t *testing.T, h *MainAppHandler, attach func(*http.Request), method, path, body string) int {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	attach(req)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w.Code
}

// assertCannotMint checks that attach's cookie no longer authenticates: the
// session-tier mint answers 401, so the cookie cannot be turned into a /rest
// token any more.
func assertCannotMint(t *testing.T, h *MainAppHandler, attach func(*http.Request), who string) {
	t.Helper()
	code := statusWith(t, h, attach, http.MethodPost, "/api/v0/auth/token", `{"deviceId":"stolen-copy"}`)
	if code != http.StatusUnauthorized {
		t.Errorf("%s: mint with the old cookie = %d, want 401", who, code)
	}
}

// Logout destroys the session server-side, so a copy of the cookie taken
// before the logout is dead too, not just the browser's own copy.
func TestLogoutEndsTheSessionServerSide(t *testing.T) {
	h, _ := newNativeAuthRouter(t)
	_, attach := doLogin(t, h, "alice", "secret")
	if code := statusWith(t, h, attach, http.MethodGet, "/api/v0/users", ""); code != http.StatusOK {
		t.Fatalf("admin session before logout = %d, want 200", code)
	}

	if code := statusWith(t, h, attach, http.MethodPost, "/api/v0/auth/logout", ""); code != http.StatusOK {
		t.Fatalf("logout = %d, want 200", code)
	}

	if code := statusWith(t, h, attach, http.MethodGet, "/api/v0/users", ""); code != http.StatusUnauthorized {
		t.Errorf("old cookie on an admin route after logout = %d, want 401", code)
	}
	assertCannotMint(t, h, attach, "alice after logout")
}

// A password change ends every session of the user: the other device's
// cookie and the caller's own.
func TestPasswordChangeEndsEverySession(t *testing.T) {
	h, _ := newNativeAuthRouter(t)
	_, deviceA := doLogin(t, h, "bob", "secret")
	_, deviceB := doLogin(t, h, "bob", "secret")
	doMintDevice(t, h, deviceB, "device-b", "Device B") // B is live before the change

	if w := doChangePassword(t, h, deviceA, "secret", "brand-new-pw"); w.Code != http.StatusNoContent {
		t.Fatalf("change password = %d, want 204: %s", w.Code, w.Body.String())
	}

	assertCannotMint(t, h, deviceB, "the other device")
	assertCannotMint(t, h, deviceA, "the device that changed the password")
}

// An admin setting another user's password ends that user's sessions.
func TestAdminPasswordResetEndsTheUsersSessions(t *testing.T) {
	h, _ := newNativeAuthRouter(t)
	_, bob := doLogin(t, h, "bob", "secret")
	_, alice := doLogin(t, h, "alice", "secret")
	bobUser, err := h.users.GetUserByLogin("bob")
	if err != nil {
		t.Fatal(err)
	}
	doMintDevice(t, h, bob, "bobs-phone", "Phone") // bob is live before the reset

	code := statusWith(t, h, alice, http.MethodPut, "/api/v0/users/"+bobUser.ID, `{"password":"long-enough-pw"}`)
	if code != http.StatusOK {
		t.Fatalf("admin password reset = %d, want 200", code)
	}

	assertCannotMint(t, h, bob, "bob after an admin reset")
	if code := statusWith(t, h, alice, http.MethodGet, "/api/v0/users", ""); code != http.StatusOK {
		t.Errorf("the admin's own session after resetting bob = %d, want 200", code)
	}
}

// A password change, the user's own or an admin's reset, removes every PAT of
// the user (D2/D5): the SPA token and the client app password a stolen cookie
// could have minted stop working on /rest, and the user's token list is empty.
func TestPasswordChangeRemovesEveryPAT(t *testing.T) {
	tests := []struct {
		name string
		// change sets bob's password to "brand-new-pw" through the route
		// under test.
		change func(t *testing.T, h *MainAppHandler, bob func(*http.Request))
	}{
		{
			name: "self change",
			change: func(t *testing.T, h *MainAppHandler, bob func(*http.Request)) {
				if w := doChangePassword(t, h, bob, "secret", "brand-new-pw"); w.Code != http.StatusNoContent {
					t.Fatalf("change password = %d, want 204: %s", w.Code, w.Body.String())
				}
			},
		},
		{
			name: "admin reset",
			change: func(t *testing.T, h *MainAppHandler, _ func(*http.Request)) {
				_, alice := doLogin(t, h, "alice", "secret")
				bobUser, err := h.users.GetUserByLogin("bob")
				if err != nil {
					t.Fatal(err)
				}
				code := statusWith(t, h, alice, http.MethodPut, "/api/v0/users/"+bobUser.ID, `{"password":"brand-new-pw"}`)
				if code != http.StatusOK {
					t.Fatalf("admin password reset = %d, want 200", code)
				}
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := newNativeAuthRouter(t)
			_, bob := doLogin(t, h, "bob", "secret")
			spa := doMintDevice(t, h, bob, "bobs-browser", "Browser")
			user, pw := mintUserToken(t, h, bob, "phone")
			salt := "c19b2d"
			salted := "u=" + user + "&t=" + saltedToken(pw, salt) + "&s=" + salt
			if code := subsonicCode(t, h, "apiKey="+spa.Token); code != 0 {
				t.Fatalf("SPA token before the change: code %d, want ok", code)
			}
			if code := subsonicCode(t, h, salted); code != 0 {
				t.Fatalf("app password before the change: code %d, want ok", code)
			}

			tc.change(t, h, bob)

			if code := subsonicCode(t, h, "apiKey="+spa.Token); code != 44 {
				t.Errorf("SPA token after the change: code %d, want 44", code)
			}
			if code := subsonicCode(t, h, salted); code != 40 {
				t.Errorf("app password after the change: code %d, want 40", code)
			}
			_, fresh := doLogin(t, h, "bob", "brand-new-pw")
			if toks := listTokenDTOs(t, h, fresh); len(toks) != 0 {
				t.Errorf("bob's tokens after the change: %+v, want none", toks)
			}
		})
	}
}

// The registry writes a Secure cookie; over plain HTTP the login answer must
// carry it without Secure, or a LAN browser drops it and login never sticks.
func TestLoginCookieIsNotSecureOverPlainHTTP(t *testing.T) {
	h, _ := newNativeAuthRouter(t)
	w, _ := doLogin(t, h, "bob", "secret")
	if w.Code != http.StatusOK {
		t.Fatalf("login = %d, want 200", w.Code)
	}
	for _, c := range w.Result().Cookies() {
		if c.Name != authHandler.SessionCookieName {
			continue
		}
		if c.Secure {
			t.Errorf("session cookie is Secure over plain HTTP: %s", c.String())
		}
		return
	}
	t.Fatalf("login set no %s cookie", authHandler.SessionCookieName)
}
