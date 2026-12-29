// Package sqlitetest provides per-test SQLite databases with migrations
// pre-applied and a helper that opens the same database file from a second
// handle so multi-process access can be exercised without spawning a
// subprocess. See plan/README.md A5 for the driver choice.
//
// Every function takes testing.TB and schedules teardown via t.Cleanup;
// callers never close anything themselves.
package sqlitetest

import (
	"database/sql"
	"io/fs"
	"testing"
)

// Open creates a fresh SQLite database in a temp dir, enables WAL mode, and
// returns a *sql.DB whose Close is scheduled via t.Cleanup. The file lives
// under t.TempDir(); no migrations are applied — call ApplyMigrations for
// that.
func Open(tb testing.TB) *DB {
	tb.Helper()
	tb.Fatalf("sqlitetest.Open: not implemented")
	return nil
}

// OpenShared returns a second *sql.DB pointing at the same file as orig so
// a test can exercise multi-process-style open semantics. The new handle's
// Close is scheduled via t.Cleanup.
func OpenShared(tb testing.TB, orig *DB) *DB {
	tb.Helper()
	tb.Fatalf("sqlitetest.OpenShared: not implemented")
	return nil
}

// ApplyMigrations runs every *.sql file in fsys in lexical order against db
// and returns the names of files applied. Each file may contain any number
// of statements separated by `-- +` on its own line (keeps simple cases
// readable without needing a full statement parser).
func ApplyMigrations(tb testing.TB, db *DB, fsys fs.FS) []string {
	tb.Helper()
	tb.Fatalf("sqlitetest.ApplyMigrations: not implemented")
	return nil
}

// DB wraps *sql.DB with a small set of panicking helpers so tests can stay
// terse. The embedded *sql.DB is reachable via Raw.
type DB struct {
	raw  *sql.DB
	path string
}

// Raw returns the underlying *sql.DB.
func (d *DB) Raw() *sql.DB { return d.raw }

// Path returns the on-disk path of the database file.
func (d *DB) Path() string { return d.path }

// Exec runs a statement and panics on error. For tests that don't care about
// result rows.
func (d *DB) Exec(query string, args ...any) {
	_, err := d.raw.Exec(query, args...)
	if err != nil {
		panic("sqlitetest: Exec(" + query + "): " + err.Error())
	}
}

// QueryInt runs a single-column, single-row query and returns the integer.
// Panics on error or on zero rows.
func (d *DB) QueryInt(query string, args ...any) int64 {
	var v int64
	if err := d.raw.QueryRow(query, args...).Scan(&v); err != nil {
		panic("sqlitetest: QueryInt(" + query + "): " + err.Error())
	}
	return v
}
