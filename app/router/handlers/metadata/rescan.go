package metadata

import "context"

// Reindexer enqueues a background re-index of the files a metadata write just
// touched and returns the job's execution id, which the client polls to know
// when the index has caught up. Satisfied by the router's
// reindexEnqueuer (over the task runner). It exists so the editor makes an edit
// durable without re-indexing inside the request. Shared by the tag and picture
// handlers (the identify handler never writes, so it has no reindexer).
type Reindexer interface {
	EnqueueReindex(ctx context.Context, scanFolder string, absPaths []string) (executionID string, err error)
}

// reindexRef is the write handlers' pointer to the enqueued re-index job. The
// SPA polls the execution to know when the music-UI index reflects the edit.
type reindexRef struct {
	ExecutionID string `json:"execution_id"`
}

// addReindexOutcome records enqueueReindex's result on a response map:
// "reindex" when a job was queued, "reindex_failed" when it could not be, and
// neither when there was nothing to do.
func addReindexOutcome(out map[string]any, rx *reindexRef, failed bool) {
	if rx != nil {
		out["reindex"] = rx
	}
	if failed {
		out["reindex_failed"] = true
	}
}

// enqueueReindex enqueues a re-index of absPaths. It returns a nil ref and
// failed=false when re-indexing is disabled (reindexer nil) or there is nothing
// to do (empty list): the response then carries neither "reindex" nor
// "reindex_failed". When the reindexer is present and the list is not empty but
// the enqueue errors (the queue is full) or yields no id, it returns a nil ref
// and failed=true so the response can say "reindex_failed": the file write
// already landed and the next scan reconciles it, so callers never fail the
// write on it. The reindexer (the router's adapter over the task runner)
// logs the cause; this handler has no logger of its own.
func enqueueReindex(ctx context.Context, reindexer Reindexer, scanFolder string, absPaths []string) (ref *reindexRef, failed bool) {
	if reindexer == nil || len(absPaths) == 0 {
		return nil, false
	}
	id, err := reindexer.EnqueueReindex(ctx, scanFolder, absPaths)
	if err != nil || id == "" {
		return nil, true
	}
	return &reindexRef{ExecutionID: id}, false
}
