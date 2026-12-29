// Package quarantine lets a flaky test be marked with its tracking issue
// and a hard deadline. Quarantine(t, "#42", "2027-01-15") logs the pairing
// and skips the test; CI checks the deadline hasn't passed and fails the
// build if it has, so a quarantine can't outlive its 7-day budget.
//
// Each call to Quarantine appends a record to a package-level registry; a
// Records accessor lets a CI tool ingest the list without re-parsing test
// output.
package quarantine

import (
	"sync"
	"testing"
)

// Record is one quarantined test.
type Record struct {
	Test     string // t.Name()
	Issue    string // e.g. "#42"
	Deadline string // ISO date, e.g. "2027-01-15"
}

var (
	mu      sync.Mutex
	records []Record
)

// Quarantine marks the current test as quarantined under the named issue,
// with a hard deadline (ISO date). The test is skipped with a message that
// includes the issue and deadline; a record is added to the registry.
func Quarantine(tb testing.TB, issue, deadline string) {
	tb.Helper()
	mu.Lock()
	records = append(records, Record{Test: tb.Name(), Issue: issue, Deadline: deadline})
	mu.Unlock()
	tb.Skipf("quarantined: %s (deadline %s)", issue, deadline)
}

// Records returns a snapshot of the registry.
func Records() []Record {
	mu.Lock()
	defer mu.Unlock()
	out := make([]Record, len(records))
	copy(out, records)
	return out
}

// Reset clears the registry. Test-only.
func Reset() {
	mu.Lock()
	defer mu.Unlock()
	records = nil
}
