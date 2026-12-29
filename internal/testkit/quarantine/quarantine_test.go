package quarantine_test

import (
	"testing"

	"github.com/mikedewar/agent/internal/testkit/quarantine"
)

// TestQuarantine_RecordsIssueAndDeadline calls Quarantine with a known issue
// and deadline from inside a sub-test, then asserts the registry picked it
// up. Golden-style: the record's three fields must appear verbatim.
func TestQuarantine_RecordsIssueAndDeadline(t *testing.T) {
	t.Cleanup(quarantine.Reset)
	quarantine.Reset()

	var innerName string
	t.Run("flaky_under_quarantine", func(t *testing.T) {
		innerName = t.Name()
		quarantine.Quarantine(t, "#42", "2027-01-15")
		// If Quarantine Skips (as the real impl does), the lines below never
		// run — but the parent still sees the record. If the stub doesn't
		// Skip, the assertion below will still run inside the sub-test.
		if !t.Skipped() {
			t.Error("quarantine did not skip the test")
		}
	})

	rec := quarantine.Records()
	if len(rec) != 1 {
		t.Fatalf("Records() has %d entries, want 1: %v", len(rec), rec)
	}
	r := rec[0]
	if r.Issue != "#42" {
		t.Errorf("Issue = %q, want %q", r.Issue, "#42")
	}
	if r.Deadline != "2027-01-15" {
		t.Errorf("Deadline = %q, want %q", r.Deadline, "2027-01-15")
	}
	if r.Test != innerName {
		t.Errorf("Test = %q, want %q", r.Test, innerName)
	}
}
