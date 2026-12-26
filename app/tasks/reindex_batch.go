package tasks

import (
	"log/slog"
	"slices"
	"sync"

	"github.com/aether-music-player/aether-server/internal/taskrunner"
	"github.com/google/uuid"
)

// ReindexJobState is where a reindex job stands in the task queue.
type ReindexJobState int

const (
	// ReindexJobWaiting means the job is queued and has not started.
	ReindexJobWaiting ReindexJobState = iota
	// ReindexJobRunning means the job has started (it may not have called Take yet).
	ReindexJobRunning
	// ReindexJobGone means the job is no longer known: finished, failed or cancelled.
	ReindexJobGone
)

// reindexJobStateFromStatus maps a taskrunner status to a ReindexJobState.
// Anything but waiting or running, and any id the runner no longer lists, is
// Gone: a vanished job must never read as mergeable.
func reindexJobStateFromStatus(status string, found bool) ReindexJobState {
	if !found {
		return ReindexJobGone
	}
	switch status {
	case "waiting":
		return ReindexJobWaiting
	case "running":
		return ReindexJobRunning
	default:
		return ReindexJobGone
	}
}

// NewRunnerReindexBatcher builds the ReindexBatcher over the task runner's
// reindex task: jobs are enqueued with taskrunner.Enqueue and their state is
// read back from the runner's list.
func NewRunnerReindexBatcher(log *slog.Logger, r *taskrunner.Runner) *ReindexBatcher {
	return NewReindexBatcher(
		log,
		func(p ReindexParams) (uuid.UUID, error) {
			id, _, err := taskrunner.Enqueue[ReindexParams](r, ReindexTaskName, p)
			return id, err
		},
		func(id uuid.UUID) ReindexJobState {
			return reindexJobStateFromStatus(r.TaskStatus(id))
		},
	)
}

// pendingBatch is the paths owed to one enqueued reindex job.
type pendingBatch struct {
	id         uuid.UUID
	scanFolder string
	paths      []string
}

// ReindexBatcher merges reindex requests into the job that is still waiting in
// the queue, so a burst of metadata writes costs one task instead of one per
// file. The job reads its paths back through Take when it starts. Safe for
// concurrent use.
type ReindexBatcher struct {
	log     *slog.Logger
	enqueue func(ReindexParams) (uuid.UUID, error)
	state   func(uuid.UUID) ReindexJobState

	mu      sync.Mutex
	batches map[string]*pendingBatch // by batch token
	current map[string]string        // scan folder -> token of the mergeable batch
}

// NewReindexBatcher builds a batcher. enqueue submits a reindex job and returns
// its id; state reports where that job stands in the queue. log may be nil.
func NewReindexBatcher(log *slog.Logger, enqueue func(ReindexParams) (uuid.UUID, error), state func(uuid.UUID) ReindexJobState) *ReindexBatcher {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &ReindexBatcher{
		log:     log,
		enqueue: enqueue,
		state:   state,
		batches: map[string]*pendingBatch{},
		current: map[string]string{},
	}
}

// Add queues paths for reindexing. When the folder's current batch is still
// waiting the paths join it and its job id is returned; otherwise a new job is
// enqueued and becomes the folder's current batch. Batches of started jobs are
// kept until their Take; batches of vanished jobs are pruned.
func (b *ReindexBatcher) Add(scanFolder string, paths []string) (uuid.UUID, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	for token, pb := range b.batches {
		if b.state(pb.id) == ReindexJobGone {
			if len(pb.paths) > 0 {
				b.log.Warn("reindex job is gone before it started, dropping its batch; its paths are lost until the next scan",
					slog.String("job", pb.id.String()),
					slog.String("scan_folder", pb.scanFolder),
					slog.Int("paths", len(pb.paths)))
			}
			delete(b.batches, token)
		}
	}

	if cur, ok := b.batches[b.current[scanFolder]]; ok && b.state(cur.id) == ReindexJobWaiting {
		cur.paths = append(cur.paths, paths...)
		return cur.id, nil
	}

	token := uuid.NewString()
	id, err := b.enqueue(ReindexParams{ScanFolder: scanFolder, Paths: paths, Batch: token})
	if err != nil {
		return uuid.Nil, err
	}
	b.batches[token] = &pendingBatch{id: id, scanFolder: scanFolder, paths: slices.Clone(paths)}
	b.current[scanFolder] = token
	return id, nil
}

// Take returns the sorted, de-duplicated paths a starting job must reindex and
// closes its batch. An unknown token falls back to p.Paths and logs a warning:
// batches live in memory only, so after a restart the paths merged into a
// waiting job are gone and only the first request's paths are reindexed. An
// empty token (a job enqueued without a batcher) is not a restart and is silent.
func (b *ReindexBatcher) Take(p ReindexParams) []string {
	b.mu.Lock()
	paths := p.Paths
	if pb, ok := b.batches[p.Batch]; ok && p.Batch != "" {
		paths = pb.paths
		delete(b.batches, p.Batch)
		if b.current[pb.scanFolder] == p.Batch {
			delete(b.current, pb.scanFolder)
		}
	} else if p.Batch != "" {
		b.log.Warn("reindex batch unknown, indexing only the job's own paths; paths merged before a restart are lost until the next scan",
			slog.String("batch", p.Batch),
			slog.String("scan_folder", p.ScanFolder),
			slog.Int("paths", len(p.Paths)))
	}
	b.mu.Unlock()

	out := slices.Clone(paths)
	slices.Sort(out)
	return slices.Compact(out)
}
