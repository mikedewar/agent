// Package fakeclaude builds and exposes the fakeclaude binary used by tests.
//
// A test writes a scenario file, calls Build(t) once, and then execs the
// returned binary with "claude -p ..." flags, passing the scenario path via
// the FAKECLAUDE_SCENARIO environment variable. The fake invokes the real
// MCP shim (or a shimstub in Phase 0) over a unix socket at
// FAKECLAUDE_MCP_SOCKET when the scenario contains tool_use events.
//
// The scenario format lives in scenario/.
package fakeclaude

import (
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
)

// cachedBin is the path to a per-process built fakeclaude binary. We build it
// once per go test invocation so repeated tests don't spend CPU on re-building
// the same source.
var (
	buildOnce sync.Once
	cachedBin string
	buildErr  error
)

// Build compiles the fakeclaude binary once per process and returns its path.
// The binary is placed under a shared temp dir so each test gets the same
// cached path.
func Build(tb testing.TB) string {
	tb.Helper()
	buildOnce.Do(func() {
		cachedBin, buildErr = buildBinary(repoRoot(tb))
	})
	if buildErr != nil {
		tb.Fatalf("fakeclaude: build: %v", buildErr)
	}
	return cachedBin
}

// buildBinary is the testable core of Build. It picks a temp dir, runs
// `go build`, and returns the output path or an error. Pulled out of the
// sync.Once body so error branches are reachable by unit tests.
func buildBinary(repo string) (string, error) {
	dir, err := osMkdirTempShared()
	if err != nil {
		return "", err
	}
	out := filepath.Join(dir, "fakeclaude")
	cmd := exec.Command("go", "build", "-o", out, "./internal/testkit/fakeclaude/cmd/fakeclaude")
	cmd.Dir = repo
	if output, err := cmd.CombinedOutput(); err != nil {
		return "", &buildFailure{err: err, output: string(output)}
	}
	return out, nil
}

type buildFailure struct {
	err    error
	output string
}

func (b *buildFailure) Error() string {
	return b.err.Error() + "\nbuild output:\n" + b.output
}
