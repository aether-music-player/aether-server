package cmd

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Both servers bound how long a client may take to send a request and how long
// an idle keep-alive connection stays open, and set no WriteTimeout: that one
// would cut every stream longer than it.
func TestNewHTTPServerTimeouts(t *testing.T) {
	srv := newHTTPServer("127.0.0.1:0", http.NotFoundHandler())
	if srv.ReadHeaderTimeout != 5*time.Second {
		t.Errorf("ReadHeaderTimeout = %v, want 5s", srv.ReadHeaderTimeout)
	}
	if srv.ReadTimeout != 2*time.Minute {
		t.Errorf("ReadTimeout = %v, want 2m", srv.ReadTimeout)
	}
	if srv.IdleTimeout != 2*time.Minute {
		t.Errorf("IdleTimeout = %v, want 2m", srv.IdleTimeout)
	}
	if srv.WriteTimeout != 0 {
		t.Errorf("WriteTimeout = %v, want none", srv.WriteTimeout)
	}
}

// ReadTimeout bounds reading the request, not the response: a stream that
// lasts many times longer than it arrives whole, with its request context
// still live. net/http lifts the read deadline once the request body is read,
// so the stream handlers need nothing of their own.
func TestStreamOutlivesReadTimeout(t *testing.T) {
	const (
		readTimeout = 100 * time.Millisecond
		chunks      = 8
		gap         = 50 * time.Millisecond // 8 × 50ms = 4 × readTimeout
	)
	ctxErr := make(chan error, 1)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for range chunks {
			_, _ = io.WriteString(w, "chunk\n")
			_ = http.NewResponseController(w).Flush()
			time.Sleep(gap)
		}
		ctxErr <- r.Context().Err()
	})
	ts := httptest.NewUnstartedServer(handler)
	ts.Config = newHTTPServer("", handler)
	ts.Config.ReadTimeout = readTimeout
	ts.Start()
	defer ts.Close()

	resp, err := http.Get(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading the stream: %v", err)
	}
	if got := strings.Count(string(body), "chunk\n"); got != chunks {
		t.Fatalf("got %d chunks, want %d", got, chunks)
	}
	if err := <-ctxErr; err != nil {
		t.Fatalf("request context ended mid-stream: %v", err)
	}
}
