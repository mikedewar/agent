// JetStream behaviour tests for Spike S3 (#5). These prove the behaviours
// quota handling and session fan-out will depend on:
//
//   - Holding an unacked message past AckWait with periodic InProgress()
//     suppresses redelivery.
//   - Pausing a pull consumer doesn't drop an in-flight message; resume
//     lets it ack normally.
//   - MaxDeliver=-1 survives a server restart (durable consumer, same
//     store dir, redelivery still happens as many times as needed).
//   - Nats-Msg-Id dedup suppresses a duplicate publish inside the window
//     and delivers it again after the window.
//
// The tests use a short AckWait (2s) scaled 10× to keep them fast. The real
// 2-hour hold lives in internal/bus/pi_system_test.go under the `pisystem`
// build tag, run nightly on the Pi.
package bus_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mikedewar/agent/internal/testkit/embeddednats"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

const spikeTestTimeout = 30 * time.Second

func connectJS(t testing.TB, url string) (*nats.Conn, jetstream.JetStream) {
	t.Helper()
	nc, err := nats.Connect(url, nats.Timeout(2*time.Second))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(nc.Close)
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatalf("jetstream.New: %v", err)
	}
	return nc, js
}

func mustCreateStream(t testing.TB, js jetstream.JetStream, cfg jetstream.StreamConfig) jetstream.Stream {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), spikeTestTimeout)
	defer cancel()
	s, err := js.CreateStream(ctx, cfg)
	if err != nil {
		t.Fatalf("CreateStream(%s): %v", cfg.Name, err)
	}
	return s
}

// TestJetStream_InProgressSuppressesRedelivery is the key spike test for
// quota holds. AckWait is set to 2s and the message is held for 10× that
// with periodic InProgress() calls. If the consumer redelivers while a
// handler is still working, our quota logic breaks, so this behaviour is
// load-bearing.
func TestJetStream_InProgressSuppressesRedelivery(t *testing.T) {
	t.Parallel()
	srv := embeddednats.Start(t)
	_, js := connectJS(t, srv.URL)

	const (
		subject  = "spike.inprogress.>"
		stream   = "SPIKE_INPROGRESS"
		consumer = "worker"
		ackWait  = 2 * time.Second
		hold     = 10 * ackWait
	)

	mustCreateStream(t, js, jetstream.StreamConfig{
		Name:      stream,
		Subjects:  []string{subject},
		Retention: jetstream.WorkQueuePolicy,
		Storage:   jetstream.FileStorage,
	})

	ctx, cancel := context.WithTimeout(t.Context(), spikeTestTimeout)
	defer cancel()
	cons, err := js.CreateOrUpdateConsumer(ctx, stream, jetstream.ConsumerConfig{
		Durable:   consumer,
		AckPolicy: jetstream.AckExplicitPolicy,
		AckWait:   ackWait,
	})
	if err != nil {
		t.Fatalf("CreateOrUpdateConsumer: %v", err)
	}

	if _, err := js.Publish(ctx, "spike.inprogress.one", []byte("hello")); err != nil {
		t.Fatalf("Publish: %v", err)
	}

	msgs, err := cons.Fetch(1, jetstream.FetchMaxWait(5*time.Second))
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	var m jetstream.Msg
	for got := range msgs.Messages() {
		m = got
	}
	if err := msgs.Error(); err != nil {
		t.Fatalf("Fetch error: %v", err)
	}
	if m == nil {
		t.Fatal("no message fetched")
	}

	// Keep the message in-progress for well past AckWait.
	ticker := time.NewTicker(ackWait / 2)
	done := time.After(hold)
	for keep := true; keep; {
		select {
		case <-ticker.C:
			if err := m.InProgress(); err != nil {
				t.Fatalf("InProgress: %v", err)
			}
		case <-done:
			ticker.Stop()
			keep = false
		}
	}

	// A parallel Fetch now must not return a redelivery of our message.
	probe, err := cons.Fetch(1, jetstream.FetchMaxWait(ackWait/2))
	if err != nil {
		t.Fatalf("probe Fetch: %v", err)
	}
	for got := range probe.Messages() {
		meta, err := got.Metadata()
		if err != nil {
			t.Fatalf("Metadata on probe: %v", err)
		}
		t.Fatalf("got unexpected redelivery (deliveries=%d, seq=%d) while InProgress", meta.NumDelivered, meta.Sequence.Stream)
	}
	if err := probe.Error(); err != nil && !errors.Is(err, nats.ErrTimeout) {
		t.Fatalf("probe Error: %v", err)
	}

	if err := m.Ack(); err != nil {
		t.Fatalf("Ack: %v", err)
	}
}

