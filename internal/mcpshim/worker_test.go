package mcpshim_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/mikedewar/agent/internal/clock"
	"github.com/mikedewar/agent/internal/mcpshim"
	"github.com/mikedewar/agent/internal/tools"
)

// --- L1: shim (#4) + worker (#9) + stub tool end-to-end -------------

// TestShim_ForwardsToolsList wires the real shim to a real Worker and
// asserts the worker's registered tool list is surfaced to Claude via
// the shim unchanged.
func TestShim_ForwardsToolsList(t *testing.T) {
	t.Parallel()
	j := newCapturingJournal()
	w, sock := startWorker(t, workerOpts{
		SessionID:   "s-list",
		ExecutionID: "exec-list",
		Registry:    registryWith(t, stubTool("read_file", `{"type":"object"}`, nil)),
		Policy:      allowTools("s-list", "read_file"),
		Journal:     j,
	})
	_ = w

	rpc := dialShimToWorker(t, sock, "exec-list")
	defer rpc.Close()

	list, err := rpc.ListTools()
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(list) != 1 || list[0].Name != "read_file" {
		t.Fatalf("ListTools = %+v, want [read_file]", list)
	}
}

// TestShim_ForwardsToolsCall: the shim-wrapped call reaches the handler
// and the handler's result is returned to the caller.
func TestShim_ForwardsToolsCall(t *testing.T) {
	t.Parallel()
	j := newCapturingJournal()
	calls := 0
	h := func(ctx context.Context, sessionID string, input json.RawMessage) (any, error) {
		calls++
		return map[string]any{"saw": sessionID}, nil
	}
	_, sock := startWorker(t, workerOpts{
		SessionID:   "s-call",
		ExecutionID: "exec-call",
		Registry: registryWith(t, tools.Tool{
			Name:    "echo",
			Schema:  json.RawMessage(`{"type":"object"}`),
			Handler: h,
		}),
		Policy:  allowTools("s-call", "echo"),
		Journal: j,
	})

	rpc := dialShimToWorker(t, sock, "exec-call")
	defer rpc.Close()
	res, err := rpc.CallTool("echo", map[string]any{"x": 1})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if calls != 1 {
		t.Errorf("handler called %d times, want 1", calls)
	}
	m, ok := res.(map[string]any)
	if !ok || m["saw"] != "s-call" {
		t.Errorf("result = %+v, want map with saw=s-call", res)
	}
}

// TestShim_RejectsInvalidExecutionToken: the worker closes the socket
// when the shim presents a token that does not match this worker's
// ExecutionID.
func TestShim_RejectsInvalidExecutionToken(t *testing.T) {
	t.Parallel()
	_, sock := startWorker(t, workerOpts{
		SessionID:   "s1",
		ExecutionID: "exec-GOOD",
		Registry:    registryWith(t, stubTool("read_file", `{"type":"object"}`, nil)),
		Policy:      allowTools("s1", "read_file"),
		Journal:     newCapturingJournal(),
	})

	rpc, err := tryDialShimToWorker(t, sock, "exec-WRONG")
	if err == nil {
		defer rpc.Close()
		// Any subsequent call must fail with a token-ish error.
		_, err = rpc.ListTools()
	}
	if err == nil {
		t.Fatal("wrong token accepted; want rejection")
	}
	if !containsAnyS(err.Error(), "token", "auth", "stale") {
		t.Errorf("err = %q, want token/auth/stale hint", err.Error())
	}
}

