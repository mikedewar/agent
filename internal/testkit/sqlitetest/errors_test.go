package sqlitetest_test

import (
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/mikedewar/agent/internal/testkit/sqlitetest"
)

// TestSQLiteTest_ExecPanicsOnBadSQL asserts Exec panics with a message
// including the query and the driver error.
func TestSQLiteTest_ExecPanicsOnBadSQL(t *testing.T) {
	t.Parallel()
	db := sqlitetest.Open(t)
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("expected panic, got none")
		}
		msg, _ := r.(string)
		if !strings.Contains(msg, "NOT_A_STATEMENT") {
			t.Errorf("panic message %q missing query", msg)
		}
	}()
	db.Exec("NOT_A_STATEMENT")
}

// TestSQLiteTest_QueryIntPanicsOnZeroRows asserts QueryInt panics when the
// query returns no rows (sql.ErrNoRows path).
func TestSQLiteTest_QueryIntPanicsOnZeroRows(t *testing.T) {
	t.Parallel()
	db := sqlitetest.Open(t)
	db.Exec("CREATE TABLE empty (v INTEGER)")
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("expected panic, got none")
		}
		msg, _ := r.(string)
		if !strings.Contains(msg, "QueryInt") {
			t.Errorf("panic message %q missing QueryInt tag", msg)
		}
	}()
	db.QueryInt("SELECT v FROM empty")
}

// TestSQLiteTest_ApplyMigrationsFailsOnBadSQL asserts a syntactically bad
// migration fails the test via tb.Fatalf — captured via a recorder.
func TestSQLiteTest_ApplyMigrationsFailsOnBadSQL(t *testing.T) {
	t.Parallel()
	db := sqlitetest.Open(t)
	fsys := fstest.MapFS{
		"001_broken.sql": {Data: []byte("THIS IS NOT SQL;")},
	}
	rec := newRecorder(t)
	func() {
		defer func() { _ = recover() }()
		sqlitetest.ApplyMigrations(rec, db, fsys)
	}()
	if !rec.failed {
		t.Fatalf("expected ApplyMigrations to fail on bad SQL")
	}
}

// TestSQLiteTest_ApplyMigrationsSkipsNonSQL asserts non-.sql entries are
// ignored (covers the extension-filter branch).
func TestSQLiteTest_ApplyMigrationsSkipsNonSQL(t *testing.T) {
	t.Parallel()
	db := sqlitetest.Open(t)
	fsys := fstest.MapFS{
		"README.md":    {Data: []byte("not a migration")},
		"001_good.sql": {Data: []byte("CREATE TABLE t (id INTEGER);")},
	}
	applied := sqlitetest.ApplyMigrations(t, db, fsys)
	if len(applied) != 1 || applied[0] != "001_good.sql" {
		t.Fatalf("applied = %v, want [001_good.sql]", applied)
	}
	_ = filepath.Base("x") // avoid unused import if we reorganise later
}

type recorder struct {
	testing.TB
	t        *testing.T
	failed   bool
	cleanups []func()
}

func newRecorder(t *testing.T) *recorder { return &recorder{TB: t, t: t} }

func (r *recorder) Errorf(string, ...any) { r.failed = true }
func (r *recorder) Fatalf(string, ...any) { r.failed = true; panic("recorder.Fatalf") }
func (r *recorder) Fail()                 { r.failed = true }
func (r *recorder) FailNow()              { r.failed = true; panic("recorder.FailNow") }
func (r *recorder) Helper()               { r.t.Helper() }
func (r *recorder) Cleanup(f func())      { r.cleanups = append(r.cleanups, f) }
func (r *recorder) TempDir() string       { return r.t.TempDir() }
