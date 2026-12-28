package agent_test

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLayout_MatchesPlan asserts that the repository has every directory called
// out in plan/README.md § Repository layout, and that every internal/* package
// has a doc.go stub so `go build ./...` and `go test ./...` work on a fresh
// checkout.
//
// Required by issue #1 (phase-0 scaffold).
func TestLayout_MatchesPlan(t *testing.T) {
	t.Parallel()

	wantDirs := []string{
		"cmd/agentd",
		"cmd/agent",
		"internal/claudecode",
		"internal/mcpshim",
		"internal/tools",
		"internal/session",
		"internal/convo",
		"internal/journal",
		"internal/worldmodel",
		"internal/shacl",
		"internal/router",
		"internal/scheduler",
		"internal/bus",
		"internal/quota",
		"internal/api",
		"internal/admin",
		"internal/store",
		"internal/clientui",
		"internal/clock",
		"internal/testkit",
		"deploy/pi",
		"deploy/rex",
		"tools/coverage",
		"tools/acceptance",
		"tools/lint/clocklint",
		"tools/recordfixtures",
		"coverage",
		"docs",
	}
	for _, dir := range wantDirs {
		info, err := os.Stat(dir)
		if err != nil {
			t.Errorf("missing directory %q: %v", dir, err)
			continue
		}
		if !info.IsDir() {
			t.Errorf("%q exists but is not a directory", dir)
		}
	}

	internalPkgs := []string{
		"internal/claudecode",
		"internal/mcpshim",
		"internal/tools",
		"internal/session",
		"internal/convo",
		"internal/journal",
		"internal/worldmodel",
		"internal/shacl",
		"internal/router",
		"internal/scheduler",
		"internal/bus",
		"internal/quota",
		"internal/api",
		"internal/admin",
		"internal/store",
		"internal/clientui",
		"internal/clock",
		"internal/testkit",
	}
	for _, pkg := range internalPkgs {
		doc := filepath.Join(pkg, "doc.go")
		if _, err := os.Stat(doc); err != nil {
			t.Errorf("missing %q: %v", doc, err)
		}
	}
}
