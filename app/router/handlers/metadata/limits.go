package metadata

import "errors"

// Path caps per cost class, so a request's paths[] stays bounded without one
// number fitting every endpoint. They are reported to the SPA through
// /metadata/capabilities (limits), which batches larger selections itself.
const (
	// maxReadPaths caps the endpoints that only read tags (raw-tags,
	// inventory, identify-album's ranking hints): cheap per path.
	maxReadPaths = 1000
	// maxWritePaths caps the endpoints that write files (PUT tracks, reindex,
	// picture apply, removals): kept well under a reverse proxy's timeout per
	// request; the SPA sends larger selections in batches.
	maxWritePaths = 100
	// maxIdentifyPaths caps identify: each path costs one fpcalc run (~1s of
	// CPU) plus one rate-limited AcoustID call.
	maxIdentifyPaths = 25
)

// maxSelectionBodyBytes caps the size of a picture-selection POST body
// (inventory, raw-tags, removals — decoded via decodeSelection), applied via
// http.MaxBytesReader before json.Decode ever runs: defense in depth against
// a pathologically large body, independent of the path-count caps
// above (a request could try to inflate its body some other way, e.g.
// absurdly long relpaths). A selection of at most maxReadPaths short
// relpaths is tens of KB, so 1 MiB only rejects abuse, never a legitimate
// selection.
const maxSelectionBodyBytes = 1 << 20 // 1 MiB

// errTooManyPaths is returned when a request's paths[] exceeds
// the endpoint's cap.
var errTooManyPaths = errors.New("too many paths in one request")

// errNoSelection is returned when a request's paths[] is empty.
var errNoSelection = errors.New("at least one path is required")

// errUnknownSlot is returned when a picture endpoint's slot is neither
// "embedded" nor "folder".
var errUnknownSlot = errors.New("slot must be one of embedded, folder")

// errUnknownType is returned when a picture endpoint's type is not in the
// registry (metadataedit.PictureTypeByID).
var errUnknownType = errors.New("unknown picture type")
