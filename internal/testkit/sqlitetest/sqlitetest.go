// Package sqlitetest provides per-test SQLite databases with migrations
// pre-applied and a helper that opens the same database file from a second
// handle so multi-process access can be exercised without spawning a
// subprocess. See plan/README.md A5 for the driver choice
// (modernc.org/sqlite, pure Go so it cross-compiles to linux/arm64 cleanly).
//
// Every function takes testing.TB and schedules teardown via t.Cleanup;
// callers never close anything themselves.
package sqlitetest

import (
	"database/sql"
	"io/fs"
	"path/filepath"
	"sort"
	"testing"

	_ "modernc.org/sqlite"
)

// dsnParams enable WAL mode and foreign-key checks. _txlock=immediate makes
// write transactions grab the write lock up front so concurrent writers
// serialise cleanly instead of racing to upgrade.
const dsnParams = "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_txlock=immediate"

// Open creates a fresh SQLite database in a temp dir, enables WAL mode, and
// returns a *DB whose Close is scheduled via t.Cleanup. The file lives under
// t.TempDir(); no migrations are applied — call ApplyMigrations for that.
func Open(tb testing.TB) *DB {
	tb.Helper()
	path := filepath.Join(tb.TempDir(), "test.db")
	db, err := sql.Open("sqlite", path+dsnParams)
	if err != nil {
		tb.Fatalf("sqlitetest: open %s: %v", path, err)
	}
	if err := db.Ping(); err != nil {
		tb.Fatalf("sqlitetest: ping %s: %v", path, err)
	}
	tb.Cleanup(func() { _ = db.Close() })
	return &DB{raw: db, path: path}
}

// OpenShared returns a second *DB pointing at the same file as orig so a
// test can exercise multi-process-style open semantics. The new handle's
// Close is scheduled via t.Cleanup.
func OpenShared(tb testing.TB, orig *DB) *DB {
	tb.Helper()
	db, err := sql.Open("sqlite", orig.path+dsnParams)
	if err != nil {
		tb.Fatalf("sqlitetest: open shared %s: %v", orig.path, err)
	}
	if err := db.Ping(); err != nil {
		tb.Fatalf("sqlitetest: ping shared %s: %v", orig.path, err)
	}
	tb.Cleanup(func() { _ = db.Close() })
	return &DB{raw: db, path: orig.path}
}

// ApplyMigrations runs every *.sql file in fsys in lexical order against db
// and returns the names of files applied.
func ApplyMigrations(tb testing.TB, db *DB, fsys fs.FS) []string {
	tb.Helper()
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		tb.Fatalf("sqlitetest: read migrations dir: %v", err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".sql" {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for _, n := range names {
		data, err := fs.ReadFile(fsys, n)
		if err != nil {
			tb.Fatalf("sqlitetest: read %s: %v", n, err)
		}
		if _, err := db.raw.Exec(string(data)); err != nil {
			tb.Fatalf("sqlitetest: apply %s: %v", n, err)
		}
	}
	return names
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

// Exec runs a statement and panics on error. For tests that don't care
// about result rows.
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
