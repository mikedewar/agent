// Package shimstub is a test-only stand-in for the MCP tool shim that will
// land in Phase 1 (issue #9). It listens on a unix socket, accepts the same
// minimal protocol fakeclaude speaks, and records every call so tests can
// assert what the fake dispatched.
//
// The wire format is intentionally the smallest thing that lets us prove the
// tool path end-to-end:
//
//	hello:    {"method": "hello", "token": "<exec-token>"}
//	          {"result": "ok"}   or
//	          {"error":  "bad token"}
//
//	list:     {"id": "...", "method": "tools/list"}
//	          {"id": "...", "result": [{"name":...,"description":...,"inputSchema":...}, ...]}
//
//	call:     {"id": "...", "method": "tools/call", "name": "...", "input": {...}}
//	          {"id": "...", "result": <any>}   or
//	          {"id": "...", "error":  "<msg>"}
//
// hello is optional: with no token configured (see RequireToken) the first
// line is treated as any other request and no auth check runs. This keeps
// existing tests — which don't yet exercise the shim's hello handshake —
// working untouched.
//
// When internal/mcpshim lands, the fake will keep speaking this to the shim,
// which will keep speaking it to shimstub in tests.
package shimstub

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// Handler is the test-written callback invoked for a single tool call.
type Handler func(input map[string]any) (any, error)

// ToolDescriptor is what Shim returns from tools/list. Mirrors the
// fields the MCP SDK's Tool type carries that are relevant to a client
// discovering what's available.
type ToolDescriptor struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	InputSchema map[string]any `json:"inputSchema,omitempty"`
}

// Call records a single invocation so tests can assert against it.
type Call struct {
	Name  string
	Input map[string]any
}

// Shim is a running stub listener.
type Shim struct {
	// Socket is the unix socket path. Hand this to fakeclaude via
	// FAKECLAUDE_MCP_SOCKET.
	Socket string

	tb       testing.TB
	ln       net.Listener
	dir      string   // short-named parent of the socket; cleaned up on Close.
	handlers sync.Map // name -> Handler

	mu    sync.Mutex
	calls []Call
	tools []ToolDescriptor
	token string     // empty = no hello required
	conns []net.Conn // accepted connections, closed on Close
}

// Start listens on a fresh unix socket under a short-named temp dir and
// schedules teardown with t.Cleanup.
//
// We deliberately do NOT use t.TempDir(): on macOS t.TempDir()'s path is long
// enough (prefixed with /var/folders/XX/<hash>/T/TestName…/001/) to exceed
// the 104-byte sun_path limit, which bind(2) rejects with EINVAL. A short
// os.MkdirTemp("", "ss-") path stays well under the limit on every OS.
func Start(tb testing.TB) *Shim {
	tb.Helper()
	dir, err := os.MkdirTemp("", "ss-")
	if err != nil {
		tb.Fatalf("shimstub: mktemp: %v", err)
	}
	sock := filepath.Join(dir, "s")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		_ = os.RemoveAll(dir)
		tb.Fatalf("shimstub: listen %q: %v", sock, err)
	}
	s := &Shim{Socket: sock, tb: tb, ln: ln, dir: dir}
	go s.serve(ln)
	tb.Cleanup(s.Close)
	return s
}

// Register sets the handler for a given tool name. Calling Register again
// with the same name replaces the handler.
func (s *Shim) Register(name string, h Handler) {
	s.handlers.Store(name, h)
}

// SetTools replaces the tool catalog returned from tools/list. Safe to
// call before or after Start.
func (s *Shim) SetTools(tools []ToolDescriptor) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tools = append(s.tools[:0], tools...)
}

// RequireToken configures the stub to reject any connection whose
// first line is not {"method":"hello","token":"<expected>"}. An empty
// expected value disables the check (the default).
func (s *Shim) RequireToken(expected string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.token = expected
}

// Calls returns a snapshot of every tool call the shim has observed, in
// invocation order.
func (s *Shim) Calls() []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Call, len(s.calls))
	copy(out, s.calls)
	return out
}

// Close stops the listener, severs every accepted connection, and
// removes the socket's parent dir. Safe to call more than once.
func (s *Shim) Close() {
	s.mu.Lock()
	ln := s.ln
	s.ln = nil
	conns := s.conns
	s.conns = nil
	dir := s.dir
	s.dir = ""
	s.mu.Unlock()
	if ln != nil {
		_ = ln.Close()
	}
	for _, c := range conns {
		_ = c.Close()
	}
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
}

func (s *Shim) serve(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			s.tb.Logf("shimstub: accept: %v", err)
			return
		}
		s.mu.Lock()
		s.conns = append(s.conns, c)
		s.mu.Unlock()
		go s.handle(c)
	}
}

func (s *Shim) handle(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	w := bufio.NewWriter(c)

	s.mu.Lock()
	expectedToken := s.token
	s.mu.Unlock()

	authed := expectedToken == ""
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed) {
				s.tb.Logf("shimstub: read: %v", err)
			}
			return
		}
		var req struct {
			ID     string         `json:"id"`
			Method string         `json:"method"`
			Name   string         `json:"name"`
			Input  map[string]any `json:"input"`
			Token  string         `json:"token"`
		}
		if err := json.Unmarshal(line, &req); err != nil {
			s.writeErr(w, "", "malformed request: "+err.Error())
			continue
		}
		if req.Method == "hello" {
			if expectedToken != "" && req.Token != expectedToken {
				s.writeErr(w, "", "bad token")
				return
			}
			authed = true
			s.writeResult(w, "", "ok")
			continue
		}
		if !authed {
			s.writeErr(w, req.ID, "unauthorized: hello first")
			return
		}
		switch req.Method {
		case "tools/list":
			s.mu.Lock()
			tools := append([]ToolDescriptor(nil), s.tools...)
			s.mu.Unlock()
			s.writeResult(w, req.ID, tools)
		case "tools/call":
			s.mu.Lock()
			s.calls = append(s.calls, Call{Name: req.Name, Input: req.Input})
			s.mu.Unlock()
			h, ok := s.handlers.Load(req.Name)
			if !ok {
				s.writeErr(w, req.ID, "no handler for "+req.Name)
				continue
			}
			result, err := h.(Handler)(req.Input)
			if err != nil {
				s.writeErr(w, req.ID, err.Error())
				continue
			}
			s.writeResult(w, req.ID, result)
		default:
			s.writeErr(w, req.ID, "unknown method "+req.Method)
		}
	}
}

func (s *Shim) writeResult(w *bufio.Writer, id string, result any) {
	resp := map[string]any{"id": id, "result": result}
	_ = json.NewEncoder(w).Encode(resp)
	_ = w.Flush()
}

func (s *Shim) writeErr(w *bufio.Writer, id, msg string) {
	resp := map[string]any{"id": id, "error": msg}
	_ = json.NewEncoder(w).Encode(resp)
	_ = w.Flush()
}
