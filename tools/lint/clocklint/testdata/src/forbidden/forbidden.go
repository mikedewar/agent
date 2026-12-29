package forbidden

import "time"

func useNow() time.Time {
	return time.Now() // want `clocklint: time\.Now is forbidden outside internal/clock; take a clock.Clock instead`
}

func useSleep() {
	time.Sleep(time.Second) // want `clocklint: time\.Sleep is forbidden outside internal/clock; take a clock.Clock instead`
}

func useAfter() <-chan time.Time {
	return time.After(time.Second) // want `clocklint: time\.After is forbidden outside internal/clock; take a clock.Clock instead`
}

func useNewTimer() *time.Timer {
	return time.NewTimer(time.Second) // want `clocklint: time\.NewTimer is forbidden outside internal/clock; take a clock.Clock instead`
}

func useNewTicker() *time.Ticker {
	return time.NewTicker(time.Second) // want `clocklint: time\.NewTicker is forbidden outside internal/clock; take a clock.Clock instead`
}

func useTick() <-chan time.Time {
	return time.Tick(time.Second) // want `clocklint: time\.Tick is forbidden outside internal/clock; take a clock.Clock instead`
}

// time.Parse, time.Date, time.Duration etc. are fine and must not be flagged.
func ok() time.Time {
	return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
}
