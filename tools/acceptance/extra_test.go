package acceptance_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mikedewar/agent/tools/acceptance"
)

// TestParseMatrix_OpenError returns an error when the file does not
// exist, so the CLI's error message points at a real missing path
// rather than silently returning an empty matrix.
func TestParseMatrix_OpenError(t *testing.T) {
	t.Parallel()
	_, err := acceptance.ParseMatrix(filepath.Join(t.TempDir(), "does-not-exist.md"))
	if err == nil {
		t.Fatal("ParseMatrix on missing file = nil error")
	}
	if !strings.Contains(err.Error(), "open matrix") {
		t.Errorf("err = %v, want substring %q", err, "open matrix")
	}
}

// TestParseMatrix_HeaderWithoutAlignmentIsMalformed guards the fence
// around the table detector: a header line followed by data (no
// alignment row) must not silently produce rows.
func TestParseMatrix_HeaderWithoutAlignmentIsMalformed(t *testing.T) {
	t.Parallel()
	body := `| ID | Section | Criterion | Tests | Level | Issue | Status |
| AE-1 | Agent execution | x | T | L0 | #1 | passing |
`
	path := filepath.Join(t.TempDir(), "m.md")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	_, err := acceptance.ParseMatrix(path)
	if err == nil {
		t.Fatal("ParseMatrix = nil error, want 'expected alignment row'")
	}
	if !strings.Contains(err.Error(), "alignment row") {
		t.Errorf("err = %v, want substring %q", err, "alignment row")
	}
}

// TestParseMatrix_NonTableLinesIgnored confirms prose and other
// headings outside the table don't confuse the parser.
func TestParseMatrix_NonTableLinesIgnored(t *testing.T) {
	t.Parallel()
	body := `# Heading

Some words.

| ID | Section | Criterion | Tests | Level | Issue | Status |
|----|---------|-----------|-------|-------|-------|--------|
| AE-1 | S | c. | TestA | L0 | #1 | passing |

More prose after the table.
`
	path := filepath.Join(t.TempDir(), "m.md")
	os.WriteFile(path, []byte(body), 0o644)
	m, err := acceptance.ParseMatrix(path)
	if err != nil {
		t.Fatalf("ParseMatrix: %v", err)
	}
	if len(m.Rows) != 1 {
		t.Fatalf("Rows = %d, want 1", len(m.Rows))
	}
}

// TestLoadJSONResults_OpenError and TestLoadJSONResults_BadJSON cover
// the error paths on the results loader.
func TestLoadJSONResults_OpenError(t *testing.T) {
	t.Parallel()
	_, err := acceptance.LoadJSONResults(filepath.Join(t.TempDir(), "missing.json"))
	if err == nil {
		t.Fatal("LoadJSONResults missing = nil error")
	}
}

func TestLoadJSONResults_BadJSON(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "r.json")
	os.WriteFile(path, []byte("not json\n"), 0o644)
	_, err := acceptance.LoadJSONResults(path)
	if err == nil {
		t.Fatal("LoadJSONResults bad json = nil error")
	}
	if !strings.Contains(err.Error(), "decode event") {
		t.Errorf("err = %v, want 'decode event'", err)
	}
}

