// Package imagecache stores display-sized, re-encoded copies of entity images
// so the server never ships a multi-megabyte original to a UI that renders it
// in an 80-pixel row.
package imagecache

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	// gen2brain/webp encodes the WebP derivatives, and its init registers the
	// binary's one "webp" decoder, which libs/imageconv relies on too.
	"github.com/gen2brain/webp"
	"golang.org/x/image/draw"
	"golang.org/x/sync/semaphore"
	"golang.org/x/sync/singleflight"

	"github.com/aether-music-player/aether-server/libs/imageconv"

	// Source images are whatever the catalog and the providers hold; GIF and
	// BMP show up as folder art (see scanner.coverExts).
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/bmp"
)

// Format is the encoding of a cached derivative.
type Format string

const (
	FormatWebP Format = "webp"
	// FormatJPEG, the fallback for clients that cannot decode WebP, is encoded
	// by libs/imageconv at its quality (85), visually comparable at roughly 5x
	// the WebP size; transparency is flattened onto white.
	FormatJPEG Format = "jpg"
)

const (
	// The WebP settings are a visual-quality/size compromise tuned for cover
	// art: WebP at 82 is visually indistinguishable from the source at display
	// sizes while landing well under a tenth of the original's bytes. Method 4
	// is libwebp's default speed/size balance — higher values buy a few percent
	// for several times the encode time, which matters because derivatives are
	// built inline on the first request for a size.
	webpQuality = 82
	webpMethod  = 4
)

// Request identifies one derivative: the (kind, key, name) entry the source
// image belongs to, rendered at Size in Format.
type Request struct {
	Kind   string
	Key    string
	Name   string
	Size   int
	Format Format
	// Fingerprint identifies the source image the derivative is built from —
	// typically path+size+mtime for a file, or a content hash for bytes. It is
	// part of the cache key, so a new source produces a new derivative instead
	// of serving the old one: cover URLs are stable while the image behind them
	// is not, and the replacement is not always newer.
	Fingerprint string
	// Load returns the source image bytes. Called only on a cache miss, so a
	// hit costs no file read of a possibly large original.
	Load func() ([]byte, error)
}

// maxConcurrentDecodes bounds how many source images are loaded and decoded at
// once. A source at imageconv.MaxPixels takes about 256 MB decoded at 8 bits
// per channel and about 512 MB as a 16-bit PNG (NRGBA64), so the two slots can
// hold about 1 GB, and
// distinct derivatives (every size and format of every entity) each start
// their own build, so the single flight alone does not bound memory.
const maxConcurrentDecodes = 2

type Cache struct {
	root string
	// flights folds concurrent builds of one derivative, keyed by its path.
	flights singleflight.Group
	decodes *semaphore.Weighted
}

func New(root string) *Cache {
	return &Cache{root: root, decodes: semaphore.NewWeighted(maxConcurrentDecodes)}
}

// errAbandoned marks a build that failed because the request that started it
// went away, not because of the image.
var errAbandoned = errors.New("imagecache: build abandoned by its caller")

// Kind/key come from entity identities (assetstore keys, DB IDs, MBIDs); the
// same guard as assetstore keeps a crafted one from escaping the cache root.
var keyRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// Entry names are one dot-separated field of the derivative filename, so unlike
// keys they must not contain dots.
var nameRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// Path returns the filesystem path of the cached derivative, building it on
// demand. Building one supersedes the entry's derivatives of every other
// fingerprint, so a changed cover does not leak a set of stale size variants.
//
// Concurrent calls for one derivative build it once. At most
// maxConcurrentDecodes builds run at a time; a call waiting for its turn gives
// up when ctx ends. A source declaring more than imageconv.MaxPixels is refused
// with imageconv.ErrTooLarge before it is decoded.
func (c *Cache) Path(ctx context.Context, req Request) (string, error) {
	dir, err := c.entryDir(req.Kind, req.Key)
	if err != nil {
		return "", err
	}
	if !nameRe.MatchString(req.Name) {
		return "", fmt.Errorf("imagecache: unsafe entry name %q", req.Name)
	}
	if req.Size <= 0 {
		return "", fmt.Errorf("imagecache: size must be > 0, got %d", req.Size)
	}
	stamp := fingerprintTag(req.Fingerprint)
	path := filepath.Join(dir, derivativeName(req.Name, stamp, req.Size, req.Format))
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	err = c.buildOnce(ctx, path, func(ctx context.Context) error {
		return c.build(ctx, req, dir, path, stamp)
	})
	if err != nil {
		return "", err
	}
	return path, nil
}

// buildOnce runs build for path unless a build of it is already in flight, in
// which case it waits for that one. A caller stops waiting when its own ctx
// ends; when the build failed only because the caller that started it went
// away, a caller still waiting starts a new one rather than inherit that
// cancellation.
func (c *Cache) buildOnce(ctx context.Context, path string, build func(context.Context) error) error {
	for {
		ch := c.flights.DoChan(path, func() (any, error) {
			err := recoverBuild(ctx, build)
			if err != nil && ctx.Err() != nil {
				return nil, fmt.Errorf("%w: %w", errAbandoned, err)
			}
			return nil, err
		})
		select {
		case <-ctx.Done():
			return fmt.Errorf("imagecache: %w", ctx.Err())
		case res := <-ch:
			if errors.Is(res.Err, errAbandoned) && ctx.Err() == nil {
				continue
			}
			return res.Err
		}
	}
}

