// Package subjectspy records every NATS subject published while a test is
// running so tests can prove negatives — "no control-subject message ever
// leaked onto the bus during this scenario." It subscribes to ">" on the
// given connection and keeps a thread-safe log of (subject, headers)
// tuples.
package subjectspy

import (
	"sync"
	"testing"

	"github.com/nats-io/nats.go"
)

// Entry is one captured publish. Header is copied, not aliased.
type Entry struct {
	Subject string
	Header  nats.Header
}

// Start attaches a spy to nc. Unsubscribe is scheduled via t.Cleanup.
func Start(tb testing.TB, nc *nats.Conn) *Spy {
	tb.Helper()
	s := &Spy{tb: tb, state: &state{}}
	sub, err := nc.Subscribe(">", s.onMsg)
	if err != nil {
		tb.Fatalf("subjectspy.Start: subscribe: %v", err)
	}
	tb.Cleanup(func() { _ = sub.Unsubscribe() })
	return s
}

// Spy is the handle returned by Start.
type Spy struct {
	tb    testing.TB
	state *state
}

// state is shared across Bind-ed views so entries recorded through the
// original spy are visible via views bound to a captured TB.
type state struct {
	mu      sync.Mutex
	entries []Entry
}

func (s *Spy) onMsg(m *nats.Msg) {
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	hdr := make(nats.Header, len(m.Header))
	for k, v := range m.Header {
		hdr[k] = append([]string(nil), v...)
	}
	s.state.entries = append(s.state.entries, Entry{Subject: m.Subject, Header: hdr})
}

// Entries returns a snapshot of everything captured so far, in order.
func (s *Spy) Entries() []Entry {
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	out := make([]Entry, len(s.state.entries))
	copy(out, s.state.entries)
	return out
}

// Subjects returns just the subject names in order.
func (s *Spy) Subjects() []string {
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	out := make([]string, 0, len(s.state.entries))
	for _, e := range s.state.entries {
		out = append(out, e.Subject)
	}
	return out
}

// AssertNoSubjectMatching fails the test if any captured subject matches
// the NATS subject pattern (with `*` and `>` wildcards). Useful for proving
// control traffic didn't escape onto the public bus.
func (s *Spy) AssertNoSubjectMatching(pattern string) {
	s.tb.Helper()
	tokens := splitSubject(pattern)
	for _, e := range s.Entries() {
		if subjectMatches(tokens, splitSubject(e.Subject)) {
			s.tb.Errorf("subjectspy.AssertNoSubjectMatching: subject %q matched pattern %q",
				e.Subject, pattern)
		}
	}
}

// Bind returns a view of this spy that uses tb for its assertion failures.
// State is shared.
func (s *Spy) Bind(tb testing.TB) *Spy {
	return &Spy{tb: tb, state: s.state}
}

func splitSubject(s string) []string {
	// NATS subject tokens are separated by '.'. Returns at least [""].
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '.' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	out = append(out, s[start:])
	return out
}

// subjectMatches reports whether candidate matches pattern per NATS
// wildcard rules: '*' matches exactly one token, '>' matches one or more
// trailing tokens.
func subjectMatches(pattern, candidate []string) bool {
	for i, p := range pattern {
		if p == ">" {
			return i < len(candidate) // '>' must match at least one token
		}
		if i >= len(candidate) {
			return false
		}
		if p == "*" {
			continue
		}
		if p != candidate[i] {
			return false
		}
	}
	return len(pattern) == len(candidate)
}
