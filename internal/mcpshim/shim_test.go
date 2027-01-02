package mcpshim_test

// L1 component tests for the MCP shim (issue #4, Spike S2).
//
// The shim is `agentd mcp-shim --socket <path> --token <exec-token>`.
// It speaks MCP/stdio to its parent process (`claude`) via the Go SDK
// and forwards tools/list and tools/call to the worker (test-side:
// shimstub) over the unix socket. These tests drive the shim directly
// from Go, bypassing claude, using the Go MCP SDK as the MCP client.
//
// Written first per plan/testing-strategy.md; intentionally fails until
// internal/mcpshim and cmd/agentd/mcp-shim land.

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mikedewar/agent/internal/mcpshim"
	"github.com/mikedewar/agent/internal/testkit/shimstub"
)

// TestShimSpike_ToolsListRoundTrip asserts the shim surfaces the
// parent's tool catalog to its MCP peer unchanged.
func TestShimSpike_ToolsListRoundTrip(t *testing.T) {
	t.Parallel()
	parent := shimstub.Start(t)
	parent.SetTools([]shimstub.ToolDescriptor{
		{Name: "read_file", Description: "read a file", InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"path": map[string]any{"type": "string"}},
			"required":   []any{"path"},
		}},
		{Name: "write_file", Description: "write a file", InputSchema: map[string]any{
			"type": "object",
		}},
	})

	sess := dialShim(t, parent.Socket, "exec-tok-ok")
	defer sess.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	list, err := sess.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	names := map[string]bool{}
	for _, tl := range list.Tools {
		names[tl.Name] = true
	}
	if !names["read_file"] || !names["write_file"] {
		t.Fatalf("missing tools: got %v", names)
	}
}

// TestShimSpike_ToolsCallRoundTrip asserts the shim forwards a
// tools/call to the parent, binds the id, and returns the parent's
// result to the MCP peer as structured content.
func TestShimSpike_ToolsCallRoundTrip(t *testing.T) {
	t.Parallel()
	parent := shimstub.Start(t)
	parent.SetTools([]shimstub.ToolDescriptor{
		{Name: "echo", Description: "echo text", InputSchema: map[string]any{"type": "object"}},
	})
	parent.Register("echo", func(in map[string]any) (any, error) {
		return map[string]any{"ok": true, "got": in["text"]}, nil
	})

	sess := dialShim(t, parent.Socket, "exec-tok-ok")
	defer sess.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	res, err := sess.CallTool(ctx, &mcp.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"text": "hello shim"},
	})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if res.IsError {
		t.Fatalf("result is error: %+v", res)
	}
	// The parent returned a map; the shim should surface it either as
	// StructuredContent (preferred — richer for Claude) or inside a
	// TextContent JSON blob. Accept either, as long as it round-trips.
	if res.StructuredContent == nil && len(res.Content) == 0 {
		t.Fatalf("no content returned: %+v", res)
	}
	// The parent must have seen the call.
	calls := parent.Calls()
	if len(calls) != 1 || calls[0].Name != "echo" {
		t.Fatalf("parent calls = %+v, want one echo", calls)
	}
	if got, _ := calls[0].Input["text"].(string); got != "hello shim" {
		t.Fatalf("forwarded input = %q, want %q", got, "hello shim")
	}
}

// TestShimSpike_RejectsWrongExecutionToken asserts the parent closes
// the socket if the shim presents the wrong token on its hello line.
// The shim must surface this as a structured MCP error on its first
// list/call, not as a Go panic or silent hang.
func TestShimSpike_RejectsWrongExecutionToken(t *testing.T) {
	t.Parallel()
	parent := shimstub.Start(t)
	parent.RequireToken("exec-tok-correct")

	sess, startErr := tryDialShim(t, parent.Socket, "exec-tok-WRONG")

	// Acceptable: the shim fails to start (parent closed the socket
	// before the shim could complete its MCP initialize). The error must
	// mention authentication / token so an operator can diagnose it.
	if startErr != nil {
		if !containsAny(startErr.Error(), "token", "auth", "unauthorized", "rejected") {
			t.Fatalf("shim start error = %q, want token/auth hint", startErr.Error())
		}
		return
	}
	defer sess.Close()

	// Alternative: the shim did start (its MCP initialize succeeded
	// before the parent hello landed). The first call MUST return a
	// structured error.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "whatever", Arguments: map[string]any{}})
	if err == nil && (res == nil || !res.IsError) {
		t.Fatalf("call succeeded under wrong token; want structured error")
	}
}

