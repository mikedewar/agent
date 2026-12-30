package coverage_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mikedewar/agent/tools/coverage"
)

// profileLines builds a synthetic `go test -coverprofile` body.
// Each line is: <import-path>/<file>.go:L1.C1,L2.C2 <statements> <count>.
func profileLines(lines ...string) string {
	return "mode: atomic\n" + strings.Join(lines, "\n") + "\n"
}

// TestCoverageGate_FailsBelowPackageMinimum verifies that a package tagged
// as safety-critical (95% minimum) with only 80% covered produces a
// below-threshold violation.
func TestCoverageGate_FailsBelowPackageMinimum(t *testing.T) {
	t.Parallel()
	// Safety-critical bucket (internal/mcpshim). 80 of 100 statements → 80%.
	prof := profileLines(
		"github.com/mikedewar/agent/internal/mcpshim/a.go:1.1,1.2 80 1",
		"github.com/mikedewar/agent/internal/mcpshim/a.go:2.1,2.2 20 0",
	)
	rep, err := coverage.Parse(strings.NewReader(prof))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	vs := coverage.Check(rep, coverage.Default(), nil)
	if !hasViolation(vs, "github.com/mikedewar/agent/internal/mcpshim", "below-threshold") {
		t.Fatalf("expected below-threshold on mcpshim, got %+v", vs)
	}
}

// TestCoverageGate_FailsBelowTotal fails when the module total slips
// below Thresholds.Total (90%) even though every package is above its
// own minimum.
func TestCoverageGate_FailsBelowTotal(t *testing.T) {
	t.Parallel()
	// Three "other" packages at 86% each. Each clears the 85% per-pkg
	// bar but the module total is 86% < 90% total threshold.
	prof := profileLines(
		"github.com/mikedewar/agent/internal/a/a.go:1.1,1.2 86 1",
		"github.com/mikedewar/agent/internal/a/a.go:2.1,2.2 14 0",
		"github.com/mikedewar/agent/internal/b/b.go:1.1,1.2 86 1",
		"github.com/mikedewar/agent/internal/b/b.go:2.1,2.2 14 0",
		"github.com/mikedewar/agent/internal/c/c.go:1.1,1.2 86 1",
		"github.com/mikedewar/agent/internal/c/c.go:2.1,2.2 14 0",
	)
	rep, err := coverage.Parse(strings.NewReader(prof))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	vs := coverage.Check(rep, coverage.Default(), nil)
	if !hasViolation(vs, "TOTAL", "below-threshold") {
		t.Fatalf("expected TOTAL below-threshold, got %+v", vs)
	}
}

// TestCoverageGate_PassesAtThreshold verifies no violations are reported
// when every package meets its minimum and the total clears 90%.
func TestCoverageGate_PassesAtThreshold(t *testing.T) {
	t.Parallel()
	// mcpshim (safety-critical, 95%) at 95%, other package at 90%.
	prof := profileLines(
		"github.com/mikedewar/agent/internal/mcpshim/a.go:1.1,1.2 95 1",
		"github.com/mikedewar/agent/internal/mcpshim/a.go:2.1,2.2 5 0",
		"github.com/mikedewar/agent/internal/widgets/b.go:1.1,1.2 90 1",
		"github.com/mikedewar/agent/internal/widgets/b.go:2.1,2.2 10 0",
	)
	rep, err := coverage.Parse(strings.NewReader(prof))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if vs := coverage.Check(rep, coverage.Default(), nil); len(vs) != 0 {
		t.Fatalf("expected no violations, got %+v", vs)
	}
}

// TestCoverageRatchet_FailsOnDrop fails the gate when a package's
// percentage falls below the stored baseline, even if it's still above
// the Thresholds minimum for its bucket.
func TestCoverageRatchet_FailsOnDrop(t *testing.T) {
	t.Parallel()
	// "other" bucket (85% minimum). Observed 90% but baseline was 95%.
	prof := profileLines(
		"github.com/mikedewar/agent/internal/widgets/a.go:1.1,1.2 90 1",
		"github.com/mikedewar/agent/internal/widgets/a.go:2.1,2.2 10 0",
	)
	rep, err := coverage.Parse(strings.NewReader(prof))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	base := &coverage.Baseline{
		Packages: map[string]float64{
			"github.com/mikedewar/agent/internal/widgets": 95,
		},
		Total: 95,
	}
	vs := coverage.Check(rep, coverage.Default(), base)
	if !hasViolation(vs, "github.com/mikedewar/agent/internal/widgets", "baseline-regression") {
		t.Fatalf("expected baseline-regression on widgets, got %+v", vs)
	}
}

