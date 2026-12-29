// Package clock exercises the exempt location rule: inside any
// .../internal/clock package, direct time.* use is allowed because that is
// the one place the real wall clock is read.
package clock

import "time"

func Now() time.Time                         { return time.Now() }
func Sleep(d time.Duration)                  { time.Sleep(d) }
func After(d time.Duration) <-chan time.Time { return time.After(d) }
func NewTimer(d time.Duration) *time.Timer   { return time.NewTimer(d) }
func NewTicker(d time.Duration) *time.Ticker { return time.NewTicker(d) }
func Tick(d time.Duration) <-chan time.Time  { return time.Tick(d) }
