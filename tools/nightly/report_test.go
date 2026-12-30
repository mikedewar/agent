package nightly_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mikedewar/agent/tools/nightly"
)

// TestNightlyReport_FormatGolden builds a fixed Report and compares the
// rendered Markdown against the golden under testdata/. Update with
// -update when the shape changes intentionally.
func TestNightlyReport_FormatGolden(t *testing.T) {
	t.Parallel()

	rep := nightly.Report{
		StartedAt: time.Date(2026, 12, 30, 2, 0, 0, 0, time.UTC),
		EndedAt:   time.Date(2026, 12, 30, 2, 17, 42, 0, time.UTC),
		Host:      "pi-diane",
		GitSHA:    "ddb42a620f84d3467df9cabc5c72ed41cb2c413e",
		Suites: []nightly.SuiteResult{
			{Name: "test-pi", Passed: 37, Failed: 0, Skipped: 1, DurationSec: 184},
			{Name: "test-nightly-slow", Passed: 4, Failed: 1, Skipped: 0, DurationSec: 7261},
			{Name: "fuzz-extended", Passed: 6, Failed: 0, Skipped: 0, DurationSec: 1800},
		},
		Budgets: []nightly.BudgetResult{
			{Name: "boot_time_ms", Observed: 820, Budget: 1000, Tolerance: 100, OK: true},
			{Name: "turn_overhead_ms", Observed: 142, Budget: 120, Tolerance: 15, OK: false},
			{Name: "stream_overhead_bytes", Observed: 168, Budget: 200, Tolerance: 20, OK: true},
			{Name: "mem_per_session_mb", Observed: 46, Budget: 50, Tolerance: 4, OK: true},
		},
		Failures: []nightly.Failure{
			{Suite: "test-nightly-slow", TestName: "TestPiJetStream_InProgressHoldsTwoHours", Message: "redelivered after 7201s (expected no redelivery)"},
		},
	}

	got := nightly.FormatMarkdown(rep)

	goldenPath := filepath.Join("testdata", "report_golden.md")
	if os.Getenv("UPDATE_GOLDENS") == "1" {
		if err := os.WriteFile(goldenPath, []byte(got), 0o644); err != nil {
			t.Fatalf("write golden: %v", err)
		}
	}
	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if got != string(want) {
		// Best-effort diff summary for the error message.
		t.Errorf("report markdown mismatch (run with UPDATE_GOLDENS=1 to accept)\n--- got ---\n%s\n--- want ---\n%s", got, string(want))
		return
	}

	// Sanity: must mention the headline counts somewhere.
	for _, s := range []string{"pi-diane", "ddb42a6", "turn_overhead_ms", "TestPiJetStream_InProgressHoldsTwoHours"} {
		if !strings.Contains(got, s) {
			t.Errorf("golden is missing %q", s)
		}
	}
}