// TestCoverageRatchet_UpdatesBaselineOnMerge verifies the baseline
// NewBaseline → WriteBaseline → LoadBaseline round-trip keeps per-package
// numbers and the total intact, and that exempt packages are dropped.
func TestCoverageRatchet_UpdatesBaselineOnMerge(t *testing.T) {
	t.Parallel()
	// One safety-critical pkg at 100%, one exempt cmd pkg at 100%.
	prof := profileLines(
		"github.com/mikedewar/agent/internal/mcpshim/a.go:1.1,1.2 50 1",
		"github.com/mikedewar/agent/cmd/agent/main.go:1.1,1.2 20 1",
	)
	rep, err := coverage.Parse(strings.NewReader(prof))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	b := coverage.NewBaseline(rep, coverage.Default())
	if _, ok := b.Packages["github.com/mikedewar/agent/cmd/agent"]; ok {
		t.Errorf("exempt cmd package leaked into baseline: %+v", b.Packages)
	}
	if got := b.Packages["github.com/mikedewar/agent/internal/mcpshim"]; got != 100 {
		t.Errorf("mcpshim baseline = %v, want 100", got)
	}
	// Round-trip through disk.
	dir := t.TempDir()
	path := filepath.Join(dir, "baseline.json")
	if err := coverage.WriteBaseline(path, b); err != nil {
		t.Fatalf("WriteBaseline: %v", err)
	}
	got, err := coverage.LoadBaseline(path)
	if err != nil {
		t.Fatalf("LoadBaseline: %v", err)
	}
	if got.Total != b.Total {
		t.Errorf("Total round-trip = %v, want %v", got.Total, b.Total)
	}
	if got.Packages["github.com/mikedewar/agent/internal/mcpshim"] != 100 {
		t.Errorf("mcpshim round-trip = %v, want 100", got.Packages["github.com/mikedewar/agent/internal/mcpshim"])
	}
	// Sanity: the on-disk form is JSON we can re-parse by hand.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var tmp coverage.Baseline
	if err := json.Unmarshal(raw, &tmp); err != nil {
		t.Fatalf("baseline JSON malformed: %v (%s)", err, raw)
	}
}

// TestCoverageRatchet_MissingBaselineBootstraps is an ergonomic check:
// if the baseline file doesn't exist, LoadBaseline returns a zero
// baseline (no ratchet effect) rather than an error, so a fresh repo
// can bootstrap without a special "init" flow.
func TestCoverageRatchet_MissingBaselineBootstraps(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	b, err := coverage.LoadBaseline(filepath.Join(dir, "does-not-exist.json"))
	if err != nil {
		t.Fatalf("LoadBaseline (missing): %v", err)
	}
	if b == nil || len(b.Packages) != 0 || b.Total != 0 {
		t.Errorf("missing baseline should be zero; got %+v", b)
	}
}

// TestCoverageIgnore_CountedAndReported walks a tree with two files
// containing `//coverage:ignore` markers and verifies CountIgnores
// returns both with their reasons preserved.
func TestCoverageIgnore_CountedAndReported(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	must := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	must("a.go", "package a\n// foo\nvar x = 1 //coverage:ignore unreachable panic path\n")
	must("b.go", "package a\nfunc f() { //coverage:ignore OS-specific guard\n _ = 1\n}\n")
	// A file with no marker must not be reported.
	must("c.go", "package a\nvar y = 2\n")
	// A nested dir should also be scanned.
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	must(filepath.Join("sub", "d.go"), "package sub\n//coverage:ignore missing reason check\n")

	records, err := coverage.CountIgnores(dir)
	if err != nil {
		t.Fatalf("CountIgnores: %v", err)
	}
	if len(records) != 3 {
		t.Fatalf("got %d records, want 3: %+v", len(records), records)
	}
	foundA, foundB, foundSub := false, false, false
	for _, r := range records {
		switch {
		case strings.HasSuffix(r.File, "/a.go"):
			foundA = true
			if r.Reason != "unreachable panic path" {
				t.Errorf("a.go reason = %q, want %q", r.Reason, "unreachable panic path")
			}
		case strings.HasSuffix(r.File, "/b.go"):
			foundB = true
			if r.Reason != "OS-specific guard" {
				t.Errorf("b.go reason = %q, want %q", r.Reason, "OS-specific guard")
			}
		case strings.HasSuffix(r.File, "/sub/d.go"):
			foundSub = true
			if r.Reason != "missing reason check" {
				t.Errorf("sub/d.go reason = %q, want %q", r.Reason, "missing reason check")
			}
		}
	}
	if !foundA || !foundB || !foundSub {
		t.Errorf("missing records: a=%v b=%v sub=%v (%+v)", foundA, foundB, foundSub, records)
	}
}

