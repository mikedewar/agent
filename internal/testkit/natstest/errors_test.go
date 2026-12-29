package natstest_test

import (
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/mikedewar/agent/internal/testkit/embeddednats"
	"github.com/mikedewar/agent/internal/testkit/natstest"
)

func mustCreateStream(t *testing.T, nc *nats.Conn, name, subjects string) {
	t.Helper()
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatalf("jetstream: %v", err)
	}
	if _, err := js.CreateStream(t.Context(), jetstream.StreamConfig{
		Name:      name,
		Subjects:  []string{subjects},
		Retention: jetstream.LimitsPolicy,
	}); err != nil {
		t.Fatalf("create stream %q: %v", name, err)
	}
}

// TestNATSTest_StreamNotFound asserts every assertion surfaces an error
// (not a panic) when the stream doesn't exist. Exercises the error branch
// in streamInfo and its callers.
func TestNATSTest_StreamNotFound(t *testing.T) {
	t.Parallel()
	ns := embeddednats.Start(t)
	nc, err := nats.Connect(ns.URL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(nc.Close)

	cases := []struct {
		name string
		run  func(*recorder)
	}{
		{"MessageCount", func(r *recorder) { natstest.Expect(r, nc, "nope").MessageCount(0) }},
		{"EveryMessageHasMsgID", func(r *recorder) { natstest.Expect(r, nc, "nope").EveryMessageHasMsgID() }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := newRecorder(t)
			tc.run(rec)
			rec.mustHaveFailed(tc.name + " against missing stream")
		})
	}
}

// TestNATSTest_ConsumerNotFound asserts Pending and Redeliveries fail
// gracefully when the stream exists but the consumer doesn't.
func TestNATSTest_ConsumerNotFound(t *testing.T) {
	t.Parallel()
	ns := embeddednats.Start(t)
	nc, err := nats.Connect(ns.URL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(nc.Close)
	// A stream so streamInfo succeeds but consumerInfo fails.
	mustCreateStream(t, nc, "s2", "s2.>")

	cases := []struct {
		name string
		run  func(*recorder)
	}{
		{"Pending", func(r *recorder) { natstest.Expect(r, nc, "s2").Pending("nope", 0) }},
		{"Redeliveries", func(r *recorder) { natstest.Expect(r, nc, "s2").Redeliveries("nope", 0) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := newRecorder(t)
			tc.run(rec)
			rec.mustHaveFailed(tc.name + " against missing consumer")
		})
	}
}