// recoverBuild runs build and turns a panic in it into an error. DoChan runs
// the build on a goroutine of its own and re-panics there, out of reach of
// net/http's per-request recovery, so a panic in a source loader (tag parsing
// of a malformed file) or a decoder would otherwise take down the server.
func recoverBuild(ctx context.Context, build func(context.Context) error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("imagecache: build panicked: %v", r)
		}
	}()
	return build(ctx)
}

// build renders the derivative at path and writes it to the cache. It runs
// inside the single flight, so it first checks whether the flight before it
// already wrote the file.
func (c *Cache) build(ctx context.Context, req Request, dir, path, stamp string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	data, err := c.render(ctx, req)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0750); err != nil {
		return fmt.Errorf("imagecache: mkdir: %w", err)
	}
	if err := writeAtomic(dir, path, data); err != nil {
		return err
	}
	c.sweep(dir, req.Name, stamp)
	return nil
}

// render loads and encodes the source while holding a decode slot, so the
// source bytes and the decoded image of at most maxConcurrentDecodes builds are
// in memory at once.
func (c *Cache) render(ctx context.Context, req Request) ([]byte, error) {
	if err := c.decodes.Acquire(ctx, 1); err != nil {
		return nil, fmt.Errorf("imagecache: wait for a decode slot: %w", err)
	}
	defer c.decodes.Release(1)
	src, err := req.Load()
	if err != nil {
		return nil, fmt.Errorf("imagecache: load source: %w", err)
	}
	return encode(src, req.Size, req.Format)
}

// Delete drops every cached derivative of an entity, in every entry, size and
// format. Used when the entity's source image changes in a way the fingerprint
// cannot see (a manual upload, a removal) and on entity deletion. Missing is
// not an error.
func (c *Cache) Delete(kind, key string) error {
	dir, err := c.entryDir(kind, key)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("imagecache: delete entity: %w", err)
	}
	return nil
}

// Reconcile deletes every entry directory under kind whose key is not in live,
// returning how many it removed. It is the sweep half of orphan-cover GC: the
// inline Delete calls handle the deletions the app sees per-id, and Reconcile
// catches the rest — the scanner's bulk aggregate pruning (no per-id signal),
// an entity that changed its key (an artist gaining an MBID), a manually dropped
// DB. A missing kind directory is not an error, and only the named kind is
// walked, so unrelated kinds — notably the metadata editor's source-file-keyed
// "editor" thumbnails — are left untouched by construction.
func (c *Cache) Reconcile(kind string, live map[string]struct{}) (removed int, err error) {
	if !keyRe.MatchString(kind) {
		return 0, fmt.Errorf("imagecache: unsafe kind %q", kind)
	}
	kindDir := filepath.Join(c.root, kind)
	entries, err := os.ReadDir(kindDir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, fmt.Errorf("imagecache: reconcile read %s: %w", kind, err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, ok := live[e.Name()]; ok {
			continue
		}
		if rmErr := os.RemoveAll(filepath.Join(kindDir, e.Name())); rmErr != nil {
			return removed, fmt.Errorf("imagecache: reconcile remove %s/%s: %w", kind, e.Name(), rmErr)
		}
		removed++
	}
	return removed, nil
}

// PruneStale deletes cached files under kind whose modification time is older
// than olderThan, and removes any entry directory left empty. It is the sweep
// for cache kinds that cannot be reconciled against live entities — notably the
// metadata editor's thumbnails, keyed by source path/bytes rather than an entity
// id — so they are bounded by age instead. Every derivative rebuilds on demand,
// so deleting one that is still in use costs only a rebuild. A missing kind
// directory is not an error, and only the named kind is walked.
func (c *Cache) PruneStale(kind string, olderThan time.Duration) (removed int, err error) {
	if !keyRe.MatchString(kind) {
		return 0, fmt.Errorf("imagecache: unsafe kind %q", kind)
	}
	kindDir := filepath.Join(c.root, kind)
	entries, err := os.ReadDir(kindDir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, fmt.Errorf("imagecache: prune stale read %s: %w", kind, err)
	}
	cutoff := time.Now().Add(-olderThan)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		entryDir := filepath.Join(kindDir, e.Name())
		files, rerr := os.ReadDir(entryDir)
		if rerr != nil {
			continue
		}
		remaining := 0
		for _, f := range files {
			info, ierr := f.Info()
			if f.IsDir() || ierr != nil || !info.ModTime().Before(cutoff) {
				remaining++
				continue
			}
			if rmErr := os.Remove(filepath.Join(entryDir, f.Name())); rmErr != nil {
				return removed, fmt.Errorf("imagecache: prune stale remove %s/%s/%s: %w", kind, e.Name(), f.Name(), rmErr)
			}
			removed++
		}
		if remaining == 0 {
			_ = os.Remove(entryDir) // best-effort: drop the now-empty entry dir
		}
	}
	return removed, nil
}

