package journaltest_test

import (
	"strings"
	"testing"

	"github.com/mikedewar/agent/internal/testkit/journaltest"
)

// TestJournalTest_SequenceMatcherFailureMessages is the headline test: a
// correct in-order subsequence must not fail, a missing-event or
// out-of-order sequence must fail with a message that names the first
// missing event and shows the full observed journal.
func TestJournalTest_SequenceMatcherFailureMessages(t *testing.T) {
	t.Parallel()
	j := journaltest.New()
	j.Add("turn_started")
	j.Add("tool_dispatch")
	j.Add("tool_result")
	j.Add("wm_commit")
	j.Add("turn_completed")

	t.Run("InOrder_correct_passes", func(t *testing.T) {
		rec := newRecorder(t)
		journaltest.Expect(rec, j).SequenceInOrder("turn_started", "wm_commit", "turn_completed")
		rec.mustNotHaveFailed("correct subsequence")
	})
	t.Run("InOrder_missing_fails_and_reports", func(t *testing.T) {
		rec := newRecorder(t)
		journaltest.Expect(rec, j).SequenceInOrder("turn_started", "ghost_event", "turn_completed")
		rec.mustHaveFailedContaining("ghost_event")
		rec.mustHaveFailedContaining("turn_started")
	})
	t.Run("InOrder_wrong_order_fails", func(t *testing.T) {
		rec := newRecorder(t)
		journaltest.Expect(rec, j).SequenceInOrder("turn_completed", "turn_started")
		rec.mustHaveFailedContaining("turn_started")
	})
	t.Run("ExactSequence_correct_passes", func(t *testing.T) {
		rec := newRecorder(t)
		journaltest.Expect(rec, j).ExactSequence("turn_started", "tool_dispatch", "tool_result", "wm_commit", "turn_completed")
		rec.mustNotHaveFailed("exact sequence correct")
	})
	t.Run("ExactSequence_missing_fails", func(t *testing.T) {
		rec := newRecorder(t)
		journaltest.Expect(rec, j).ExactSequence("turn_started", "turn_completed")
		rec.mustHaveFailed("exact sequence mismatch")
	})
}

// recorder captures Errorf/Fatalf and their messages so tests can assert
// the message quality, not just the fact of failure.
type recorder struct {
	testing.TB
	t      *testing.T
	failed bool
	msgs   []string
}

func newRecorder(t *testing.T) *recorder { return &recorder{TB: t, t: t} }

func (r *recorder) Errorf(format string, args ...any) {
	r.failed = true
	r.msgs = append(r.msgs, sprintf(format, args...))
}
func (r *recorder) Fatalf(format string, args ...any) {
	r.failed = true
	r.msgs = append(r.msgs, sprintf(format, args...))
}
func (r *recorder) Fail()    { r.failed = true }
func (r *recorder) FailNow() { r.failed = true }
func (r *recorder) Helper()  { r.t.Helper() }

func (r *recorder) mustHaveFailed(name string) {
	r.t.Helper()
	if !r.failed {
		r.t.Fatalf("journaltest %s: expected failure, got none", name)
	}
}
func (r *recorder) mustNotHaveFailed(name string) {
	r.t.Helper()
	if r.failed {
		r.t.Fatalf("journaltest %s: expected no failure, got one. msgs=%v", name, r.msgs)
	}
}
func (r *recorder) mustHaveFailedContaining(needle string) {
	r.t.Helper()
	if !r.failed {
		r.t.Fatalf("journaltest: expected failure containing %q, got none", needle)
	}
	for _, m := range r.msgs {
		if strings.Contains(m, needle) {
			return
		}
	}
	r.t.Fatalf("journaltest: failure messages %v do not contain %q", r.msgs, needle)
}

// sprintf is a minimal stand-in for fmt.Sprintf to keep this test file free
// of fmt-vs-TB confusion when an implementation changes its format strings.
func sprintf(format string, args ...any) string {
	s := format
	for _, a := range args {
		s += " "
		switch v := a.(type) {
		case string:
			s += v
		case []string:
			s += strings.Join(v, ",")
		default:
			s += "?"
		}
	}
	return s
}
