// Package mcpshim is the stdio MCP server spawned by claude. It proxies
// tool calls to the worker process over a unix socket.
//
// Phase 0 / Spike S2 (issue #4): this file is the minimum that proves
// the path claude → agentd mcp-shim → unix socket → worker end-to-end.
// Phase 1 (issue #9) will fold the worker-side protocol into the real
// (session_id, execution_id, call_id) binding described in
// plan/architecture.md §2.
package mcpshim

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mikedewar/agent/internal/clock"
)

// Config carries the shim's one-shot invocation parameters.
type Config struct {
	// ParentSocket is the unix socket the worker (or in tests, shimstub)
	// is listening on.
	ParentSocket string
	// ExecutionToken is sent on the hello handshake and binds this shim
	// instance to one claude execution. The worker rejects a stale token.
	ExecutionToken string
	// DialTimeout caps the initial parent-socket dial + hello exchange.
	// Zero uses a reasonable default (3s).
	DialTimeout time.Duration
	// CallTimeout caps every tools/call forwarded to the parent. Zero
	// uses a default (60s).
	CallTimeout time.Duration
	// Clock is the source of time for deadline computations. Zero
	// uses the real system clock; tests pass a fake to drive timeouts
	// deterministically. See internal/clock.
	Clock clock.Clock
}

// Server speaks MCP on one transport (from claude's stdio) and forwards
// tools/list and tools/call to the parent over cfg.ParentSocket.
//
// A Server is single-use: one Run per instance. Multi-connection life-
// cycle is a Phase 1 concern.
type Server struct {
	cfg Config

	mu   sync.Mutex
	conn net.Conn // parent socket; nil before Run
	// nextID is the id attached to every outbound socket request. It's
	// scoped to one shim instance because the parent demuxes replies by
	// id and we own the whole conversation.
	nextID atomic.Uint64
	// pending maps request id → reply channel. Writes happen under mu;
	// one goroutine (readLoop) delivers and deletes.
	pending map[string]chan parentReply
	// closed is latched true once the parent socket is gone, so every
	// in-flight call can be drained with a disconnect error.
	closed    atomic.Bool
	closedErr error
}

// NewServer returns a shim configured to dial cfg.ParentSocket on Run.
func NewServer(cfg Config) *Server {
	return &Server{cfg: cfg, pending: map[string]chan parentReply{}}
}

// Run dials the parent, discovers tools, serves one MCP peer on t,
// and returns when t closes or the parent disconnects.
func (s *Server) Run(ctx context.Context, t mcp.Transport) error {
	dialTO := s.cfg.DialTimeout
	if dialTO == 0 {
		dialTO = 3 * time.Second
	}
	callTO := s.cfg.CallTimeout
	if callTO == 0 {
		callTO = 60 * time.Second
	}
	s.cfg.DialTimeout = dialTO
	s.cfg.CallTimeout = callTO
	if s.cfg.Clock == nil {
		s.cfg.Clock = clock.System()
	}

	server := mcp.NewServer(&mcp.Implementation{
		Name:    "agentd-mcp-shim",
		Version: "spike",
	}, nil)

	// Hello + tool discovery: on failure, latch the server as
	// disconnected so every CallTool returns a structured error.
	// Registering no tools is also an acceptable signal to the peer
	// that the shim never came up.
	if err := s.dialAndHello(ctx); err != nil {
		s.closedErr = err
		s.closed.Store(true)
	} else {
		go s.readLoop()
		tools, err := s.listTools(ctx)
		if err != nil {
			s.closeParent(err)
		} else {
			for _, td := range tools {
				s.addForwardingTool(server, td)
			}
		}
	}

	srvDone := make(chan error, 1)
	go func() { srvDone <- server.Run(ctx, t) }()

	select {
	case err := <-srvDone:
		s.closeParent(nil)
		return err
	case <-ctx.Done():
		s.closeParent(ctx.Err())
		return ctx.Err()
	}
}

// --- parent socket protocol ---------------------------------------

type parentRequest struct {
	ID     string         `json:"id,omitempty"`
	Method string         `json:"method"`
	Name   string         `json:"name,omitempty"`
	Input  map[string]any `json:"input,omitempty"`
	Token  string         `json:"token,omitempty"`
}

