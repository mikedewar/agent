// Command recordfixtures drives the real Claude CLI for each
// committed scenario and writes redacted stream-json to
// internal/claudecode/testdata/<cli-version>/<scenario>.jsonl.
//
// It never retries, never installs into the agent's own config dir
// (ConfigDir is required), and never bypasses the invocation budget
// set by the caller. Run it on the Pi via `make test-realclaude`
// (one-shot) or via the systemd canary timer (weekly).
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/mikedewar/agent/tools/recordfixtures"
)

func main() {
	var (
		cliVersion = flag.String("cli-version", "2.1.220", "CLI version — writes into testdata/<cli-version>/")
		outDir     = flag.String("out", "internal/claudecode/testdata", "root of testdata")
		configDir  = flag.String("config-dir", "", "CLAUDE_CONFIG_DIR for the live CLI (REQUIRED; must be an isolated per-run dir)")
		binary     = flag.String("binary", "claude", "`claude` binary on PATH")
		only       = flag.String("only", "", "record just one scenario by name; empty = record all")
		timeout    = flag.Duration("timeout", 90*time.Second, "per-scenario wall-clock timeout")
	)
	flag.Parse()

	if *configDir == "" {
		fmt.Fprintln(os.Stderr, "recordfixtures: -config-dir is required (refuse to run against the default CLAUDE_CONFIG_DIR)")
		os.Exit(2)
	}

	rec := &recordfixtures.LiveRecorder{
		Binary:    *binary,
		ConfigDir: *configDir,
	}
	scenarios := recordfixtures.Scenarios()
	if *only != "" {
		var matched []recordfixtures.Scenario
		for _, s := range scenarios {
			if s.Name == *only {
				matched = append(matched, s)
			}
		}
		if len(matched) == 0 {
			fmt.Fprintf(os.Stderr, "recordfixtures: no scenario named %q\n", *only)
			os.Exit(1)
		}
		scenarios = matched
	}

	versionDir := filepath.Join(*outDir, *cliVersion)
	for _, s := range scenarios {
		ctx, cancel := context.WithTimeout(context.Background(), *timeout)
		data, err := rec.Record(ctx, s)
		cancel()
		if err != nil {
			fmt.Fprintf(os.Stderr, "recordfixtures: %s: %v\n", s.Name, err)
			os.Exit(1)
		}
		path := filepath.Join(versionDir, s.Name+".jsonl")
		if err := recordfixtures.WriteFixture(path, data); err != nil {
			fmt.Fprintf(os.Stderr, "recordfixtures: write %s: %v\n", path, err)
			os.Exit(1)
		}
		fmt.Printf("recorded %s → %s (%d bytes)\n", s.Name, path, len(data))
	}
}
