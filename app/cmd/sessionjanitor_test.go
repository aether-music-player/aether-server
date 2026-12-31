package cmd

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// fakePurger counts PurgeExpired calls, fails every call when fail is set, and
// cancels the janitor's context once it reaches stopAt calls.
type fakePurger struct {
	calls  atomic.Int32
	fail   bool
	stopAt int32
	cancel context.CancelFunc
}

func (f *fakePurger) PurgeExpired() (int, error) {
	n := f.calls.Add(1)
	if n >= f.stopAt {
		f.cancel()
	}
	if f.fail {
		return 0, errors.New("disk on fire")
	}
	return 1, nil
}

// The janitor purges once at start, then on every tick until its context
// ends, and a failing purge does not stop it.
func TestRunSessionJanitor(t *testing.T) {
	for _, fail := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		p := &fakePurger{fail: fail, stopAt: 3, cancel: cancel}

		done := make(chan struct{})
		go func() {
			runSessionJanitor(ctx, p, 10*time.Millisecond, nil)
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			cancel()
			t.Fatalf("fail=%v: the janitor did not return after its context ended", fail)
		}
		if got := p.calls.Load(); got < 3 {
			t.Errorf("fail=%v: PurgeExpired called %d times, want at least 3", fail, got)
		}
	}
}

// The first purge runs right away, not one interval later.
func TestRunSessionJanitorPurgesAtStart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	p := &fakePurger{stopAt: 1, cancel: cancel}

	done := make(chan struct{})
	go func() {
		runSessionJanitor(ctx, p, time.Hour, nil)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("no purge at start")
	}
}
