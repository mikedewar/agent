//go:build pisystem

// Package pisystem starts real nats-server (and, in later phases,
// agentd service) processes on the Pi with per-run isolation. It's the
// test-side entry point for L2 Pi system tests (`make test-pi`) and
// the nightly chaos suite.
//
// Every instance picks random free ports, a fresh data dir under
// t.TempDir(), a unique subject prefix and its own CLAUDE_CONFIG_DIR.
// A ProductionGuardPaths option asserts a configured set of paths
// doesn't change during the test's lifetime.
//
// See plan/testing-strategy.md § Pi-side runs and issue #58.
package pisystem

import (
	"syscall"
	"testing"
)

// Options tunes a single Instance.
type Options struct {
	// ProductionGuardPaths, if set, causes Start to snapshot each
	// listed path and Stop to assert it's unchanged. The test fails
	// with a clear diff if anything mutated.
	ProductionGuardPaths []string
}

// Instance is a live isolated Pi test environment: one nats-server
// process, one data dir, one CLAUDE_CONFIG_DIR, one subject prefix.
// Kill/Restart/Pause/Resume drive the nats-server process itself for
// chaos tests.
type Instance struct {
	// Populated by the implementation in later commits.
}

// Start brings an Instance up and registers Stop with t.Cleanup.
func Start(t testing.TB, opts Options) *Instance {
	panic("pisystem: not implemented (see issue #58)")
}

// Stop tears the Instance down.
func (i *Instance) Stop() { panic("pisystem: not implemented (see issue #58)") }

// NATSURL returns the client URL for this instance's nats-server.
func (i *Instance) NATSURL() string { panic("pisystem: not implemented (see issue #58)") }

// DataDir returns the root data dir — everything this Instance owns
// lives below it.
func (i *Instance) DataDir() string { panic("pisystem: not implemented (see issue #58)") }

// ClaudeConfigDir returns the isolated CLAUDE_CONFIG_DIR for the
// runtime's Claude Code instance (when later phases exec it).
func (i *Instance) ClaudeConfigDir() string {
	panic("pisystem: not implemented (see issue #58)")
}

// SubjectPrefix is the NATS subject namespace carved out for this
// Instance so two parallel runs can never collide on the bus.
func (i *Instance) SubjectPrefix() string {
	panic("pisystem: not implemented (see issue #58)")
}

// PID returns the nats-server pid, for chaos probes that want to
// inspect /proc/<pid>.
func (i *Instance) PID() int { panic("pisystem: not implemented (see issue #58)") }

// Kill sends sig to the nats-server process. SIGKILL is the common
// chaos probe; SIGTERM is the graceful one.
func (i *Instance) Kill(sig syscall.Signal) error {
	panic("pisystem: not implemented (see issue #58)")
}

// Restart brings the nats-server back up on the same ports/data dir
// so durability-dependent tests can prove replay works.
func (i *Instance) Restart() error { panic("pisystem: not implemented (see issue #58)") }

// Pause sends SIGSTOP; Resume sends SIGCONT.
func (i *Instance) Pause() error  { panic("pisystem: not implemented (see issue #58)") }
func (i *Instance) Resume() error { panic("pisystem: not implemented (see issue #58)") }

// PathGuard snapshots the contents of a set of paths so tests can
// assert they stayed identical across an Instance's life.
type PathGuard struct {
	// Fields populated by the implementation.
}

// NewPathGuard snapshots now and returns a guard. It errors if any
// listed path is missing or unreadable.
func NewPathGuard(paths []string) (*PathGuard, error) {
	panic("pisystem: not implemented (see issue #58)")
}

// Snapshot returns the current path -> checksum map.
func (g *PathGuard) Snapshot() map[string]string {
	panic("pisystem: not implemented (see issue #58)")
}
