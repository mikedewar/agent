// Package leakcheck provides two assertions tests schedule via t.Cleanup:
//
//   - AssertNoLeakedProcesses tracks every *exec.Cmd handed to it and, at
//     test end, asserts that none are still running. Catches the common
//     bug where a subprocess test forgets a kill path.
//   - AssertNoLeakedGoroutines wraps go.uber.org/goleak so a single
//     one-line call at the end of a test fails on any goroutine that
//     wasn't present at test start.
package leakcheck

import (
	"os/exec"
	"sync"
	"testing"

	"go.uber.org/goleak"
)

// Tracker records child processes so AssertNoLeakedProcesses can report
// leaks. Create one at the top of a test, pass it to code that spawns
// children, and schedule tracker.Assert() via t.Cleanup.
type Tracker struct {
	tb       testing.TB
	mu       sync.Mutex
	children []*exec.Cmd
	asserted bool
}

// NewTracker returns an empty tracker and schedules Assert via t.Cleanup.
func NewTracker(tb testing.TB) *Tracker {
	tb.Helper()
	t := &Tracker{tb: tb}
	tb.Cleanup(t.Assert)
	return t
}

// Track records a *exec.Cmd whose exit the test is responsible for.
func (t *Tracker) Track(cmd *exec.Cmd) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.children = append(t.children, cmd)
}

// Assert fails the test if any tracked child is still running. Safe to
// call multiple times — second and subsequent calls are no-ops.
func (t *Tracker) Assert() {
	t.tb.Helper()
	t.mu.Lock()
	if t.asserted {
		t.mu.Unlock()
		return
	}
	t.asserted = true
	children := append([]*exec.Cmd(nil), t.children...)
	t.mu.Unlock()
	for _, cmd := range children {
		if cmd.Process == nil {
			continue
		}
		// Signal 0 probes liveness without affecting the process.
		if err := cmd.Process.Signal(syscallSignalZero); err == nil {
			t.tb.Errorf("leakcheck: child pid=%d (%s) still running at test end",
				cmd.Process.Pid, cmd.Path)
		}
	}
}

// goleakState is the per-test state captured by AssertNoLeakedGoroutines.
type goleakState struct {
	options []goleak.Option
	checked bool
}

var (
	goleakMu     sync.Mutex
	goleakState_ map[testing.TB]*goleakState = map[testing.TB]*goleakState{}
)

// AssertNoLeakedGoroutines must be called at the very start of a test. It
// schedules a t.Cleanup that fails if any goroutine not in the snapshot is
// still running at test end.
func AssertNoLeakedGoroutines(tb testing.TB) {
	tb.Helper()
	st := &goleakState{
		options: []goleak.Option{
			// The testing framework starts its own background goroutines; ignore
			// anything that originates in testing or runtime bookkeeping.
			goleak.IgnoreTopFunction("testing.(*T).Parallel"),
			goleak.IgnoreTopFunction("testing.tRunner.func1"),
			goleak.IgnoreCurrent(),
		},
	}
	goleakMu.Lock()
	goleakState_[tb] = st
	goleakMu.Unlock()
	tb.Cleanup(func() { runGoleak(tb) })
}

// MustCheckNow runs the goroutine-leak check immediately against the
// snapshot taken by the most recent AssertNoLeakedGoroutines call. It's a
// test-only sync point so tests can assert the check fires without
// depending on t.Cleanup ordering. Fails via tb if a leaked goroutine is
// found.
func MustCheckNow(tb testing.TB) {
	tb.Helper()
	runGoleak(tb)
}

func runGoleak(tb testing.TB) {
	tb.Helper()
	goleakMu.Lock()
	st, ok := goleakState_[tb]
	goleakMu.Unlock()
	if !ok {
		return
	}
	goleakMu.Lock()
	if st.checked {
		goleakMu.Unlock()
		return
	}
	st.checked = true
	goleakMu.Unlock()
	if err := goleak.Find(st.options...); err != nil {
		tb.Errorf("leakcheck: leaked goroutine(s): %v", err)
	}
}
