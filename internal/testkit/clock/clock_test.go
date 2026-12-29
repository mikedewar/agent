package clock_test

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	fakeclock "github.com/mikedewar/agent/internal/testkit/clock"
)

// epoch is the canonical start-of-fake-time used by these tests. Picked so
// that comparing against time.Time{} zero values in buggy implementations
// shows up loudly.
var epoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// TestFakeClock_AdvanceFiresTimersInOrder asserts that Advance delivers to
// timers in strictly ascending deadline order, with ties broken by
// registration order, and that each timer's channel carries the fake-clock
// time at which it fired (not the time at which Advance returned).
func TestFakeClock_AdvanceFiresTimersInOrder(t *testing.T) {
	t.Parallel()
	c := fakeclock.New(epoch)

	t50 := c.NewTimer(50 * time.Millisecond)
	t10a := c.NewTimer(10 * time.Millisecond)
	t10b := c.NewTimer(10 * time.Millisecond) // ties broken by registration
	t30 := c.NewTimer(30 * time.Millisecond)
	for name, tm := range map[string]any{"t50": t50, "t10a": t10a, "t10b": t10b, "t30": t30} {
		if tm == nil {
			t.Fatalf("NewTimer %s returned nil", name)
		}
	}

	c.Advance(100 * time.Millisecond)

	got := []struct {
		name string
		when time.Time
	}{
		{"t10a", recv(t, t10a.C())},
		{"t10b", recv(t, t10b.C())},
		{"t30", recv(t, t30.C())},
		{"t50", recv(t, t50.C())},
	}
	want := []time.Time{
		epoch.Add(10 * time.Millisecond),
		epoch.Add(10 * time.Millisecond),
		epoch.Add(30 * time.Millisecond),
		epoch.Add(50 * time.Millisecond),
	}
	for i, g := range got {
		if !g.when.Equal(want[i]) {
			t.Errorf("timer %s: fired at %v, want %v", g.name, g.when, want[i])
		}
	}
	if now := c.Now(); !now.Equal(epoch.Add(100 * time.Millisecond)) {
		t.Errorf("Now after Advance = %v, want %v", now, epoch.Add(100*time.Millisecond))
	}
}

// TestFakeClock_BlockUntilWaiters covers the sync contract needed to drive
// code under test without racing it: BlockUntil(n) returns only once n
// goroutines are parked inside Sleep/After/Timer.C/Ticker.C.
func TestFakeClock_BlockUntilWaiters(t *testing.T) {
	t.Parallel()
	c := fakeclock.New(epoch)

	var wake atomic.Int32
	done := make(chan struct{})

	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })

	recvOrStop := func(ch <-chan time.Time) {
		if ch == nil {
			<-stop
			return
		}
		select {
		case <-ch:
		case <-stop:
		}
	}

	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); c.Sleep(100 * time.Millisecond); wake.Add(1) }()
	go func() { defer wg.Done(); recvOrStop(c.After(200 * time.Millisecond)); wake.Add(1) }()
	go func() {
		defer wg.Done()
		tm := c.NewTimer(300 * time.Millisecond)
		if tm == nil {
			<-stop
			return
		}
		recvOrStop(tm.C())
		wake.Add(1)
	}()

	go func() { wg.Wait(); close(done) }()

	// A real BlockUntil blocks until 3 waiters are parked; the stub returns
	// immediately, so this check may pass trivially on the stub. The point is
	// that under the real implementation, wake must still be 0.
	c.BlockUntil(3)
	if n := wake.Load(); n != 0 {
		t.Fatalf("wake count after BlockUntil but before Advance = %d, want 0", n)
	}

	c.Advance(300 * time.Millisecond)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("goroutines did not wake after Advance (got %d/3)", wake.Load())
	}
	if n := wake.Load(); n != 3 {
		t.Fatalf("wake count after full Advance = %d, want 3", n)
	}
}

