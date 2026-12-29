package leakcheck_test

import (
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/mikedewar/agent/internal/testkit/leakcheck"
)

// TestLeakCheck_DetectsLeakedChild spawns a child that lives longer than
// the test, hands it to the tracker, and asserts Assert() flags it.
func TestLeakCheck_DetectsLeakedChild(t *testing.T) {
	t.Parallel()

	// Use a captured TB so we can see the failure the tracker would have
	// raised on the real test.
	rec := newRecorder(t)
	tr := leakcheck.NewTracker(rec)

	cmd := exec.Command("sleep", "3")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start sleep: %v", err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	tr.Track(cmd)

	// Assert runs automatically via the Cleanup scheduled in NewTracker.
	// Call it manually so we can observe the failure inside this test.
	tr.Assert()
	rec.mustHaveFailed("leaked child")
}

// TestGoleak_DetectsLeakedGoroutine starts an obviously-leaking goroutine
// and asserts AssertNoLeakedGoroutines reports it.
func TestGoleak_DetectsLeakedGoroutine(t *testing.T) {
	t.Parallel()
	rec := newRecorder(t)

	leakcheck.AssertNoLeakedGoroutines(rec)

	// Spawn a goroutine that will still be alive at the t.Cleanup point.
	var wg sync.WaitGroup
	wg.Add(1)
	done := make(chan struct{})
	go func() {
		defer wg.Done()
		<-done
	}()
	t.Cleanup(func() {
		close(done)
		wg.Wait()
	})

	// Give the scheduler a moment so the goroutine is in a stable parked
	// state before Cleanup fires.
	time.Sleep(10 * time.Millisecond)

	// The t.Cleanup queue is LIFO: our close(done) runs first (registered
	// after), then the recorder's internal cleanup will dump a failure if
	// any extra goroutine is present. We can't observe that here without
	// re-entering Cleanup, so set a separate assertion: trigger recorder
	// evaluation now by calling an explicit API the real implementation
	// exposes for sync-point testing.
	leakcheck.MustCheckNow(rec)
	rec.mustHaveFailed("leaked goroutine")
}

type recorder struct {
	testing.TB
	t      *testing.T
	failed bool
}

func newRecorder(t *testing.T) *recorder { return &recorder{TB: t, t: t} }

func (r *recorder) Errorf(string, ...any) { r.failed = true }
func (r *recorder) Fatalf(string, ...any) { r.failed = true }
func (r *recorder) Fail()                 { r.failed = true }
func (r *recorder) FailNow()              { r.failed = true }
func (r *recorder) Helper()               { r.t.Helper() }
func (r *recorder) Cleanup(f func())      { r.t.Cleanup(f) }
func (r *recorder) TempDir() string       { return r.t.TempDir() }

func (r *recorder) mustHaveFailed(name string) {
	r.t.Helper()
	if !r.failed {
		r.t.Fatalf("leakcheck %s: expected failure, got none", name)
	}
}