// TestCoverageIgnore_SkipsVendorAndGit ensures the walker ignores
// the vendor/ and .git/ trees — they can contain huge amounts of
// third-party Go source that would swamp the count.
func TestCoverageIgnore_SkipsVendorAndGit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, sub := range []string{"vendor/thirdparty", ".git/pack"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", sub, err)
		}
		if err := os.WriteFile(filepath.Join(dir, sub, "x.go"), []byte("package x\n//coverage:ignore vendored\n"), 0o644); err != nil {
			t.Fatalf("write %s: %v", sub, err)
		}
	}
	records, err := coverage.CountIgnores(dir)
	if err != nil {
		t.Fatalf("CountIgnores: %v", err)
	}
	if len(records) != 0 {
		t.Errorf("records = %+v, want 0 (vendor/.git excluded)", records)
	}
}

// TestParse_BadProfileReturnsError guards against a malformed profile
// slipping past the parser and producing a nonsense report.
func TestParse_BadProfileReturnsError(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"missing mode":    "github.com/x/y/a.go:1.1,1.2 1 0\n",
		"bad line fields": "mode: atomic\nnot enough\n",
		"bad count":       "mode: atomic\ngithub.com/x/y/a.go:1.1,1.2 one 0\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := coverage.Parse(strings.NewReader(body)); err == nil {
				t.Errorf("Parse(%q): want error, got nil", name)
			}
		})
	}
}

// TestThresholds_MinFor pins the classification rules so a bucket
// reshuffle shows up as a test failure, not a surprise prod gate drop.
func TestThresholds_MinFor(t *testing.T) {
	t.Parallel()
	th := coverage.Default()
	cases := map[string]float64{
		"github.com/mikedewar/agent/internal/mcpshim":            95, // safety-critical
		"github.com/mikedewar/agent/internal/mcpshim/sub":        95, // nested safety-critical
		"github.com/mikedewar/agent/internal/scheduler":          95,
		"github.com/mikedewar/agent/internal/testkit/clock":      80,
		"github.com/mikedewar/agent/internal/testkit/fakeclaude": 80,
		"github.com/mikedewar/agent/internal/widgets":            85,
		"github.com/mikedewar/agent/internal/clock":              85, // not in safety list
	}
	for pkg, want := range cases {
		if got := th.MinFor(pkg); got != want {
			t.Errorf("MinFor(%q) = %v, want %v", pkg, got, want)
		}
	}
}

// The Default() exempt list skips cmd/* wiring under the 30-line cap
// AND the CLI wrappers of each tool. Narrowing an exemption after
// landing the library tests must be visible here — a future refactor
// that accidentally broadens `/tools/recordfixtures` back to the whole
// package would silently ungate the library, which is exactly the
// drift this test guards against (see issue #57).
func TestDefault_ExemptsCoverCmdWrappersAndNotLibraries(t *testing.T) {
	th := coverage.Default()

	// CLI wrappers must be exempt.
	exempt := []string{
		"github.com/mikedewar/agent/cmd/agentd",
		"github.com/mikedewar/agent/tools/lint/clocklint/cmd/clocklint",
		"github.com/mikedewar/agent/tools/coverage/cmd/coverage",
		"github.com/mikedewar/agent/tools/recordfixtures/cmd/recordfixtures",
		"github.com/mikedewar/agent/tools/canary/cmd/canary",
		"github.com/mikedewar/agent/tools/nightly/cmd/nightly",
		"github.com/mikedewar/agent/internal/testkit/fakeclaude/cmd/fakeclaude",
	}
	for _, p := range exempt {
		if !th.IsExempt(p) {
			t.Errorf("IsExempt(%q) = false, want true (cmd/wrapper must be exempt)", p)
		}
	}

	// Libraries of the same tools must NOT be exempt — they are gated.
	gated := []string{
		"github.com/mikedewar/agent/tools/recordfixtures",
		"github.com/mikedewar/agent/tools/canary",
	}
	for _, p := range gated {
		if th.IsExempt(p) {
			t.Errorf("IsExempt(%q) = true, want false (library must be gated)", p)
		}
	}
}

func hasViolation(vs []coverage.Violation, pkg, kind string) bool {
	for _, v := range vs {
		if v.Package == pkg && v.Kind == kind {
			return true
		}
	}
	return false
}
