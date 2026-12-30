package nightly

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Report summarises a nightly run: suites executed, performance
// budgets, and specific failures.
type Report struct {
	StartedAt time.Time
	EndedAt   time.Time
	Host      string
	GitSHA    string
	Suites    []SuiteResult
	Budgets   []BudgetResult
	Failures  []Failure
}

// SuiteResult is one logical test batch.
type SuiteResult struct {
	Name        string
	Passed      int
	Failed      int
	Skipped     int
	DurationSec int
}

// Budget is a declared performance limit from
// docs/performance-budgets.md.
type Budget struct {
	Name      string
	Value     float64
	Tolerance float64
	Unit      string
	Test      string
}

// BudgetResult is a Budget joined to one observed measurement.
type BudgetResult struct {
	Name      string
	Observed  float64
	Budget    float64
	Tolerance float64
	Unit      string
	OK        bool
}

// Failure is one failing test within a suite.
type Failure struct {
	Suite    string
	TestName string
	Message  string
}

// OK is the aggregate pass/fail for the whole report: every suite is
// clean AND every budget is within tolerance.
func (r Report) OK() bool {
	for _, s := range r.Suites {
		if s.Failed > 0 {
			return false
		}
	}
	for _, b := range r.Budgets {
		if !b.OK {
			return false
		}
	}
	return true
}

// EvaluateBudget checks one observed value against a Budget. OK means
// observed <= budget + tolerance; a reading inside the tolerance band
// above the budget is still a pass, by design (the band is for
// measurement noise, not a free raise of the ceiling).
func EvaluateBudget(b Budget, observed float64) BudgetResult {
	ceiling := b.Value + b.Tolerance
	return BudgetResult{
		Name:      b.Name,
		Observed:  observed,
		Budget:    b.Value,
		Tolerance: b.Tolerance,
		Unit:      b.Unit,
		OK:        observed <= ceiling,
	}
}

