//go:build pisystem

// L2 Pi system tests for the canary systemd unit, per
// plan/testing-strategy.md.
//
// Issue #57: the weekly canary runs via a Pi systemd timer. This
// test is the authoritative check that the shipped unit files parse
// under systemd-analyze on the Pi — a typo in the unit silently
// disables the canary, which is exactly the class of bug the harness
// is meant to catch.

package pi

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPiCanary_TimerUnitValid(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skipf("canary unit is linux-only; GOOS=%s", runtime.GOOS)
	}
	if _, err := exec.LookPath("systemd-analyze"); err != nil {
		t.Skipf("systemd-analyze not on PATH: %v", err)
	}

	// Resolve to the repo-root deploy/pi dir regardless of cwd.
	_, thisFile, _, _ := runtime.Caller(0)
	dir := filepath.Dir(thisFile)

	service := filepath.Join(dir, "agentd-canary.service")
	timer := filepath.Join(dir, "agentd-canary.timer")

	for _, unit := range []string{service, timer} {
		out, err := exec.Command("systemd-analyze", "verify", unit).CombinedOutput()
		if err != nil {
			t.Errorf("systemd-analyze verify %s failed: %v\n%s", unit, err, out)
		}
	}
}

// TestPiNightly_TimerUnitValid: same guard for the nightly L2/L2-slow
// timer shipped under issue #58. A typo in this unit silently disables
// the whole nightly regression check; the matrix regression would only
// surface days later.
func TestPiNightly_TimerUnitValid(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skipf("nightly unit is linux-only; GOOS=%s", runtime.GOOS)
	}
	if _, err := exec.LookPath("systemd-analyze"); err != nil {
		t.Skipf("systemd-analyze not on PATH: %v", err)
	}

	_, thisFile, _, _ := runtime.Caller(0)
	dir := filepath.Dir(thisFile)

	service := filepath.Join(dir, "agentd-test-nightly.service")
	timer := filepath.Join(dir, "agentd-test-nightly.timer")

	for _, unit := range []string{service, timer} {
		out, err := exec.Command("systemd-analyze", "verify", unit).CombinedOutput()
		if err != nil {
			t.Errorf("systemd-analyze verify %s failed: %v\n%s", unit, err, out)
		}
	}
}
