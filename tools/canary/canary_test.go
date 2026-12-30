// Tests for the canary orchestrator: given a budget, a recorder,
// and an issue-filer, it records each scenario, diffs the result
// against the committed fixture, and files or updates a single
// `regression`-labelled issue when any scenario drifts.
//
// Issue #57: "On a new CLI version or drift, it opens or updates
// an issue labelled `regression` with the diff."

package canary

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeIssueFiler captures the one issue the canary would file.
type fakeIssueFiler struct {
	Label string
	Title string
	Body  string
	Calls int
}

func (f *fakeIssueFiler) FindOrCreate(_ context.Context, label, title, body string) error {
	f.Calls++
	f.Label = label
	f.Title = title
	f.Body = body
	return nil
}

func TestCanary_OpensIssueOnDrift(t *testing.T) {
	// Fixture dir layout: fixtures/<cli-version>/<scenario>.jsonl
	// matches internal/claudecode/testdata/<cli-version>/.
	dir := t.TempDir()
	fixtures := filepath.Join(dir, "fixtures", "2.1.220")
	if err := os.MkdirAll(fixtures, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	committed := `{"type":"system","subtype":"init","session_id":"ssn_FIXED","model":"claude-sonnet-5","tools":[]}
{"type":"result","subtype":"success","is_error":false,"num_turns":1}
`
	if err := os.WriteFile(filepath.Join(fixtures, "say-hi.jsonl"), []byte(committed), 0o644); err != nil {
		t.Fatalf("write committed: %v", err)
	}

	// The fresh recording changes `num_turns` from int to string: real
	// shape drift. The recorder is fake — it just returns the bytes.
	fresh := `{"type":"system","subtype":"init","session_id":"ssn_FIXED","model":"claude-sonnet-5","tools":[]}
{"type":"result","subtype":"success","is_error":false,"num_turns":"many"}
`
	rec := RecorderFunc(func(_ context.Context, scenario string) ([]byte, error) {
		if scenario != "say-hi" {
			t.Fatalf("recorder called with unexpected scenario %q", scenario)
		}
		return []byte(fresh), nil
	})

	filer := &fakeIssueFiler{}
	cfg := Config{
		CLIVersion:  "2.1.220",
		FixtureDir:  fixtures,
		Scenarios:   []string{"say-hi"},
		Budget:      NewBudget(5),
		Recorder:    rec,
		IssueFiler:  filer,
		IssueLabel:  "regression",
	}

	report, err := Run(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if report.DriftingScenarios != 1 {
		t.Errorf("DriftingScenarios = %d, want 1", report.DriftingScenarios)
	}
	if filer.Calls != 1 {
		t.Errorf("IssueFiler called %d times, want 1", filer.Calls)
	}
	if filer.Label != "regression" {
		t.Errorf("Label = %q, want regression", filer.Label)
	}
	if !strings.Contains(filer.Title, "2.1.220") {
		t.Errorf("Title missing CLI version: %q", filer.Title)
	}
	if !strings.Contains(filer.Body, "say-hi") {
		t.Errorf("Body missing scenario name: %q", filer.Body)
	}
	if !strings.Contains(filer.Body, "num_turns") {
		t.Errorf("Body missing drifted path num_turns: %q", filer.Body)
	}
}

// With no drift, the canary must NOT file any issue. This is the
// common case on every weekly run.
func TestCanary_SilentOnNoDrift(t *testing.T) {
	dir := t.TempDir()
	fixtures := filepath.Join(dir, "fixtures", "2.1.220")
	if err := os.MkdirAll(fixtures, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	fixture := `{"type":"system","subtype":"init","session_id":"ssn_FIXED","model":"claude-sonnet-5"}
{"type":"result","subtype":"success","is_error":false,"num_turns":1}
`
	if err := os.WriteFile(filepath.Join(fixtures, "say-hi.jsonl"), []byte(fixture), 0o644); err != nil {
		t.Fatalf("write committed: %v", err)
	}

	// Recorder returns a byte-for-byte match. (Values can differ as long
	// as shape doesn't, but byte-identical is the easiest no-drift case.)
	rec := RecorderFunc(func(_ context.Context, _ string) ([]byte, error) {
		return []byte(fixture), nil
	})

	filer := &fakeIssueFiler{}
	cfg := Config{
		CLIVersion: "2.1.220",
		FixtureDir: fixtures,
		Scenarios:  []string{"say-hi"},
		Budget:     NewBudget(5),
		Recorder:   rec,
		IssueFiler: filer,
		IssueLabel: "regression",
	}
	report, err := Run(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if report.DriftingScenarios != 0 {
		t.Errorf("DriftingScenarios = %d, want 0", report.DriftingScenarios)
	}
	if filer.Calls != 0 {
		t.Errorf("IssueFiler called %d times on no drift, want 0", filer.Calls)
	}
}

// When the budget runs out mid-way through scenarios, Run must stop
// and return ErrBudgetExceeded, and MUST NOT file a regression issue
// (budget exhaustion is operator error, not CLI drift).
func TestCanary_StopsOnBudgetExhaustion(t *testing.T) {
	dir := t.TempDir()
	fixtures := filepath.Join(dir, "fixtures", "2.1.220")
	if err := os.MkdirAll(fixtures, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	fixture := `{"type":"result","subtype":"success"}` + "\n"
	for _, name := range []string{"a", "b", "c"} {
		if err := os.WriteFile(filepath.Join(fixtures, name+".jsonl"), []byte(fixture), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	rec := RecorderFunc(func(_ context.Context, _ string) ([]byte, error) {
		return []byte(fixture), nil
	})
	filer := &fakeIssueFiler{}
	cfg := Config{
		CLIVersion: "2.1.220",
		FixtureDir: fixtures,
		Scenarios:  []string{"a", "b", "c"},
		Budget:     NewBudget(2), // only enough for 2 of 3
		Recorder:   rec,
		IssueFiler: filer,
		IssueLabel: "regression",
	}
	_, err := Run(context.Background(), cfg)
	if err == nil {
		t.Fatalf("Run with insufficient budget must fail")
	}
	// Budget error, not a regression — don't file an issue.
	if filer.Calls != 0 {
		t.Errorf("IssueFiler called %d times on budget exhaustion, want 0", filer.Calls)
	}
}
