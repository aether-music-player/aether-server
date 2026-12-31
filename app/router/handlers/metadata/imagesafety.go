package metadata

import (
	"bytes"
	"image"
	"io"
	"net/http"
	"os"
)

// pictureCSP is the policy every served picture carries: the response may load
// nothing and runs sandboxed, so even a body a browser chose to render as a
// page could not run script on the Aether origin. Set by the handler, on the
// response itself, because the global header policy has to allow the SPA.
const pictureCSP = "default-src 'none'; sandbox"

// servedImageTypes maps the formats image.DecodeConfig recognises (the
// decoders this binary registers) to the Content-Type they are served with.
// Anything else — HTML, SVG, bytes no decoder takes — is never served.
var servedImageTypes = map[string]string{
	"jpeg": "image/jpeg",
	"png":  "image/png",
	"gif":  "image/gif",
	"webp": "image/webp",
	"bmp":  "image/bmp",
}

// setPictureHeaders sets the response policy shared by every picture the
// metadata editor serves: no MIME sniffing and the restrictive CSP.
func setPictureHeaders(h http.Header) {
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", pictureCSP)
}

// imageContentType decodes the image header in r and returns the Content-Type
// for its format, false when r does not hold an image this server serves. The
// bytes decide, never a file name.
func imageContentType(r io.Reader) (string, bool) {
	_, format, err := image.DecodeConfig(r)
	if err != nil {
		return "", false
	}
	ct, ok := servedImageTypes[format]
	return ct, ok
}

// serveImageFile serves the file at path when its bytes decode as an image,
// typed by the decoded format, and reports false — having written nothing —
// when it cannot be opened or is not an image. Range and conditional requests
// work as with http.ServeFile.
func serveImageFile(w http.ResponseWriter, r *http.Request, path string) bool {
	f, err := os.Open(path) //nolint:gosec // G304: path is confined to a scan folder root by the caller (ResolveInRoot / pathguard)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		return false
	}
	ct, ok := imageContentType(f)
	if !ok {
		return false
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return false
	}
	w.Header().Set("Content-Type", ct)
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
	return true
}

// serveImageBytes is serveImageFile for bytes already in memory (an embedded
// picture).
func serveImageBytes(w http.ResponseWriter, data []byte) bool {
	ct, ok := imageContentType(bytes.NewReader(data))
	if !ok {
		return false
	}
	w.Header().Set("Content-Type", ct)
	_, _ = w.Write(data)
	return true
}
