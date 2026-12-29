package clock

import "time"

// Clock is the sole interface through which the module reads time. Production
// code depends on this type; tests swap in the fake clock from
// internal/testkit/clock. See plan/testing-strategy.md § Determinism
// conventions.
type Clock interface {
	Now() time.Time
	Sleep(d time.Duration)
	After(d time.Duration) <-chan time.Time
	NewTimer(d time.Duration) Timer
	NewTicker(d time.Duration) Ticker
}

// Timer is the subset of *time.Timer we rely on. Fakes return their own
// implementation; the real clock wraps time.Timer.
type Timer interface {
	// C returns the channel on which the current time is delivered.
	C() <-chan time.Time
	// Stop prevents the Timer from firing. It returns true if the call stops
	// the timer, false if the timer has already expired or been stopped.
	Stop() bool
	// Reset changes the timer to expire after duration d. Returns true if the
	// timer had been active, false if it had expired or been stopped.
	Reset(d time.Duration) bool
}

// Ticker is the subset of *time.Ticker we rely on.
type Ticker interface {
	// C returns the channel on which ticks are delivered.
	C() <-chan time.Time
	// Stop turns off the ticker. After Stop, no more ticks will be sent.
	Stop()
}

// System returns the real wall-clock Clock. This is the only constructor that
// may call time.Now and friends directly; everything else in the module takes
// a Clock and the CI clock lint enforces that.
func System() Clock { return systemClock{} }

type systemClock struct{}

func (systemClock) Now() time.Time                         { return time.Now() }
func (systemClock) Sleep(d time.Duration)                  { time.Sleep(d) }
func (systemClock) After(d time.Duration) <-chan time.Time { return time.After(d) }
func (systemClock) NewTimer(d time.Duration) Timer         { return systemTimer{time.NewTimer(d)} }
func (systemClock) NewTicker(d time.Duration) Ticker       { return systemTicker{time.NewTicker(d)} }

type systemTimer struct{ t *time.Timer }

func (s systemTimer) C() <-chan time.Time        { return s.t.C }
func (s systemTimer) Stop() bool                 { return s.t.Stop() }
func (s systemTimer) Reset(d time.Duration) bool { return s.t.Reset(d) }

type systemTicker struct{ t *time.Ticker }

func (s systemTicker) C() <-chan time.Time { return s.t.C }
func (s systemTicker) Stop()               { s.t.Stop() }
