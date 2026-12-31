package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/aether-music-player/aether-server/app/router/handlers/problems"
	tokensHandler "github.com/aether-music-player/aether-server/app/router/handlers/tokens"
	"github.com/go-bumbu/userauth/auth/cookieauth"
	"github.com/go-bumbu/userauth/service/pat"
)

// SessionRegistry ends a user's server-side sessions but one, for "log out
// other devices". *session.Service satisfies it.
type SessionRegistry interface {
	RevokeAllExcept(userID, keepID string) (int, error)
}

// LogoutOthersResponse is the 200 body of POST /auth/logout-others.
type LogoutOthersResponse struct {
	SessionsEnded int `json:"sessionsEnded"`
	TokensRevoked int `json:"tokensRevoked"`
}

// logoutOthersHandler signs the caller out of every other device: it ends
// every other server-side session of the caller and revokes the caller's SPA
// tokens but the one the optional {tokenId} body names, so this device keeps
// both its session and its /rest token (D3/D6). A missing, unknown or foreign
// id, or a client PAT's, matches no SPA token of the caller, so every SPA
// token goes. Client PATs are never touched: they are the user's third-party
// apps, not devices signed in with the password.
//
// Both steps run even when the first fails; either failing answers 500.
func (h *Handler) logoutOthersHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := cookieauth.CtxGetUserData(r)
		if err != nil || !data.IsAuthenticated {
			// The session guard should have caught this; belt and braces.
			h.Problems.Write(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		// RevokeAllExcept with an empty id ends every session, the caller's
		// too, so a session without a registry record must never reach it.
		if data.SessionID == "" || h.Registry == nil {
			h.logger().Error("auth: log out other devices without a server-side session", "user", data.UserId)
			h.Problems.Write(w, r, http.StatusInternalServerError, "internal", "no server-side session to keep")
			return
		}

		var in struct {
			TokenID string `json:"tokenId"`
		}
		if r.Body != nil {
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
				problems.WriteBodyError(h.Problems, w, r, err, "invalid JSON")
				return
			}
		}

		ended, serr := h.Registry.RevokeAllExcept(data.UserId, data.SessionID)
		revoked, terr := h.revokeOtherSPATokens(data.UserId, in.TokenID)
		if err := errors.Join(serr, terr); err != nil {
			h.logger().Error("auth: could not sign out every other device", "user", data.UserId, "error", err)
			h.Problems.Write(w, r, http.StatusInternalServerError, "internal", "could not sign out every other device")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(LogoutOthersResponse{SessionsEnded: ended, TokensRevoked: revoked})
	})
}

// revokeOtherSPATokens revokes every SPA token of userID except keepID and
// reports how many it revoked. It tries them all; a token already gone (swept
// by a concurrent mint) is not a failure.
func (h *Handler) revokeOtherSPATokens(userID, keepID string) (int, error) {
	if h.Tokens == nil {
		return 0, errors.New("no token service")
	}
	recs, err := h.Tokens.List(userID)
	if err != nil {
		return 0, fmt.Errorf("list tokens: %w", err)
	}
	revoked := 0
	var errs []error
	for _, rec := range recs {
		if !tokensHandler.IsSPA(rec) || rec.TokenID == keepID {
			continue
		}
		if err := h.Tokens.Revoke(userID, rec.TokenID); err != nil {
			if !errors.Is(err, pat.ErrTokenNotFound) {
				errs = append(errs, fmt.Errorf("revoke token %s: %w", rec.TokenID, err))
			}
			continue
		}
		revoked++
	}
	return revoked, errors.Join(errs...)
}