// FormatMarkdown renders r as the nightly Markdown report pasted
// into PRs/issues. Deterministic across runs with identical input.
func FormatMarkdown(r Report) string {
	var b bytes.Buffer
	status := "PASS"
	if !r.OK() {
		status = "FAIL"
	}
	fmt.Fprintf(&b, "# Nightly report — %s\n\n", status)
	fmt.Fprintf(&b, "Host: `%s`  \n", r.Host)
	if len(r.GitSHA) >= 7 {
		fmt.Fprintf(&b, "Commit: `%s`  \n", r.GitSHA[:7])
	} else {
		fmt.Fprintf(&b, "Commit: `%s`  \n", r.GitSHA)
	}
	if !r.StartedAt.IsZero() {
		fmt.Fprintf(&b, "Started: `%s`  \n", r.StartedAt.UTC().Format(time.RFC3339))
	}
	if !r.EndedAt.IsZero() {
		fmt.Fprintf(&b, "Ended:   `%s`  \n", r.EndedAt.UTC().Format(time.RFC3339))
	}
	b.WriteString("\n")

	b.WriteString("## Suites\n\n")
	b.WriteString("| Suite | Pass | Fail | Skip | Duration |\n")
	b.WriteString("|---|---:|---:|---:|---:|\n")
	for _, s := range r.Suites {
		fmt.Fprintf(&b, "| `%s` | %d | %d | %d | %s |\n",
			s.Name, s.Passed, s.Failed, s.Skipped, formatDuration(s.DurationSec))
	}
	b.WriteString("\n")

	b.WriteString("## Performance budgets\n\n")
	b.WriteString("| Budget | Observed | Budget | Tolerance | Status |\n")
	b.WriteString("|---|---:|---:|---:|:---:|\n")
	for _, bud := range r.Budgets {
		status := "✅"
		if !bud.OK {
			status = "❌"
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | ±%s | %s |\n",
			bud.Name,
			formatNum(bud.Observed, bud.Unit),
			formatNum(bud.Budget, bud.Unit),
			formatNum(bud.Tolerance, bud.Unit),
			status,
		)
	}
	b.WriteString("\n")

	if len(r.Failures) > 0 {
		b.WriteString("## Failing tests\n\n")
		for _, f := range r.Failures {
			fmt.Fprintf(&b, "- `%s` / `%s` — %s\n", f.Suite, f.TestName, f.Message)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func formatDuration(sec int) string {
	if sec >= 3600 {
		h := sec / 3600
		m := (sec % 3600) / 60
		s := sec % 60
		return fmt.Sprintf("%dh%02dm%02ds", h, m, s)
	}
	if sec >= 60 {
		return fmt.Sprintf("%dm%02ds", sec/60, sec%60)
	}
	return fmt.Sprintf("%ds", sec)
}

func formatNum(v float64, unit string) string {
	if unit == "" {
		if v == float64(int(v)) {
			return fmt.Sprintf("%d", int(v))
		}
		return fmt.Sprintf("%.2f", v)
	}
	if v == float64(int(v)) {
		return fmt.Sprintf("%d%s", int(v), unit)
	}
	return fmt.Sprintf("%.2f%s", v, unit)
}

// IssueFiler is the subset of tools/canary.GHIssueFiler the nightly
// code uses, declared here so wire-ups and tests can stub it
// independently of canary.
type IssueFiler interface {
	FindOrCreate(ctx context.Context, label, title, body string) error
}

// FileRegressionIssue opens or updates a single `regression`-labelled
// GitHub issue when the report fails. A clean report is a no-op.
// Label and title are stable so repeat failures land as comments on
// the same open issue rather than flooding the tracker.
func FileRegressionIssue(ctx context.Context, filer IssueFiler, r Report) error {
	if filer == nil {
		return fmt.Errorf("nightly: FileRegressionIssue: filer is nil")
	}
	if r.OK() {
		return nil
	}
	title := "Nightly regression: Pi suite failed"
	body := formatIssueBody(r)
	return filer.FindOrCreate(ctx, "regression", title, body)
}

func formatIssueBody(r Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "The Pi nightly suite (`make test-nightly`) reported a failure on `%s`", r.Host)
	if r.GitSHA != "" {
		if len(r.GitSHA) >= 7 {
			fmt.Fprintf(&b, " at `%s`", r.GitSHA[:7])
		} else {
			fmt.Fprintf(&b, " at `%s`", r.GitSHA)
		}
	}
	b.WriteString(".\n\n")

	var failingSuites []string
	for _, s := range r.Suites {
		if s.Failed > 0 {
			failingSuites = append(failingSuites, s.Name)
		}
	}
	sort.Strings(failingSuites)
	if len(failingSuites) > 0 {
		b.WriteString("**Failing suites:** ")
		for i, name := range failingSuites {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "`%s`", name)
		}
		b.WriteString("\n\n")
	}

	var failingBudgets []BudgetResult
	for _, bud := range r.Budgets {
		if !bud.OK {
			failingBudgets = append(failingBudgets, bud)
		}
	}
	if len(failingBudgets) > 0 {
		b.WriteString("**Failing budgets:**\n")
		for _, bud := range failingBudgets {
			fmt.Fprintf(&b, "- `%s`: observed %s, budget %s ±%s\n",
				bud.Name,
				formatNum(bud.Observed, bud.Unit),
				formatNum(bud.Budget, bud.Unit),
				formatNum(bud.Tolerance, bud.Unit),
			)
		}
		b.WriteString("\n")
	}

	if len(r.Failures) > 0 {
		b.WriteString("**Failing tests:**\n")
		for _, f := range r.Failures {
			fmt.Fprintf(&b, "- `%s` / `%s` — %s\n", f.Suite, f.TestName, f.Message)
		}
		b.WriteString("\n")
	}

	b.WriteString("Full report is attached to the nightly run output under `/var/lib/agentd-test/reports/`.\n")
	return b.String()
}
