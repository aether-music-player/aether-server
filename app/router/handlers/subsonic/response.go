package subsonic

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/aether-music-player/aether-server/app/metainfo"
)

const (
	apiVersion = "1.16.1"
	serverType = "Aether"
)

type errorBody struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func writeResponse(w http.ResponseWriter, data map[string]any) {
	resp := map[string]any{
		"status":        "ok",
		"version":       apiVersion,
		"type":          serverType,
		"serverVersion": metainfo.Version,
		"openSubsonic":  true,
	}
	for k, v := range data {
		resp[k] = v
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"subsonic-response": resp})
}

func writeError(w http.ResponseWriter, code int, message string) {
	resp := map[string]any{
		"status":        "failed",
		"version":       apiVersion,
		"type":          serverType,
		"serverVersion": metainfo.Version,
		"openSubsonic":  true,
		"error":         errorBody{Code: code, Message: message},
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"subsonic-response": resp})
}

// bodyTooLargeMessage is the error message for a request body over a limit.
const bodyTooLargeMessage = "request body too large"

// WriteBodyTooLarge answers a request body over a limit the Subsonic way: HTTP
// 200 with a failed envelope, error code 0. Clients treat any other status as a
// transport failure. The router calls it for its global body limit.
func WriteBodyTooLarge(w http.ResponseWriter) {
	writeError(w, 0, bodyTooLargeMessage)
}

// WriteHostNotAllowed answers a request whose Host header the server does not
// answer to (auth none's Host check) the Subsonic way: HTTP 200 with a failed
// envelope, error code 0.
func WriteHostNotAllowed(w http.ResponseWriter) {
	writeError(w, 0, "host not allowed")
}

// parseCoverForm parses a multipart cover upload, capped at
// maxCoverRequestBytes, and answers error code 0 when it cannot: "request body
// too large" over the cap, "invalid multipart body" otherwise. It reports
// whether the handler may go on.
func parseCoverForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxCoverRequestBytes)
	err := r.ParseMultipartForm(coverMultipartMemory) //nolint:gosec // G120: body is bounded by http.MaxBytesReader on the previous line
	if err == nil {
		return true
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		WriteBodyTooLarge(w)
		return false
	}
	writeError(w, 0, "invalid multipart body")
	return false
}