// TestShim_TokenFromOtherSessionRejected: another session's token must
// not work on this worker, even if both tokens are well-formed.
func TestShim_TokenFromOtherSessionRejected(t *testing.T) {
	t.Parallel()
	_, sockA := startWorker(t, workerOpts{
		SessionID:   "sessA",
		ExecutionID: "exec-A",
		Registry:    registryWith(t, stubTool("read_file", `{"type":"object"}`, nil)),
		Policy:      allowTools("sessA", "read_file"),
		Journal:     newCapturingJournal(),
	})
	_, sockB := startWorker(t, workerOpts{
		SessionID:   "sessB",
		ExecutionID: "exec-B",
		Registry:    registryWith(t, stubTool("read_file", `{"type":"object"}`, nil)),
		Policy:      allowTools("sessB", "read_file"),
		Journal:     newCapturingJournal(),
	})
	_ = sockA
	rpc, err := tryDialShimToWorker(t, sockB, "exec-A")
	if err == nil {
		defer rpc.Close()
		_, err = rpc.ListTools()
	}
	if err == nil {
		t.Fatal("cross-session token accepted; want rejection")
	}
}

// TestShim_HoldsNoPolicy: every allow/deny decision lives on the worker
// side. With the worker set to deny, the shim must return the worker's
// error verbatim; it must not pre-approve on its own.
func TestShim_HoldsNoPolicy(t *testing.T) {
	t.Parallel()
	_, sock := startWorker(t, workerOpts{
		SessionID:   "s-deny",
		ExecutionID: "exec-deny",
		Registry:    registryWith(t, stubTool("run_command", `{"type":"object"}`, nil)),
		Policy:      tools.DenyAll{},
		Journal:     newCapturingJournal(),
	})
	rpc := dialShimToWorker(t, sock, "exec-deny")
	defer rpc.Close()
	_, err := rpc.CallTool("run_command", map[string]any{"cmd": "ls"})
	if err == nil {
		t.Fatal("DenyAll call succeeded via shim; the shim must not pre-approve")
	}
	if !containsAnyS(err.Error(), "denied", "policy") {
		t.Errorf("err = %q, want a 'denied/policy' message from the worker verbatim", err.Error())
	}
}

