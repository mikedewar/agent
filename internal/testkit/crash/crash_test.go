package crash_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mikedewar/agent/internal/testkit/crash"
)

// TestCrash_PointNoOpWithoutBuildTag asserts the registry is inert by
// default: calling Point in the current test binary neither aborts nor
// panics. This is the contract that keeps production code paying zero
// runtime cost for the injection site.
func TestCrash_PointNoOpWithoutBuildTag(t *testing.T) {
	t.Parallel()
	crash.SetArmed("here")
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("crash.Point panicked without the crashtest tag: %v", r)
		}
	}()
	crash.Point("here")
	crash.Point("nowhere")
	// If we get here without aborting, we're good.
}

// TestCrash_HarnessRunToPointKillsAtNamedLocation builds a small helper
// binary that calls crash.Point("boom") and runs it through the harness.
// The harness expects a non-zero exit when the point fires and zero on a
// restart with no fault armed.
func TestCrash_HarnessRunToPointKillsAtNamedLocation(t *testing.T) {
	t.Parallel()
	// Build a tiny child binary that imports the crashtest-tagged variant.
	// We stamp the current repo root in so `go build` finds it.
	repo := repoRoot(t)
	helper := filepath.Join(repo, "internal/testkit/crash/testdata/faultpoint/faultpoint.go")
	if _, err := os.Stat(helper); err != nil {
		t.Fatalf("missing helper source %s: %v", helper, err)
	}
	binDir := t.TempDir()
	bin := filepath.Join(binDir, "faultpoint")
	cmd := exec.Command("go", "build", "-tags=crashtest", "-o", bin, "./internal/testkit/crash/testdata/faultpoint")
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build faultpoint: %v\n%s", err, out)
	}

	h := crash.NewHarness(t, bin)
	out := h.RunToPoint("boom")
	if !strings.Contains(string(out), "pre-boom") {
		t.Errorf("faultpoint stdout missing pre-boom line: %q", out)
	}
	if strings.Contains(string(out), "post-boom") {
		t.Errorf("faultpoint reached post-boom: should have been killed at Point")
	}

	out = h.Restart()
	if !strings.Contains(string(out), "post-boom") {
		t.Errorf("restart stdout missing post-boom line: %q", out)
	}
}

// repoRoot walks up to find go.mod.
func repoRoot(tb testing.TB) string {
	tb.Helper()
	dir, err := os.Getwd()
	if err != nil {
		tb.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			tb.Fatalf("no go.mod walking up from %s", dir)
		}
		dir = parent
	}
}
