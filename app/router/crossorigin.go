package router

import (
	"fmt"
	"net/http"

	"github.com/go-bumbu/http/problemjson"
)

// trustedAppOrigins are the desktop player's webview origins. Its
// tauri-plugin-http transport may send the webview's origin or no Origin at
// all; a request without Origin passes the check anyway, and these three are
// the origins Tauri 2 gives its webview (tauri:// on macOS and Linux,
// http(s)://tauri.localhost on Windows).
var trustedAppOrigins = []string{
	"tauri://localhost",
	"http://tauri.localhost",
	"https://tauri.localhost",
}

// newCrossOrigin builds the cross-origin check every /api/v0 request passes
// first, in every auth mode, login and logout included: an unsafe request a
// browser marks cross-site or same-site (Sec-Fetch-Site), or whose Origin is
// neither the server's host nor a trusted app origin, is refused with a 403
// problem. Safe methods and requests without Origin or Sec-Fetch-Site (curl,
// the desktop player's Rust side) pass.
func newCrossOrigin(pw *problemjson.Writer) (*http.CrossOriginProtection, error) {
	co := http.NewCrossOriginProtection()
	for _, origin := range trustedAppOrigins {
		if err := co.AddTrustedOrigin(origin); err != nil {
			return nil, fmt.Errorf("trusted origin %q: %w", origin, err)
		}
	}
	co.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pw.Write(w, r, http.StatusForbidden, "forbidden", "cross-origin request refused")
	}))
	return co, nil
}
