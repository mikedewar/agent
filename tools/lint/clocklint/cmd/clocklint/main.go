// Command clocklint runs the clocklint analyzer as a standalone binary so CI
// can `go install` it and invoke it like a linter. See package clocklint.
package main

import (
	"github.com/mikedewar/agent/tools/lint/clocklint"
	"golang.org/x/tools/go/analysis/singlechecker"
)

func main() { singlechecker.Main(clocklint.Analyzer) }
