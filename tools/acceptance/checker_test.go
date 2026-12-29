package acceptance_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mikedewar/agent/tools/acceptance"
)

// TestChecker_FailsOnMissingTest reports the row as broken when one of
// its referenced tests never appears in the `go test -json` events.
func TestChecker_FailsOnMissingTest(t *testing.T) {
	t.Parallel()
	matrix := acceptance.Matrix{Rows: []acceptance.Row{
		{ID: "AE-1", Section: "Agent execution", Criterion: "Sessions run.", Tests: []string{"TestSessionsRun", "TestSessionsNope"}, Level: "L0", Issue: "#1", Status: acceptance.StatusPassing},
	}}
	results := acceptance.Results{
		L0L1: map[string]acceptance.TestResult{
			"TestSessionsRun": {Name: "TestSessionsRun", Pass: true},
		},
	}
	rep := acceptance.Check(matrix, results)
	if rep.OK {
		t.Fatalf("OK = true, want false: %+v", rep)
	}
	if len(rep.Issues) != 1 {
		t.Fatalf("Issues = %d, want 1: %+v", len(rep.Issues), rep.Issues)
	}
	iss := rep.Issues[0]
	if iss.RowID != "AE-1" || iss.Reason != acceptance.ReasonMissing || iss.Test != "TestSessionsNope" {
		t.Errorf("issue = %+v", iss)
	}
}

// TestChecker_FailsOnFailedTest reports the row as broken when a
// referenced test ran but failed.
func TestChecker_FailsOnFailedTest(t *testing.T) {
	t.Parallel()
	matrix := acceptance.Matrix{Rows: []acceptance.Row{
		{ID: "AE-1", Section: "Agent execution", Criterion: "Sessions run.", Tests: []string{"TestSessionsRun"}, Level: "L1", Issue: "#1", Status: acceptance.StatusPassing},
	}}
	results := acceptance.Results{
		L0L1: map[string]acceptance.TestResult{
			"TestSessionsRun": {Name: "TestSessionsRun", Pass: false},
		},
	}
	rep := acceptance.Check(matrix, results)
	if rep.OK {
		t.Fatalf("OK = true, want false: %+v", rep)
	}
	if rep.Issues[0].Reason != acceptance.ReasonFailed {
		t.Errorf("Reason = %q, want %q", rep.Issues[0].Reason, acceptance.ReasonFailed)
	}
}

// TestChecker_PassesWhenAllPresentAndPassed is the happy path.
func TestChecker_PassesWhenAllPresentAndPassed(t *testing.T) {
	t.Parallel()
	matrix := acceptance.Matrix{Rows: []acceptance.Row{
		{ID: "AE-1", Section: "Agent execution", Criterion: "a.", Tests: []string{"TestA"}, Level: "L0", Issue: "#1", Status: acceptance.StatusPassing},
		{ID: "AE-2", Section: "Agent execution", Criterion: "b.", Tests: []string{"TestB1", "TestB2"}, Level: "L1", Issue: "#1", Status: acceptance.StatusPassing},
	}}
	results := acceptance.Results{
		L0L1: map[string]acceptance.TestResult{
			"TestA":  {Name: "TestA", Pass: true},
			"TestB1": {Name: "TestB1", Pass: true},
			"TestB2": {Name: "TestB2", Pass: true},
		},
	}
	rep := acceptance.Check(matrix, results)
	if !rep.OK {
		t.Fatalf("OK = false: %+v", rep)
	}
}

// TestChecker_L2L4RowsUseRecordedResults covers that L2–L4 rows read
// their test results from the recorded files keyed by level, not the
// live `go test -json` output (which never runs those levels in CI).
func TestChecker_L2L4RowsUseRecordedResults(t *testing.T) {
	t.Parallel()
	matrix := acceptance.Matrix{Rows: []acceptance.Row{
		{ID: "AE-1", Section: "Agent execution", Criterion: "L2 one.", Tests: []string{"TestPi"}, Level: "L2", Issue: "#1", Status: acceptance.StatusPassing},
		{ID: "AE-2", Section: "Agent execution", Criterion: "L3 one.", Tests: []string{"TestCanary"}, Level: "L3", Issue: "#1", Status: acceptance.StatusPassing},
		{ID: "AE-3", Section: "Agent execution", Criterion: "L4 one.", Tests: []string{"RexLayout"}, Level: "L4", Issue: "#1", Status: acceptance.StatusPassing},
	}}
	// Live L0/L1 results don't mention any of these test names — if the
	// checker queries the wrong source, every row fails.
	results := acceptance.Results{
		L0L1: map[string]acceptance.TestResult{},
		Recorded: map[string]map[string]acceptance.TestResult{
			"L2": {"TestPi": {Name: "TestPi", Pass: true}},
			"L3": {"TestCanary": {Name: "TestCanary", Pass: true}},
			"L4": {"RexLayout": {Name: "RexLayout", Pass: true}},
		},
	}
	rep := acceptance.Check(matrix, results)
	if !rep.OK {
		t.Fatalf("OK = false: %+v", rep)
	}
	// Now flip a recorded result and expect the matching row to fail.
	results.Recorded["L2"]["TestPi"] = acceptance.TestResult{Name: "TestPi", Pass: false}
	rep = acceptance.Check(matrix, results)
	if rep.OK {
		t.Fatalf("OK = true after L2 flip, want false")
	}
	if rep.Issues[0].RowID != "AE-1" || rep.Issues[0].Reason != acceptance.ReasonFailed {
		t.Errorf("issue = %+v", rep.Issues[0])
	}
}

