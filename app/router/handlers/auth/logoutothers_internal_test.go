package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aether-music-player/aether-server/app/router/handlers/problems"
	"github.com/go-bumbu/userauth/auth/cookieauth"
)

// countingRegistry records every RevokeAllExcept call.
type countingRegistry struct{ calls int }

func (c *countingRegistry) RevokeAllExcept(string, string) (int, error) {
	c.calls++
	return 0, nil
}

// RevokeAllExcept with an empty keep id ends every session, the caller's too
// (R6), so a session without a registry record must be refused before the
// registry is ever called, whatever the body.
func TestLogoutOthersRefusesASessionWithoutARecord(t *testing.T) {
	reg := &countingRegistry{}
	h := &Handler{Registry: reg, Problems: problems.New(false)}

	req := httptest.NewRequest(http.MethodPost, "/api/v0/auth/logout-others", nil)
	cookieauth.CtxSetUserData(req, cookieauth.SessionData{
		UserData: cookieauth.UserData{UserId: "u1", IsAuthenticated: true}, // no SessionID
	})
	w := httptest.NewRecorder()
	h.logoutOthersHandler().ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", w.Code)
	}
	if reg.calls != 0 {
		t.Errorf("RevokeAllExcept called %d times, want never", reg.calls)
	}
}
