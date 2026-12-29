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
	"testing"
)

// Tracker records child processes so AssertNoLeakedProcesses can report
// leaks. Create one at the top of a test, pass it to code that spawns
// children, and schedule tracker.Assert() via t.Cleanup.
type Tracker struct {
	tb       testing.TB
	children []*exec.Cmd
}

// NewTracker returns an empty tracker and schedules Assert via t.Cleanup.
func NewTracker(tb testing.TB) *Tracker {
	tb.Helper()
	t := &Tracker{tb: tb}
	tb.Cleanup(t.Assert)
	return t
}

// Track records a *exec.Cmd whose exit the test is responsible for.
func (t *Tracker) Track(cmd *exec.Cmd) { t.children = append(t.children, cmd) }

// Assert fails the test if any tracked child is still running. Called
// automatically at test end via t.Cleanup.
//
// Stub.
func (t *Tracker) Assert() {
	t.tb.Helper()
	// Intentionally empty in the stub so the leak-detection test fails on
	// its own assertion (not here).
}

// AssertNoLeakedGoroutines must be called at the very start of a test. It
// snapshots the current goroutine set and schedules a t.Cleanup that fails
// if any goroutine not in the snapshot is still running at test end.
//
// Stub.
func AssertNoLeakedGoroutines(tb testing.TB) {
	tb.Helper()
	// Stub — goroutine capture happens in the real implementation.
	_ = tb
}

// MustCheckNow runs the goroutine-leak check immediately against the
// snapshot taken by the most recent AssertNoLeakedGoroutines call. It's a
// test-only sync point so tests can assert the check fires without
// depending on t.Cleanup ordering. Fails via tb if a leaked goroutine is
// found.
//
// Stub.
func MustCheckNow(tb testing.TB) {
	tb.Helper()
	_ = tb
}
