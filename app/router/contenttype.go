package router

import (
	"mime"
	"net/http"

	"github.com/aether-music-player/aether-server/app/router/handlers/problems"
	"github.com/go-bumbu/http/problemjson"
	"github.com/gorilla/mux"
)

// requireBodyType refuses an /api/v0 request body that is not
// application/json, or multipart/form-data on the upload routes (uploadRoutes),
// with a 415 problem. A text/plain or form body needs no CORS preflight, so
// accepting one would let any page post JSON-shaped data cross-site. A request
// without a body passes; ContentLength -1 (chunked) counts as a body.
func requireBodyType(pw *problemjson.Writer) mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ContentLength == 0 {
				next.ServeHTTP(w, r)
				return
			}
			want := "application/json"
			if isUploadRoute(r) {
				want = "multipart/form-data"
			}
			mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || mt != want {
				problems.WriteUnsupportedMediaType(pw, w, r, want)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
