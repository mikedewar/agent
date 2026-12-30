package nightly_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/mikedewar/agent/tools/canary"
	"github.com/mikedewar/agent/tools/nightly"
)

// fakeGHRunner captures gh invocations so we can assert on them without
// shelling out. Scripted stdout per command verb; errors optional.
type fakeGHRunner struct {
	listStdout []byte
	listErr    error
	calls      [][]string
	stdins     [][]byte
}

func (f *fakeGHRunner) Run(_ context.Context, args []string, stdin []byte) ([]byte, []byte, error) {
	f.calls = append(f.calls, append([]string(nil), args...))
	f.stdins = append(f.stdins, append([]byte(nil), stdin...))
	if len(args) >= 2 && args[0] == "issue" && args[1] == "list" {
		return f.listStdout, nil, f.listErr
	}
	return nil, nil, nil
}

// TestNightly_OpensRegressionIssueOnFailure proves: a nightly report
// with at least one failure uses the shared GH filer with label
// "regression" and a stable title, body contains the failing suite and
// failing budget. A clean report files nothing.
func TestNightly_OpensRegressionIssueOnFailure(t *testing.T) {
	t.Parallel()

	rep := nightly.Report{
		Host:   "pi-diane",
		GitSHA: "ddb42a6",
		Suites: []nightly.SuiteResult{
			{Name: "test-pi", Passed: 37, Failed: 0},
			{Name: "test-nightly-slow", Passed: 4, Failed: 1},
		},
		Budgets: []nightly.BudgetResult{
			{Name: "turn_overhead_ms", Observed: 142, Budget: 120, Tolerance: 15, OK: false},
		},
		Failures: []nightly.Failure{
			{Suite: "test-nightly-slow", TestName: "TestPiJetStream_InProgressHoldsTwoHours", Message: "redelivered after 7201s"},
		},
	}

	runner := &fakeGHRunner{listStdout: []byte("[]")}
	filer := &canary.GHIssueFiler{Runner: runner}

	if err := nightly.FileRegressionIssue(context.Background(), filer, rep); err != nil {
		t.Fatalf("FileRegressionIssue: %v", err)
	}

	if len(runner.calls) < 2 {
		t.Fatalf("expected at least list + create calls, got %d", len(runner.calls))
	}
	// First call: issue list filtered by regression label.
	if runner.calls[0][0] != "issue" || runner.calls[0][1] != "list" {
		t.Errorf("first call should be `gh issue list`, got %v", runner.calls[0])
	}
	foundLabel := false
	for i, a := range runner.calls[0] {
		if a == "--label" && i+1 < len(runner.calls[0]) && runner.calls[0][i+1] == "regression" {
			foundLabel = true
		}
	}
	if !foundLabel {
		t.Errorf("list call did not filter by --label regression: %v", runner.calls[0])
	}
	// Second call: issue create with --title containing "Nightly".
	createCall := runner.calls[1]
	if createCall[0] != "issue" || createCall[1] != "create" {
		t.Errorf("second call should be `gh issue create`, got %v", createCall)
	}
	title := ""
	for i, a := range createCall {
		if a == "--title" && i+1 < len(createCall) {
			title = createCall[i+1]
		}
	}
	if !strings.Contains(title, "Nightly") {
		t.Errorf("create title missing 'Nightly': %q", title)
	}
	body := string(runner.stdins[1])
	for _, want := range []string{"test-nightly-slow", "TestPiJetStream_InProgressHoldsTwoHours", "turn_overhead_ms", "pi-diane", "ddb42a6"} {
		if !strings.Contains(body, want) {
			t.Errorf("issue body missing %q\nbody=%s", want, body)
		}
	}

	// Clean report: filer must NOT be invoked.
	cleanRunner := &fakeGHRunner{listStdout: []byte("[]")}
	cleanFiler := &canary.GHIssueFiler{Runner: cleanRunner}
	clean := nightly.Report{
		Suites:  []nightly.SuiteResult{{Name: "test-pi", Passed: 3}},
		Budgets: []nightly.BudgetResult{{Name: "a", OK: true}},
	}
	if err := nightly.FileRegressionIssue(context.Background(), cleanFiler, clean); err != nil {
		t.Fatalf("FileRegressionIssue(clean): %v", err)
	}
	if len(cleanRunner.calls) != 0 {
		t.Errorf("clean report must not invoke gh, got %v", cleanRunner.calls)
	}

	// Filer error surfaces.
	errRunner := &fakeGHRunner{listErr: errors.New("boom")}
	errFiler := &canary.GHIssueFiler{Runner: errRunner}
	if err := nightly.FileRegressionIssue(context.Background(), errFiler, rep); err == nil {
		t.Errorf("expected error when runner errs")
	}
}
