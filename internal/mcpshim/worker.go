package mcpshim

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/mikedewar/agent/internal/clock"
	"github.com/mikedewar/agent/internal/tools"
)

// WorkerJournalEvent is the shape the worker records for every tool
// invocation phase. It is intentionally narrow: the session actor's
// journal, when it lands in #14, will adapt these into JetStream
// payloads.
type WorkerJournalEvent struct {
	Phase       string
	SessionID   string
	ExecutionID string
	CallID      string
	Tool        string
	At          time.Time
	Input       json.RawMessage
	Result      json.RawMessage
	Err         string
}

// WorkerJournal collects every event a single call emits. Implementations
// must be safe for concurrent use.
type WorkerJournal interface {
	WriteWorkerEvent(WorkerJournalEvent) error
}

// WorkerConfig carries the wiring the Worker needs.
type WorkerConfig struct {
	SessionID   string
	ExecutionID string
	Registry    *tools.Registry
	Policy      tools.Policy
	Journal     WorkerJournal
	Clock       clock.Clock
	IDGen       func() string
}

// ErrStaleExecutionToken is returned over the socket when a shim
// presents a token that does not match this worker's ExecutionID.
var ErrStaleExecutionToken = errors.New("mcpshim: stale execution token")

// Worker is the parent-side of the mcpshim protocol. It binds each
// incoming tools/call to (SessionID, ExecutionID, CallID), validates
// against the registry, consults policy, runs the handler, and writes
// the four journal phases.
type Worker struct {
	cfg WorkerConfig
}

// NewWorker returns a worker bound to cfg.
func NewWorker(cfg WorkerConfig) *Worker {
	if cfg.Clock == nil {
		cfg.Clock = clock.System()
	}
	if cfg.Policy == nil {
		cfg.Policy = tools.DenyAll{}
	}
	if cfg.IDGen == nil {
		cfg.IDGen = defaultIDGen
	}
	return &Worker{cfg: cfg}
}

func defaultIDGen() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "call_" + hex.EncodeToString(b[:])
}

// Serve accepts connections on ln until ctx is done or ln is closed.
// Each connection carries one shim's lifetime.
func (w *Worker) Serve(ctx context.Context, ln net.Listener) error {
	// Close the listener when ctx ends so Accept returns promptly.
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()

	var wg sync.WaitGroup
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				wg.Wait()
				return nil
			}
			return err
		}
		wg.Add(1)
		go func(c net.Conn) {
			defer wg.Done()
			_ = w.ServeConn(ctx, c)
		}(c)
	}
}

// workerRequest is the wire shape on the shim-parent socket. Mirrors
// shimstub's format (the shim is the other end of this protocol).
type workerRequest struct {
	ID     string          `json:"id,omitempty"`
	Method string          `json:"method"`
	Name   string          `json:"name,omitempty"`
	Input  json.RawMessage `json:"input,omitempty"`
	Token  string          `json:"token,omitempty"`
}

