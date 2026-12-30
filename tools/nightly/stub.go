package nightly

import (
	"context"
	"time"
)

// Report summarises a nightly run: suites executed, performance
// budgets, and specific failures. Filled in by issue #58.
type Report struct {
	StartedAt time.Time
	EndedAt   time.Time
	Host      string
	GitSHA    string
	Suites    []SuiteResult
	Budgets   []BudgetResult
	Failures  []Failure
}

// SuiteResult is one logical test batch (test-pi, test-nightly-slow,
// fuzz-extended, ...). DurationSec is wall-clock, not CPU time.
type SuiteResult struct {
	Name        string
	Passed      int
	Failed      int
	Skipped     int
	DurationSec int
}

// Budget is a declared performance limit from docs/performance-budgets.md.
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

// OK is the aggregate pass/fail for the whole report.
func (r Report) OK() bool { panic("nightly: not implemented (see issue #58)") }

// FormatMarkdown renders r as the Markdown report pasted into
// PRs/issues.
func FormatMarkdown(r Report) string { panic("nightly: not implemented (see issue #58)") }

// EvaluateBudget checks one observed value against a Budget.
func EvaluateBudget(b Budget, observed float64) BudgetResult {
	panic("nightly: not implemented (see issue #58)")
}

// IssueFiler is the subset of tools/canary.GHIssueFiler the nightly
// code uses; declared here so the nightly package doesn't
// unconditionally pull in canary's dependencies at test time.
type IssueFiler interface {
	FindOrCreate(ctx context.Context, label, title, body string) error
}

// FileRegressionIssue opens or updates the nightly regression issue
// via filer. A clean report is a no-op.
func FileRegressionIssue(ctx context.Context, filer IssueFiler, r Report) error {
	panic("nightly: not implemented (see issue #58)")
}
