package natstest_test

import (
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/mikedewar/agent/internal/testkit/embeddednats"
	"github.com/mikedewar/agent/internal/testkit/natstest"
)

// TestNATSTest_AssertionsDetectMismatch publishes a known set of messages,
// drives a consumer so Pending/Redeliveries have meaningful values, then
// runs each assertion twice — once with the correct value (must not fire)
// and once with a planted mismatch (must fire). A stub that always errors
// fails the correct-value half; a correct implementation passes both.
func TestNATSTest_AssertionsDetectMismatch(t *testing.T) {
	t.Parallel()
	ns := embeddednats.Start(t)
	nc, err := nats.Connect(ns.URL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(nc.Close)
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatalf("jetstream: %v", err)
	}
	stream := "events"
	if _, err := js.CreateStream(t.Context(), jetstream.StreamConfig{
		Name:      stream,
		Subjects:  []string{"events.>"},
		Retention: jetstream.LimitsPolicy,
	}); err != nil {
		t.Fatalf("create stream: %v", err)
	}
	for i := 0; i < 3; i++ {
		msg := &nats.Msg{Subject: "events.x", Data: []byte("payload"), Header: nats.Header{}}
		msg.Header.Set("Nats-Msg-Id", "id-"+time.Now().Format("150405.000000000"))
		if _, err := js.PublishMsg(t.Context(), msg); err != nil {
			t.Fatalf("publish: %v", err)
		}
	}

	// A durable consumer so Pending and Redeliveries have something to look
	// at. Pull one message, Nak it so it redelivers at least once.
	consumer := "watcher"
	cons, err := js.CreateOrUpdateConsumer(t.Context(), stream, jetstream.ConsumerConfig{
		Durable:   consumer,
		AckPolicy: jetstream.AckExplicitPolicy,
	})
	if err != nil {
		t.Fatalf("consumer: %v", err)
	}
	m, err := cons.Next(jetstream.FetchMaxWait(500 * time.Millisecond))
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if err := m.Nak(); err != nil {
		t.Fatalf("nak: %v", err)
	}
	// Second fetch forces the server to count this message as redelivered.
	// Leave it unacked so NumRedelivered stays > 0 for the assertions below.
	time.Sleep(50 * time.Millisecond)
	if _, err := cons.Next(jetstream.FetchMaxWait(1 * time.Second)); err != nil {
		t.Fatalf("fetch after nak: %v", err)
	}
	time.Sleep(50 * time.Millisecond)

	t.Run("MessageCount", func(t *testing.T) {
		rec := newRecorder(t)
		natstest.Expect(rec, nc, stream).MessageCount(3)
		rec.mustNotHaveFailed("MessageCount correct value")

		rec = newRecorder(t)
		natstest.Expect(rec, nc, stream).MessageCount(99)
		rec.mustHaveFailed("MessageCount planted mismatch")
	})
	t.Run("Pending", func(t *testing.T) {
		rec := newRecorder(t)
		natstest.Expect(rec, nc, stream).Pending(consumer, 3)
		rec.mustNotHaveFailed("Pending correct value")

		rec = newRecorder(t)
		natstest.Expect(rec, nc, stream).Pending(consumer, 999)
		rec.mustHaveFailed("Pending planted mismatch")
	})
	t.Run("Redeliveries", func(t *testing.T) {
		rec := newRecorder(t)
		natstest.Expect(rec, nc, stream).Redeliveries(consumer, 1)
		rec.mustNotHaveFailed("Redeliveries correct value")

		rec = newRecorder(t)
		natstest.Expect(rec, nc, stream).Redeliveries(consumer, 999)
		rec.mustHaveFailed("Redeliveries planted mismatch")
	})
	t.Run("EveryMessageHasMsgID", func(t *testing.T) {
		rec := newRecorder(t)
		natstest.Expect(rec, nc, stream).EveryMessageHasMsgID()
		rec.mustNotHaveFailed("EveryMessageHasMsgID all tagged")

		if _, err := js.Publish(t.Context(), "events.x", []byte("no-id")); err != nil {
			t.Fatalf("publish: %v", err)
		}
		rec = newRecorder(t)
		natstest.Expect(rec, nc, stream).EveryMessageHasMsgID()
		rec.mustHaveFailed("EveryMessageHasMsgID planted mismatch")
	})
}

// recorder captures Errorf/Fatalf without aborting the parent test so we
// can assert each natstest assertion fires on planted mismatches and stays
// silent on correct values.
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
		r.t.Fatalf("natstest %s: expected failure, got none", name)
	}
}
func (r *recorder) mustNotHaveFailed(name string) {
	r.t.Helper()
	if r.failed {
		r.t.Fatalf("natstest %s: expected no failure, got one", name)
	}
}
