//go:build pisystem

package pisystem

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFindRepoRoot exercises the go.mod walk-up.
func TestFindRepoRoot(t *testing.T) {
	root, err := findRepoRoot()
	if err != nil {
		t.Fatalf("findRepoRoot: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("expected go.mod at %s: %v", root, err)
	}
	if !strings.Contains(root, "agent") {
		t.Errorf("expected repo root to contain 'agent', got %q", root)
	}
}

// TestShortTrimsHashes covers the short-hash helper used in PathGuard
// diff output.
func TestShortTrimsHashes(t *testing.T) {
	long := "0123456789abcdef0123456789abcdef"
	if got := short(long); got != "0123456789ab" {
		t.Errorf("short(%q) = %q; want %q", long, got, "0123456789ab")
	}
	// Under 12 chars: returned untouched.
	if got := short("abc"); got != "abc" {
		t.Errorf("short(%q) = %q; want %q", "abc", got, "abc")
	}
}

// TestPathGuard_DiffReportsChanges mutates a seeded file after
// snapshot; diff() must report changed/added/missing entries.
func TestPathGuard_DiffReportsChanges(t *testing.T) {
	dir := t.TempDir()
	keep := filepath.Join(dir, "keep")
	if err := os.WriteFile(keep, []byte("orig"), 0o644); err != nil {
		t.Fatalf("seed keep: %v", err)
	}
	remove := filepath.Join(dir, "remove")
	if err := os.WriteFile(remove, []byte("vanish"), 0o644); err != nil {
		t.Fatalf("seed remove: %v", err)
	}

	g, err := NewPathGuard([]string{dir})
	if err != nil {
		t.Fatalf("NewPathGuard: %v", err)
	}

	if err := os.WriteFile(keep, []byte("mutated"), 0o644); err != nil {
		t.Fatalf("mutate keep: %v", err)
	}
	if err := os.Remove(remove); err != nil {
		t.Fatalf("delete remove: %v", err)
	}
	add := filepath.Join(dir, "added")
	if err := os.WriteFile(add, []byte("new"), 0o644); err != nil {
		t.Fatalf("seed added: %v", err)
	}

	diff := g.diff(g.Snapshot())
	if !strings.Contains(diff, "changed: ") {
		t.Errorf("diff missing 'changed:' line:\n%s", diff)
	}
	if !strings.Contains(diff, "missing: ") {
		t.Errorf("diff missing 'missing:' line:\n%s", diff)
	}
	if !strings.Contains(diff, "added:   ") {
		t.Errorf("diff missing 'added:' line:\n%s", diff)
	}
}

// TestPathGuard_DiffEmptyOnNoChange proves a clean Snapshot produces
// empty diff output — the happy path for the production-path guard.
func TestPathGuard_DiffEmptyOnNoChange(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x"), []byte("x"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	g, err := NewPathGuard([]string{dir})
	if err != nil {
		t.Fatalf("NewPathGuard: %v", err)
	}
	if got := g.diff(g.Snapshot()); got != "" {
		t.Errorf("expected empty diff; got:\n%s", got)
	}
}

// TestPathGuard_SingleFileRoot exercises the non-dir branch of
// hashPaths (the guard is pointed at a file, not a dir).
func TestPathGuard_SingleFileRoot(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "single")
	if err := os.WriteFile(f, []byte("hi"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	g, err := NewPathGuard([]string{f})
	if err != nil {
		t.Fatalf("NewPathGuard: %v", err)
	}
	snap := g.Snapshot()
	if _, ok := snap[f]; !ok {
		t.Errorf("snapshot missing %s", f)
	}
}

// TestHashFile_MatchesSHA256 covers the hashFile helper.
func TestHashFile_MatchesSHA256(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x")
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	sum, err := hashFile(path)
	if err != nil {
		t.Fatalf("hashFile: %v", err)
	}
	// sha256("hello") = 2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824
	const want = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	if sum != want {
		t.Errorf("hashFile = %s; want %s", sum, want)
	}
	// Missing file: error path.
	if _, err := hashFile(filepath.Join(dir, "does-not-exist")); err == nil {
		t.Errorf("hashFile on missing file: want error, got nil")
	}
}

// TestEnsureNATSBinary_Cached makes sure a second call after the
// sync.Once build short-circuits and returns the same path.
func TestEnsureNATSBinary_Cached(t *testing.T) {
	first, err := ensureNATSBinary()
	if err != nil {
		t.Fatalf("ensureNATSBinary first: %v", err)
	}
	if first == "" {
		t.Fatalf("ensureNATSBinary first: empty path")
	}
	second, err := ensureNATSBinary()
	if err != nil {
		t.Fatalf("ensureNATSBinary second: %v", err)
	}
	if first != second {
		t.Errorf("ensureNATSBinary not cached: %q vs %q", first, second)
	}
	if _, err := os.Stat(first); err != nil {
		t.Errorf("ensureNATSBinary path missing on disk: %v", err)
	}
}
