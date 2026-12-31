package router

import (
	"io"
	"net/http"
	"net/http/httptest"
)

// jsonRequest builds a test request carrying a JSON body, labelled
// application/json the way /api/v0 requires of every body.
func jsonRequest(method, target string, body io.Reader) *http.Request {
	r := httptest.NewRequest(method, target, body)
	r.Header.Set("Content-Type", "application/json")
	return r
}