// TestLoadJSONResults_IgnoresPackageOnlyEvents proves package-scope
// events (no Test field) are skipped — they appear for every test
// package and would otherwise flood the result map.
func TestLoadJSONResults_IgnoresPackageOnlyEvents(t *testing.T) {
	t.Parallel()
	events := strings.Join([]string{
		`{"Action":"start","Package":"a"}`,
		`{"Action":"pass","Package":"a","Elapsed":0.1}`,
	}, "\n") + "\n"
	path := filepath.Join(t.TempDir(), "r.json")
	os.WriteFile(path, []byte(events), 0o644)
	got, err := acceptance.LoadJSONResults(path)
	if err != nil {
		t.Fatalf("LoadJSONResults: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("got = %v, want empty", got)
	}
}

// TestLoadJSONResults_FailedSubtestWinsOverPassedParent: a subtest that
// fails must not be overwritten by the parent's own pass event — a
// parent passes only when all its subtests pass, but the stream order
// is implementation-defined, so the loader must preserve the "fail"
// state once seen.
func TestLoadJSONResults_FailedSubtestWinsOverPassedParent(t *testing.T) {
	t.Parallel()
	events := strings.Join([]string{
		`{"Action":"fail","Package":"a","Test":"TestParent/sub","Elapsed":0.01}`,
		`{"Action":"pass","Package":"a","Test":"TestParent","Elapsed":0.02}`,
	}, "\n") + "\n"
	path := filepath.Join(t.TempDir(), "r.json")
	os.WriteFile(path, []byte(events), 0o644)
	got, _ := acceptance.LoadJSONResults(path)
	if res, ok := got["TestParent"]; !ok || res.Pass {
		t.Errorf("TestParent = %+v, want present and failing", res)
	}
}

// TestExtractDesignDocCriteria_OpenError returns an error for a
// missing design-doc path.
func TestExtractDesignDocCriteria_OpenError(t *testing.T) {
	t.Parallel()
	_, err := acceptance.ExtractDesignDocCriteria(filepath.Join(t.TempDir(), "missing.typ"))
	if err == nil {
		t.Fatal("ExtractDesignDocCriteria = nil error on missing file")
	}
}

// TestExtractDesignDocCriteria_NoChapter returns a specific error when
// the design doc is missing the acceptance-criteria chapter.
func TestExtractDesignDocCriteria_NoChapter(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "d.typ")
	os.WriteFile(path, []byte("= Something else\n\n- bullet\n"), 0o644)
	_, err := acceptance.ExtractDesignDocCriteria(path)
	if err == nil || !strings.Contains(err.Error(), "Acceptance criteria") {
		t.Errorf("err = %v, want chapter-missing error", err)
	}
}

// TestExtractDesignDocCriteria_StopsAtNextChapter: bullets after the
// next `= Chapter` heading must not leak into the result.
func TestExtractDesignDocCriteria_StopsAtNextChapter(t *testing.T) {
	t.Parallel()
	body := `= Acceptance criteria

== Agent execution
- One.
- Two.

= Next chapter

== Something
- Three.
`
	path := filepath.Join(t.TempDir(), "d.typ")
	os.WriteFile(path, []byte(body), 0o644)
	c, err := acceptance.ExtractDesignDocCriteria(path)
	if err != nil {
		t.Fatalf("ExtractDesignDocCriteria: %v", err)
	}
	if len(c) != 2 {
		t.Fatalf("got %d criteria, want 2: %+v", len(c), c)
	}
	if c[0].Text != "One." || c[1].Text != "Two." {
		t.Errorf("criteria = %+v", c)
	}
}

// TestExtractDesignDocCriteria_SkipsBulletsBeforeSection: bullets that
// appear after `= Acceptance criteria` but before any `== Section`
// heading have no section to attach to and are discarded.
func TestExtractDesignDocCriteria_SkipsBulletsBeforeSection(t *testing.T) {
	t.Parallel()
	body := `= Acceptance criteria

- orphan bullet

== Agent execution
- Real one.
`
	path := filepath.Join(t.TempDir(), "d.typ")
	os.WriteFile(path, []byte(body), 0o644)
	c, err := acceptance.ExtractDesignDocCriteria(path)
	if err != nil {
		t.Fatalf("ExtractDesignDocCriteria: %v", err)
	}
	if len(c) != 1 {
		t.Fatalf("got %d criteria, want 1 (orphan dropped): %+v", len(c), c)
	}
}

// TestCheck_RecordedForLevelAbsent: an L2 row whose recorded file is
// absent surfaces as a missing-test issue — we never pretend L2+ is
// green when we have no evidence.
func TestCheck_RecordedForLevelAbsent(t *testing.T) {
	t.Parallel()
	matrix := acceptance.Matrix{Rows: []acceptance.Row{
		{ID: "AE-1", Section: "s", Criterion: "c.", Tests: []string{"TestL2"}, Level: "L2", Issue: "#1", Status: acceptance.StatusPassing},
	}}
	rep := acceptance.Check(matrix, acceptance.Results{Recorded: map[string]map[string]acceptance.TestResult{}})
	if rep.OK {
		t.Fatal("OK = true, want false when recorded level data missing")
	}
	if rep.Issues[0].Reason != acceptance.ReasonMissing {
		t.Errorf("Reason = %q, want missing", rep.Issues[0].Reason)
	}
}
