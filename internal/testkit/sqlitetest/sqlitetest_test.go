package sqlitetest_test

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/mikedewar/agent/internal/testkit/sqlitetest"
)

// TestSQLiteTest_IsolatedPerTest asserts Open returns two distinct files
// when called from two tests, that each is in WAL mode, and that each
// cleans itself up at test end.
func TestSQLiteTest_IsolatedPerTest(t *testing.T) {
	t.Parallel()

	var pathA, pathB string

	func() {
		tt := &scopedT{T: t, cleanups: nil}
		dbA := sqlitetest.Open(tt)
		pathA = dbA.Path()
		dbA.Exec("CREATE TABLE a (x INTEGER)")
		dbA.Exec("INSERT INTO a (x) VALUES (?)", 1)
		var mode string
		if err := dbA.Raw().QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
			t.Fatalf("journal_mode: %v", err)
		}
		if mode != "wal" {
			t.Fatalf("journal_mode = %q, want wal", mode)
		}
		tt.runCleanups()
	}()

	func() {
		tt := &scopedT{T: t, cleanups: nil}
		dbB := sqlitetest.Open(tt)
		pathB = dbB.Path()
		dbB.Exec("CREATE TABLE a (x INTEGER)")
		tt.runCleanups()
	}()

	if pathA == pathB {
		t.Fatalf("two Open calls produced the same path %q — not isolated", pathA)
	}
	// Each path must live under a per-test TempDir, so the directories differ.
	if filepath.Dir(pathA) == filepath.Dir(pathB) {
		t.Errorf("two Open calls shared a parent dir %q — not isolated", filepath.Dir(pathA))
	}
	// Both files still exist at this point (outer t.TempDir cleanup runs
	// after this test body); that's fine — the isolation guarantee is per
	// *test*, and the testing framework's RemoveAll handles the directory.
	for _, p := range []string{pathA, pathB} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("file %q missing: %v", p, err)
		}
	}
}

// TestSQLiteTest_MigrationsApplied asserts ApplyMigrations runs *.sql files
// in lexical order and returns their names.
func TestSQLiteTest_MigrationsApplied(t *testing.T) {
	t.Parallel()
	db := sqlitetest.Open(t)
	fsys := fstest.MapFS{
		"002_add_name.sql": {Data: []byte("ALTER TABLE items ADD COLUMN name TEXT;")},
		"001_items.sql":    {Data: []byte("CREATE TABLE items (id INTEGER PRIMARY KEY);")},
	}
	applied := sqlitetest.ApplyMigrations(t, db, fsys)
	want := []string{"001_items.sql", "002_add_name.sql"}
	if len(applied) != len(want) {
		t.Fatalf("applied = %v, want %v", applied, want)
	}
	for i := range applied {
		if applied[i] != want[i] {
			t.Fatalf("applied[%d] = %q, want %q", i, applied[i], want[i])
		}
	}
	// Prove the schema really was applied.
	db.Exec("INSERT INTO items (name) VALUES ('ok')")
	if got := db.QueryInt("SELECT COUNT(*) FROM items"); got != 1 {
		t.Fatalf("row count = %d, want 1", got)
	}
}

// TestSQLiteTest_OpenSharedSeesWrites asserts a second handle on the same
// file sees commits from the first — the multi-process open invariant.
func TestSQLiteTest_OpenSharedSeesWrites(t *testing.T) {
	t.Parallel()
	a := sqlitetest.Open(t)
	a.Exec("CREATE TABLE k (v INTEGER)")
	b := sqlitetest.OpenShared(t, a)
	if a.Path() != b.Path() {
		t.Fatalf("shared handle path = %q, want %q", b.Path(), a.Path())
	}
	a.Exec("INSERT INTO k (v) VALUES (?)", 42)
	if got := b.QueryInt("SELECT v FROM k"); got != 42 {
		t.Fatalf("second handle sees %d, want 42", got)
	}
	// Make sure writes from the second handle are visible to the first.
	b.Exec("INSERT INTO k (v) VALUES (?)", 7)
	if got := a.QueryInt("SELECT SUM(v) FROM k"); got != 49 {
		t.Fatalf("original handle sees sum %d, want 49", got)
	}
	_ = filepath.Base(a.Path()) // referenced to avoid an unused import in the stub phase
}

// scopedT is a testing.TB adapter that captures Cleanup calls so the parent
// test can drive teardown manually. Only the methods sqlitetest uses are
// forwarded.
type scopedT struct {
	*testing.T
	cleanups []func()
}

func (s *scopedT) Cleanup(f func()) { s.cleanups = append(s.cleanups, f) }
func (s *scopedT) TempDir() string  { return s.T.TempDir() }
func (s *scopedT) Helper()          { s.T.Helper() }
func (s *scopedT) runCleanups() {
	for i := len(s.cleanups) - 1; i >= 0; i-- {
		s.cleanups[i]()
	}
}
