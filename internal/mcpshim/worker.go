package mcpshim

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"time"

	"github.com/mikedewar/agent/internal/clock"
	"github.com/mikedewar/agent/internal/tools"
)

// WorkerJournalEvent is the shape the worker records for every tool
// invocation phase. It is intentionally narrow: the session actor's
// journal, when it lands in #14, will adapt these into JetStream
// payloads.
type WorkerJournalEvent struct {
	// Phase is one of "request", "authz", "start", "completion",
	// "uncertain".
	Phase string
	// SessionID identifies the session that owns the call.
	SessionID string
	// ExecutionID binds the call to one claude execution, enforced by
	// the worker's token check.
	ExecutionID string
	// CallID is the per-call identifier the worker generates.
	CallID string
	// Tool is the name of the tool being invoked.
	Tool string
	// At is the wall-clock moment the event was recorded.
	At time.Time
	// Input is the redacted input (request phase only; empty otherwise).
	Input json.RawMessage
	// Result is the tool's return value (completion phase only).
	Result json.RawMessage
	// Err is the error string (authz deny, validation, handler error).
	Err string
}

// WorkerJournal collects every event a single call emits. Implementations
// must be safe for concurrent use.
type WorkerJournal interface {
	WriteWorkerEvent(WorkerJournalEvent) error
}

// WorkerConfig carries the wiring the Worker needs.
type WorkerConfig struct {
	// SessionID names the session the worker serves; every journal
	// event carries this value.
	SessionID string
	// ExecutionID is the token the shim must present on hello.
	ExecutionID string
	// Registry holds the tool catalog + schemas.
	Registry *tools.Registry
	// Policy is consulted after schema validation; nil means deny all.
	Policy tools.Policy
	// Journal receives the four-phase record for each call.
	Journal WorkerJournal
	// Clock is used for every event timestamp; zero uses the real clock.
	Clock clock.Clock
	// IDGen is a deterministic id source for call_id values; zero uses
	// a crypto-random generator.
	IDGen func() string
}

// ErrStaleExecutionToken is returned over the socket when a shim
// presents a token that does not match this worker's ExecutionID.
var ErrStaleExecutionToken = errors.New("mcpshim: stale execution token")

// Worker is the parent-side of the mcpshim protocol. It binds each
// incoming tools/call to (SessionID, ExecutionID, CallID), validates
// against the registry, consults policy, runs the handler, and writes
// the four journal phases.
//
// A Worker serves any number of connections sequentially from a single
// Listener. Serve returns when the listener is closed or ctx is done.
type Worker struct {
	cfg WorkerConfig
}

// NewWorker returns a worker bound to cfg.
func NewWorker(cfg WorkerConfig) *Worker { return nil }

// Serve accepts connections on ln until ctx is done or ln is closed.
// Each connection carries one shim's lifetime: the hello handshake
// authenticates, then tools/list and tools/call requests arrive until
// the shim disconnects.
func (w *Worker) Serve(ctx context.Context, ln net.Listener) error { panic("not implemented") }

// ServeConn handles a single accepted connection. It is split out so
// tests can bypass Serve's accept loop and run against an in-memory
// net.Pipe.
func (w *Worker) ServeConn(ctx context.Context, c net.Conn) error { panic("not implemented") }
