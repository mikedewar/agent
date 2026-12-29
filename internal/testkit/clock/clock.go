// Package clock provides a deterministic fake implementation of
// internal/clock.Clock. Tests call Advance(d) to drive time forward;
// BlockUntil(n) waits for n goroutines to be parked in Sleep/After/timer/ticker
// calls so test code can advance the fake clock without racing with the code
// under test.
package clock

import (
	"sort"
	"sync"
	"time"

	modclock "github.com/mikedewar/agent/internal/clock"
)

// Fake is a deterministic Clock. Zero value is not usable; use New.
type Fake struct {
	mu      sync.Mutex
	cond    *sync.Cond
	now     time.Time
	waiters []*waiter
	// seq records registration order so ties on deadline are broken
	// deterministically (earlier-registered waiter fires first).
	seq uint64
}

// waiter is one parked caller. It is either a one-shot (Sleep/After/Timer)
// or a recurring tick (Ticker). Delivery is done by the owner of the fake
// clock inside Advance; Fake never calls out while holding mu.
type waiter struct {
	when     time.Time
	seq      uint64
	interval time.Duration // 0 for one-shot
	ch       chan time.Time
	stopped  bool
}

// New returns a Fake whose initial Now() is start.
func New(start time.Time) *Fake {
	f := &Fake{now: start}
	f.cond = sync.NewCond(&f.mu)
	return f
}

// Now returns the current fake time.
func (f *Fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// Sleep blocks until the fake clock has advanced by d.
func (f *Fake) Sleep(d time.Duration) {
	ch := f.register(d, 0)
	<-ch
}

// After returns a channel that receives the current fake time after d has
// elapsed on the fake clock.
func (f *Fake) After(d time.Duration) <-chan time.Time {
	return f.register(d, 0)
}

// NewTimer returns a Timer backed by the fake clock.
func (f *Fake) NewTimer(d time.Duration) modclock.Timer {
	f.mu.Lock()
	defer f.mu.Unlock()
	w := f.registerLocked(d, 0)
	return &fakeTimer{f: f, w: w}
}

// NewTicker returns a Ticker backed by the fake clock.
func (f *Fake) NewTicker(d time.Duration) modclock.Ticker {
	if d <= 0 {
		panic("fakeclock: NewTicker with non-positive duration")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	w := f.registerLocked(d, d)
	return &fakeTicker{f: f, w: w}
}

// Advance moves the fake clock forward by d, firing any timers/tickers whose
// deadline has passed, in deadline order (ties broken by registration order).
// Delivery happens outside the lock so test callbacks on the channel can't
// deadlock the clock.
func (f *Fake) Advance(d time.Duration) {
	if d < 0 {
		panic("fakeclock: Advance with negative duration")
	}
	f.mu.Lock()
	target := f.now.Add(d)

	for {
		// Pick every waiter due at or before target, in deadline-then-seq order.
		var due []*waiter
		for _, w := range f.waiters {
			if !w.stopped && !w.when.After(target) {
				due = append(due, w)
			}
		}
		if len(due) == 0 {
			f.now = target
			f.mu.Unlock()
			return
		}
		sort.SliceStable(due, func(i, j int) bool {
			if !due[i].when.Equal(due[j].when) {
				return due[i].when.Before(due[j].when)
			}
			return due[i].seq < due[j].seq
		})

		// Advance virtual time to the first due waiter so delivered channels
		// carry the deadline they fired at, not the Advance target.
		fireAt := due[0].when
		// Collect all waiters with exactly fireAt to deliver as one batch,
		// preserving deterministic order.
		var batch []*waiter
		for _, w := range due {
			if w.when.Equal(fireAt) {
				batch = append(batch, w)
			}
		}

		// Update bookkeeping before releasing the lock so a BlockUntil waking
		// after delivery sees the right parked count.
		f.now = fireAt
		for _, w := range batch {
			if w.interval > 0 {
				// Reschedule ticker for the next tick.
				w.when = w.when.Add(w.interval)
			} else {
				f.removeLocked(w)
			}
		}

		// Deliver without the lock held.
		f.mu.Unlock()
		for _, w := range batch {
			w.ch <- fireAt
		}
		f.mu.Lock()
	}
}

// BlockUntil blocks until at least n goroutines are parked waiting on the
// fake clock (Sleep, After, Timer.C, Ticker.C). "Parked" here means
// registered; one-shot waiters are removed on delivery and tickers are
// re-counted each tick.
func (f *Fake) BlockUntil(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for f.parkedLocked() < n {
		f.cond.Wait()
	}
}

func (f *Fake) parkedLocked() int {
	n := 0
	for _, w := range f.waiters {
		if !w.stopped {
			n++
		}
	}
	return n
}

func (f *Fake) register(d, interval time.Duration) chan time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	w := f.registerLocked(d, interval)
	return w.ch
}

func (f *Fake) registerLocked(d, interval time.Duration) *waiter {
	// Tickers buffer generously so a single Advance(d) that crosses N
	// intervals delivers N ticks (deterministic-countable, unlike the
	// real time.Ticker which silently drops under backpressure).
	// One-shot waiters only ever receive a single value, so buf=1 suffices.
	buf := 1
	if interval > 0 {
		buf = 1 << 14
	}
	w := &waiter{
		when:     f.now.Add(d),
		seq:      f.seq,
		interval: interval,
		ch:       make(chan time.Time, buf),
	}
	f.seq++
	f.waiters = append(f.waiters, w)
	f.cond.Broadcast()
	return w
}

func (f *Fake) removeLocked(target *waiter) {
	for i, w := range f.waiters {
		if w == target {
			f.waiters = append(f.waiters[:i], f.waiters[i+1:]...)
			return
		}
	}
}

func (f *Fake) stop(target *waiter) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if target.stopped {
		return false
	}
	// A one-shot timer is "active" if it is still registered; a ticker is
	// active until Stop is called.
	active := false
	for _, w := range f.waiters {
		if w == target {
			active = true
			break
		}
	}
	target.stopped = true
	if active {
		f.removeLocked(target)
	}
	return active
}

func (f *Fake) reset(target *waiter, d time.Duration) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	wasActive := false
	for _, w := range f.waiters {
		if w == target {
			wasActive = true
			break
		}
	}
	target.stopped = false
	target.when = f.now.Add(d)
	target.seq = f.seq
	f.seq++
	if !wasActive {
		f.waiters = append(f.waiters, target)
	}
	f.cond.Broadcast()
	return wasActive
}

// fakeTimer is the Timer returned by Fake.NewTimer.
type fakeTimer struct {
	f *Fake
	w *waiter
}

func (t *fakeTimer) C() <-chan time.Time        { return t.w.ch }
func (t *fakeTimer) Stop() bool                 { return t.f.stop(t.w) }
func (t *fakeTimer) Reset(d time.Duration) bool { return t.f.reset(t.w, d) }

// fakeTicker is the Ticker returned by Fake.NewTicker.
type fakeTicker struct {
	f *Fake
	w *waiter
}

func (t *fakeTicker) C() <-chan time.Time { return t.w.ch }
func (t *fakeTicker) Stop()               { t.f.stop(t.w) }
