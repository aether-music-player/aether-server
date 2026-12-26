package tasks

import (
	"slices"
	"sync"

	"github.com/google/uuid"
)

// pendingBatch is the reindex job still waiting in the queue for one scan folder.
type pendingBatch struct {
	id    uuid.UUID
	token string
	paths []string
}

// ReindexBatcher merges reindex requests into the job that is still waiting in
// the queue, so a burst of metadata writes costs one task instead of one per
// file. The job reads its paths back through Take when it starts. Safe for
// concurrent use.
type ReindexBatcher struct {
	enqueue   func(ReindexParams) (uuid.UUID, error)
	isWaiting func(uuid.UUID) bool

	mu      sync.Mutex
	pending map[string]*pendingBatch // by scan folder
}

// NewReindexBatcher builds a batcher. enqueue submits a reindex job and returns
// its id; isWaiting reports whether that job is still queued, not yet running.
func NewReindexBatcher(enqueue func(ReindexParams) (uuid.UUID, error), isWaiting func(uuid.UUID) bool) *ReindexBatcher {
	return &ReindexBatcher{
		enqueue:   enqueue,
		isWaiting: isWaiting,
		pending:   map[string]*pendingBatch{},
	}
}

// Add queues paths for reindexing. When the folder already has a waiting job
// the paths join it and its id is returned; otherwise a new job is enqueued.
func (b *ReindexBatcher) Add(scanFolder string, paths []string) (uuid.UUID, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if cur, ok := b.pending[scanFolder]; ok {
		if b.isWaiting(cur.id) {
			cur.paths = append(cur.paths, paths...)
			return cur.id, nil
		}
		delete(b.pending, scanFolder)
	}

	token := uuid.NewString()
	id, err := b.enqueue(ReindexParams{ScanFolder: scanFolder, Paths: paths, Batch: token})
	if err != nil {
		return uuid.Nil, err
	}
	b.pending[scanFolder] = &pendingBatch{id: id, token: token, paths: slices.Clone(paths)}
	return id, nil
}

// Take returns the sorted, de-duplicated paths a starting job must reindex. When
// p belongs to the folder's pending batch the batch is closed and its merged
// paths are returned; otherwise p.Paths is used.
func (b *ReindexBatcher) Take(p ReindexParams) []string {
	b.mu.Lock()
	paths := p.Paths
	if cur, ok := b.pending[p.ScanFolder]; ok && p.Batch != "" && cur.token == p.Batch {
		paths = cur.paths
		delete(b.pending, p.ScanFolder)
	}
	b.mu.Unlock()

	out := slices.Clone(paths)
	slices.Sort(out)
	return slices.Compact(out)
}
