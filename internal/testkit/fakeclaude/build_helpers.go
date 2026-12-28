package fakeclaude

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// repoRoot walks up from the current working directory until it finds a
// go.mod file so `go build ./internal/...` can be invoked from the module
// root even when tests run from a sub-package dir.
func repoRoot(tb testing.TB) string {
	tb.Helper()
	wd, err := os.Getwd()
	if err != nil {
		tb.Fatalf("fakeclaude: getwd: %v", err)
	}
	dir := wd
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			tb.Fatalf("fakeclaude: no go.mod found walking up from %s", wd)
		}
		dir = parent
	}
}

// osMkdirTempShared creates a process-wide temp directory for the compiled
// binary. We avoid t.TempDir because that is scoped to a single test and the
// binary is shared across every test in the package.
func osMkdirTempShared() (string, error) {
	dir, err := os.MkdirTemp("", "fakeclaude-bin-*")
	if err != nil {
		return "", errors.Join(errors.New("mktemp"), err)
	}
	return dir, nil
}