// TestChecker_PendingRowsWithoutTestsAreAllowed: rows for unbuilt
// features (status=pending, no tests listed) are accepted so the
// matrix can be authored ahead of the implementation.
func TestChecker_PendingRowsWithoutTestsAreAllowed(t *testing.T) {
	t.Parallel()
	matrix := acceptance.Matrix{Rows: []acceptance.Row{
		{ID: "AE-1", Section: "Agent execution", Criterion: "future.", Tests: nil, Level: "L1", Issue: "#99", Status: acceptance.StatusPending},
	}}
	rep := acceptance.Check(matrix, acceptance.Results{})
	if !rep.OK {
		t.Fatalf("OK = false: %+v", rep)
	}
}

// TestChecker_PendingRowWithTestsStillChecked: if a pending row lists
// tests, they are still verified — otherwise the matrix would let a
// typo'd test name slip past review unnoticed.
func TestChecker_PendingRowWithTestsStillChecked(t *testing.T) {
	t.Parallel()
	matrix := acceptance.Matrix{Rows: []acceptance.Row{
		{ID: "AE-1", Section: "Agent execution", Criterion: "listed.", Tests: []string{"TestTypo"}, Level: "L0", Issue: "#1", Status: acceptance.StatusPending},
	}}
	rep := acceptance.Check(matrix, acceptance.Results{})
	if rep.OK {
		t.Fatalf("OK = true, want false (pending but test missing)")
	}
}

// TestLoadJSONResults reads a tiny stream of go-test-json events and
// aggregates per-test pass/fail outcomes.
func TestLoadJSONResults(t *testing.T) {
	t.Parallel()
	events := strings.Join([]string{
		`{"Time":"2026-12-29T10:00:00Z","Action":"run","Package":"a","Test":"TestA"}`,
		`{"Time":"2026-12-29T10:00:00Z","Action":"pass","Package":"a","Test":"TestA","Elapsed":0.01}`,
		`{"Time":"2026-12-29T10:00:00Z","Action":"run","Package":"a","Test":"TestB"}`,
		`{"Time":"2026-12-29T10:00:00Z","Action":"fail","Package":"a","Test":"TestB","Elapsed":0.01}`,
		`{"Time":"2026-12-29T10:00:00Z","Action":"skip","Package":"a","Test":"TestC","Elapsed":0.00}`,
		`{"Time":"2026-12-29T10:00:00Z","Action":"pass","Package":"b","Test":"TestA/subtest","Elapsed":0.00}`,
	}, "\n")
	dir := t.TempDir()
	path := filepath.Join(dir, "results.json")
	if err := os.WriteFile(path, []byte(events), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := acceptance.LoadJSONResults(path)
	if err != nil {
		t.Fatalf("LoadJSONResults: %v", err)
	}
	if res, ok := got["TestA"]; !ok || !res.Pass {
		t.Errorf("TestA = %+v, want {Pass:true}", res)
	}
	if res, ok := got["TestB"]; !ok || res.Pass {
		t.Errorf("TestB = %+v, want {Pass:false}", res)
	}
	// Skipped tests are recorded as present but not passing: a skip
	// never satisfies a matrix row.
	if res, ok := got["TestC"]; !ok || res.Pass {
		t.Errorf("TestC = %+v, want present and not passing", res)
	}
	// Subtest events roll up to the parent name as well (matrix rows
	// reference the parent, never subtest paths).
	if res, ok := got["TestA"]; !ok || !res.Pass {
		t.Errorf("parent rollup lost: %+v", res)
	}
}
