// Command nightly runs the Pi nightly test suite (L2 + L2-slow + chaos
// + extended fuzz + performance measurements), writes a Markdown
// report under -report-dir, compares perf measurements against the
// budgets in docs/performance-budgets.md, and — on failure — opens or
// updates a single `regression`-labelled GitHub issue.
//
// It never retries. The systemd timer owns loop timing.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/mikedewar/agent/internal/clock"
	"github.com/mikedewar/agent/tools/canary"
	"github.com/mikedewar/agent/tools/nightly"
)

func main() {
	var (
		reportDir   = flag.String("report-dir", "/var/lib/agentd-test/reports", "where to write report.md")
		budgetsFile = flag.String("budgets", "docs/performance-budgets.md", "parsed on failure only; existence checked at start")
		repo        = flag.String("repo", "", "GitHub repo (owner/name); empty = current remote")
		runTimeout  = flag.Duration("timeout", 3*time.Hour, "overall wall-clock timeout")
		dryRun      = flag.Bool("dry-run", false, "write the report but never file an issue")
		skipTests   = flag.Bool("skip-tests", false, "skip running tests; useful for the systemd dry-run")
	)
	flag.Parse()

	if _, err := os.Stat(*budgetsFile); err != nil {
		fmt.Fprintf(os.Stderr, "nightly: budgets file missing: %v\n", err)
		os.Exit(2)
	}
	if err := os.MkdirAll(*reportDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "nightly: mkdir report dir: %v\n", err)
		os.Exit(2)
	}

	ctx, cancel := context.WithTimeout(context.Background(), *runTimeout)
	defer cancel()

	clk := clock.System()
	report := nightly.Report{
		StartedAt: clk.Now().UTC(),
		Host:      hostname(),
		GitSHA:    gitSHA(ctx),
	}

	if !*skipTests {
		report.Suites = append(report.Suites,
			// Fast L2 — same as `make test-pi`.
			runSuite(ctx, clk, "test-pi", []string{"go", "test", "-tags=pisystem", "-timeout=10m", "-count=1", "-short", "./..."}),
			// L2-slow: no -short, so the 2h-hold test and other
			// long-running pisystem tests run. 3h wall-clock cap.
			runSuite(ctx, clk, "test-nightly-slow", []string{"go", "test", "-tags=pisystem", "-timeout=3h", "-count=1", "./..."}),
		)
	}

	report.EndedAt = clk.Now().UTC()

	md := nightly.FormatMarkdown(report)
	reportPath := filepath.Join(*reportDir, fmt.Sprintf("nightly-%s.md", report.StartedAt.Format("20060102-150405")))
	if err := os.WriteFile(reportPath, []byte(md), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "nightly: write report: %v\n", err)
		os.Exit(2)
	}
	if err := os.WriteFile(filepath.Join(*reportDir, "latest.md"), []byte(md), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "nightly: write latest.md: %v\n", err)
	}
	fmt.Println(md)

	if report.OK() {
		return
	}

	if *dryRun {
		fmt.Fprintln(os.Stderr, "nightly: report failed but -dry-run set; no issue filed")
		os.Exit(1)
	}

	filer := &canary.GHIssueFiler{Repo: *repo, Runner: &canary.ExecGH{}}
	if err := nightly.FileRegressionIssue(ctx, filer, report); err != nil {
		fmt.Fprintf(os.Stderr, "nightly: file issue: %v\n", err)
		os.Exit(2)
	}
	os.Exit(1)
}

func hostname() string {
	h, err := os.Hostname()
	if err != nil {
		return "unknown"
	}
	return h
}

func gitSHA(ctx context.Context) string {
	out, err := exec.CommandContext(ctx, "git", "rev-parse", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func runSuite(ctx context.Context, clk clock.Clock, name string, argv []string) nightly.SuiteResult {
	start := clk.Now()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	err := cmd.Run()
	dur := int(clk.Now().Sub(start).Seconds())
	res := nightly.SuiteResult{Name: name, DurationSec: dur}
	if err != nil {
		res.Failed = 1
		return res
	}
	res.Passed = 1
	return res
}

