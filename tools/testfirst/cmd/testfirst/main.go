// Command testfirst enforces the test-first discipline on a PR diff.
// It runs `git diff --name-status <base>...<head>` under the hood and
// fails if any package has a non-test Go change without a paired
// _test.go change (unless the PR has the `no-test-needed` label).
//
// Typical CI invocation:
//
//	testfirst -base=origin/main -head=HEAD -labels="${PR_LABELS}"
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/mikedewar/agent/tools/testfirst"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("testfirst", flag.ContinueOnError)
	fs.SetOutput(stderr)
	base := fs.String("base", "origin/main", "base ref for the diff")
	head := fs.String("head", "HEAD", "head ref for the diff")
	labels := fs.String("labels", "", "comma-separated PR labels; the gate is bypassed with 'no-test-needed'")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	cmd := exec.Command("git", "diff", "--name-status", *base+"..."+*head)
	cmd.Stderr = stderr
	out, err := cmd.Output()
	if err != nil {
		fmt.Fprintf(stderr, "testfirst: git diff: %v\n", err)
		return 2
	}
	files, err := testfirst.ParseGitDiff(strings.NewReader(string(out)))
	if err != nil {
		fmt.Fprintf(stderr, "testfirst: parse diff: %v\n", err)
		return 2
	}
	v := testfirst.Classify(files, testfirst.Options{Labels: splitLabels(*labels)})
	switch {
	case v.Bypassed:
		fmt.Fprintln(stdout, "testfirst: bypassed via no-test-needed label")
		return 0
	case v.OK:
		fmt.Fprintf(stdout, "testfirst: ok (%d files)\n", len(files))
		return 0
	}
	fmt.Fprintln(stderr, "testfirst: packages changed production code without a paired _test.go change:")
	for _, p := range v.MissingTests {
		fmt.Fprintf(stderr, "  %s\n", p)
	}
	fmt.Fprintln(stderr, "testfirst: either add tests or add the `no-test-needed` label to the PR")
	return 1
}

func splitLabels(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
