package problems

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-bumbu/http/problemjson"
)

func TestNewDevWritesAetherTitleAndType(t *testing.T) {
	w := New(false)
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v0/auth/tokens", nil)

	w.Write(rr, req, http.StatusConflict, "too_many_tokens", "limit reached")

	if ct := rr.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type = %q", ct)
	}
	var got problemjson.Details
	if err := json.NewDecoder(rr.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Type != "https://aether.local/probs/too_many_tokens" {
		t.Errorf("type = %q", got.Type)
	}
	if got.Title != "Too many tokens" {
		t.Errorf("title = %q", got.Title)
	}
	if got.Detail != "limit reached" {
		t.Errorf("detail = %q, want passthrough in dev mode", got.Detail)
	}
}

func TestNewMaskedStripsDetailKeepsReference(t *testing.T) {
	w := New(true)
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v0/auth/tokens", nil)
	req.Header.Set("Request-Id", "req-123")

	w.Write(rr, req, http.StatusConflict, "too_many_tokens", "limit reached")

	var got problemjson.Details
	if err := json.NewDecoder(rr.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Detail != "" {
		t.Errorf("detail = %q, want empty when masked", got.Detail)
	}
	if got.Status != http.StatusConflict {
		t.Errorf("status = %d", got.Status)
	}
	if got.Reference != "req-123" {
		t.Errorf("reference = %q, want request id preserved when masked", got.Reference)
	}
}

// WriteBodyError answers a body that hit an http.MaxBytesReader limit with 413
// payload_too_large, wrapped or not, and any other read or decode failure with
// 400 validation_error.
func TestWriteBodyError(t *testing.T) {
	tooBig := &http.MaxBytesError{Limit: 1 << 20}
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantSlug   string
		wantDetail string
	}{
		{"over the limit", tooBig, http.StatusRequestEntityTooLarge, "payload_too_large", "request body is larger than 1048576 bytes"},
		{"wrapped", fmt.Errorf("multipart: %w", tooBig), http.StatusRequestEntityTooLarge, "payload_too_large", "request body is larger than 1048576 bytes"},
		{"malformed", errors.New("unexpected EOF"), http.StatusBadRequest, "validation_error", "invalid JSON: unexpected EOF"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/v0/users", nil)

			WriteBodyError(New(false), rr, req, tc.err, "invalid JSON")

			if rr.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rr.Code, tc.wantStatus)
			}
			var got problemjson.Details
			if err := json.NewDecoder(rr.Body).Decode(&got); err != nil {
				t.Fatal(err)
			}
			if got.Type != "https://aether.local/probs/"+tc.wantSlug {
				t.Errorf("type = %q, want slug %q", got.Type, tc.wantSlug)
			}
			if got.Detail != tc.wantDetail {
				t.Errorf("detail = %q, want %q", got.Detail, tc.wantDetail)
			}
		})
	}
}

func TestWriteTooLargeHasTitle(t *testing.T) {
	rr := httptest.NewRecorder()
	WriteTooLarge(New(false), rr, httptest.NewRequest(http.MethodPost, "/api/v0/auth/logout", nil), 1<<20)
	var got problemjson.Details
	if err := json.NewDecoder(rr.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if rr.Code != http.StatusRequestEntityTooLarge || got.Title != "Payload too large" {
		t.Errorf("status = %d, title = %q", rr.Code, got.Title)
	}
}

func TestWriteUnsupportedMediaTypeHasTitle(t *testing.T) {
	rr := httptest.NewRecorder()
	WriteUnsupportedMediaType(New(false), rr, httptest.NewRequest(http.MethodPost, "/api/v0/users", nil), "application/json")
	var got problemjson.Details
	if err := json.NewDecoder(rr.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if rr.Code != http.StatusUnsupportedMediaType || got.Title != "Unsupported media type" ||
		got.Detail != "request body must be application/json" {
		t.Errorf("status = %d, title = %q, detail = %q", rr.Code, got.Title, got.Detail)
	}
}
