// Package testfirst enforces the test-first discipline described in
// plan/testing-strategy.md § CI (job `test-first`): a PR that changes
// non-test Go code in a package must also change a _test.go file in
// that same package, unless the PR carries the `no-test-needed` label
// (reviewer-verified). The API is written test-first; the
// implementation lands in a follow-up commit.
package testfirst
