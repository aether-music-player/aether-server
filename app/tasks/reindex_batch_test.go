package tasks

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"
)

type batcherFixture struct {
	mu      sync.Mutex
	calls   []ReindexParams
	waiting map[uuid.UUID]bool
	failNxt bool
	b       *ReindexBatcher
}

func newBatcherFixture() *batcherFixture {
	f := &batcherFixture{waiting: map[uuid.UUID]bool{}}
	f.b = NewReindexBatcher(
		func(p ReindexParams) (uuid.UUID, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.failNxt {
				f.failNxt = false
				return uuid.Nil, errors.New("queue full")
			}
			id := uuid.New()
			f.calls = append(f.calls, p)
			f.waiting[id] = true
			return id, nil
		},
		func(id uuid.UUID) bool {
			f.mu.Lock()
			defer f.mu.Unlock()
			return f.waiting[id]
		},
	)
	return f
}

func mustAdd(t *testing.T, f *batcherFixture, folder string, paths ...string) uuid.UUID {
	t.Helper()
	id, err := f.b.Add(folder, paths)
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	return id
}

func wantPaths(t *testing.T, want, got []string) {
	t.Helper()
	if !slices.Equal(want, got) {
		t.Fatalf("paths: want %v, got %v", want, got)
	}
}

func wantCalls(t *testing.T, f *batcherFixture, n int) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) != n {
		t.Fatalf("enqueue calls: want %d, got %d", n, len(f.calls))
	}
}

func TestBatcherMergesIntoWaitingJob(t *testing.T) {
	f := newBatcherFixture()
	id1 := mustAdd(t, f, "Main", "a")
	id2 := mustAdd(t, f, "Main", "b")
	if id1 != id2 {
		t.Fatalf("want same job id, got %v and %v", id1, id2)
	}
	wantCalls(t, f, 1)
	wantPaths(t, []string{"a", "b"}, f.b.Take(f.calls[0]))
}

func TestBatcherStartsNewJobAfterTake(t *testing.T) {
	f := newBatcherFixture()
	id1 := mustAdd(t, f, "Main", "a")
	f.b.Take(f.calls[0])
	id2 := mustAdd(t, f, "Main", "b")
	if id1 == id2 {
		t.Fatal("want a new job after Take")
	}
	wantCalls(t, f, 2)
}

func TestBatcherStartsNewJobWhenWaitingJobIsGone(t *testing.T) {
	f := newBatcherFixture()
	id1 := mustAdd(t, f, "Main", "a")
	f.waiting[id1] = false
	id2 := mustAdd(t, f, "Main", "b")
	if id1 == id2 {
		t.Fatal("want a new job when the old one is no longer waiting")
	}
	wantCalls(t, f, 2)
}

func TestBatcherKeepsFoldersApart(t *testing.T) {
	f := newBatcherFixture()
	mustAdd(t, f, "Main", "a")
	mustAdd(t, f, "Other", "b")
	wantCalls(t, f, 2)
	wantPaths(t, []string{"a"}, f.b.Take(f.calls[0]))
	wantPaths(t, []string{"b"}, f.b.Take(f.calls[1]))
}

func TestBatcherEnqueueErrorRecordsNothing(t *testing.T) {
	f := newBatcherFixture()
	f.failNxt = true
	if _, err := f.b.Add("Main", []string{"a"}); err == nil {
		t.Fatal("want error from failed enqueue")
	}
	mustAdd(t, f, "Main", "b")
	wantCalls(t, f, 1)
	wantPaths(t, []string{"b"}, f.b.Take(f.calls[0]))
}

func TestBatcherTakeDedupes(t *testing.T) {
	f := newBatcherFixture()
	mustAdd(t, f, "Main", "a", "b")
	mustAdd(t, f, "Main", "b", "c")
	wantPaths(t, []string{"a", "b", "c"}, f.b.Take(f.calls[0]))
}

func TestBatcherTakeUnknownBatchReturnsParams(t *testing.T) {
	f := newBatcherFixture()
	got := f.b.Take(ReindexParams{ScanFolder: "Main", Paths: []string{"x"}, Batch: "stale"})
	wantPaths(t, []string{"x"}, got)
}

func TestBatcherConcurrentAdd(t *testing.T) {
	f := newBatcherFixture()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.b.Add("Main", []string{"p"}); err != nil {
				t.Errorf("Add: %v", err)
			}
		}()
	}
	wg.Wait()
	wantCalls(t, f, 1)
}
