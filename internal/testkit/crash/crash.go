// Package crash is a named fault-injection registry. Production code calls
// crash.Point("after_wm_commit") at places where tests want to simulate a
// mid-operation kill. In the default build the Point call is a no-op and
// costs nothing. Under the `crashtest` build tag, the Point function is
// replaced by a lookup that will os.Exit when its name matches the one
// set by SetArmed.
//
// This keeps the rule: production code never sees crash-injection logic.
//
// # Harness
//
// The Harness type exposes a RunToPoint / Restart loop that a test can use
// to kill a child binary at a named point and restart it, then assert the
// post-crash recovery behaviour. The subprocess is expected to call
// crash.SetArmed with the FAULT_POINT env var so the same test binary can be
// re-run without a build-tag rebuild.
package crash

import (
	"os/exec"
	"testing"
)

// Harness drives a child binary that calls crash.Point. RunToPoint starts
// the binary with FAULT_POINT=name and expects a non-zero exit when the
// point fires; Restart runs it again with no fault for recovery.
type Harness struct {
	tb      testing.TB
	binPath string
}

// NewHarness binds a test to a prebuilt binary that calls crash.Point.
func NewHarness(tb testing.TB, binPath string) *Harness {
	tb.Helper()
	return &Harness{tb: tb, binPath: binPath}
}

// RunToPoint runs the binary with FAULT_POINT=name and asserts that the
// process exited non-zero. Returns the combined stdout/stderr output.
func (h *Harness) RunToPoint(name string, args ...string) []byte {
	h.tb.Helper()
	cmd := h.command(name, args)
	out, err := cmd.CombinedOutput()
	if err == nil {
		h.tb.Errorf("crash.Harness.RunToPoint: %s with FAULT_POINT=%s exited 0; expected non-zero\n%s",
			h.binPath, name, out)
	}
	return out
}

// Restart runs the same binary with no fault point armed and asserts exit
// code 0. Returns combined output.
func (h *Harness) Restart(args ...string) []byte {
	h.tb.Helper()
	cmd := h.command("", args)
	out, err := cmd.CombinedOutput()
	if err != nil {
		h.tb.Errorf("crash.Harness.Restart: %s exited non-zero: %v\n%s", h.binPath, err, out)
	}
	return out
}

// command is a build-tag-independent helper that returns a *exec.Cmd with
// FAULT_POINT= set (or unset if name == "").
func (h *Harness) command(name string, args []string) *exec.Cmd {
	cmd := exec.Command(h.binPath, args...)
	if name != "" {
		cmd.Env = append(cmd.Env, "FAULT_POINT="+name)
	}
	return cmd
}
