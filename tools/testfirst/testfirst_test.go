package testfirst_test

import (
	"strings"
	"testing"

	"github.com/mikedewar/agent/tools/testfirst"
)

// TestClassify_ProductionChangeWithoutTestFails is the baseline: a PR
// that edits a non-test .go file but no _test.go file in the same
// package must fail the gate.
func TestTestFirstCheck_FailsWhenOnlyNonTestGoChanged(t *testing.T) {
	t.Parallel()
	files := []testfirst.ChangedFile{
		{Path: "internal/mcpshim/shim.go", Status: "M"},
	}
	v := testfirst.Classify(files, testfirst.Options{})
	if v.OK {
		t.Fatalf("expected failure, got OK (%+v)", v)
	}
	if len(v.MissingTests) != 1 || v.MissingTests[0] != "internal/mcpshim" {
		t.Fatalf("MissingTests = %v, want [internal/mcpshim]", v.MissingTests)
	}
}

// TestClassify_ProductionChangeWithTestPasses: a matching _test.go
// change in the same package satisfies the gate.
func TestTestFirstCheck_PassesWithTests(t *testing.T) {
	t.Parallel()
	files := []testfirst.ChangedFile{
		{Path: "internal/mcpshim/shim.go", Status: "M"},
		{Path: "internal/mcpshim/shim_test.go", Status: "M"},
	}
	v := testfirst.Classify(files, testfirst.Options{})
	if !v.OK {
		t.Fatalf("expected OK, got %+v", v)
	}
}

// TestClassify_TestInSubpackageDoesNotSatisfy: a test file in a sibling
// package does NOT cover a production change in another package. The
// pairing must be package-local.
func TestClassify_TestInSubpackageDoesNotSatisfy(t *testing.T) {
	t.Parallel()
	files := []testfirst.ChangedFile{
		{Path: "internal/mcpshim/shim.go", Status: "M"},
		{Path: "internal/widgets/widgets_test.go", Status: "M"},
	}
	v := testfirst.Classify(files, testfirst.Options{})
	if v.OK {
		t.Fatalf("expected failure, got %+v", v)
	}
	if len(v.MissingTests) != 1 || v.MissingTests[0] != "internal/mcpshim" {
		t.Fatalf("MissingTests = %v, want [internal/mcpshim]", v.MissingTests)
	}
}

// TestClassify_ExternalTestPackageSatisfies: a *_test.go file declared
// in `package foo_test` still lives in the foo/ directory and must
// count towards the gate for that package.
func TestClassify_ExternalTestPackageSatisfies(t *testing.T) {
	t.Parallel()
	files := []testfirst.ChangedFile{
		{Path: "internal/mcpshim/shim.go", Status: "M"},
		{Path: "internal/mcpshim/shim_external_test.go", Status: "A"},
	}
	v := testfirst.Classify(files, testfirst.Options{})
	if !v.OK {
		t.Fatalf("expected OK (external test counts), got %+v", v)
	}
}

// TestClassify_NoTestNeededLabelBypasses: when the PR carries the
// `no-test-needed` label, the gate is skipped entirely. Review process
// (not the tool) is responsible for verifying the label is justified.
func TestTestFirstCheck_RespectsNoTestNeededLabel(t *testing.T) {
	t.Parallel()
	files := []testfirst.ChangedFile{
		{Path: "internal/mcpshim/shim.go", Status: "M"},
	}
	v := testfirst.Classify(files, testfirst.Options{
		Labels: []string{"no-test-needed"},
	})
	if !v.OK {
		t.Fatalf("expected OK with label, got %+v", v)
	}
	if !v.Bypassed {
		t.Errorf("expected Bypassed=true, got %+v", v)
	}
}

// TestClassify_DocsAndConfigAreExempt: non-Go edits (docs, YAML, SQL
// migrations, Markdown, etc.) don't require tests — the gate only
// triggers on Go source changes.
func TestClassify_DocsAndConfigAreExempt(t *testing.T) {
	t.Parallel()
	files := []testfirst.ChangedFile{
		{Path: "docs/testing.md", Status: "M"},
		{Path: ".github/workflows/ci.yml", Status: "M"},
		{Path: "plan/testing-strategy.md", Status: "A"},
		{Path: "go.mod", Status: "M"},
	}
	v := testfirst.Classify(files, testfirst.Options{})
	if !v.OK {
		t.Fatalf("expected OK (non-Go changes), got %+v", v)
	}
}

