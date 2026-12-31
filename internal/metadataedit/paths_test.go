package metadataedit_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aether-music-player/aether-server/internal/metadataedit"
)

func TestResolveInRoot_Empty(t *testing.T) {
	root := t.TempDir()
	got, err := metadataedit.ResolveInRoot(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Clean(root) {
		t.Fatalf("empty rel should resolve to root, got %q", got)
	}
}

func TestResolveInRoot_Nested(t *testing.T) {
	root := t.TempDir()
	got, err := metadataedit.ResolveInRoot(root, "a/b")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(root, "a", "b")
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestResolveInRoot_RejectsParentEscape(t *testing.T) {
	root := t.TempDir()
	_, err := metadataedit.ResolveInRoot(root, "../etc/passwd")
	if err == nil {
		t.Fatal("expected error on .. escape")
	}
	if !errors.Is(err, metadataedit.ErrOutsideRoot) {
		t.Fatalf("expected ErrOutsideRoot, got %v", err)
	}
	if !strings.Contains(err.Error(), "outside") {
		t.Fatalf("expected the outside-the-scan-folder error, got %v", err)
	}
}

func TestResolveInRoot_RejectsAbsolute(t *testing.T) {
	root := t.TempDir()
	_, err := metadataedit.ResolveInRoot(root, "/etc/passwd")
	if err == nil {
		t.Fatal("expected error on absolute path")
	}
	if !errors.Is(err, metadataedit.ErrOutsideRoot) {
		t.Fatalf("expected ErrOutsideRoot, got %v", err)
	}
}

func TestResolveInRoot_RejectsDotDotInMiddle(t *testing.T) {
	root := t.TempDir()
	_, err := metadataedit.ResolveInRoot(root, "a/../../b")
	if err == nil {
		t.Fatal("expected error on mid-path escape")
	}
	if !errors.Is(err, metadataedit.ErrOutsideRoot) {
		t.Fatalf("expected ErrOutsideRoot, got %v", err)
	}
}

// symlinkOrSkip creates link -> target, skipping where the filesystem cannot.
func symlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

// A symlink inside the root that points out of it must not smuggle a path past
// the check — for a file, a directory, a path below that directory that does
// not exist yet (a write target), and the root itself. Links that stay inside
// the root, and a root reached through a symlink, keep working.
func TestResolveInRoot_Symlinks(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.html"), []byte("<html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	realRoot := t.TempDir()
	if err := os.Mkdir(filepath.Join(realRoot, "album"), 0o750); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, filepath.Join(outside, "secret.html"), filepath.Join(realRoot, "evil.html"))
	symlinkOrSkip(t, outside, filepath.Join(realRoot, "outdir"))
	symlinkOrSkip(t, filepath.Join(realRoot, "album"), filepath.Join(realRoot, "inside"))
	linkedRoot := filepath.Join(t.TempDir(), "music")
	symlinkOrSkip(t, realRoot, linkedRoot)

	tests := []struct {
		name    string
		root    string
		rel     string
		wantErr bool
	}{
		{"file link out of root", realRoot, "evil.html", true},
		{"dir link out of root", realRoot, "outdir", true},
		{"file under dir link out of root", realRoot, "outdir/secret.html", true},
		{"missing file under dir link out of root", realRoot, "outdir/new/cover.jpg", true},
		{"dir link inside root", realRoot, "inside", false},
		{"missing file under dir link inside root", realRoot, "inside/new.jpg", false},
		{"root behind a symlink", linkedRoot, "album", false},
		{"root behind a symlink, link out", linkedRoot, "outdir/secret.html", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := metadataedit.ResolveInRoot(tc.root, tc.rel)
			if tc.wantErr {
				if !errors.Is(err, metadataedit.ErrOutsideRoot) {
					t.Fatalf("ResolveInRoot(%q) = %q, %v; want ErrOutsideRoot", tc.rel, got, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ResolveInRoot(%q): %v", tc.rel, err)
			}
			if want := filepath.Join(tc.root, tc.rel); got != want {
				t.Fatalf("got %q, want %q (the path as spelled under the root)", got, want)
			}
		})
	}
}
