// app/tasks/reindex_test.go
package tasks

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/aether-music-player/aether-server/internal/model"
	"github.com/aether-music-player/aether-server/internal/scanfolder"
	"github.com/aether-music-player/aether-server/internal/scanner"
	"github.com/aether-music-player/aether-server/internal/store"
	"github.com/aether-music-player/aether-server/internal/tags"
	"github.com/google/uuid"
)

func TestNewReindexTaskFnIndexesPaths(t *testing.T) {
	// Arrange: a store with one scan folder whose directory holds one audio
	// file that is NOT yet in the index. (Reuse the scanner package's test
	// fixtures / helpers for building store+folder+file; see
	// internal/scanner/*_test.go.)
	cfg, store, reader, folder, audioPath := setupReindexFixture(t)

	fn := NewReindexTaskFn(cfg, store, reader, nil)
	if err := fn(context.Background(), slog.Default(), ReindexParams{ScanFolder: folder, Paths: []string{audioPath}}); err != nil {
		t.Fatalf("reindex fn: %v", err)
	}

	if n := countTracks(t, store, folder); n != 1 {
		t.Fatalf("track not indexed: got %d tracks, want 1", n)
	}
}

// setupReindexFixture builds a store with one scan folder whose directory
// holds one real (tag-less) audio file, plus a real tags.Reader — so the
// reindex task's RescanPaths call exercises actual tag reading end to end (a
// stub reader would not catch a wiring break between the task, the scanner,
// and a real Reader).
//
// It reuses newTestStore (defined in helpers_test.go) for the
// migrated in-memory store, and copies the same testdata/empty.flac fixture
// internal/tags and internal/metadataedit tests already share into the
// scan folder — this package never writes to the shared fixture itself.
func setupReindexFixture(t *testing.T) (scanner.Config, *store.Store, tags.Reader, string, string) {
	t.Helper()
	fx := "../../internal/tags/testdata/empty.flac"
	if _, err := os.Stat(fx); err != nil {
		t.Skipf("no fixture at %s: %v", fx, err)
	}
	data, err := os.ReadFile(fx)
	if err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	dst := filepath.Join(root, "song.flac")
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		t.Fatal(err)
	}

	st := newTestStore(t)
	set, err := scanfolder.NewSet([]scanfolder.Folder{{Name: "Main", Path: root, FollowSymlinks: true}})
	if err != nil {
		t.Fatal(err)
	}

	reader := tags.NewFallbackReader(tags.TaglibReader{}, tags.FFProbeReader{})
	return scanner.Config{Folders: set}, st, reader, "Main", dst
}

func countTracks(t *testing.T, s *store.Store, scanFolder string) int {
	t.Helper()
	var n int64
	s.DB().Model(&model.Track{}).Where("scan_folder = ?", scanFolder).Count(&n)
	return int(n)
}

// copyFixtureNextTo copies an existing fixture file to a sibling named name.
func copyFixtureNextTo(t *testing.T, src, name string) string {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(filepath.Dir(src), name)
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return dst
}

func TestReindexTaskIndexesMergedPaths(t *testing.T) {
	cfg, st, reader, folder, a := setupReindexFixture(t)
	b := copyFixtureNextTo(t, a, "song2.flac")

	var captured []ReindexParams
	batcher := NewReindexBatcher(
		slog.Default(),
		func(p ReindexParams) (uuid.UUID, error) {
			captured = append(captured, p)
			return uuid.New(), nil
		},
		func(uuid.UUID) ReindexJobState { return ReindexJobWaiting },
	)
	if _, err := batcher.Add(folder, []string{a}); err != nil {
		t.Fatal(err)
	}
	if _, err := batcher.Add(folder, []string{b}); err != nil {
		t.Fatal(err)
	}
	if len(captured) != 1 {
		t.Fatalf("want one enqueued job, got %d", len(captured))
	}

	fn := NewReindexTaskFn(cfg, st, reader, batcher)
	if err := fn(context.Background(), slog.Default(), captured[0]); err != nil {
		t.Fatalf("reindex fn: %v", err)
	}
	if n := countTracks(t, st, folder); n != 2 {
		t.Fatalf("merged paths not indexed: got %d tracks, want 2", n)
	}
}

func TestReindexTaskFallsBackToParamsPaths(t *testing.T) {
	cfg, st, reader, folder, a := setupReindexFixture(t)
	copyFixtureNextTo(t, a, "song2.flac")

	batcher := NewReindexBatcher(
		slog.Default(),
		func(ReindexParams) (uuid.UUID, error) { return uuid.New(), nil },
		func(uuid.UUID) ReindexJobState { return ReindexJobWaiting },
	)
	fn := NewReindexTaskFn(cfg, st, reader, batcher)
	if err := fn(context.Background(), slog.Default(), ReindexParams{ScanFolder: folder, Paths: []string{a}, Batch: "lost"}); err != nil {
		t.Fatalf("reindex fn: %v", err)
	}
	if n := countTracks(t, st, folder); n != 1 {
		t.Fatalf("got %d tracks, want 1", n)
	}
}

func TestReindexJobStateFromStatus(t *testing.T) {
	cases := []struct {
		status string
		found  bool
		want   ReindexJobState
	}{
		{"waiting", true, ReindexJobWaiting},
		{"running", true, ReindexJobRunning},
		{"complete", true, ReindexJobGone},
		{"failed", true, ReindexJobGone},
		{"panicked", true, ReindexJobGone},
		{"canceled", true, ReindexJobGone},
		{"cancel_error", true, ReindexJobGone},
		{"unknown", true, ReindexJobGone},
		{"", false, ReindexJobGone},
		{"waiting", false, ReindexJobGone},
	}
	for _, c := range cases {
		if got := reindexJobStateFromStatus(c.status, c.found); got != c.want {
			t.Errorf("status %q found=%v: got %v, want %v", c.status, c.found, got, c.want)
		}
	}
}
