package subjectspy_test

import (
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/mikedewar/agent/internal/testkit/embeddednats"
	"github.com/mikedewar/agent/internal/testkit/subjectspy"
)

// TestSubjectSpy_RecordsAllSubjects publishes on three subjects and asserts
// the spy's Subjects() lists each in the order they appeared.
func TestSubjectSpy_RecordsAllSubjects(t *testing.T) {
	t.Parallel()
	ns := embeddednats.Start(t)
	nc, err := nats.Connect(ns.URL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(nc.Close)
	spy := subjectspy.Start(t, nc)

	for _, s := range []string{"public.a", "public.b", "ctrl.quota"} {
		if err := nc.Publish(s, []byte("x")); err != nil {
			t.Fatalf("publish: %v", err)
		}
	}
	if err := nc.Flush(); err != nil {
		t.Fatalf("flush: %v", err)
	}
	// Spy subscribes with its own connection; give the server a moment.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(spy.Subjects()) >= 3 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	got := spy.Subjects()
	if len(got) != 3 {
		t.Fatalf("captured %d subjects, want 3: %v", len(got), got)
	}
	want := []string{"public.a", "public.b", "ctrl.quota"}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("subjects[%d] = %q, want %q (all=%v)", i, got[i], want[i], got)
		}
	}
}

// TestSubjectSpy_AssertNoSubjectMatchingFails proves the wildcard matcher:
// a pattern that doesn't match stays silent; one that does fires.
func TestSubjectSpy_AssertNoSubjectMatchingFails(t *testing.T) {
	t.Parallel()
	ns := embeddednats.Start(t)
	nc, err := nats.Connect(ns.URL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(nc.Close)
	spy := subjectspy.Start(t, nc)
	if err := nc.Publish("ctrl.quota.exceeded", []byte("x")); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if err := nc.Flush(); err != nil {
		t.Fatalf("flush: %v", err)
	}
	// Wait for the spy to pick up the publish.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(spy.Subjects()) >= 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// A non-matching pattern must stay silent.
	rec := newRecorder(t)
	bindSpyTB(spy, rec).AssertNoSubjectMatching("other.>")
	rec.mustNotHaveFailed("non-matching pattern")

	// A matching pattern must fail.
	rec = newRecorder(t)
	bindSpyTB(spy, rec).AssertNoSubjectMatching("ctrl.>")
	rec.mustHaveFailed("matching pattern")
}

type recorder struct {
	testing.TB
	t      *testing.T
	failed bool
}

func newRecorder(t *testing.T) *recorder { return &recorder{TB: t, t: t} }

func (r *recorder) Errorf(string, ...any) { r.failed = true }
func (r *recorder) Fatalf(string, ...any) { r.failed = true }
func (r *recorder) Fail()                 { r.failed = true }
func (r *recorder) FailNow()              { r.failed = true }
func (r *recorder) Helper()               { r.t.Helper() }

func (r *recorder) mustHaveFailed(name string) {
	r.t.Helper()
	if !r.failed {
		r.t.Fatalf("subjectspy %s: expected failure, got none", name)
	}
}
func (r *recorder) mustNotHaveFailed(name string) {
	r.t.Helper()
	if r.failed {
		r.t.Fatalf("subjectspy %s: expected no failure, got one", name)
	}
}

// bindSpyTB swaps the recorder in as the TB used by the spy's assertions.
// The Spy exposes a Bind method the implementation adds so tests can run
// its assertions against a captured TB.
func bindSpyTB(spy *subjectspy.Spy, tb testing.TB) *subjectspy.Spy {
	return spy.Bind(tb)
}
