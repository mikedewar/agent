// Command coverage enforces the coverage gate and ratchet described in
// plan/testing-strategy.md. Run it with the `go test -coverprofile`
// output and a stored baseline JSON file:
//
//	coverage -profile=coverage.out -baseline=plan/coverage-baseline.json
//
// `-update` rewrites the baseline from the profile without running the
// ratchet check (only the thresholds are enforced). Use `-root=.` to
// also scan for `//coverage:ignore` markers and include them in the
// report.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/mikedewar/agent/tools/coverage"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("coverage", flag.ContinueOnError)
	fs.SetOutput(stderr)
	profile := fs.String("profile", "coverage.out", "path to go test -coverprofile output")
	baselinePath := fs.String("baseline", "plan/coverage-baseline.json", "path to the stored baseline JSON file")
	root := fs.String("root", "", "repo root; if non-empty, //coverage:ignore markers are counted here")
	update := fs.Bool("update", false, "rewrite the baseline from the current profile; ratchet check is skipped")
	ratchetOnly := fs.Bool("ratchet-only", false, "skip absolute thresholds; enforce only the baseline ratchet (Phase-0 transitional)")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	f, err := os.Open(*profile)
	if err != nil {
		fmt.Fprintf(stderr, "coverage: open profile: %v\n", err)
		return 2
	}
	defer f.Close()
	rep, err := coverage.Parse(f)
	if err != nil {
		fmt.Fprintf(stderr, "coverage: parse profile: %v\n", err)
		return 2
	}

	th := coverage.Default()
	if *ratchetOnly {
		th.Total = 0
		th.SafetyCritical = 0
		th.Testkit = 0
		th.Other = 0
	}

	if *update {
		b := coverage.NewBaseline(rep, th)
		if err := coverage.WriteBaseline(*baselinePath, b); err != nil {
			fmt.Fprintf(stderr, "coverage: write baseline: %v\n", err)
			return 2
		}
		// Thresholds still apply on update — a baseline below the
		// floor shouldn't be allowed to land.
		if vs := coverage.Check(rep, th, nil); len(vs) > 0 {
			printViolations(stderr, vs)
			return 1
		}
		fmt.Fprintf(stdout, "coverage: baseline updated → %s (total=%.2f%%)\n", *baselinePath, b.Total)
		return 0
	}

	base, err := coverage.LoadBaseline(*baselinePath)
	if err != nil {
		fmt.Fprintf(stderr, "coverage: load baseline: %v\n", err)
		return 2
	}
	vs := coverage.Check(rep, th, base)
	fmt.Fprintf(stdout, "coverage: total=%.2f%% packages=%d violations=%d\n",
		rep.Total.Percent, len(rep.Packages), len(vs))
	if len(vs) > 0 {
		printViolations(stderr, vs)
		return 1
	}

	if *root != "" {
		ignores, err := coverage.CountIgnores(*root)
		if err != nil {
			fmt.Fprintf(stderr, "coverage: count ignores: %v\n", err)
			return 2
		}
		fmt.Fprintf(stdout, "coverage: //coverage:ignore markers = %d\n", len(ignores))
		missing := 0
		for _, ig := range ignores {
			if ig.Reason == "" {
				fmt.Fprintf(stderr, "coverage: %s:%d //coverage:ignore missing reason\n", ig.File, ig.Line)
				missing++
			}
		}
		if missing > 0 {
			return 1
		}
	}
	return 0
}

func printViolations(w *os.File, vs []coverage.Violation) {
	for _, v := range vs {
		fmt.Fprintf(w, "coverage: %s %s observed=%.2f%% want>=%.2f%%\n",
			v.Package, v.Kind, v.Percent, v.Want)
	}
}
