package canary

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Recorder re-records one scenario against the real CLI, returning
// the redacted stream-json. It's a seam so the canary can be tested
// without a live CLI — see RecorderFunc below for the fake used in
// tests.
type Recorder interface {
	Record(ctx context.Context, scenario string) ([]byte, error)
}

// RecorderFunc is an adapter so a plain func can satisfy Recorder.
type RecorderFunc func(ctx context.Context, scenario string) ([]byte, error)

// Record implements Recorder.
func (f RecorderFunc) Record(ctx context.Context, scenario string) ([]byte, error) {
	return f(ctx, scenario)
}

// IssueFiler opens or updates one GitHub issue by label. The weekly
// canary files at most one `regression` issue per run — the body
// lists every drifting scenario and the paths that changed.
type IssueFiler interface {
	FindOrCreate(ctx context.Context, label, title, body string) error
}

// Config drives one canary run.
type Config struct {
	// CLIVersion is the version string under which fixtures live, e.g.
	// "2.1.220" — the canary reads from
	// <FixtureDir>/<scenario>.jsonl and compares to a fresh recording.
	CLIVersion string
	// FixtureDir is the per-version fixture directory, resolved by the
	// caller (typically internal/claudecode/testdata/<CLIVersion>).
	FixtureDir string
	// Scenarios is the ordered list of scenario names (without the
	// ".jsonl" suffix) the canary should re-record.
	Scenarios []string
	// Budget caps the number of live CLI invocations this run may make.
	Budget *Budget
	// Recorder is the live-CLI driver. Tests supply RecorderFunc.
	Recorder Recorder
	// IssueFiler is invoked exactly once if any scenario drifts. Tests
	// supply a fake.
	IssueFiler IssueFiler
	// IssueLabel is the label the filer uses. Defaults to "regression".
	IssueLabel string
}

// Report summarises the outcome of one canary run.
type Report struct {
	Scenarios         int
	DriftingScenarios int
	// Drifts[scenario] = ordered changes detected.
	Drifts map[string][]Change
}

// Run executes the canary end to end. On drift, it files a single
// regression issue whose body lists every drifting scenario. On
// budget exhaustion it returns the budget error WITHOUT filing an
// issue — budget exhaustion is operator error, not CLI drift.
func Run(ctx context.Context, cfg Config) (Report, error) {
	label := cfg.IssueLabel
	if label == "" {
		label = "regression"
	}

	rep := Report{
		Scenarios: len(cfg.Scenarios),
		Drifts:    map[string][]Change{},
	}

	for _, scenario := range cfg.Scenarios {
		if err := cfg.Budget.Spend(ctx, 1); err != nil {
			return rep, err
		}
		fresh, err := cfg.Recorder.Record(ctx, scenario)
		if err != nil {
			return rep, fmt.Errorf("record %s: %w", scenario, err)
		}
		fixture, err := os.ReadFile(filepath.Join(cfg.FixtureDir, scenario+".jsonl"))
		if err != nil {
			return rep, fmt.Errorf("read fixture %s: %w", scenario, err)
		}
		changes, err := Diff(fixture, fresh)
		if err != nil {
			return rep, fmt.Errorf("diff %s: %w", scenario, err)
		}
		if len(changes) > 0 {
			rep.DriftingScenarios++
			rep.Drifts[scenario] = changes
		}
	}

	if rep.DriftingScenarios > 0 && cfg.IssueFiler != nil {
		title := fmt.Sprintf("L3 canary: stream-json drift against CLI %s", cfg.CLIVersion)
		body := formatIssueBody(cfg.CLIVersion, rep)
		if err := cfg.IssueFiler.FindOrCreate(ctx, label, title, body); err != nil {
			return rep, fmt.Errorf("file issue: %w", err)
		}
	}
	return rep, nil
}

func formatIssueBody(cliVersion string, rep Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "The weekly L3 canary (issue #57) found stream-json shape drift against the installed Claude CLI `%s`.\n\n", cliVersion)
	fmt.Fprintf(&b, "Drifting scenarios: %d / %d\n\n", rep.DriftingScenarios, rep.Scenarios)

	names := make([]string, 0, len(rep.Drifts))
	for name := range rep.Drifts {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Fprintf(&b, "## `%s`\n\n", name)
		for _, c := range rep.Drifts[name] {
			if c.Kind == ChangeTypeChanged {
				fmt.Fprintf(&b, "- `%s`: %s (`%s` → `%s`)\n", c.Path, c.Kind, c.FromType, c.ToType)
			} else {
				fmt.Fprintf(&b, "- `%s`: %s\n", c.Path, c.Kind)
			}
		}
		fmt.Fprintln(&b)
	}
	b.WriteString("Next step: update `internal/claudecode/VERSIONS.md` and re-record the affected fixtures test-first.\n")
	return b.String()
}
