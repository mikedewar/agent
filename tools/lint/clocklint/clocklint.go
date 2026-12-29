// Package clocklint hosts the analyzer that forbids direct use of the time
// package's wall-clock entry points outside internal/clock. It is wired into
// CI by #54 and consumed as a binary from the tools/lint/clocklint/cmd/
// subcommand. Scaffold only — the real analyzer is added in the
// implementation commit for #55.
package clocklint

import "golang.org/x/tools/go/analysis"

// Analyzer is the go/analysis analyzer for the clock lint.
var Analyzer = &analysis.Analyzer{
	Name: "clocklint",
	Doc:  "forbid direct use of time.Now/Sleep/After/Tick/NewTimer/NewTicker outside internal/clock",
	Run:  run,
}

func run(_ *analysis.Pass) (any, error) { return nil, nil }
