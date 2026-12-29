// Command quarantinecheck fails the build if any
// quarantine.Quarantine(...) call site has a deadline on or before
// today. Walks the tree rooted at -root (default: current dir).
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/mikedewar/agent/internal/clock"
	"github.com/mikedewar/agent/tools/quarantinecheck"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("quarantinecheck", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "repo root to scan")
	todayStr := fs.String("today", "", "override today's date (YYYY-MM-DD); defaults to the system date")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	calls, err := quarantinecheck.Scan(*root)
	if err != nil {
		fmt.Fprintf(stderr, "quarantinecheck: %v\n", err)
		return 2
	}
	today := clock.System().Now()
	if *todayStr != "" {
		t, err := time.Parse("2006-01-02", *todayStr)
		if err != nil {
			fmt.Fprintf(stderr, "quarantinecheck: bad -today %q: %v\n", *todayStr, err)
			return 2
		}
		today = t
	}
	stale := quarantinecheck.StaleOn(calls, today)
	fmt.Fprintf(stdout, "quarantinecheck: %d quarantined tests, %d stale\n", len(calls), len(stale))
	if len(stale) == 0 {
		return 0
	}
	for _, c := range stale {
		fmt.Fprintf(stderr, "  %s:%d  %s  deadline=%s\n", c.File, c.Line, c.Issue, c.Deadline)
	}
	return 1
}