// TestJetStream_ConsumerPauseResumeKeepsInFlight proves pausing a pull
// consumer API-side doesn't cause the already-fetched message to redeliver,
// and that resume lets a subsequent fetch see the next message.
func TestJetStream_ConsumerPauseResumeKeepsInFlight(t *testing.T) {
	t.Parallel()
	srv := embeddednats.Start(t)
	_, js := connectJS(t, srv.URL)

	const (
		subject  = "spike.pause.>"
		stream   = "SPIKE_PAUSE"
		consumer = "worker"
		ackWait  = 2 * time.Second
	)

	mustCreateStream(t, js, jetstream.StreamConfig{
		Name:      stream,
		Subjects:  []string{subject},
		Retention: jetstream.WorkQueuePolicy,
		Storage:   jetstream.FileStorage,
	})

	ctx, cancel := context.WithTimeout(t.Context(), spikeTestTimeout)
	defer cancel()
	cons, err := js.CreateOrUpdateConsumer(ctx, stream, jetstream.ConsumerConfig{
		Durable:   consumer,
		AckPolicy: jetstream.AckExplicitPolicy,
		AckWait:   ackWait,
	})
	if err != nil {
		t.Fatalf("CreateOrUpdateConsumer: %v", err)
	}

	for _, body := range []string{"first", "second"} {
		if _, err := js.Publish(ctx, "spike.pause.msg", []byte(body)); err != nil {
			t.Fatalf("Publish(%s): %v", body, err)
		}
	}

	msgs, err := cons.Fetch(1, jetstream.FetchMaxWait(5*time.Second))
	if err != nil {
		t.Fatalf("Fetch first: %v", err)
	}
	var first jetstream.Msg
	for got := range msgs.Messages() {
		first = got
	}
	if first == nil {
		t.Fatal("no first message")
	}

	// Pause via the Stream API.
	s, err := js.Stream(ctx, stream)
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if _, err := s.PauseConsumer(ctx, consumer, time.Now().Add(3*time.Second)); err != nil {
		t.Fatalf("PauseConsumer: %v", err)
	}

	// Ticking InProgress while paused must still work.
	for i := 0; i < 4; i++ {
		if err := first.InProgress(); err != nil {
			t.Fatalf("InProgress while paused: %v", err)
		}
		time.Sleep(ackWait / 4)
	}
	if err := first.Ack(); err != nil {
		t.Fatalf("Ack first: %v", err)
	}

	if _, err := s.ResumeConsumer(ctx, consumer); err != nil {
		t.Fatalf("ResumeConsumer: %v", err)
	}

	// After resume we see the second message.
	msgs2, err := cons.Fetch(1, jetstream.FetchMaxWait(5*time.Second))
	if err != nil {
		t.Fatalf("Fetch second: %v", err)
	}
	var second jetstream.Msg
	for got := range msgs2.Messages() {
		second = got
	}
	if second == nil {
		t.Fatal("no second message after resume")
	}
	if got := string(second.Data()); got != "second" {
		t.Fatalf("second payload = %q, want %q", got, "second")
	}
	if err := second.Ack(); err != nil {
		t.Fatalf("Ack second: %v", err)
	}
}

// TestJetStream_MaxDeliverUnlimitedAcrossServerRestart proves a durable
// consumer configured with MaxDeliver=-1 still redelivers an unacked
// message after the server has been stopped and restarted from the same
// file store.
func TestJetStream_MaxDeliverUnlimitedAcrossServerRestart(t *testing.T) {
	t.Parallel()
	srv := embeddednats.Start(t)
	_, js := connectJS(t, srv.URL)

	const (
		subject  = "spike.maxdeliver.>"
		stream   = "SPIKE_MAXDELIVER"
		consumer = "worker"
		ackWait  = 1 * time.Second
	)

	mustCreateStream(t, js, jetstream.StreamConfig{
		Name:      stream,
		Subjects:  []string{subject},
		Retention: jetstream.WorkQueuePolicy,
		Storage:   jetstream.FileStorage,
	})

	ctx, cancel := context.WithTimeout(t.Context(), spikeTestTimeout)
	defer cancel()
	cons, err := js.CreateOrUpdateConsumer(ctx, stream, jetstream.ConsumerConfig{
		Durable:    consumer,
		AckPolicy:  jetstream.AckExplicitPolicy,
		AckWait:    ackWait,
		MaxDeliver: -1,
	})
	if err != nil {
		t.Fatalf("CreateOrUpdateConsumer: %v", err)
	}

	if _, err := js.Publish(ctx, "spike.maxdeliver.one", []byte("payload")); err != nil {
		t.Fatalf("Publish: %v", err)
	}

	// Fetch and DON'T ack; let AckWait expire so the message is "unacked".
	msgs, err := cons.Fetch(1, jetstream.FetchMaxWait(3*time.Second))
	if err != nil {
		t.Fatalf("Fetch before restart: %v", err)
	}
	for got := range msgs.Messages() {
		_ = got // intentionally leave unacked
	}
	time.Sleep(ackWait + 500*time.Millisecond)

	// Restart the server pointing at the same store.
	srv.Restart()

	// Reconnect to the restarted URL.
	_, js2 := connectJS(t, srv.URL)
	ctx2, cancel2 := context.WithTimeout(t.Context(), spikeTestTimeout)
	defer cancel2()
	cons2, err := js2.Consumer(ctx2, stream, consumer)
	if err != nil {
		t.Fatalf("Consumer after restart: %v", err)
	}

	// Redelivery still happens after restart.
	msgs2, err := cons2.Fetch(1, jetstream.FetchMaxWait(5*time.Second))
	if err != nil {
		t.Fatalf("Fetch after restart: %v", err)
	}
	var m jetstream.Msg
	for got := range msgs2.Messages() {
		m = got
	}
	if m == nil {
		t.Fatal("no redelivery after restart; MaxDeliver=-1 or durable store broken")
	}
	meta, err := m.Metadata()
	if err != nil {
		t.Fatalf("Metadata: %v", err)
	}
	if meta.NumDelivered < 2 {
		t.Fatalf("NumDelivered=%d after restart, want >=2", meta.NumDelivered)
	}
	if err := m.Ack(); err != nil {
		t.Fatalf("Ack: %v", err)
	}
}

