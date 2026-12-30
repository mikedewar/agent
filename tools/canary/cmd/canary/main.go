// Command canary runs the weekly L3 drift check against the
// installed `claude` CLI.
//
// It walks the committed scenarios in tools/recordfixtures, records
// each against the real CLI (using an isolated CLAUDE_CONFIG_DIR),
// diffs each result against the committed fixture, and files or
// updates a single `regression`-labelled GitHub issue if anything
// drifted.
//
// It never retries on failure and respects a per-run invocation
// budget (default 20) — exactly one invocation per scenario.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/mikedewar/agent/tools/canary"
	"github.com/mikedewar/agent/tools/recordfixtures"
)

func main() {
	var (
		cliVersion  = flag.String("cli-version", "2.1.220", "CLI version — matches testdata/<cli-version>/")
		fixtureRoot = flag.String("fixture-root", "internal/claudecode/testdata", "testdata root")
		configDir   = flag.String("config-dir", "", "CLAUDE_CONFIG_DIR for the live CLI (REQUIRED)")
		binary      = flag.String("binary", "claude", "`claude` binary on PATH")
		budget      = flag.Int("budget", 20, "maximum real-CLI invocations per run")
		issueLabel  = flag.String("issue-label", "regression", "label for the drift issue")
		repo        = flag.String("repo", "", "GitHub repo (owner/name); empty = current remote")
		runTimeout  = flag.Duration("timeout", 10*time.Minute, "overall wall-clock timeout")
		dryRun      = flag.Bool("dry-run", false, "skip filing a GitHub issue even on drift")
	)
	flag.Parse()

	if *configDir == "" {
		fmt.Fprintln(os.Stderr, "canary: -config-dir is required (refuse to run against the default CLAUDE_CONFIG_DIR)")
		os.Exit(2)
	}

	ctx, cancel := context.WithTimeout(context.Background(), *runTimeout)
	defer cancel()

	scenarios := recordfixtures.Scenarios()
	names := make([]string, 0, len(scenarios))
	for _, s := range scenarios {
		names = append(names, s.Name)
	}

	rec := &recorder{live: &recordfixtures.LiveRecorder{Binary: *binary, ConfigDir: *configDir}, scenarios: scenarios}

	var filer canary.IssueFiler
	if !*dryRun {
		filer = &canary.GHIssueFiler{Repo: *repo, Runner: &canary.ExecGH{}}
	}

	cfg := canary.Config{
		CLIVersion: *cliVersion,
		FixtureDir: filepath.Join(*fixtureRoot, *cliVersion),
		Scenarios:  names,
		Budget:     canary.NewBudget(*budget),
		Recorder:   rec,
		IssueFiler: filer,
		IssueLabel: *issueLabel,
	}
	report, err := canary.Run(ctx, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "canary: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("canary: %d scenarios, %d drifting\n", report.Scenarios, report.DriftingScenarios)
	if report.DriftingScenarios > 0 {
		os.Exit(1)
	}
}

// recorder adapts recordfixtures.LiveRecorder to canary.Recorder, so
// the canary can address scenarios by name and the recorder knows
// the full Scenario (flags, prompt).
type recorder struct {
	live      *recordfixtures.LiveRecorder
	scenarios []recordfixtures.Scenario
}

func (r *recorder) Record(ctx context.Context, name string) ([]byte, error) {
	for _, s := range r.scenarios {
		if s.Name == name {
			return r.live.Record(ctx, s)
		}
	}
	return nil, fmt.Errorf("canary: scenario %q not in catalog", name)
}