// TestShimSpike_ParentDisconnectReturnsStructuredError asserts that
// if the parent process goes away mid-call, the shim surfaces a
// structured MCP error (IsError=true, Content explains it) rather
// than panicking or returning a transport-level failure to Claude.
func TestShimSpike_ParentDisconnectReturnsStructuredError(t *testing.T) {
	t.Parallel()
	parent := shimstub.Start(t)
	parent.SetTools([]shimstub.ToolDescriptor{
		{Name: "sleeper", Description: "sleeps", InputSchema: map[string]any{"type": "object"}},
	})
	parent.Register("sleeper", func(in map[string]any) (any, error) {
		// Never responds; parent.Close() below severs the socket.
		time.Sleep(10 * time.Second)
		return nil, errors.New("unreached")
	})

	sess := dialShim(t, parent.Socket, "exec-tok-ok")
	defer sess.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Kick the call, then yank the parent socket.
	done := make(chan *mcp.CallToolResult, 1)
	errCh := make(chan error, 1)
	go func() {
		res, err := sess.CallTool(ctx, &mcp.CallToolParams{
			Name:      "sleeper",
			Arguments: map[string]any{},
		})
		if err != nil {
			errCh <- err
			return
		}
		done <- res
	}()
	time.Sleep(200 * time.Millisecond)
	parent.Close()

	select {
	case res := <-done:
		if res == nil || !res.IsError {
			t.Fatalf("got result %+v, want IsError=true", res)
		}
		if !hasText(res.Content, "disconnect") && !hasText(res.Content, "parent") && !hasText(res.Content, "closed") {
			t.Fatalf("content missing disconnect hint: %+v", res.Content)
		}
	case err := <-errCh:
		// Accept a transport-level error too, but it must mention the
		// cause plainly for an operator.
		if !containsAny(err.Error(), "disconnect", "closed", "EOF", "broken") {
			t.Fatalf("got non-descriptive error %q", err.Error())
		}
	case <-ctx.Done():
		t.Fatalf("call hung past 5s after parent disconnect; want structured error")
	}
}

// TestShim_ParentReturnsErrorOnCall: the shim surfaces a parent-side
// handler error as a structured MCP IsError result, not as a transport
// failure. Covers forwardCall's reply.Error != "" branch.
func TestShim_ParentReturnsErrorOnCall(t *testing.T) {
	t.Parallel()
	parent := shimstub.Start(t)
	parent.SetTools([]shimstub.ToolDescriptor{
		{Name: "boom", Description: "fails", InputSchema: map[string]any{"type": "object"}},
	})
	parent.Register("boom", func(map[string]any) (any, error) {
		return nil, errors.New("handler exploded")
	})

	sess := dialShim(t, parent.Socket, "exec-tok-ok")
	defer sess.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	res, err := sess.CallTool(ctx, &mcp.CallToolParams{
		Name:      "boom",
		Arguments: map[string]any{},
	})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if res == nil || !res.IsError {
		t.Fatalf("result = %+v, want IsError=true", res)
	}
	if !hasText(res.Content, "handler exploded") {
		t.Errorf("content missing handler message: %+v", res.Content)
	}
}

// TestShim_ParentReturnsStringResult: the shim unwraps a JSON-string
// result into a TextContent verbatim. Covers resultFromRaw's
// string-decode branch.
func TestShim_ParentReturnsStringResult(t *testing.T) {
	t.Parallel()
	parent := shimstub.Start(t)
	parent.SetTools([]shimstub.ToolDescriptor{
		{Name: "text", Description: "returns a string", InputSchema: map[string]any{"type": "object"}},
	})
	parent.Register("text", func(map[string]any) (any, error) {
		return "hello from parent", nil
	})

	sess := dialShim(t, parent.Socket, "exec-tok-ok")
	defer sess.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	res, err := sess.CallTool(ctx, &mcp.CallToolParams{
		Name:      "text",
		Arguments: map[string]any{},
	})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected error result: %+v", res)
	}
	if !hasText(res.Content, "hello from parent") {
		t.Errorf("missing string result; content = %+v", res.Content)
	}
}