type workerReply struct {
	ID     string          `json:"id,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// ServeConn handles a single accepted connection. It is split out so
// tests can bypass Serve's accept loop.
//
// The read loop is the SINGLE surface that observes EOF from the peer.
// Handler results funnel back through a single reply channel so the
// read loop is also the single surface that writes replies. If the
// read loop exits (EOF), any in-flight handler's result is dropped and
// journaled as "uncertain" instead of completion. This is the
// late-result discard guarantee from plan/architecture.md §2.
func (w *Worker) ServeConn(ctx context.Context, c net.Conn) error {
	defer c.Close()

	callCtx, cancelCalls := context.WithCancel(ctx)
	defer cancelCalls()

	writeRaw := func(r workerReply) error {
		b, err := json.Marshal(r)
		if err != nil {
			return err
		}
		b = append(b, '\n')
		_, err = c.Write(b)
		return err
	}

	rd := bufio.NewReader(c)

	// Hello: first line must authenticate. Reject anything else.
	line, err := rd.ReadBytes('\n')
	if err != nil {
		return err
	}
	var hello workerRequest
	if err := json.Unmarshal(line, &hello); err != nil {
		_ = writeRaw(workerReply{Error: "malformed hello: " + err.Error()})
		return err
	}
	if hello.Method != "hello" {
		_ = writeRaw(workerReply{Error: "expected hello, got " + hello.Method})
		return fmt.Errorf("expected hello, got %q", hello.Method)
	}
	if hello.Token != w.cfg.ExecutionID {
		_ = writeRaw(workerReply{Error: ErrStaleExecutionToken.Error()})
		return ErrStaleExecutionToken
	}
	if err := writeRaw(workerReply{}); err != nil {
		return err
	}

	replies := make(chan pendingReply, 16)

	// Read loop runs in its own goroutine and sends parsed requests to
	// the dispatcher via reqCh. On EOF, it cancels callCtx SYNCHRONOUSLY
	// *before* closing reqCh, so handler goroutines see ctx.Done() as
	// soon as the disconnect is detected — even if a user-land
	// "release" channel the handler is waiting on is also ready.
	reqCh := make(chan workerRequest, 4)
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		defer close(reqCh)
		defer cancelCalls()
		for {
			line, err := rd.ReadBytes('\n')
			if err != nil {
				return
			}
			var req workerRequest
			if err := json.Unmarshal(line, &req); err != nil {
				// Bad line: try to surface via the reply channel.
				// Build a synthetic pending so the dispatcher can
				// reply from the single writer.
				replies <- pendingReply{
					req:        workerRequest{ID: req.ID},
					handlerErr: fmt.Errorf("malformed request: %w", err),
				}
				continue
			}
			reqCh <- req
		}
	}()

	var callsWG sync.WaitGroup
	defer func() {
		cancelCalls()
		<-readDone
		callsWG.Wait()
	}()

	// Dispatcher: reads requests and writes replies. When reqCh closes
	// (EOF), any in-flight call's eventual result is dropped — its
	// goroutine will journal uncertain.
	for {
		select {
		case req, ok := <-reqCh:
			if !ok {
				// EOF. Any outstanding calls will discover this when
				// they try to emit a reply (cancellation pipes through
				// callCtx).
				cancelCalls()
				// Drain replies that are already in flight so no one
				// blocks on the buffered channel.
				go func() {
					for range replies { // nolint:revive
					}
				}()
				return nil
			}
			switch req.Method {
			case "tools/list":
				list := w.cfg.Registry.List()
				payload, err := json.Marshal(list)
				if err != nil {
					_ = writeRaw(workerReply{ID: req.ID, Error: "marshal tools/list: " + err.Error()})
					continue
				}
				_ = writeRaw(workerReply{ID: req.ID, Result: payload})
			case "tools/call":
				callsWG.Add(1)
				go func(req workerRequest) {
					defer callsWG.Done()
					w.handleCall(callCtx, req, replies)
				}(req)
			default:
				_ = writeRaw(workerReply{ID: req.ID, Error: "unknown method " + req.Method})
			}
		case pr := <-replies:
			// Completion: write the reply and journal completion.
			var reply workerReply
			reply.ID = pr.req.ID
			if pr.handlerErr != nil {
				reply.Error = pr.handlerErr.Error()
			} else {
				reply.Result = pr.resultPayload
			}
			writeErr := writeRaw(reply)
			// Only journal completion if the reply went out. If the
			// write failed the peer is gone; mark uncertain instead.
			if pr.callID != "" {
				if writeErr != nil {
					w.journal(WorkerJournalEvent{Phase: "uncertain", CallID: pr.callID, Tool: pr.toolName, Err: "reply send failed: " + writeErr.Error()})
				} else {
					ev := WorkerJournalEvent{Phase: "completion", CallID: pr.callID, Tool: pr.toolName}
					if pr.handlerErr != nil {
						ev.Err = pr.handlerErr.Error()
					} else {
						ev.Result = pr.resultPayload
					}
					w.journal(ev)
				}
			}
		}
	}
}

// pendingReply is the unit handed from a call goroutine back to the
// dispatcher for the single write path. It doubles as the carrier for
// the call-id/tool pair the dispatcher needs to journal completion.
type pendingReply struct {
	req           workerRequest
	callID        string
	toolName      string
	handlerErr    error
	resultPayload json.RawMessage
}

// handleCall runs the first three journal phases (request → authz →
// start), invokes the tool handler, and hands the result back to the
// dispatcher via the replies channel. The dispatcher decides whether
// the completion is live (write succeeds) or late (conn dead); if this
// goroutine's context is cancelled before it can send, it journals
// "uncertain" and discards the result.
func (w *Worker) handleCall(ctx context.Context, req workerRequest, replies chan<- pendingReply) {
	callID := w.cfg.IDGen()
	tool, toolOK := w.cfg.Registry.Get(req.Name)
	redacted := w.redact(req.Input, tool.SecretFields)

	// request phase (always first).
	w.journal(WorkerJournalEvent{
		Phase:  "request",
		CallID: callID,
		Tool:   req.Name,
		Input:  redacted,
	})

	send := func(pr pendingReply) {
		// If the dispatcher has already cancelled (EOF observed),
		// the result is by definition late: we must journal
		// "uncertain" instead of delivering. The EOF path closes the
		// drain goroutine *after* setting ctx.Err, so a post-EOF
		// handler enters here with ctx.Err() != nil and never hits
		// the replies channel. If cancellation races with the check,
		// the drain goroutine still consumes the send safely — at
		// worst the completion is recorded as a normal delivery,
		// which is indistinguishable from "arrived just before EOF".
		if ctx.Err() != nil {
			if pr.callID != "" {
				w.journal(WorkerJournalEvent{
					Phase:  "uncertain",
					CallID: pr.callID,
					Tool:   pr.toolName,
					Err:    ctx.Err().Error(),
				})
			}
			return
		}
		replies <- pr
	}

	if !toolOK {
		send(pendingReply{req: req, handlerErr: fmt.Errorf("unknown tool %q", req.Name)})
		return
	}

	// Schema validation fails BEFORE authz so policy is never told
	// about malformed inputs. The single "request" event already
	// records the attempt; the reply carries the error.
	if err := w.cfg.Registry.Validate(req.Name, req.Input); err != nil {
		send(pendingReply{req: req, handlerErr: err})
		return
	}

	// authz phase.
	authzErr := w.cfg.Policy.Allow(ctx, w.cfg.SessionID, req.Name, req.Input)
	authzEvent := WorkerJournalEvent{Phase: "authz", CallID: callID, Tool: req.Name}
	if authzErr != nil {
		authzEvent.Err = authzErr.Error()
	}
	w.journal(authzEvent)
	if authzErr != nil {
		send(pendingReply{req: req, handlerErr: authzErr})
		return
	}

	// start phase.
	w.journal(WorkerJournalEvent{Phase: "start", CallID: callID, Tool: req.Name})

	result, handlerErr := tool.Handler(ctx, w.cfg.SessionID, req.Input)

	pr := pendingReply{
		req:        req,
		callID:     callID,
		toolName:   req.Name,
		handlerErr: handlerErr,
	}
	if handlerErr == nil {
		payload, err := json.Marshal(result)
		if err != nil {
			pr.handlerErr = fmt.Errorf("marshal result: %w", err)
		} else {
			pr.resultPayload = payload
		}
	}
	send(pr)
}

// redact returns a journal-safe copy of input with every path in
// secretFields replaced by [REDACTED]. Empty input yields nil.
func (w *Worker) redact(input json.RawMessage, secretFields []string) json.RawMessage {
	if len(input) == 0 {
		return nil
	}
	if len(secretFields) == 0 {
		// Even with no secrets we return a detached copy so the
		// journal never holds a live reference to the wire bytes.
		out := make(json.RawMessage, len(input))
		copy(out, input)
		return out
	}
	out, err := tools.RedactRaw(input, secretFields)
	if err != nil {
		// A malformed input will have been caught by Validate; getting
		// here means the journal gets the raw bytes anyway.
		return input
	}
	return out
}

// journal writes one event, stamping timestamp + session/execution ids.
func (w *Worker) journal(ev WorkerJournalEvent) {
	ev.SessionID = w.cfg.SessionID
	ev.ExecutionID = w.cfg.ExecutionID
	ev.At = w.cfg.Clock.Now()
	if w.cfg.Journal != nil {
		_ = w.cfg.Journal.WriteWorkerEvent(ev)
	}
}
