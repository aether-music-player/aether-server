package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// logoutOthersResult is the 200 body of POST /auth/logout-others.
type logoutOthersResult struct {
	SessionsEnded int `json:"sessionsEnded"`
	TokensRevoked int `json:"tokensRevoked"`
}

// doLogoutOthers posts body (raw JSON, "" for none) to /auth/logout-others
// with attach's cookie.
func doLogoutOthers(t *testing.T, h *MainAppHandler, attach func(*http.Request), body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v0/auth/logout-others", strings.NewReader(body))
	if attach != nil {
		attach(req)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func decodeLogoutOthers(t *testing.T, w *httptest.ResponseRecorder) logoutOthersResult {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("logout-others = %d, want 200: %s", w.Code, w.Body.String())
	}
	var res logoutOthersResult
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("logout-others body %q: %v", w.Body.String(), err)
	}
	return res
}

// bobOnTwoDevices logs bob in as devices A and B, each minting its SPA token,
// and gives bob a client app password. It returns A's and B's cookies, their
// SPA tokens, and the app password's salted /rest query.
func bobOnTwoDevices(t *testing.T, h *MainAppHandler) (a, b func(*http.Request), spaA, spaB mintResponse, client string) {
	t.Helper()
	_, a = doLogin(t, h, "bob", "secret")
	_, b = doLogin(t, h, "bob", "secret")
	spaA = doMintDevice(t, h, a, "device-a", "Device A")
	spaB = doMintDevice(t, h, b, "device-b", "Device B")
	user, pw := mintUserToken(t, h, a, "phone app")
	salt := "a1b2c3"
	client = "u=" + user + "&t=" + saltedToken(pw, salt) + "&s=" + salt
	return a, b, spaA, spaB, client
}

// Log out other devices ends every other session of the caller and their SPA
// tokens, and keeps the caller's own session, the SPA token it names, and the
// user's client app passwords (D3/D6).
func TestLogoutOthersKeepsTheCurrentDevice(t *testing.T) {
	h, _ := newNativeAuthRouter(t)
	a, b, spaA, spaB, client := bobOnTwoDevices(t, h)

	res := decodeLogoutOthers(t, doLogoutOthers(t, h, a, `{"tokenId":"`+spaA.TokenID+`"}`))
	if res.SessionsEnded != 1 || res.TokensRevoked != 1 {
		t.Errorf("logout-others = %+v, want 1 session ended and 1 token revoked", res)
	}

	if code := statusWith(t, h, a, http.MethodGet, "/api/v0/auth/tokens", ""); code != http.StatusOK {
		t.Errorf("the caller's own session afterwards = %d, want 200", code)
	}
	if code := statusWith(t, h, b, http.MethodGet, "/api/v0/auth/tokens", ""); code != http.StatusUnauthorized {
		t.Errorf("the other device's session afterwards = %d, want 401", code)
	}
	if code := subsonicCode(t, h, "apiKey="+spaA.Token); code != 0 {
		t.Errorf("the caller's SPA token afterwards: code %d, want ok", code)
	}
	if code := subsonicCode(t, h, "apiKey="+spaB.Token); code != 44 {
		t.Errorf("the other device's SPA token afterwards: code %d, want 44", code)
	}
	if code := subsonicCode(t, h, client); code != 0 {
		t.Errorf("the client app password afterwards: code %d, want ok", code)
	}
}

// Without a kept token of the caller's own (no body, an empty one, an unknown
// id, another user's id, a client PAT's id), every SPA token of the caller is
// revoked; the caller's session still survives, and so do client PATs and
// other users' tokens (D6).
func TestLogoutOthersWithoutAKeptTokenRevokesEverySPAToken(t *testing.T) {
	tests := []struct {
		name string
		// body builds the request body from alice's SPA token id and bob's
		// client PAT id.
		body func(aliceSPA, bobClient string) string
	}{
		{name: "no body", body: func(string, string) string { return "" }},
		{name: "empty object", body: func(string, string) string { return `{}` }},
		{name: "unknown id", body: func(string, string) string { return `{"tokenId":"no-such-token"}` }},
		{name: "another user's token", body: func(alice, _ string) string { return `{"tokenId":"` + alice + `"}` }},
		{name: "a client PAT", body: func(_, client string) string { return `{"tokenId":"` + client + `"}` }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := newNativeAuthRouter(t)
			a, _, spaA, spaB, client := bobOnTwoDevices(t, h)
			clientID := strings.TrimPrefix(strings.SplitN(client, "&", 2)[0], "u=")
			_, alice := doLogin(t, h, "alice", "secret")
			aliceSPA := doMintDevice(t, h, alice, "alice-laptop", "Laptop")

			res := decodeLogoutOthers(t, doLogoutOthers(t, h, a, tc.body(aliceSPA.TokenID, clientID)))
			if res.SessionsEnded != 1 || res.TokensRevoked != 2 {
				t.Errorf("logout-others = %+v, want 1 session ended and 2 tokens revoked", res)
			}

			for name, tok := range map[string]string{"A": spaA.Token, "B": spaB.Token} {
				if code := subsonicCode(t, h, "apiKey="+tok); code != 44 {
					t.Errorf("bob's SPA token %s afterwards: code %d, want 44", name, code)
				}
			}
			if code := statusWith(t, h, a, http.MethodGet, "/api/v0/auth/tokens", ""); code != http.StatusOK {
				t.Errorf("the caller's own session afterwards = %d, want 200", code)
			}
			if code := subsonicCode(t, h, client); code != 0 {
				t.Errorf("bob's client app password afterwards: code %d, want ok", code)
			}
			if code := subsonicCode(t, h, "apiKey="+aliceSPA.Token); code != 0 {
				t.Errorf("alice's SPA token afterwards: code %d, want ok", code)
			}
			if code := statusWith(t, h, alice, http.MethodGet, "/api/v0/users", ""); code != http.StatusOK {
				t.Errorf("alice's session afterwards = %d, want 200", code)
			}
		})
	}
}

// The endpoint is session tier: no session is 401. A disabled user is 401 too,
// not the guard's 403, because the disable already ended their sessions; the
// guard's Enabled check stays as belt and braces (TestSessionGuardBlocksDisabledUser).
// A body that is not JSON is refused before anything is revoked.
func TestLogoutOthersRefusals(t *testing.T) {
	h, _ := newNativeAuthRouter(t)
	a, b, _, _, _ := bobOnTwoDevices(t, h)

	if w := doLogoutOthers(t, h, nil, ""); w.Code != http.StatusUnauthorized {
		t.Errorf("without a session = %d, want 401", w.Code)
	}
	if w := doLogoutOthers(t, h, a, "{not json"); w.Code != http.StatusBadRequest {
		t.Errorf("a body that is not JSON = %d, want 400", w.Code)
	}
	if code := statusWith(t, h, b, http.MethodGet, "/api/v0/auth/tokens", ""); code != http.StatusOK {
		t.Errorf("the other session after a refused request = %d, want 200", code)
	}

	bob, err := h.users.GetUserByLogin("bob")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.users.SetEnabled(bob.ID, false); err != nil {
		t.Fatal(err)
	}
	if w := doLogoutOthers(t, h, a, ""); w.Code != http.StatusUnauthorized {
		t.Errorf("a disabled user = %d, want 401 (the disable ended the session)", w.Code)
	}
}