// FormatForAccept picks the derivative format for a request's Accept header.
// WebP is a third to a fifth of JPEG's bytes at the same visual quality, so it
// wins whenever the client names it; anything else — including a bare `*/*`,
// which plenty of Subsonic clients send while having no WebP decoder — gets
// JPEG.
func FormatForAccept(accept string) Format {
	for _, part := range strings.Split(accept, ",") {
		mediaType, _, _ := strings.Cut(part, ";")
		if strings.EqualFold(strings.TrimSpace(mediaType), "image/webp") {
			return FormatWebP
		}
	}
	return FormatJPEG
}

// ContentType is the MIME type a derivative in this format is served as.
func (f Format) ContentType() string {
	if f == FormatWebP {
		return "image/webp"
	}
	return "image/jpeg"
}

// derivativeName builds a derivative's filename: <name>.<stamp>.<size>.<ext>,
// e.g. "back.3f9a1c2b.200.webp".
func derivativeName(name, stamp string, size int, format Format) string {
	return name + "." + stamp + "." + strconv.Itoa(size) + "." + string(format)
}

// fingerprintTag hashes a fingerprint into a short filename-safe tag. The
// fingerprint itself is a path or an mtime string, neither of which belongs in
// a filename.
func fingerprintTag(fingerprint string) string {
	sum := sha256.Sum256([]byte(fingerprint))
	return hex.EncodeToString(sum[:6])
}

// sweep removes the entry's derivatives built from superseded sources, in every
// size and format. Other named entries of the same entity are left alone.
func (c *Cache) sweep(dir, name, keepStamp string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		n, stamp, ok := splitDerivative(e.Name())
		if !ok || n != name || stamp == keepStamp {
			continue
		}
		_ = os.Remove(filepath.Join(dir, e.Name()))
	}
}

// splitDerivative parses a derivative filename back into its entry name and
// fingerprint tag. Anything else (a temp file, a stray file) returns ok=false
// so the sweep never removes it.
func splitDerivative(filename string) (name, stamp string, ok bool) {
	parts := strings.Split(filename, ".")
	if len(parts) != 4 {
		return "", "", false
	}
	return parts[0], parts[1], parts[0] != "" && parts[1] != ""
}

func (c *Cache) entryDir(kind, key string) (string, error) {
	if !keyRe.MatchString(kind) || !keyRe.MatchString(key) || strings.Contains(key, "..") {
		return "", fmt.Errorf("imagecache: unsafe kind/key %q/%q", kind, key)
	}
	return filepath.Join(c.root, kind, key), nil
}

// encode decodes src, scales it to fit a size×size box, and re-encodes it in
// format. A source above imageconv.MaxPixels is refused from its header, before
// the decode would allocate it.
func encode(src []byte, size int, format Format) ([]byte, error) {
	if err := imageconv.CheckSize(src); err != nil {
		return nil, fmt.Errorf("imagecache: check source: %w", err)
	}
	img, _, err := image.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, fmt.Errorf("imagecache: decode source: %w", err)
	}
	dst := scale(img, size)
	var buf bytes.Buffer
	switch format {
	case FormatJPEG:
		err = imageconv.EncodeJPEG(&buf, dst)
	case FormatWebP:
		err = webp.Encode(&buf, dst, webp.Options{Quality: webpQuality, Method: webpMethod})
	default:
		return nil, fmt.Errorf("imagecache: unknown format %q", format)
	}
	if err != nil {
		return nil, fmt.Errorf("imagecache: encode %s: %w", format, err)
	}
	return buf.Bytes(), nil
}

// scale resizes img to fit inside a size×size box, keeping its aspect ratio:
// the long edge becomes size and the short edge follows. Squashing a 16:9
// artist photo into a square would distort it.
func scale(img image.Image, size int) image.Image {
	b := img.Bounds()
	w, h := fit(b.Dx(), b.Dy(), size)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	return dst
}

// fit returns the dimensions of a srcW×srcH image scaled to fit a size box,
// never smaller than a single pixel on either edge. A source already smaller
// than the box is left at its own size: upscaling only invents detail and costs
// bytes.
func fit(srcW, srcH, size int) (int, int) {
	if srcW <= 0 || srcH <= 0 {
		return size, size
	}
	if srcW <= size && srcH <= size {
		return srcW, srcH
	}
	w, h := size, size
	if srcW > srcH {
		h = srcH * size / srcW
	} else if srcH > srcW {
		w = srcW * size / srcH
	}
	return max(w, 1), max(h, 1)
}

// writeAtomic writes data to a temp file in dir and renames it over path, so a
// concurrent reader never sees a partially written image.
func writeAtomic(dir, path string, data []byte) error {
	tmp, err := os.CreateTemp(dir, "img-*.tmp")
	if err != nil {
		return fmt.Errorf("imagecache: temp: %w", err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("imagecache: write: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("imagecache: close: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("imagecache: rename: %w", err)
	}
	return nil
}
