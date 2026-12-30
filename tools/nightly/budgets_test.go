package nightly_test

import (
	"testing"

	"github.com/mikedewar/agent/tools/nightly"
)

// TestBudgets_ExceededFailsReport exercises the per-budget evaluator: a
// reading within budget+tolerance is OK, strictly outside tolerance is
// not. The report's overall OK flag is the AND of every budget's OK.
func TestBudgets_ExceededFailsReport(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		budget    nightly.Budget
		observed  float64
		wantOK    bool
		wantDelta float64
	}{
		{"within budget", nightly.Budget{Name: "boot_time_ms", Value: 1000, Tolerance: 100}, 820, true, -180},
		{"at ceiling (budget+tolerance)", nightly.Budget{Name: "boot_time_ms", Value: 1000, Tolerance: 100}, 1100, true, 100},
		{"just over ceiling", nightly.Budget{Name: "boot_time_ms", Value: 1000, Tolerance: 100}, 1101, false, 101},
		{"way over", nightly.Budget{Name: "turn_overhead_ms", Value: 120, Tolerance: 15}, 500, false, 380},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			result := nightly.EvaluateBudget(tc.budget, tc.observed)
			if result.OK != tc.wantOK {
				t.Errorf("OK=%v, want %v (observed=%v budget=%v tol=%v)", result.OK, tc.wantOK, tc.observed, tc.budget.Value, tc.budget.Tolerance)
			}
			if result.Observed != tc.observed {
				t.Errorf("Observed=%v, want %v", result.Observed, tc.observed)
			}
		})
	}

	// A report with any failing budget must fail overall.
	rep := nightly.Report{
		Budgets: []nightly.BudgetResult{
			{Name: "a", OK: true},
			{Name: "b", OK: true},
			{Name: "c", OK: false},
		},
	}
	if rep.OK() {
		t.Errorf("report with a failing budget reported OK")
	}
	// All budgets passing + no suite failures = OK.
	rep2 := nightly.Report{
		Suites:  []nightly.SuiteResult{{Name: "x", Passed: 1}},
		Budgets: []nightly.BudgetResult{{Name: "a", OK: true}},
	}
	if !rep2.OK() {
		t.Errorf("clean report reported not-OK")
	}
	// Any suite failure also fails overall.
	rep3 := nightly.Report{
		Suites:  []nightly.SuiteResult{{Name: "x", Failed: 1}},
		Budgets: []nightly.BudgetResult{{Name: "a", OK: true}},
	}
	if rep3.OK() {
		t.Errorf("report with a suite failure reported OK")
	}
}
