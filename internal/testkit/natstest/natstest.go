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
	"testing"

	"github.com/nats-io/nats.go"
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

// MessageCount asserts that the stream currently holds exactly want messages.
func (e *Expecter) MessageCount(want int) *Expecter {
	e.tb.Helper()
	e.tb.Errorf("natstest.MessageCount: not implemented")
	return e
}

// Pending asserts that consumer has exactly want pending (unacked +
// not-yet-delivered) messages.
func (e *Expecter) Pending(consumer string, want int) *Expecter {
	e.tb.Helper()
	e.tb.Errorf("natstest.Pending: not implemented")
	return e
}

// Redeliveries asserts that the stream has at least want redelivered
// messages (NumDelivered > 1). Useful for retry tests.
func (e *Expecter) Redeliveries(consumer string, atLeast int) *Expecter {
	e.tb.Helper()
	e.tb.Errorf("natstest.Redeliveries: not implemented")
	return e
}

// EveryMessageHasMsgID asserts every stored message has a non-empty
// Nats-Msg-Id header, which is how JetStream deduplicates publishes.
func (e *Expecter) EveryMessageHasMsgID() *Expecter {
	e.tb.Helper()
	e.tb.Errorf("natstest.EveryMessageHasMsgID: not implemented")
	return e
}
