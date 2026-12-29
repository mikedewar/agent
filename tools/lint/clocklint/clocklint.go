// Package clocklint hosts the analyzer that forbids direct use of the time
// package's wall-clock entry points outside internal/clock. Production code
// takes an internal/clock.Clock and the fake clock in internal/testkit/clock
// is swapped in by tests.
//
// Exemptions:
//   - The internal/clock package itself (where the exemption is unavoidable —
//     it wraps the real time package).
//   - *_test.go files (tests may use real time; the determinism rule is a
//     property of production code paths).
package clocklint

import (
	"go/ast"
	"go/types"
	"strings"

	"golang.org/x/tools/go/analysis"
)

// Analyzer is the go/analysis analyzer for the clock lint.
var Analyzer = &analysis.Analyzer{
	Name: "clocklint",
	Doc:  "forbid direct use of time.Now/Sleep/After/Tick/NewTimer/NewTicker outside internal/clock",
	Run:  run,
}

var forbidden = map[string]bool{
	"Now":       true,
	"Sleep":     true,
	"After":     true,
	"Tick":      true,
	"NewTimer":  true,
	"NewTicker": true,
}

func run(pass *analysis.Pass) (any, error) {
	if isExemptPackage(pass.Pkg.Path()) {
		return nil, nil
	}
	for _, file := range pass.Files {
		fname := pass.Fset.Position(file.Pos()).Filename
		if strings.HasSuffix(fname, "_test.go") {
			continue
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			name := sel.Sel.Name
			if !forbidden[name] {
				return true
			}
			ident, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			pkgName, ok := pass.TypesInfo.ObjectOf(ident).(*types.PkgName)
			if !ok {
				return true
			}
			if pkgName.Imported().Path() != "time" {
				return true
			}
			pass.ReportRangef(sel, "clocklint: time.%s is forbidden outside internal/clock; take a clock.Clock instead", name)
			return true
		})
	}
	return nil, nil
}

// isExemptPackage returns true for the one package allowed to call the real
// time clock: internal/clock, wherever it lives in the import path.
func isExemptPackage(importPath string) bool {
	return importPath == "internal/clock" ||
		strings.HasSuffix(importPath, "/internal/clock")
}
