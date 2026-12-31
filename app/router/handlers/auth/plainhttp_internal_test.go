package auth

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-bumbu/userauth/auth/cookieauth"
	"github.com/go-bumbu/userauth/service/session"
	sessionmem "github.com/go-bumbu/userauth/service/session/store/memory"
)

// newRegistryManager is the registry flavour production runs, over an
// in-memory session store: it always writes a Secure cookie, which is what
// plainHTTPSessions has to undo on plain HTTP.
func newRegistryManager(t *testing.T) *cookieauth.Manager {
	t.Helper()
	reg, err := session.NewService(sessionmem.New(), session.Opts{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := cookieauth.New(cookieauth.Cfg{
		Registry:   reg,
		HashKey:    make([]byte, 64),
		CookieName: SessionCookieName,
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// setCookies parses every Set-Cookie value the recorder holds, by name.
func setCookies(t *testing.T, w *httptest.ResponseRecorder) map[string]*http.Cookie {
	t.Helper()
	out := map[string]*http.Cookie{}
	for _, v := range w.Header().Values("Set-Cookie") {
		c, err := http.ParseSetCookie(v)
		if err != nil {
			t.Fatalf("unparsable Set-Cookie %q: %v", v, err)
		}
		out[c.Name] = c
	}
	return out
}

func TestPlainHTTPSessionsSecure(t *testing.T) {
	const other = "other_cookie"
	tests := []struct {
		name string
		tls  bool
		// logout runs LogoutUser after a login on the same session, so the
		// deletion cookie is the one checked.
		logout     bool
		wantSecure bool
	}{
		{name: "plain HTTP login drops Secure", wantSecure: false},
		{name: "TLS login keeps Secure", tls: true, wantSecure: true},
		{name: "plain HTTP logout drops Secure from the deletion cookie", logout: true, wantSecure: false},
		{name: "TLS logout keeps Secure on the deletion cookie", tls: true, logout: true, wantSecure: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := plainHTTPSessions{inner: newRegistryManager(t)}
			newReq := func() *http.Request {
				r := httptest.NewRequest(http.MethodPost, "/api/v0/auth/login", nil)
				if tc.tls {
					r.TLS = &tls.ConnectionState{}
				}
				return r
			}

			w := httptest.NewRecorder()
			// A cookie set by someone else before the session write must
			// come out exactly as it went in.
			w.Header().Add("Set-Cookie", other+"=1; Path=/; Secure")
			if err := s.LoginUser(newReq(), w, "user-1", false); err != nil {
				t.Fatal(err)
			}
			if tc.logout {
				r := newReq()
				for _, c := range w.Result().Cookies() {
					r.AddCookie(c)
				}
				w = httptest.NewRecorder()
				w.Header().Add("Set-Cookie", other+"=1; Path=/; Secure")
				if err := s.LogoutUser(r, w); err != nil {
					t.Fatal(err)
				}
			}

			got := setCookies(t, w)
			sess, ok := got[SessionCookieName]
			if !ok {
				t.Fatalf("no %s cookie written; Set-Cookie = %v", SessionCookieName, w.Header().Values("Set-Cookie"))
			}
			if sess.Secure != tc.wantSecure {
				t.Errorf("session cookie Secure = %v, want %v", sess.Secure, tc.wantSecure)
			}
			if !sess.HttpOnly || sess.SameSite != http.SameSiteLaxMode || sess.Path != "/" {
				t.Errorf("session cookie lost an attribute: %+v", sess)
			}
			if tc.logout && sess.MaxAge >= 0 {
				t.Errorf("logout cookie MaxAge = %d, want a deletion cookie", sess.MaxAge)
			}
			if c, ok := got[other]; !ok || !c.Secure {
				t.Errorf("unrelated cookie changed: %+v", c)
			}
		})
	}
}
