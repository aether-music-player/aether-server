package router

import "net/http"

// contentSecurityPolicy is the policy every response carries unless its handler
// sets a stricter one (the metadata editor's pictures do). It fits the SPA:
//   - script-src 'self': the built bundle only, no inline script, no eval.
//   - style-src 'unsafe-inline': PrimeVue injects its theme as <style> tags;
//     a nonce would need index.html templating.
//   - img-src / media-src http: https:: radio favicons, image-search thumbs
//     and radio streams come straight from third-party hosts.
//   - frame-ancestors 'none': nobody may frame the SPA (clickjacking of admin
//     actions).
//
// The desktop player loads the same SPA from a tauri:// origin and sets its own
// CSP in tauri.conf.json; this header never reaches that document.
const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob: http: https:; media-src 'self' blob: http: https:; connect-src 'self'; " +
	"object-src 'none'; base-uri 'self'; frame-ancestors 'none'"

// SecurityHeaders sets the security headers on every response. It wraps the
// whole router rather than going through mux's Use, which runs only on matched
// routes and so would miss mux's own 404/405 answers. The headers are set before
// next runs, so a handler that sets its own value replaces them. app/cmd wraps
// the observability server in it too.
//
// Referrer-Policy is strict-origin-when-cross-origin, not no-referrer: with
// no-referrer browsers send Origin: null on the SPA's same-origin POSTs, which
// the cross-origin check refuses. Third-party <img> tags in the SPA carry
// referrerpolicy="no-referrer" themselves.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}
