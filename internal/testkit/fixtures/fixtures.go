// Package fixtures loads recorded stream-json transcripts captured from a
// real Claude Code CLI run. Tests compare fakeclaude output against these
// fixtures so when the CLI's wire format changes we see a diff, not silence.
//
// Fixtures live under internal/testkit/testdata/fixtures/<cli-version>/<name>.jsonl
// and are one JSON event per line.
package fixtures

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Fixture is a recorded CLI transcript for a specific cli version.
type Fixture struct {
	CLIVersion string
	Name       string
	Events     []map[string]any
}

// Load reads the fixture <cliVersion>/<name>.jsonl relative to this package's
// testdata directory. It resolves that path relative to this source file so
// callers don't have to worry about the test working dir.
func Load(cliVersion, name string) (*Fixture, error) {
	if cliVersion == "" {
		return nil, errors.New("fixtures.Load: cliVersion is required")
	}
	if name == "" {
		return nil, errors.New("fixtures.Load: name is required")
	}
	root, err := testdataDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(root, "fixtures", cliVersion, name+".jsonl")
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("fixtures.Load %s/%s: %w", cliVersion, name, err)
	}
	defer f.Close()

	fx := &Fixture{CLIVersion: cliVersion, Name: name}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev map[string]any
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			return nil, fmt.Errorf("fixtures.Load %s/%s: parse line %d: %w", cliVersion, name, len(fx.Events)+1, err)
		}
		fx.Events = append(fx.Events, ev)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("fixtures.Load %s/%s: scan: %w", cliVersion, name, err)
	}
	return fx, nil
}

// testdataDir returns the absolute path to internal/testkit/testdata by using
// the caller location of this source file.
func testdataDir() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", errors.New("fixtures: runtime.Caller failed")
	}
	// file is .../internal/testkit/fixtures/fixtures.go — go up two to
	// internal/testkit, then join testdata.
	return filepath.Join(filepath.Dir(filepath.Dir(file)), "testdata"), nil
}
