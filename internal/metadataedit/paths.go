// Package metadataedit provides folder-relative filesystem operations
// and tag read/write for the admin metadata editor. It deliberately
// avoids any coupling to the store (tracks/albums/artists) or player
// code, and to the scanner beyond its front-cover filename heuristic
// (scanner.BestCover, a one-way dependency: the scanner does not import
// this package), so it can be extracted into a standalone tool.
package metadataedit

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/aether-music-player/aether-server/internal/pathguard"
)

// ErrOutsideRoot is returned when a folder-relative path resolves
// to a location outside the scan folder root.
var ErrOutsideRoot = errors.New("path resolves outside the scan folder")

// ResolveInRoot takes a root (absolute) and a relative path
// (possibly empty) and returns the absolute resolved path, rejecting
// anything that escapes the root. An absolute `rel` is always rejected.
//
// The check runs twice: lexically, so a `..` cannot climb out, and again
// with symlinks resolved (pathguard.Within), so a link inside the root that
// points out of it is refused like playback refuses it — whatever the scan
// folder's FollowSymlinks says. A path that does not exist yet (a write
// target) is checked through its deepest existing ancestor. Links that stay
// inside the root keep working. The path is returned as spelled under root,
// not resolved, so callers can still relate it to the root.
func ResolveInRoot(root, rel string) (string, error) {
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("%w: %q is absolute", ErrOutsideRoot, rel)
	}
	cleanRoot := filepath.Clean(root)
	if rel == "" {
		// Empty rel cannot traverse; cleanRoot is the root itself.
		return cleanRoot, nil
	}
	joined := filepath.Clean(filepath.Join(cleanRoot, rel))
	// The lexical check: filepath.Rel catches `..` traversal.
	relResolved, err := filepath.Rel(cleanRoot, joined)
	if err != nil {
		return "", fmt.Errorf("resolve: %w", err)
	}
	if relResolved == ".." || strings.HasPrefix(relResolved, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: %q", ErrOutsideRoot, rel)
	}
	if !pathguard.Within(cleanRoot, joined) {
		return "", fmt.Errorf("%w: %q follows a symlink out of it", ErrOutsideRoot, rel)
	}
	return joined, nil
}
