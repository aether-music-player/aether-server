package auth

import (
	"net/http"

	"github.com/go-bumbu/userauth/auth/cookieauth"
)

// SessionCookieName is the name of aether's session cookie.
const SessionCookieName = "_aether_login"

// plainHTTPSessions wraps the session manager at the two places it writes the
// session cookie (login and logout) and drops the Secure attribute from that
// cookie when the request did not arrive over TLS.
//
// The registry flavour of userauth always marks the cookie Secure. Aether is
// commonly served plain-HTTP on a LAN, where a browser drops a Secure cookie
// and login silently never sticks. Behind a TLS-terminating proxy r.TLS is nil
// too, so the cookie is not Secure there either, as before the registry; a
// direct TLS listener keeps it. Neither write calls WriteHeader, so the header
// can still be rewritten after the inner call returns. Meant to move upstream
// as a userauth Cfg option.
type plainHTTPSessions struct {
	inner *cookieauth.Manager
}

// LoginUser starts the session, then fixes up its cookie for plain HTTP.
func (s plainHTTPSessions) LoginUser(r *http.Request, w http.ResponseWriter, userID string, renew bool) error {
	err := s.inner.LoginUser(r, w, userID, renew)
	dropSecureOnPlainHTTP(w, r)
	return err
}

// LogoutUser ends the session, then fixes up the deletion cookie for plain HTTP.
// The inner call writes that cookie even when it returns an error.
func (s plainHTTPSessions) LogoutUser(r *http.Request, w http.ResponseWriter) error {
	err := s.inner.LogoutUser(r, w)
	dropSecureOnPlainHTTP(w, r)
	return err
}

// dropSecureOnPlainHTTP rewrites every Set-Cookie of the session cookie
// without Secure when r did not arrive over TLS. Other cookies, and values
// that do not parse, are left as they are.
func dropSecureOnPlainHTTP(w http.ResponseWriter, r *http.Request) {
	if r.TLS != nil {
		return
	}
	values := w.Header()["Set-Cookie"]
	for i, v := range values {
		c, err := http.ParseSetCookie(v)
		if err != nil || c.Name != SessionCookieName || !c.Secure {
			continue
		}
		c.Secure = false
		values[i] = c.String()
	}
}
