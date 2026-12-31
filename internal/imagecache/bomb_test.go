package imagecache_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aether-music-player/aether-server/internal/imagecache"
	"github.com/aether-music-player/aether-server/libs/imageconv"
)

// bombPNG is a valid 1×1 PNG whose header is rewritten to claim w×h. Its pixel
// data stays a single row, so decoding it allocates the full w×h canvas and then
// fails: the shape of a decompression bomb, without the bomb's own bytes.
func bombPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	out := bytes.Clone(pngBytes(t, 1, 1))
	// IHDR follows the 8-byte signature: length(4) "IHDR"(4) width(4) height(4)
	// ..., and its CRC over type+data sits at offset 29.
	binary.BigEndian.PutUint32(out[16:], uint32(w))
	binary.BigEndian.PutUint32(out[20:], uint32(h))
	binary.BigEndian.PutUint32(out[29:], crc32.ChecksumIEEE(out[12:29]))
	return out
}

// A source declaring more pixels than imageconv.MaxPixels is refused from its
// header: Path fails with ErrTooLarge and never allocates the canvas (9000×8000
// RGBA would be 288 MB).
func TestPathRefusesOversizedSourceBeforeDecoding(t *testing.T) {
	c := imagecache.New(t.TempDir())
	src := bombPNG(t, 9000, 8000)

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	_, err := c.Path(t.Context(), imagecache.Request{
		Kind: "playlist", Key: "1", Name: "cover", Size: 256, Format: imagecache.FormatJPEG,
		Load: func() ([]byte, error) { return src, nil },
	})
	runtime.ReadMemStats(&after)

	if !errors.Is(err, imageconv.ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
	if grew := after.TotalAlloc - before.TotalAlloc; grew > 16<<20 {
		t.Errorf("Path allocated %d bytes refusing an oversized source, want under 16 MiB", grew)
	}
}

// Parallel requests for one derivative build it once: the rest wait for the
// build in flight instead of loading and decoding the source again.
func TestPathBuildsOneDerivativeOnceUnderConcurrency(t *testing.T) {
	c := imagecache.New(t.TempDir())
	src := pngBytes(t, 300, 300)
	var loads atomic.Int32
	req := imagecache.Request{
		Kind: "album", Key: "1", Name: "cover", Size: 96, Format: imagecache.FormatWebP,
		Load: func() ([]byte, error) {
			loads.Add(1)
			time.Sleep(50 * time.Millisecond)
			return src, nil
		},
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := c.Path(t.Context(), req); err != nil {
				t.Errorf("Path: %v", err)
			}
		})
	}
	wg.Wait()

	if n := loads.Load(); n != 1 {
		t.Errorf("source loaded %d times, want 1", n)
	}
}

// Distinct derivatives defeat the single flight, so at most two sources are
// loaded and decoded at once whatever the number of requests.
func TestPathDecodesAtMostTwoSourcesAtOnce(t *testing.T) {
	c := imagecache.New(t.TempDir())
	src := pngBytes(t, 300, 300)
	var active, peak atomic.Int32
	load := func() ([]byte, error) {
		n := active.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		active.Add(-1)
		return src, nil
	}

	var wg sync.WaitGroup
	for size := 10; size < 70; size += 10 {
		wg.Go(func() {
			if _, err := c.Path(t.Context(), imagecache.Request{
				Kind: "album", Key: "1", Name: "cover", Size: size, Format: imagecache.FormatJPEG, Load: load,
			}); err != nil {
				t.Errorf("Path size %d: %v", size, err)
			}
		})
	}
	wg.Wait()

	if p := peak.Load(); p > 2 {
		t.Errorf("%d sources decoded at once, want at most 2", p)
	}
}

// blockDecodeSlots fills both decode slots with builds that hang until the
// returned release is called.
func blockDecodeSlots(t *testing.T, c *imagecache.Cache) (release func()) {
	t.Helper()
	src := pngBytes(t, 8, 8)
	gate := make(chan struct{})
	started := make(chan struct{}, 2)
	var wg sync.WaitGroup
	for i := range 2 {
		wg.Go(func() {
			_, _ = c.Path(context.Background(), imagecache.Request{
				Kind: "album", Key: "blocker" + strconv.Itoa(i), Name: "cover", Size: 8, Format: imagecache.FormatJPEG,
				Load: func() ([]byte, error) { started <- struct{}{}; <-gate; return src, nil },
			})
		})
	}
	<-started
	<-started
	return func() { close(gate); wg.Wait() }
}

// A request whose context ends while it waits for a decode slot gives up with
// the context's error instead of queueing forever.
func TestPathHonorsContextWhileWaitingForDecodeSlot(t *testing.T) {
	c := imagecache.New(t.TempDir())
	release := blockDecodeSlots(t, c)
	defer release()

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	_, err := c.Path(ctx, imagecache.Request{
		Kind: "album", Key: "2", Name: "cover", Size: 64, Format: imagecache.FormatJPEG,
		Load: func() ([]byte, error) { t.Error("Load called after the context ended"); return nil, nil },
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
}

// A source loader or decoder that panics fails only the requests for that
// derivative: Path returns an error instead of crashing the process, and the
// decode slot the build held is released.
func TestPathTurnsBuildPanicIntoError(t *testing.T) {
	c := imagecache.New(t.TempDir())
	for i := range 3 { // more panics than decode slots: each must free its slot
		_, err := c.Path(t.Context(), imagecache.Request{
			Kind: "album", Key: "panic" + strconv.Itoa(i), Name: "cover", Size: 32, Format: imagecache.FormatJPEG,
			Load: func() ([]byte, error) { panic("malformed tag") },
		})
		if err == nil {
			t.Fatalf("Path %d: err = nil, want the build's panic as an error", i)
		}
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	src := pngBytes(t, 64, 64)
	if _, err := c.Path(ctx, imagecache.Request{
		Kind: "album", Key: "after", Name: "cover", Size: 32, Format: imagecache.FormatJPEG,
		Load: func() ([]byte, error) { return src, nil },
	}); err != nil {
		t.Fatalf("Path after the panics: %v", err)
	}
}

// When the request that started a build gives up, a request still waiting for
// the same derivative does not inherit that cancellation: it builds it itself.
func TestPathWaiterOutlivesCanceledLeader(t *testing.T) {
	c := imagecache.New(t.TempDir())
	release := blockDecodeSlots(t, c)
	src := pngBytes(t, 64, 64)
	req := imagecache.Request{
		Kind: "album", Key: "3", Name: "cover", Size: 32, Format: imagecache.FormatJPEG,
		Load: func() ([]byte, error) { return src, nil },
	}

	leaderCtx, cancelLeader := context.WithCancel(t.Context())
	leaderDone := make(chan error, 1)
	go func() { _, err := c.Path(leaderCtx, req); leaderDone <- err }()
	time.Sleep(20 * time.Millisecond) // let the leader start its build
	waiterDone := make(chan error, 1)
	go func() { _, err := c.Path(t.Context(), req); waiterDone <- err }()
	time.Sleep(20 * time.Millisecond) // let the waiter join it

	cancelLeader()
	if err := <-leaderDone; !errors.Is(err, context.Canceled) {
		t.Errorf("leader err = %v, want context.Canceled", err)
	}
	release()
	if err := <-waiterDone; err != nil {
		t.Errorf("waiter err = %v, want the derivative", err)
	}
}
