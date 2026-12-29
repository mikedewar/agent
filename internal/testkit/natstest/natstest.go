// Package natstest provides assertions about a JetStream stream used by a
// test: how many messages it holds, how many are pending for a given
// consumer, how many have been redelivered, and whether every message
// carried a Nats-Msg-Id header (for dedupe).
//
// All assertions take testing.TB and call t.Errorf (not Fatalf) so callers
// can chain several asserts and see every failure at once. For fatal checks
// callers can wrap in t.Fatalf themselves.
package natstest

import (
	"context"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// Expect binds the test to a specific stream on the given connection.
func Expect(tb testing.TB, nc *nats.Conn, stream string) *Expecter {
	tb.Helper()
	return &Expecter{tb: tb, nc: nc, stream: stream}
}

// Expecter is the chaining assertion object returned by Expect.
type Expecter struct {
	tb     testing.TB
	nc     *nats.Conn
	stream string
}

// MessageCount asserts that the stream currently holds exactly want
// messages (JetStream State.Msgs).
func (e *Expecter) MessageCount(want int) *Expecter {
	e.tb.Helper()
	info, err := e.streamInfo()
	if err != nil {
		e.tb.Errorf("natstest.MessageCount: stream info: %v", err)
		return e
	}
	if int(info.State.Msgs) != want {
		e.tb.Errorf("natstest.MessageCount: stream %q holds %d messages, want %d",
			e.stream, info.State.Msgs, want)
	}
	return e
}

// Pending asserts that consumer has exactly want pending messages
// (NumPending + NumAckPending — everything the consumer still owes).
func (e *Expecter) Pending(consumer string, want int) *Expecter {
	e.tb.Helper()
	info, err := e.consumerInfo(consumer)
	if err != nil {
		e.tb.Errorf("natstest.Pending: consumer info %q: %v", consumer, err)
		return e
	}
	got := int(info.NumPending) + info.NumAckPending
	if got != want {
		e.tb.Errorf("natstest.Pending: consumer %q has %d pending (NumPending=%d NumAckPending=%d), want %d",
			consumer, got, info.NumPending, info.NumAckPending, want)
	}
	return e
}

// Redeliveries asserts that the consumer has at least atLeast redelivered
// messages (NumRedelivered).
func (e *Expecter) Redeliveries(consumer string, atLeast int) *Expecter {
	e.tb.Helper()
	info, err := e.consumerInfo(consumer)
	if err != nil {
		e.tb.Errorf("natstest.Redeliveries: consumer info %q: %v", consumer, err)
		return e
	}
	if info.NumRedelivered < atLeast {
		e.tb.Errorf("natstest.Redeliveries: consumer %q has %d redeliveries, want >= %d",
			consumer, info.NumRedelivered, atLeast)
	}
	return e
}

// EveryMessageHasMsgID asserts every stored message has a non-empty
// Nats-Msg-Id header, which is how JetStream deduplicates publishes.
func (e *Expecter) EveryMessageHasMsgID() *Expecter {
	e.tb.Helper()
	js, err := jetstream.New(e.nc)
	if err != nil {
		e.tb.Errorf("natstest.EveryMessageHasMsgID: jetstream: %v", err)
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	s, err := js.Stream(ctx, e.stream)
	if err != nil {
		e.tb.Errorf("natstest.EveryMessageHasMsgID: stream %q: %v", e.stream, err)
		return e
	}
	info, err := s.Info(ctx)
	if err != nil {
		e.tb.Errorf("natstest.EveryMessageHasMsgID: stream info: %v", err)
		return e
	}
	for seq := info.State.FirstSeq; seq <= info.State.LastSeq; seq++ {
		msg, err := s.GetMsg(ctx, seq)
		if err != nil {
			e.tb.Errorf("natstest.EveryMessageHasMsgID: GetMsg %d: %v", seq, err)
			return e
		}
		if msg.Header.Get("Nats-Msg-Id") == "" {
			e.tb.Errorf("natstest.EveryMessageHasMsgID: seq=%d subject=%q has no Nats-Msg-Id",
				seq, msg.Subject)
			return e
		}
	}
	return e
}

func (e *Expecter) streamInfo() (*jetstream.StreamInfo, error) {
	js, err := jetstream.New(e.nc)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	s, err := js.Stream(ctx, e.stream)
	if err != nil {
		return nil, err
	}
	return s.Info(ctx)
}

func (e *Expecter) consumerInfo(name string) (*jetstream.ConsumerInfo, error) {
	js, err := jetstream.New(e.nc)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	c, err := js.Consumer(ctx, e.stream, name)
	if err != nil {
		return nil, err
	}
	return c.Info(ctx)
}
