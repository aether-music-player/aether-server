package router

import (
	"net/http"
	"strings"

	"github.com/aether-music-player/aether-server/app/router/handlers/problems"
	"github.com/aether-music-player/aether-server/app/router/handlers/subsonic"
	"github.com/go-bumbu/http/problemjson"
)

// maxBodyBytes caps every request body but the upload routes'.
const maxBodyBytes = 1 << 20 // 1 MiB

// apiV0UploadPaths are the /api/v0 routes that take a file upload, POST only.
// They cap the body themselves at 12 MiB (metadata maxPictureRequestBytes).
var apiV0UploadPaths = []string{
	apiV0MountPrefix + "/metadata/pictures",
	apiV0MountPrefix + "/metadata/artist-image",
}

// restUploadEndpoints are the /rest endpoints that take a cover upload, each
// also under its .view name. They cap the body themselves at about 6 MB
// (subsonic maxCoverRequestBytes).
var restUploadEndpoints = []string{
	"createInternetRadioStation",
	"updateInternetRadioStation",
	"updateAlbum",
	"updateArtist",
	"updateGenre",
	"updatePlaylist",
}

// uploadRoutes is the one list of the routes that take a file upload, keyed
// "METHOD path". They skip the global body limit; any other route gets it, so
// a new upload route missing here fails closed.
var uploadRoutes = func() map[string]bool {
	routes := make(map[string]bool, len(apiV0UploadPaths)+2*len(restUploadEndpoints))
	for _, p := range apiV0UploadPaths {
		routes[http.MethodPost+" "+p] = true
	}
	for _, name := range restUploadEndpoints {
		routes[http.MethodPost+" /rest/"+name] = true
		routes[http.MethodPost+" /rest/"+name+".view"] = true
	}
	return routes
}()

// isUploadRoute reports whether r goes to a route in uploadRoutes.
func isUploadRoute(r *http.Request) bool {
	return uploadRoutes[r.Method+" "+r.URL.Path]
}

// limitBody caps every request body at maxBodyBytes, except on the upload
// routes. A declared length over the cap is refused before anything reads the
// body; a chunked body trips the cap while a handler reads it, and the handler
// maps the *http.MaxBytesError (problems.WriteBodyError). Like SecurityHeaders
// it wraps the whole router, so no route escapes it.
//
// /api/v0 and everything else answer 413 problem+json; /rest answers HTTP 200
// with the Subsonic error envelope, code 0, as clients expect of /rest.
func limitBody(pw *problemjson.Writer, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isUploadRoute(r) {
			next.ServeHTTP(w, r)
			return
		}
		if r.ContentLength > maxBodyBytes {
			if strings.HasPrefix(r.URL.Path, "/rest/") {
				subsonic.WriteBodyTooLarge(w)
				return
			}
			problems.WriteTooLarge(pw, w, r, maxBodyBytes)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		next.ServeHTTP(w, r)
	})
}