type parentReply struct {
	ID     string          `json:"id,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

func (s *Server) dialAndHello(ctx context.Context) error {
	d := net.Dialer{Timeout: s.cfg.DialTimeout}
	conn, err := d.DialContext(ctx, "unix", s.cfg.ParentSocket)
	if err != nil {
		return fmt.Errorf("mcpshim: dial parent %q: %w", s.cfg.ParentSocket, err)
	}
	s.mu.Lock()
	s.conn = conn
	s.mu.Unlock()

	// Send hello synchronously BEFORE starting readLoop; the reply is
	// the first line we expect. The deadline is a wall-clock value on
	// the socket; we still route it via cfg.Clock so a test can swap
	// in a fake and so this file is clocklint-clean.
	helloDeadline := s.cfg.Clock.Now().Add(s.cfg.DialTimeout)
	_ = conn.SetDeadline(helloDeadline)
	if err := json.NewEncoder(conn).Encode(parentRequest{
		Method: "hello",
		Token:  s.cfg.ExecutionToken,
	}); err != nil {
		_ = conn.Close()
		return fmt.Errorf("mcpshim: send hello: %w", err)
	}
	r := bufio.NewReader(conn)
	line, err := r.ReadBytes('\n')
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("mcpshim: read hello reply: %w", err)
	}
	_ = conn.SetDeadline(time.Time{})
	var reply parentReply
	if err := json.Unmarshal(line, &reply); err != nil {
		_ = conn.Close()
		return fmt.Errorf("mcpshim: parse hello reply: %w", err)
	}
	if reply.Error != "" {
		_ = conn.Close()
		return fmt.Errorf("mcpshim: parent rejected hello: %s", reply.Error)
	}

	// Stash the reader into the connection so readLoop keeps reading
	// from the same buffered stream.
	s.setReader(conn, r)
	return nil
}

// bufferedConn holds the net.Conn alongside the bufio.Reader created
// during hello so readLoop doesn't lose already-buffered bytes.
type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (b *bufferedConn) Read(p []byte) (int, error) { return b.r.Read(p) }

func (s *Server) setReader(conn net.Conn, r *bufio.Reader) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conn = &bufferedConn{Conn: conn, r: r}
}

// listTools issues a one-shot tools/list request and returns what the
// parent reported. On error the socket is left open — the caller
// decides whether to close.
func (s *Server) listTools(ctx context.Context) ([]parentToolDesc, error) {
	id := s.newID()
	ch := s.registerPending(id)
	defer s.unregisterPending(id)
	if err := s.send(parentRequest{ID: id, Method: "tools/list"}); err != nil {
		return nil, err
	}
	select {
	case reply := <-ch:
		if reply.Error != "" {
			return nil, fmt.Errorf("mcpshim: parent tools/list: %s", reply.Error)
		}
		var tools []parentToolDesc
		if len(reply.Result) == 0 || string(reply.Result) == "null" {
			return nil, nil
		}
		if err := json.Unmarshal(reply.Result, &tools); err != nil {
			return nil, fmt.Errorf("mcpshim: parse tools/list result: %w", err)
		}
		return tools, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.cfg.Clock.After(s.cfg.DialTimeout):
		return nil, fmt.Errorf("mcpshim: tools/list timed out after %s", s.cfg.DialTimeout)
	}
}

type parentToolDesc struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func (s *Server) addForwardingTool(server *mcp.Server, td parentToolDesc) {
	schema := any(td.InputSchema)
	if td.InputSchema == nil {
		schema = map[string]any{"type": "object"}
	}
	tool := &mcp.Tool{
		Name:        td.Name,
		Description: td.Description,
		InputSchema: schema,
	}
	server.AddTool(tool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		res, _, err := s.forwardCall(ctx, td.Name, req.Params.Arguments)
		return res, err
	})
}

// forwardCall sends tools/call to the parent and translates the
// outcome into an MCP CallToolResult. A parent disconnect becomes a
// structured error (IsError=true) rather than a transport failure, so
// claude sees a usable reply.
func (s *Server) forwardCall(ctx context.Context, name string, args any) (*mcp.CallToolResult, any, error) {
	input, _ := args.(map[string]any)
	if input == nil {
		if args != nil {
			b, _ := json.Marshal(args)
			_ = json.Unmarshal(b, &input)
		}
		if input == nil {
			input = map[string]any{}
		}
	}

	id := s.newID()
	ch := s.registerPending(id)
	defer s.unregisterPending(id)

	if err := s.send(parentRequest{ID: id, Method: "tools/call", Name: name, Input: input}); err != nil {
		return disconnectResult(err), nil, nil
	}

	callTO := s.cfg.CallTimeout
	callCtx, cancel := context.WithTimeout(ctx, callTO)
	defer cancel()

	select {
	case reply := <-ch:
		if reply.Error != "" {
			return &mcp.CallToolResult{
				IsError: true,
				Content: []mcp.Content{&mcp.TextContent{Text: reply.Error}},
			}, nil, nil
		}
		return resultFromRaw(reply.Result), nil, nil
	case <-callCtx.Done():
		if s.closed.Load() {
			return disconnectResult(s.closedErr), nil, nil
		}
		return &mcp.CallToolResult{
			IsError: true,
			Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf("mcpshim: tools/call timed out after %s", callTO)}},
		}, nil, nil
	}
}

func resultFromRaw(raw json.RawMessage) *mcp.CallToolResult {
	if len(raw) == 0 {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: ""}}}
	}
	// Try to surface a text result verbatim; otherwise send the JSON
	// blob as text AND as StructuredContent for richer consumption.
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: str}}}
	}
	var structured any
	if err := json.Unmarshal(raw, &structured); err != nil {
		return &mcp.CallToolResult{
			IsError: true,
			Content: []mcp.Content{&mcp.TextContent{Text: "mcpshim: bad result JSON: " + err.Error()}},
		}
	}
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: string(raw)}},
		StructuredContent: structured,
	}
}

func disconnectResult(cause error) *mcp.CallToolResult {
	msg := "mcpshim: parent disconnected"
	if cause != nil {
		msg += ": " + cause.Error()
	}
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: msg}},
	}
}

// --- socket I/O ---------------------------------------------------

func (s *Server) newID() string {
	return "shim-" + strconv.FormatUint(s.nextID.Add(1), 10)
}

func (s *Server) registerPending(id string) chan parentReply {
	ch := make(chan parentReply, 1)
	s.mu.Lock()
	s.pending[id] = ch
	s.mu.Unlock()
	return ch
}

func (s *Server) unregisterPending(id string) {
	s.mu.Lock()
	delete(s.pending, id)
	s.mu.Unlock()
}

// send encodes one request + newline onto the parent socket. Writes
// are serialised under mu because multiple concurrent tool calls may
// share the connection.
func (s *Server) send(req parentRequest) error {
	s.mu.Lock()
	conn := s.conn
	s.mu.Unlock()
	if conn == nil || s.closed.Load() {
		return errors.New("mcpshim: parent disconnected")
	}
	b, err := json.Marshal(req)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err = conn.Write(b)
	return err
}

// readLoop demuxes replies from the parent socket into the pending
// map. It returns when the socket closes, which marks all in-flight
// calls as disconnected so their select wakes up with closedErr.
func (s *Server) readLoop() {
	s.mu.Lock()
	conn := s.conn
	s.mu.Unlock()
	if conn == nil {
		return
	}
	dec := json.NewDecoder(conn)
	for {
		var reply parentReply
		if err := dec.Decode(&reply); err != nil {
			s.closeParent(err)
			return
		}
		if reply.ID == "" {
			continue
		}
		s.mu.Lock()
		ch := s.pending[reply.ID]
		s.mu.Unlock()
		if ch == nil {
			continue
		}
		select {
		case ch <- reply:
		default:
		}
	}
}

// closeParent latches the server as disconnected and wakes every
// pending caller with a synthetic error reply so no CallTool hangs.
func (s *Server) closeParent(cause error) {
	if !s.closed.CompareAndSwap(false, true) {
		return
	}
	if cause != nil && !errors.Is(cause, io.EOF) {
		s.closedErr = cause
	}
	s.mu.Lock()
	conn := s.conn
	pending := s.pending
	s.pending = map[string]chan parentReply{}
	s.conn = nil
	s.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
	for id, ch := range pending {
		select {
		case ch <- parentReply{ID: id, Error: disconnectMessage(cause)}:
		default:
		}
	}
}

func disconnectMessage(cause error) string {
	msg := "mcpshim: parent disconnected"
	if cause != nil && !errors.Is(cause, io.EOF) {
		msg += ": " + cause.Error()
	}
	return msg
}