// TestShim_ForwardsStructArgs: a CallTool with non-map arguments (a
// struct that marshals to an object) is re-marshalled into a
// map[string]any before being forwarded. Covers forwardCall's
// json-round-trip branch for non-map args.
func TestShim_ForwardsStructArgs(t *testing.T) {
	t.Parallel()
	parent := shimstub.Start(t)
	parent.SetTools([]shimstub.ToolDescriptor{
		{Name: "needargs", Description: "", InputSchema: map[string]any{"type": "object"}},
	})
	seen := make(chan map[string]any, 1)
	parent.Register("needargs", func(in map[string]any) (any, error) {
		seen <- in
		return "ok", nil
	})

	sess := dialShim(t, parent.Socket, "exec-tok-ok")
	defer sess.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Pass a struct — not a map[string]any. The shim must round-trip.
	type args struct {
		Path string `json:"path"`
	}
	if _, err := sess.CallTool(ctx, &mcp.CallToolParams{
		Name:      "needargs",
		Arguments: args{Path: "/tmp/x"},
	}); err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	select {
	case got := <-seen:
		if got["path"] != "/tmp/x" {
			t.Errorf("forwarded args = %+v, want path=/tmp/x", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("handler never received args")
	}
}

// TestShim_DialAndHelloDialFail: if the parent socket doesn't exist,
// the shim stays up but every CallTool returns a structured error so
// Claude never hangs. Covers the dial-error branch of dialAndHello.
func TestShim_DialAndHelloDialFail(t *testing.T) {
	t.Parallel()
	// A non-existent socket path under a brand-new tempdir.
	dir, err := os.MkdirTemp("", "shim-nosuch-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "does-not-exist")

	sess, err := tryDialShim(t, sock, "exec-tok-ok")
	if err != nil {
		// Acceptable — shim refused to start. Content must hint at the
		// dial failure.
		if !containsAny(err.Error(), "dial", "connect", "no such", "disconnect") {
			t.Fatalf("shim start err = %q; want dial hint", err.Error())
		}
		return
	}
	defer sess.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	res, callErr := sess.CallTool(ctx, &mcp.CallToolParams{Name: "any", Arguments: map[string]any{}})
	// Either a structured MCP error or a Go-level error is fine; both
	// mean the shim didn't silently succeed with a dead parent.
	if callErr == nil && (res == nil || !res.IsError) {
		t.Fatalf("CallTool against dead parent succeeded: res=%+v", res)
	}
}

// TestShim_ParentReturnsEmptyResult: an empty/null parent result still
// produces a well-formed structured result with an empty text body.
// Covers resultFromRaw's len(raw)==0 branch.
func TestShim_ParentReturnsEmptyResult(t *testing.T) {
	t.Parallel()
	parent := shimstub.Start(t)
	parent.SetTools([]shimstub.ToolDescriptor{
		{Name: "silent", Description: "returns nil", InputSchema: map[string]any{"type": "object"}},
	})
	parent.Register("silent", func(map[string]any) (any, error) {
		return nil, nil
	})

	sess := dialShim(t, parent.Socket, "exec-tok-ok")
	defer sess.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	res, err := sess.CallTool(ctx, &mcp.CallToolParams{
		Name:      "silent",
		Arguments: map[string]any{},
	})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected error result: %+v", res)
	}
}

// dialShim starts an in-process mcpshim.Shim (if present) connected to
// an in-memory MCP transport pair, and returns the client session.
func dialShim(t *testing.T, socket, token string) *mcp.ClientSession {
	t.Helper()
	sess, err := tryDialShim(t, socket, token)
	if err != nil {
		t.Fatalf("dialShim: %v", err)
	}
	return sess
}

func tryDialShim(t *testing.T, socket, token string) (*mcp.ClientSession, error) {
	t.Helper()
	// Use an in-memory transport pair so the MCP client and the shim's
	// MCP server can talk without a real stdio pipe. This is the test
	// surface the production entrypoint (`agentd mcp-shim`) will wrap
	// around os.Stdin/os.Stdout.
	clientT, serverT := mcp.NewInMemoryTransports()

	server := mcpshim.NewServer(mcpshim.Config{
		ParentSocket:   socket,
		ExecutionToken: token,
	})

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	srvDone := make(chan error, 1)
	go func() {
		srvDone <- server.Run(ctx, serverT)
	}()

	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	sess, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		cancel()
		if runErr := <-srvDone; runErr != nil && !errors.Is(runErr, io.EOF) {
			return nil, runErr
		}
		return nil, err
	}
	t.Cleanup(func() {
		_ = sess.Close()
		cancel()
		select {
		case <-srvDone:
		case <-time.After(2 * time.Second):
		}
	})
	return sess, nil
}

func hasText(cs []mcp.Content, needle string) bool {
	for _, c := range cs {
		if tc, ok := c.(*mcp.TextContent); ok {
			if containsAny(tc.Text, needle) {
				return true
			}
		}
	}
	return false
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if indexFold(s, sub) >= 0 {
			return true
		}
	}
	return false
}

func indexFold(s, sub string) int {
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
