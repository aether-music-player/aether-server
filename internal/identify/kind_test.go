package identify

import (
	"errors"
	"fmt"
	"testing"

	"github.com/go-bumbu/http/outbound"
)

// Classification is by error type, never by text: a plain error that merely
// mentions acoustid is still a fingerprint failure.
func TestFailureKind(t *testing.T) {
	upstream := fmt.Errorf("acoustid: %w",
		outbound.WrapError("AcoustID", outbound.KindRateLimited, 429, errors.New("boom")))
	for _, tc := range []struct {
		name string
		err  error
		want Kind
		text string
	}{
		{"upstream", upstream, KindLookup, ReasonLookupFailed},
		{"plain", errors.New("fingerprint: exec /usr/bin/fpcalc: exit 1"), KindFingerprint, ReasonNotFingerprinted},
		{"text lookalike", errors.New("acoustid: lookup failed"), KindFingerprint, ReasonNotFingerprinted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := FailureKind(tc.err)
			if k != tc.want {
				t.Fatalf("kind = %q, want %q", k, tc.want)
			}
			if got := Reason(k); got != tc.text {
				t.Fatalf("reason = %q, want %q", got, tc.text)
			}
		})
	}
}
