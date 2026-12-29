// Package clock provides a deterministic fake implementation of
// internal/clock.Clock. Tests call Advance(d) to drive time forward;
// BlockUntil(n) waits for n goroutines to be parked in Sleep/After/timer/ticker
// calls so test code can advance the fake clock without racing with the code
// under test.
//
// Scaffold only — the real behaviour arrives in the implementation commit for
// issue #55. All public methods currently panic or return zero values so the
// failing tests committed first can anchor the behaviour we want.
package clock

import (
	"time"

	modclock "github.com/mikedewar/agent/internal/clock"
)

// Fake is a deterministic Clock. Zero value is not usable; use New.
type Fake struct{}

// New returns a Fake whose initial Now() is epoch. Scaffold only.
func New(_ time.Time) *Fake { return &Fake{} }

// Now returns the current fake time. Scaffold only.
func (f *Fake) Now() time.Time { return time.Time{} }

// Sleep blocks until the fake clock has advanced by d. Scaffold only.
func (f *Fake) Sleep(_ time.Duration) {}

// After returns a channel that receives the current fake time after d has
// elapsed on the fake clock. Scaffold only.
func (f *Fake) After(_ time.Duration) <-chan time.Time { return nil }

// NewTimer returns a Timer backed by the fake clock. Scaffold only.
func (f *Fake) NewTimer(_ time.Duration) modclock.Timer { return nil }

// NewTicker returns a Ticker backed by the fake clock. Scaffold only.
func (f *Fake) NewTicker(_ time.Duration) modclock.Ticker { return nil }

// Advance moves the fake clock forward by d, firing any timers/tickers whose
// deadline has passed, in deterministic order (earliest first; ties broken by
// registration order). Scaffold only.
func (f *Fake) Advance(_ time.Duration) {}

// BlockUntil blocks until at least n goroutines are parked waiting on the
// fake clock (Sleep, After, Timer.C, Ticker.C). Scaffold only.
func (f *Fake) BlockUntil(_ int) {}