// TestJournal_RecordsRequestAuthzStartCompletion: every successful call
// emits the four phases in order.
func TestJournal_RecordsRequestAuthzStartCompletion(t *testing.T) {
	t.Parallel()
	j := newCapturingJournal()
	_, sock := startWorker(t, workerOpts{
		SessionID:   "s-journal",
		ExecutionID: "exec-journal",
		Registry: registryWith(t, tools.Tool{
			Name:   "noop",
			Schema: json.RawMessage(`{"type":"object"}`),
			Handler: func(context.Context, string, json.RawMessage) (any, error) {
				return "ok", nil
			},
		}),
		Policy:  allowTools("s-journal", "noop"),
		Journal: j,
	})

	rpc := dialShimToWorker(t, sock, "exec-journal")
	defer rpc.Close()
	if _, err := rpc.CallTool("noop", map[string]any{}); err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	// CallTool returns once the reply hits the socket, but the
	// dispatcher journals "completion" AFTER writeRaw — a tight race
	// with this goroutine's read. Poll for the completion event with
	// a bounded budget (same sync pattern as TestCancel_LateResultDiscarded).
	want := []string{"request", "authz", "start", "completion"}
	deadline := time.Now().Add(3 * time.Second)
	var phases []string
	for time.Now().Before(deadline) {
		phases = j.phases()
		if len(phases) >= len(want) && phases[len(want)-1] == "completion" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(phases) != len(want) {
		t.Fatalf("phases = %v, want %v", phases, want)
	}
	for i := range want {
		if phases[i] != want[i] {
			t.Errorf("phase[%d] = %q, want %q", i, phases[i], want[i])
		}
	}
	// Binding: every phase names the same (SessionID, ExecutionID, CallID, Tool).
	evs := j.snapshot()
	callID := evs[0].CallID
	if callID == "" {
		t.Error("CallID empty on first phase; want a non-empty id")
	}
	for i, ev := range evs {
		if ev.SessionID != "s-journal" {
			t.Errorf("event[%d].SessionID = %q, want s-journal", i, ev.SessionID)
		}
		if ev.ExecutionID != "exec-journal" {
			t.Errorf("event[%d].ExecutionID = %q, want exec-journal", i, ev.ExecutionID)
		}
		if ev.CallID != callID {
			t.Errorf("event[%d].CallID = %q, want %q (bound to one call)", i, ev.CallID, callID)
		}
		if ev.Tool != "noop" {
			t.Errorf("event[%d].Tool = %q, want noop", i, ev.Tool)
		}
	}
}

// TestJournal_AuthzDenyStopsBeforeStart: a policy denial journals
// request and authz (with the error), then stops. No start or
// completion events.
func TestJournal_AuthzDenyStopsBeforeStart(t *testing.T) {
	t.Parallel()
	j := newCapturingJournal()
	_, sock := startWorker(t, workerOpts{
		SessionID:   "s-deny",
		ExecutionID: "exec-deny",
		Registry:    registryWith(t, stubTool("run_command", `{"type":"object"}`, nil)),
		Policy:      tools.DenyAll{},
		Journal:     j,
	})
	rpc := dialShimToWorker(t, sock, "exec-deny")
	defer rpc.Close()
	_, _ = rpc.CallTool("run_command", map[string]any{})
	phases := j.phases()
	want := []string{"request", "authz"}
	if len(phases) != len(want) {
		t.Fatalf("phases = %v, want %v", phases, want)
	}
	for i := range want {
		if phases[i] != want[i] {
			t.Errorf("phase[%d] = %q, want %q", i, phases[i], want[i])
		}
	}
	evs := j.snapshot()
	if !containsAnyS(evs[1].Err, "denied", "policy") {
		t.Errorf("authz event Err = %q, want denied/policy", evs[1].Err)
	}
}

// TestJournal_ValidationFailsBeforeAuthz: a schema violation journals
// only the request phase with an error; policy is never consulted.
func TestJournal_ValidationFailsBeforeAuthz(t *testing.T) {
	t.Parallel()
	j := newCapturingJournal()
	_, sock := startWorker(t, workerOpts{
		SessionID:   "s-bad",
		ExecutionID: "exec-bad",
		Registry: registryWith(t, tools.Tool{
			Name: "read_file",
			Schema: json.RawMessage(`{
				"type":"object",
				"properties":{"path":{"type":"string"}},
				"required":["path"]
			}`),
			Handler: func(context.Context, string, json.RawMessage) (any, error) {
				t.Error("handler ran on invalid input; want short-circuit")
				return nil, nil
			},
		}),
		Policy:  &recordingPolicy{},
		Journal: j,
	})
	rpc := dialShimToWorker(t, sock, "exec-bad")
	defer rpc.Close()
	_, err := rpc.CallTool("read_file", map[string]any{}) // missing "path"
	if err == nil {
		t.Fatal("invalid input accepted; want schema error")
	}
	if phases := j.phases(); len(phases) != 1 || phases[0] != "request" {
		t.Errorf("phases = %v, want [request] only (schema fails pre-authz)", phases)
	}
}

// TestCancel_LateResultDiscarded: after the client cancels, a late
// completion produced by the handler is not forwarded to the caller
// and is journaled as uncertain.
func TestCancel_LateResultDiscarded(t *testing.T) {
	t.Parallel()
	j := newCapturingJournal()
	release := make(chan struct{})
	started := make(chan struct{})
	_, sock := startWorker(t, workerOpts{
		SessionID:   "s-cancel",
		ExecutionID: "exec-cancel",
		Registry: registryWith(t, tools.Tool{
			Name:   "slow",
			Schema: json.RawMessage(`{"type":"object"}`),
			Handler: func(ctx context.Context, _ string, _ json.RawMessage) (any, error) {
				close(started)
				select {
				case <-release:
					return "finally", nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			},
		}),
		Policy:  allowTools("s-cancel", "slow"),
		Journal: j,
	})

	rpc := dialShimToWorker(t, sock, "exec-cancel")

	// Kick the call in a goroutine; close the socket while it's
	// in-flight. The worker must observe the disconnect, cancel the
	// handler context, and write an "uncertain" journal event.
	done := make(chan error, 1)
	go func() {
		_, err := rpc.CallTool("slow", map[string]any{})
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("handler never started")
	}
	rpc.Close()
	// Let the handler run to "completion" AFTER the socket is shut — this
	// is the late-result scenario.
	close(release)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}

	// Poll for "uncertain" phase with a bounded budget. The worker-side
	// race (handler returning vs. read loop detecting EOF) plays out
	// after the client sees the connection closed, so we can't assert
	// synchronously on rpc.Close returning.
	//
	// Ticker is 10ms so the poll loop is cheap on the Pi and nowhere
	// near the "real sleeps in L0/L1" threshold the project bans; this
	// is a boundedly-terminated synchronization probe, not a delay.
	deadline := time.Now().Add(3 * time.Second)
	var phases []string
	for time.Now().Before(deadline) {
		phases = j.phases()
		sawUncertain := false
		for _, p := range phases {
			if p == "uncertain" {
				sawUncertain = true
				break
			}
		}
		if sawUncertain {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Journal should contain request, authz, start, and exactly one
	// uncertain phase. No completion (the handler's return arrived after
	// cancel).
	sawStart, sawUncertain, sawCompletion := false, false, false
	for _, p := range phases {
		switch p {
		case "start":
			sawStart = true
		case "uncertain":
			sawUncertain = true
		case "completion":
			sawCompletion = true
		}
	}
	if !sawStart || !sawUncertain {
		t.Errorf("phases = %v, want both start and uncertain", phases)
	}
	if sawCompletion {
		t.Errorf("phases = %v; late result must not be recorded as completion", phases)
	}
}

// TestWorker_NewWorker_Defaults covers the defaulting branches of
// NewWorker: nil Clock → system clock, nil Policy → DenyAll, nil IDGen
// → random. We can't inspect the private cfg, so we drive it indirectly
// by confirming a worker with nil Policy denies an otherwise-valid
// call (proving DenyAll was installed), and that it runs at all
// (proving Clock/IDGen were populated without panic).
func TestWorker_NewWorker_Defaults(t *testing.T) {
	t.Parallel()
	j := newCapturingJournal()
	_, sock := startWorkerBare(t, mcpshim.WorkerConfig{
		SessionID:   "s-def",
		ExecutionID: "exec-def",
		Registry:    registryWith(t, stubTool("read_file", `{"type":"object"}`, nil)),
		// Policy, Clock, IDGen deliberately unset.
		Journal: j,
	})
	rpc := dialShimToWorker(t, sock, "exec-def")
	defer rpc.Close()
	_, err := rpc.CallTool("read_file", map[string]any{})
	if err == nil {
		t.Fatal("CallTool with default (DenyAll) policy: want denial, got nil")
	}
}

// TestWorker_Hello_EOFBeforeAnything: the worker must not hang if the
// peer disconnects before writing the hello line.
func TestWorker_Hello_EOFBeforeAnything(t *testing.T) {
	t.Parallel()
	_, sock := startWorker(t, workerOpts{
		SessionID:   "s-eof",
		ExecutionID: "exec-eof",
		Registry:    registryWith(t, stubTool("read_file", `{"type":"object"}`, nil)),
		Policy:      allowTools("s-eof", "read_file"),
		Journal:     newCapturingJournal(),
	})
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	_ = c.Close()
	// Nothing to assert beyond "serve doesn't hang" — cleanup will block
	// on Serve returning if the worker is stuck.
}

// TestWorker_Hello_MalformedJSON: the worker writes a structured error
// and returns. Covers the malformed-hello branch.
func TestWorker_Hello_MalformedJSON(t *testing.T) {
	t.Parallel()
	_, sock := startWorker(t, workerOpts{
		SessionID:   "s-bh",
		ExecutionID: "exec-bh",
		Registry:    registryWith(t, stubTool("read_file", `{"type":"object"}`, nil)),
		Policy:      allowTools("s-bh", "read_file"),
		Journal:     newCapturingJournal(),
	})
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()
	if _, err := c.Write([]byte("{not json\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	b := make([]byte, 256)
	n, _ := c.Read(b)
	if n == 0 {
		t.Error("expected an error reply before connection close")
	}
}

// TestWorker_Hello_UnexpectedMethod: first message is valid JSON but
// is not the hello method. Covers the "expected hello" branch.
func TestWorker_Hello_UnexpectedMethod(t *testing.T) {
	t.Parallel()
	_, sock := startWorker(t, workerOpts{
		SessionID:   "s-wm",
		ExecutionID: "exec-wm",
		Registry:    registryWith(t, stubTool("read_file", `{"type":"object"}`, nil)),
		Policy:      allowTools("s-wm", "read_file"),
		Journal:     newCapturingJournal(),
	})
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()
	if _, err := c.Write([]byte(`{"method":"tools/list"}` + "\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	dec := json.NewDecoder(c)
	var reply struct{ Error string }
	if err := dec.Decode(&reply); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if reply.Error == "" {
		t.Error("expected error reply; got empty")
	}
}

// TestWorker_MalformedRequest_AfterHello: once the handshake is done,
// a non-JSON line is reported back as a structured reply rather than
// killing the shim connection silently.
func TestWorker_MalformedRequest_AfterHello(t *testing.T) {
	t.Parallel()
	_, sock := startWorker(t, workerOpts{
		SessionID:   "s-br",
		ExecutionID: "exec-br",
		Registry:    registryWith(t, stubTool("read_file", `{"type":"object"}`, nil)),
		Policy:      allowTools("s-br", "read_file"),
		Journal:     newCapturingJournal(),
	})
	rpc := dialShimToWorker(t, sock, "exec-br")
	defer rpc.Close()
	// Write a bad line directly.
	if _, err := rpc.c.Write([]byte("{not json\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	var reply struct{ Error string }
	if err := rpc.dec.Decode(&reply); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if reply.Error == "" {
		t.Error("expected malformed-request error; got empty")
	}
}

// TestWorker_UnknownMethod: an unknown method after hello is replied
// with a structured error rather than dropping the connection.
func TestWorker_UnknownMethod(t *testing.T) {
	t.Parallel()
	_, sock := startWorker(t, workerOpts{
		SessionID:   "s-um",
		ExecutionID: "exec-um",
		Registry:    registryWith(t, stubTool("read_file", `{"type":"object"}`, nil)),
		Policy:      allowTools("s-um", "read_file"),
		Journal:     newCapturingJournal(),
	})
	rpc := dialShimToWorker(t, sock, "exec-um")
	defer rpc.Close()
	if err := rpc.send(map[string]any{"id": "x", "method": "tools/evil"}); err != nil {
		t.Fatalf("send: %v", err)
	}
	var reply struct{ Error string }
	if err := rpc.dec.Decode(&reply); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if reply.Error == "" || !containsAnyS(reply.Error, "unknown method") {
		t.Errorf("error = %q, want unknown-method message", reply.Error)
	}
}

// TestWorker_UnknownTool: a tools/call naming a tool that isn't in the
// registry is replied with a handler-side error and no completion
// event. Covers handleCall's !toolOK branch.
func TestWorker_UnknownTool(t *testing.T) {
	t.Parallel()
	j := newCapturingJournal()
	_, sock := startWorker(t, workerOpts{
		SessionID:   "s-ut",
		ExecutionID: "exec-ut",
		Registry:    registryWith(t, stubTool("read_file", `{"type":"object"}`, nil)),
		Policy:      allowTools("s-ut", "read_file"),
		Journal:     j,
	})
	rpc := dialShimToWorker(t, sock, "exec-ut")
	defer rpc.Close()
	_, err := rpc.CallTool("does_not_exist", map[string]any{})
	if err == nil {
		t.Fatal("CallTool(unknown): want error, got nil")
	}
	// Journal: we expect a single "request" phase with no authz/start.
	phases := j.phases()
	for _, p := range phases {
		if p == "authz" || p == "start" || p == "completion" {
			t.Errorf("unknown tool journaled phase %q; want request only", p)
		}
	}
}

// TestWorker_ResultMarshalError: a handler that returns a value json
// can't encode must surface a handler-side error. Exercises the
// marshal branch of handleCall.
func TestWorker_ResultMarshalError(t *testing.T) {
	t.Parallel()
	_, sock := startWorker(t, workerOpts{
		SessionID:   "s-me",
		ExecutionID: "exec-me",
		Registry: registryWith(t, tools.Tool{
			Name:   "bad",
			Schema: json.RawMessage(`{"type":"object"}`),
			Handler: func(context.Context, string, json.RawMessage) (any, error) {
				// channel is not JSON-serialisable.
				return make(chan int), nil
			},
		}),
		Policy:  allowTools("s-me", "bad"),
		Journal: newCapturingJournal(),
	})
	rpc := dialShimToWorker(t, sock, "exec-me")
	defer rpc.Close()
	_, err := rpc.CallTool("bad", map[string]any{})
	if err == nil || !containsAnyS(err.Error(), "marshal result") {
		t.Errorf("CallTool err = %v, want marshal-result error", err)
	}
}

// TestWorker_EmptyInputRedactNoop: when the wire request carries no
// "input" field, Worker.redact short-circuits (len==0) and the
// request-phase journal event carries a nil Input.
func TestWorker_EmptyInputRedactNoop(t *testing.T) {
	t.Parallel()
	j := newCapturingJournal()
	_, sock := startWorker(t, workerOpts{
		SessionID:   "s-empty",
		ExecutionID: "exec-empty",
		Registry:    registryWith(t, stubTool("noargs", `{}`, nil)),
		Policy:      allowTools("s-empty", "noargs"),
		Journal:     j,
	})
	rpc := dialShimToWorker(t, sock, "exec-empty")
	defer rpc.Close()
	// Send a tools/call with NO input field. json.Marshal of a map that
	// doesn't contain "input" satisfies this.
	id := rpc.nextID()
	if err := rpc.send(map[string]any{
		"id":     id,
		"method": "tools/call",
		"name":   "noargs",
	}); err != nil {
		t.Fatalf("send: %v", err)
	}
	var reply struct {
		Result json.RawMessage `json:"result"`
		Error  string          `json:"error"`
	}
	if err := rpc.dec.Decode(&reply); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if reply.Error != "" {
		t.Fatalf("unexpected error: %s", reply.Error)
	}
	for _, e := range j.snapshot() {
		if e.Phase == "request" && e.Input != nil {
			t.Errorf("request phase Input = %s; want nil for empty request", e.Input)
		}
	}
}

// TestWorker_RedactsSecretInRequestJournal: a tool with SecretFields
// must have the request-phase Input redacted. This exercises the
// redact path in handleCall and the RedactRaw branch of Worker.redact.
func TestWorker_RedactsSecretInRequestJournal(t *testing.T) {
	t.Parallel()
	j := newCapturingJournal()
	_, sock := startWorker(t, workerOpts{
		SessionID:   "s-red",
		ExecutionID: "exec-red",
		Registry: registryWith(t, tools.Tool{
			Name:         "fetch",
			Schema:       json.RawMessage(`{"type":"object"}`),
			SecretFields: []string{"token"},
			Handler:      func(context.Context, string, json.RawMessage) (any, error) { return "ok", nil },
		}),
		Policy:  allowTools("s-red", "fetch"),
		Journal: j,
	})
	rpc := dialShimToWorker(t, sock, "exec-red")
	defer rpc.Close()
	if _, err := rpc.CallTool("fetch", map[string]any{"token": "VERY-SECRET"}); err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	for _, e := range j.snapshot() {
		if e.Phase != "request" {
			continue
		}
		if containsAnyS(string(e.Input), "VERY-SECRET") {
			t.Errorf("request phase leaked secret: %s", e.Input)
		}
	}
}

// startWorkerBare is like startWorker but takes a raw WorkerConfig so
// tests can leave Clock/Policy/IDGen unset.
func startWorkerBare(t *testing.T, cfg mcpshim.WorkerConfig) (*mcpshim.Worker, string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "mw-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	sock := filepath.Join(dir, "w")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		_ = os.RemoveAll(dir)
		t.Fatalf("listen: %v", err)
	}
	w := mcpshim.NewWorker(cfg)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = w.Serve(ctx, ln)
	}()
	t.Cleanup(func() {
		cancel()
		_ = ln.Close()
		<-done
		_ = os.RemoveAll(dir)
	})
	return w, sock
}

// --- helpers --------------------------------------------------------

type workerOpts struct {
	SessionID   string
	ExecutionID string
	Registry    *tools.Registry
	Policy      tools.Policy
	Journal     *capturingJournal
}

// startWorker builds a Worker, listens on a temp unix socket, starts
// Serve in a goroutine, and registers cleanup.
func startWorker(t *testing.T, opts workerOpts) (*mcpshim.Worker, string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "mw-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	sock := filepath.Join(dir, "w")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		_ = os.RemoveAll(dir)
		t.Fatalf("listen: %v", err)
	}
	w := mcpshim.NewWorker(mcpshim.WorkerConfig{
		SessionID:   opts.SessionID,
		ExecutionID: opts.ExecutionID,
		Registry:    opts.Registry,
		Policy:      opts.Policy,
		Journal:     opts.Journal,
		Clock:       clock.System(),
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = w.Serve(ctx, ln)
	}()
	t.Cleanup(func() {
		cancel()
		_ = ln.Close()
		<-done
		_ = os.RemoveAll(dir)
	})
	return w, sock
}

// dialShimToWorker dials the worker via the same shim wire protocol the
// shimstub speaks. For #9 we test the worker directly (without claude
// in the loop) by replacing the shim with a thin RPC client — that's
// enough to prove the shim-parent protocol, because the shim itself is
// exercised against shimstub in the existing #4 tests.
func dialShimToWorker(t *testing.T, sock, token string) *rpcConn {
	t.Helper()
	c, err := tryDialShimToWorker(t, sock, token)
	if err != nil {
		t.Fatalf("dial worker: %v", err)
	}
	return c
}

func tryDialShimToWorker(t *testing.T, sock, token string) (*rpcConn, error) {
	t.Helper()
	d := net.Dialer{Timeout: 2 * time.Second}
	c, err := d.Dial("unix", sock)
	if err != nil {
		return nil, err
	}
	rpc := &rpcConn{c: c, dec: json.NewDecoder(bufio.NewReader(c))}
	// Send hello, read the reply synchronously.
	if err := rpc.send(map[string]any{"method": "hello", "token": token}); err != nil {
		_ = c.Close()
		return nil, err
	}
	var reply struct {
		Error string `json:"error"`
	}
	if err := rpc.dec.Decode(&reply); err != nil {
		_ = c.Close()
		return nil, err
	}
	if reply.Error != "" {
		_ = c.Close()
		return nil, errors.New(reply.Error)
	}
	return rpc, nil
}

type rpcConn struct {
	c   net.Conn
	dec *json.Decoder
	mu  sync.Mutex
	n   int
}

func (r *rpcConn) send(v any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = r.c.Write(b)
	return err
}

func (r *rpcConn) nextID() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.n++
	return "rpc-" + itoa(r.n)
}

func (r *rpcConn) ListTools() ([]tools.ToolDescriptor, error) {
	id := r.nextID()
	if err := r.send(map[string]any{"id": id, "method": "tools/list"}); err != nil {
		return nil, err
	}
	var reply struct {
		Result []tools.ToolDescriptor `json:"result"`
		Error  string                 `json:"error"`
	}
	if err := r.dec.Decode(&reply); err != nil {
		return nil, err
	}
	if reply.Error != "" {
		return nil, errors.New(reply.Error)
	}
	return reply.Result, nil
}

func (r *rpcConn) CallTool(name string, input map[string]any) (any, error) {
	id := r.nextID()
	if err := r.send(map[string]any{
		"id":     id,
		"method": "tools/call",
		"name":   name,
		"input":  input,
	}); err != nil {
		return nil, err
	}
	var reply struct {
		Result json.RawMessage `json:"result"`
		Error  string          `json:"error"`
	}
	if err := r.dec.Decode(&reply); err != nil {
		return nil, err
	}
	if reply.Error != "" {
		return nil, errors.New(reply.Error)
	}
	var out any
	if len(reply.Result) > 0 {
		if err := json.Unmarshal(reply.Result, &out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *rpcConn) Close() error { return r.c.Close() }

// capturingJournal records every WriteWorkerEvent for test assertions.
type capturingJournal struct {
	mu     sync.Mutex
	events []mcpshim.WorkerJournalEvent
}

func newCapturingJournal() *capturingJournal { return &capturingJournal{} }

func (j *capturingJournal) WriteWorkerEvent(e mcpshim.WorkerJournalEvent) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.events = append(j.events, e)
	return nil
}

func (j *capturingJournal) snapshot() []mcpshim.WorkerJournalEvent {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make([]mcpshim.WorkerJournalEvent, len(j.events))
	copy(out, j.events)
	return out
}

func (j *capturingJournal) phases() []string {
	evs := j.snapshot()
	out := make([]string, len(evs))
	for i, e := range evs {
		out[i] = e.Phase
	}
	return out
}

// recordingPolicy fails the test if Allow is ever called — used to
// assert schema validation runs first.
type recordingPolicy struct{ called bool }

func (p *recordingPolicy) Allow(context.Context, string, string, json.RawMessage) error {
	p.called = true
	return errors.New("policy should not have been consulted")
}

func allowTools(session string, names ...string) tools.Policy {
	m := map[string]bool{}
	for _, n := range names {
		m[n] = true
	}
	return tools.AllowList{Sessions: map[string]map[string]bool{session: m}}
}

func registryWith(t *testing.T, ts ...tools.Tool) *tools.Registry {
	t.Helper()
	r := tools.NewRegistry()
	for _, tool := range ts {
		if err := r.Register(tool); err != nil {
			t.Fatalf("Register(%q): %v", tool.Name, err)
		}
	}
	return r
}

func stubTool(name, schema string, fn func(ctx context.Context, sessionID string, input json.RawMessage) (any, error)) tools.Tool {
	if fn == nil {
		fn = func(context.Context, string, json.RawMessage) (any, error) { return "ok", nil }
	}
	return tools.Tool{
		Name:    name,
		Schema:  json.RawMessage(schema),
		Handler: fn,
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// containsAnyS is a case-insensitive substring-any check for error
// message assertions.
func containsAnyS(s string, subs ...string) bool {
	for _, sub := range subs {
		if indexFoldS(s, sub) >= 0 {
			return true
		}
	}
	return false
}

func indexFoldS(s, sub string) int {
	if len(sub) == 0 {
		return 0
	}
	for i := 0; i+len(sub) <= len(s); i++ {
		match := true
		for j := 0; j < len(sub); j++ {
			a := s[i+j]
			b := sub[j]
			if a >= 'A' && a <= 'Z' {
				a += 32
			}
			if b >= 'A' && b <= 'Z' {
				b += 32
			}
			if a != b {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

// silence unused-import hint for io when tests shrink.
var _ = io.EOF
