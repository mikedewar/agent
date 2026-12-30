// Package nightly produces the Pi nightly test report (L2 + L2-slow +
// chaos + extended fuzz + performance measurements), compares
// measurements against the budgets in docs/performance-budgets.md, and
// files or updates a single `regression` GitHub issue on failure. The
// systemd timer in deploy/pi/agentd-test-nightly.timer invokes the
// `nightly` binary under `tools/nightly/cmd/nightly`.
//
// See plan/testing-strategy.md § Pi-side runs and issue #58.
package nightly
