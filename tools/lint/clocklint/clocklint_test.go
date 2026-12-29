package clocklint_test

import (
	"testing"

	"github.com/mikedewar/agent/tools/lint/clocklint"
	"golang.org/x/tools/go/analysis/analysistest"
)

// TestClockLint_FlagsForbiddenCalls checks that the analyzer reports every
// forbidden time.* call in a package that lives outside internal/clock, and
// gives the right diagnostic kind for each.
func TestClockLint_FlagsForbiddenCalls(t *testing.T) {
	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, clocklint.Analyzer, "forbidden")
}

// TestClockLint_AllowsInsideClockPackage checks that the exempt location
// (internal/clock) is not flagged, even though it uses the same calls.
func TestClockLint_AllowsInsideClockPackage(t *testing.T) {
	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, clocklint.Analyzer, "allowed/internal/clock")
}
