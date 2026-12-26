package router

import (
	"context"
	"fmt"
	"log/slog"
	"testing"

	apptasks "github.com/aether-music-player/aether-server/app/tasks"
	"github.com/aether-music-player/aether-server/internal/taskrunner"
)

// Regression test for "I identified all songs yet the album shows up twice": an
// Identify save writes one file per track and each write used to queue its own
// reindex job, so a burst overflowed the queue and the dropped reindexes left
// tracks in the old album. The runner below is never started, so every job
// stays waiting, as behind a long scan.
func TestReindexEnqueuerSurvivesASaveBurst(t *testing.T) {
	runner, err := taskrunner.NewRunner(taskrunner.Cfg{QueueSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	taskrunner.Register[apptasks.ReindexParams](runner,
		func(context.Context, *slog.Logger, apptasks.ReindexParams) error { return nil },
		apptasks.ReindexTaskName, 1,
		taskrunner.ExclusionGroup(apptasks.LibraryWriteExclusionGroup))

	enq := reindexEnqueuer{batcher: apptasks.NewRunnerReindexBatcher(slog.Default(), runner)}

	first := ""
	for i := 0; i < 30; i++ {
		id, err := enq.EnqueueReindex(context.Background(), "Main", []string{fmt.Sprintf("/music/a/%02d.flac", i)})
		if err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		if first == "" {
			first = id
		}
		if id != first {
			t.Fatalf("call %d returned job %s, want the merged job %s", i, id, first)
		}
	}
	if n := len(runner.List()); n != 1 {
		t.Fatalf("runner holds %d tasks, want 1", n)
	}
}
