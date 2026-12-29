// Package journaltest matches an in-memory sequence of journal events
// emitted by code under test. The matcher looks for a subsequence (not a
// prefix) so a test can assert key milestones without pinning every
// intermediate event.
//
// Failure messages include the full observed sequence so a reader can see
// what was recorded.
package journaltest

import (
	"strings"
	"testing"
)

// Journal records Event names as the code under test calls Add. It is
// deliberately minimal: a journal in production carries structured payloads,
// but here we only need the event ordering to drive matchers.
type Journal struct {
	events []string
}

// New returns an empty Journal.
func New() *Journal { return &Journal{} }

// Add records an event name.
func (j *Journal) Add(event string) { j.events = append(j.events, event) }

// Events returns a copy of the recorded event names in order.
func (j *Journal) Events() []string {
	out := make([]string, len(j.events))
	copy(out, j.events)
	return out
}

// Expect starts a fluent assertion.
func Expect(tb testing.TB, j *Journal) *Expecter {
	tb.Helper()
	return &Expecter{tb: tb, j: j}
}

// Expecter chains assertions on a Journal.
type Expecter struct {
	tb testing.TB
	j  *Journal
}

// SequenceInOrder asserts that want appears as a subsequence of the journal
// in order (other events may appear between them). Fails via t.Errorf with
// a message naming the first want element that wasn't found and the full
// observed sequence.
func (e *Expecter) SequenceInOrder(want ...string) *Expecter {
	e.tb.Helper()
	got := e.j.events
	i := 0
	for _, g := range got {
		if i < len(want) && g == want[i] {
			i++
		}
	}
	if i < len(want) {
		e.tb.Errorf("journaltest: missing %q after %q in subsequence; wanted=%v, got=%v",
			want[i], strings.Join(want[:i], ","), want, got)
	}
	return e
}

// ExactSequence asserts the journal holds exactly want, in order.
func (e *Expecter) ExactSequence(want ...string) *Expecter {
	e.tb.Helper()
	got := e.j.events
	if len(got) != len(want) {
		e.tb.Errorf("journaltest: exact length %d, want %d; wanted=%v, got=%v",
			len(got), len(want), want, got)
		return e
	}
	for i := range got {
		if got[i] != want[i] {
			e.tb.Errorf("journaltest: event[%d] = %q, want %q; wanted=%v, got=%v",
				i, got[i], want[i], want, got)
			return e
		}
	}
	return e
}
