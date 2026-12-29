package clock_test

import (
	"testing"
	"time"

	"github.com/mikedewar/agent/internal/clock"
)

// TestSystemClock_WrapsRealTime exercises every System() method just enough
// to prove the wrappers delegate to the standard time package. We don't
// assert on the real wall clock's values (that's flaky) — we only check that
// Now advances, Sleep returns, and the Timer/Ticker channels deliver.
func TestSystemClock_WrapsRealTime(t *testing.T) {
	t.Parallel()
	c := clock.System()

	before := c.Now()
	c.Sleep(2 * time.Millisecond)
	after := c.Now()
	if !after.After(before) {
		t.Fatalf("Now did not advance after Sleep: before=%v after=%v", before, after)
	}

	<-c.After(1 * time.Millisecond)

	tm := c.NewTimer(1 * time.Millisecond)
	<-tm.C()
	if tm.Reset(1 * time.Millisecond); false {
		t.Fatal("unreachable")
	}
	<-tm.C()
	tm.Stop()

	tk := c.NewTicker(1 * time.Millisecond)
	<-tk.C()
	tk.Stop()
}
