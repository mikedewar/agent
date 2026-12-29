// Command acceptance checks the acceptance matrix against a run of
// `go test -json` plus any committed recorded-results files.
//
// Usage:
//
//	acceptance -matrix docs/acceptance-matrix.md \
//	           -results build/results.json \
//	           -recorded tools/acceptance/testdata/recorded
//
// Exit status 0 on success, 1 on any issue.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/mikedewar/agent/tools/acceptance"
)

func main() {
	matrixPath := flag.String("matrix", "docs/acceptance-matrix.md", "path to the acceptance matrix")
	resultsPath := flag.String("results", "", "path to `go test -json` output (L0/L1); empty = only check recorded levels")
	recordedDir := flag.String("recorded", "tools/acceptance/testdata/recorded", "directory of recorded <level>-results.json files")
	designDoc := flag.String("design-doc", "docs/go-agent-harness-design-v1.11.typ", "path to the design doc; disables extraction when empty")
	flag.Parse()

	if err := run(*matrixPath, *resultsPath, *recordedDir, *designDoc); err != nil {
		fmt.Fprintln(os.Stderr, "acceptance:", err)
		os.Exit(1)
	}
}

func run(matrixPath, resultsPath, recordedDir, designDoc string) error {
	m, err := acceptance.ParseMatrix(matrixPath)
	if err != nil {
		return err
	}

	if designDoc != "" {
		criteria, err := acceptance.ExtractDesignDocCriteria(designDoc)
		if err != nil {
			return err
		}
		if err := checkDesignDocCoverage(m, criteria); err != nil {
			return err
		}
	}

	results := acceptance.Results{Recorded: map[string]map[string]acceptance.TestResult{}}
	if resultsPath != "" {
		results.L0L1, err = acceptance.LoadJSONResults(resultsPath)
		if err != nil {
			return err
		}
	}
	if recordedDir != "" {
		if err := loadRecorded(recordedDir, &results); err != nil {
			return err
		}
	}

	rep := acceptance.Check(m, results)
	if !rep.OK {
		for _, iss := range rep.Issues {
			fmt.Fprintf(os.Stderr, "  %s: test %q %s\n", iss.RowID, iss.Test, iss.Reason)
		}
		return fmt.Errorf("%d matrix row(s) failed", len(rep.Issues))
	}
	fmt.Fprintf(os.Stderr, "acceptance: %d rows OK\n", len(m.Rows))
	return nil
}

func loadRecorded(dir string, results *acceptance.Results) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read recorded dir: %w", err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		for _, level := range []string{"L2", "L3", "L4"} {
			prefix := level + "-results.json"
			if name == prefix {
				res, err := acceptance.LoadJSONResults(filepath.Join(dir, name))
				if err != nil {
					return fmt.Errorf("load %s: %w", name, err)
				}
				results.Recorded[level] = res
			}
		}
	}
	return nil
}

func checkDesignDocCoverage(m acceptance.Matrix, criteria []acceptance.DesignDocCriterion) error {
	have := map[string]bool{}
	for _, r := range m.Rows {
		have[r.Section+"\x00"+r.Criterion] = true
	}
	var missing []string
	for _, c := range criteria {
		if !have[c.Section+"\x00"+c.Text] {
			missing = append(missing, fmt.Sprintf("%s: %s", c.Section, c.Text))
		}
	}
	if len(missing) > 0 {
		for _, m := range missing {
			fmt.Fprintln(os.Stderr, "  missing matrix row for:", m)
		}
		return fmt.Errorf("%d design-doc criteria have no matrix row", len(missing))
	}
	return nil
}
