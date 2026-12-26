package router

import (
	"context"
	"log/slog"

	metadataHandler "github.com/aether-music-player/aether-server/app/router/handlers/metadata"
	apptasks "github.com/aether-music-player/aether-server/app/tasks"
)

// reindexEnqueuer adapts the reindex batcher to the metadata handlers' Reindexer
// interface: it merges the paths into the waiting reindex job (or enqueues a
// new one) and returns that job's execution id.
type reindexEnqueuer struct {
	batcher *apptasks.ReindexBatcher
	// logger records a dropped enqueue (see EnqueueReindex); nil is safe,
	// it just leaves that failure unlogged.
	logger *slog.Logger
}

var _ metadataHandler.Reindexer = reindexEnqueuer{}

// metadataReindexer builds the metadata handlers' Reindexer over h's task
// reindex batcher; nil when none is configured, which disables re-indexing
// but leaves the file writes themselves working.
func (h *MainAppHandler) metadataReindexer() metadataHandler.Reindexer {
	if h.reindexBatcher == nil {
		return nil
	}
	return reindexEnqueuer{batcher: h.reindexBatcher, logger: h.logger}
}

func (e reindexEnqueuer) EnqueueReindex(_ context.Context, scanFolder string, absPaths []string) (string, error) {
	id, err := e.batcher.Add(scanFolder, absPaths)
	if err != nil {
		// The caller (enqueueReindex) drops the "reindex" field from the
		// response, sets "reindex_failed" and lets the next scan reconcile the edit — log
		// here so a dropped enqueue (e.g. a queue-full burst behind a long
		// scan) still leaves an operator-visible trace.
		if e.logger != nil {
			e.logger.Warn("reindex enqueue failed; edit will be reconciled by the next scan",
				"scan_folder", scanFolder, "paths", len(absPaths), "error", err)
		}
		return "", err
	}
	return id.String(), nil
}