// TestFakeClock_TickerFiresPerInterval asserts a ticker fires once per
// interval crossed, not per Advance call, and that Stop halts delivery.
func TestFakeClock_TickerFiresPerInterval(t *testing.T) {
	t.Parallel()
	c := fakeclock.New(epoch)

	tk := c.NewTicker(10 * time.Millisecond)
	if tk == nil {
		t.Fatal("NewTicker returned nil")
	}

	c.Advance(35 * time.Millisecond)
	ticks := drain(tk.C())
	if len(ticks) != 3 {
		t.Fatalf("ticks after 35ms = %d, want 3", len(ticks))
	}
	want := []time.Time{
		epoch.Add(10 * time.Millisecond),
		epoch.Add(20 * time.Millisecond),
		epoch.Add(30 * time.Millisecond),
	}
	for i, g := range ticks {
		if !g.Equal(want[i]) {
			t.Errorf("tick %d = %v, want %v", i, g, want[i])
		}
	}

	tk.Stop()
	c.Advance(100 * time.Millisecond)
	if extra := drain(tk.C()); len(extra) != 0 {
		t.Fatalf("ticks after Stop = %d, want 0", len(extra))
	}
}

// TestFakeClock_ConcurrentWaitersRaceFree exercises many goroutines racing to
// register timers and tickers while another advances the clock. Runs under
// -race in CI.
func TestFakeClock_ConcurrentWaitersRaceFree(t *testing.T) {
	t.Parallel()
	c := fakeclock.New(epoch)

	const n = 64
	done := make(chan struct{}, n)
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	for i := 0; i < n; i++ {
		d := time.Duration(1+i%8) * time.Millisecond
		go func() {
			tm := c.NewTimer(d)
			if tm == nil {
				<-stop
				return
			}
			select {
			case <-tm.C():
				done <- struct{}{}
			case <-stop:
			}
		}()
	}

	c.BlockUntil(n)
	c.Advance(10 * time.Millisecond)

	deadline := time.After(2 * time.Second)
	for i := 0; i < n; i++ {
		select {
		case <-done:
		case <-deadline:
			t.Fatalf("timed out waiting for timer %d of %d", i, n)
		}
	}
}

// TestFakeClock_TimerStopAndReset covers the Timer.Stop/Reset paths. Stop on
// an active timer removes it from the schedule; Reset re-arms it; Stop on an
// already-fired or already-stopped timer returns false.
func TestFakeClock_TimerStopAndReset(t *testing.T) {
	t.Parallel()
	c := fakeclock.New(epoch)

	tm := c.NewTimer(10 * time.Millisecond)
	if !tm.Stop() {
		t.Fatal("Stop on active timer returned false")
	}
	if tm.Stop() {
		t.Fatal("Stop on already-stopped timer returned true")
	}
	c.Advance(100 * time.Millisecond)
	select {
	case v := <-tm.C():
		t.Fatalf("stopped timer still fired at %v", v)
	default:
	}

	if tm.Reset(5 * time.Millisecond) {
		t.Fatal("Reset on stopped timer returned wasActive=true")
	}
	c.Advance(10 * time.Millisecond)
	fire := recv(t, tm.C())
	if want := epoch.Add(105 * time.Millisecond); !fire.Equal(want) {
		t.Fatalf("reset timer fired at %v, want %v", fire, want)
	}

	// Reset on an active timer returns true.
	tm2 := c.NewTimer(50 * time.Millisecond)
	if !tm2.Reset(10 * time.Millisecond) {
		t.Fatal("Reset on active timer returned false")
	}
}

func recv(t *testing.T, ch <-chan time.Time) time.Time {
	t.Helper()
	select {
	case v := <-ch:
		return v
	default:
		t.Fatalf("expected value on channel, got none")
		return time.Time{}
	}
}

func drain(ch <-chan time.Time) []time.Time {
	var out []time.Time
	for {
		select {
		case v := <-ch:
			out = append(out, v)
		default:
			return out
		}
	}
}
