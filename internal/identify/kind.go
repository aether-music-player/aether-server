package identify

import (
	"errors"

	"github.com/go-bumbu/http/outbound"
)

// Kind classifies why one file produced no identification. Only the
// distinctions that change what the user can DO about it are kept: fix or
// replace the file, retry later, or fix the selection.
type Kind string

const (
	// KindFingerprint: the local fingerprint step failed — fpcalc is missing,
	// the file is not decodable audio, or it produced no fingerprint.
	KindFingerprint Kind = "fingerprint"
	// KindLookup: the file fingerprinted but the AcoustID lookup failed.
	// Worth retrying.
	KindLookup Kind = "lookup"
	// KindPath: the path never reached identification because it resolved
	// outside the scan folder. Set by the API layer, which resolves paths.
	KindPath Kind = "path"
)

// Per-file failure reasons. These are the sentences a person reads next to the
// file name, so they say what happened and nothing about how: a raw Go error
// would put server filesystem paths ("/usr/bin/fpcalc") and fpcalc's own
// stderr into a user-facing response body, which docs/agents/architecture.md
// forbids.
const (
	ReasonNotFingerprinted = "could not be fingerprinted"
	ReasonLookupFailed     = "could not be looked up — the identification service failed"
	ReasonOutsideFolder    = "is outside the scan folder"
)

// FailureKind maps one file's fingerprint/lookup error to its Kind. An
// upstream-typed error means the AcoustID call itself failed (see asUpstream);
// anything else came from the local fingerprint step.
//
// It classifies on the error TYPE, never on error text, so a reworded message
// upstream cannot silently reclassify a failure.
func FailureKind(err error) Kind {
	var uerr *outbound.Error
	if errors.As(err, &uerr) {
		return KindLookup
	}
	return KindFingerprint
}

// Reason is the fixed user-facing sentence for a Kind.
func Reason(k Kind) string {
	switch k {
	case KindLookup:
		return ReasonLookupFailed
	case KindPath:
		return ReasonOutsideFolder
	default:
		return ReasonNotFingerprinted
	}
}
