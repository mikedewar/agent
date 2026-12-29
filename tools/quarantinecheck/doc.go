// Package quarantinecheck statically scans the repo for
// `quarantine.Quarantine(t, "#N", "YYYY-MM-DD")` calls and fails the
// build if any deadline has passed. See
// internal/testkit/quarantine/quarantine.go for the runtime helper
// this tool complements. Implementation lands in a follow-up commit.
package quarantinecheck