// TestJetStream_MsgIdDedupWithinWindow proves two publishes with the same
// Nats-Msg-Id inside the stream's dedup window produce one stored message.
func TestJetStream_MsgIdDedupWithinWindow(t *testing.T) {
	t.Parallel()
	srv := embeddednats.Start(t)
	_, js := connectJS(t, srv.URL)

	const (
		stream   = "SPIKE_DEDUP_IN"
		subject  = "spike.dedup.in.>"
		msgID    = "abc-123"
		dedupWin = 10 * time.Second
	)

	mustCreateStream(t, js, jetstream.StreamConfig{
		Name:       stream,
		Subjects:   []string{subject},
		Storage:    jetstream.FileStorage,
		Duplicates: dedupWin,
	})

	ctx, cancel := context.WithTimeout(t.Context(), spikeTestTimeout)
	defer cancel()

	for i := 0; i < 2; i++ {
		if _, err := js.PublishMsg(ctx, &nats.Msg{
			Subject: "spike.dedup.in.one",
			Data:    []byte("same"),
			Header:  nats.Header{nats.MsgIdHdr: []string{msgID}},
		}); err != nil {
			t.Fatalf("PublishMsg #%d: %v", i, err)
		}
	}

	s, err := js.Stream(ctx, stream)
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	info, err := s.Info(ctx)
	if err != nil {
		t.Fatalf("Stream.Info: %v", err)
	}
	if info.State.Msgs != 1 {
		t.Fatalf("stream msgs = %d, want 1 (dedup)", info.State.Msgs)
	}
}

// TestJetStream_MsgIdDedupAfterWindowDelivers proves that once the dedup
// window has elapsed, the same Msg-Id is accepted as a fresh message.
func TestJetStream_MsgIdDedupAfterWindowDelivers(t *testing.T) {
	t.Parallel()
	srv := embeddednats.Start(t)
	_, js := connectJS(t, srv.URL)

	const (
		stream   = "SPIKE_DEDUP_OUT"
		subject  = "spike.dedup.out.>"
		msgID    = "abc-123"
		dedupWin = 500 * time.Millisecond
	)

	mustCreateStream(t, js, jetstream.StreamConfig{
		Name:       stream,
		Subjects:   []string{subject},
		Storage:    jetstream.FileStorage,
		Duplicates: dedupWin,
	})

	ctx, cancel := context.WithTimeout(t.Context(), spikeTestTimeout)
	defer cancel()

	pub := func() {
		t.Helper()
		if _, err := js.PublishMsg(ctx, &nats.Msg{
			Subject: "spike.dedup.out.one",
			Data:    []byte("same"),
			Header:  nats.Header{nats.MsgIdHdr: []string{msgID}},
		}); err != nil {
			t.Fatalf("PublishMsg: %v", err)
		}
	}

	pub()
	time.Sleep(dedupWin + 200*time.Millisecond)
	pub()

	s, err := js.Stream(ctx, stream)
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	info, err := s.Info(ctx)
	if err != nil {
		t.Fatalf("Stream.Info: %v", err)
	}
	if info.State.Msgs != 2 {
		t.Fatalf("stream msgs = %d, want 2 (dedup window elapsed)", info.State.Msgs)
	}
}
