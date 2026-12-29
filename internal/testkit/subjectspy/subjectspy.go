// Package subjectspy records every NATS subject published while a test is
// running so tests can prove negatives — "no control-subject message ever
// leaked onto the bus during this scenario." It subscribes to ">" on the
// given connection and keeps a thread-safe log of (subject, headers)
// tuples.
package subjectspy

import (
	"testing"

	"github.com/nats-io/nats.go"
)

// Entry is one captured publish. Header is copied, not aliased.
type Entry struct {
	Subject string
	Header  nats.Header
}

// Start attaches a spy to nc. Unsubscribe is scheduled via t.Cleanup.
//
// Stub.
func Start(tb testing.TB, nc *nats.Conn) *Spy {
	tb.Helper()
	_ = nc
	return &Spy{tb: tb}
}

// Spy is the handle returned by Start.
type Spy struct {
	tb      testing.TB
	entries []Entry
}

// Entries returns a snapshot of everything captured so far, in order.
func (s *Spy) Entries() []Entry {
	out := make([]Entry, len(s.entries))
	copy(out, s.entries)
	return out
}

// Subjects returns just the subject names in order. Convenience for tests
// that only care about subjects.
func (s *Spy) Subjects() []string {
	out := make([]string, 0, len(s.entries))
	for _, e := range s.entries {
		out = append(out, e.Subject)
	}
	return out
}

// AssertNoSubjectMatching fails the test if any captured subject matches
// the NATS subject pattern (with `*` and `>` wildcards). Useful for proving
// control traffic didn't escape onto the public bus.
//
// Stub.
func (s *Spy) AssertNoSubjectMatching(pattern string) {
	s.tb.Helper()
	_ = pattern
	s.tb.Errorf("subjectspy.AssertNoSubjectMatching: not implemented")
}

// Bind returns a view of this spy that uses tb for its assertion failures.
// The underlying capture state is shared so Subjects() etc. see the same
// entries. Used by tests that want to run the matcher against a captured
// testing.TB.
func (s *Spy) Bind(tb testing.TB) *Spy {
	return &Spy{tb: tb, entries: s.entries}
}