// TestClassify_GeneratedCodeIsExempt: files tagged //go:build generated
// or in paths matching the exempt set (e.g. mock_* or *.pb.go) skip
// the gate.
func TestClassify_GeneratedCodeIsExempt(t *testing.T) {
	t.Parallel()
	files := []testfirst.ChangedFile{
		{Path: "internal/api/api.pb.go", Status: "M"},
		{Path: "internal/api/mock_server.go", Status: "A"},
	}
	v := testfirst.Classify(files, testfirst.Options{})
	if !v.OK {
		t.Fatalf("expected OK (generated code), got %+v", v)
	}
}

// TestClassify_OnlyTestsChangingIsFine: a PR that only adds or edits
// test files is always OK (that's the test-first commit itself).
func TestClassify_OnlyTestsChangingIsFine(t *testing.T) {
	t.Parallel()
	files := []testfirst.ChangedFile{
		{Path: "internal/mcpshim/shim_test.go", Status: "A"},
		{Path: "internal/bus/bus_test.go", Status: "M"},
	}
	v := testfirst.Classify(files, testfirst.Options{})
	if !v.OK {
		t.Fatalf("expected OK (tests only), got %+v", v)
	}
}

// TestClassify_DeletingProductionCodeNeedsTestDelete: when a .go file
// is deleted, a corresponding test change (deletion or update) in the
// same package still satisfies the gate.
func TestClassify_DeletingProductionCodeNeedsTestDelete(t *testing.T) {
	t.Parallel()
	files := []testfirst.ChangedFile{
		{Path: "internal/mcpshim/oldshim.go", Status: "D"},
		{Path: "internal/mcpshim/shim_test.go", Status: "M"},
	}
	v := testfirst.Classify(files, testfirst.Options{})
	if !v.OK {
		t.Fatalf("expected OK (delete w/ test change), got %+v", v)
	}
}

// TestClassify_CmdExempt: files under cmd/ are wiring glue below the
// 30-line cap and don't require their own unit tests.
func TestClassify_CmdExempt(t *testing.T) {
	t.Parallel()
	files := []testfirst.ChangedFile{
		{Path: "cmd/agent/main.go", Status: "M"},
		{Path: "cmd/agentd/main.go", Status: "A"},
	}
	v := testfirst.Classify(files, testfirst.Options{})
	if !v.OK {
		t.Fatalf("expected OK (cmd/ exempt), got %+v", v)
	}
}

// TestParseGitDiff accepts the `git diff --name-status` output form and
// returns a slice of ChangedFile. Rename lines (`R100\told\tnew`) are
// decomposed into a delete of `old` and an add of `new`.
func TestParseGitDiff(t *testing.T) {
	t.Parallel()
	in := strings.Join([]string{
		"M\tinternal/mcpshim/shim.go",
		"A\tinternal/mcpshim/shim_test.go",
		"D\tinternal/oldpkg/old.go",
		"R100\tinternal/foo/a.go\tinternal/bar/a.go",
	}, "\n") + "\n"
	got, err := testfirst.ParseGitDiff(strings.NewReader(in))
	if err != nil {
		t.Fatalf("ParseGitDiff: %v", err)
	}
	want := []testfirst.ChangedFile{
		{Path: "internal/mcpshim/shim.go", Status: "M"},
		{Path: "internal/mcpshim/shim_test.go", Status: "A"},
		{Path: "internal/oldpkg/old.go", Status: "D"},
		{Path: "internal/foo/a.go", Status: "D"},
		{Path: "internal/bar/a.go", Status: "A"},
	}
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d: %+v", len(got), len(want), got)
	}
	for i, g := range got {
		if g != want[i] {
			t.Errorf("[%d] = %+v, want %+v", i, g, want[i])
		}
	}
}
