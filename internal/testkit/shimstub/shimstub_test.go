package shimstub_test

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/mikedewar/agent/internal/testkit/shimstub"
)

// TestShimstub_ToolsCallRoundTrip asserts a registered handler's result is
// relayed back over the socket and the call is recorded.
func TestShimstub_ToolsCallRoundTrip(t *testing.T) {
	t.Parallel()
	s := shimstub.Start(t)
	s.Register("echo", func(in map[string]any) (any, error) {
		return map[string]any{"echoed": in["payload"]}, nil
	})

	resp := send(t, s.Socket, map[string]any{
		"id":     "r1",
		"method": "tools/call",
		"name":   "echo",
		"input":  map[string]any{"payload": "hi"},
	})
	if resp["id"] != "r1" {
		t.Errorf("id = %v, want r1", resp["id"])
	}
	res, _ := resp["result"].(map[string]any)
	if res == nil || res["echoed"] != "hi" {
		t.Errorf("result = %v, want echoed:hi", resp["result"])
	}
	calls := s.Calls()
	if len(calls) != 1 || calls[0].Name != "echo" {
		t.Fatalf("Calls = %+v, want one call to echo", calls)
	}
}

// TestShimstub_UnknownToolReturnsError covers the "no handler" branch.
func TestShimstub_UnknownToolReturnsError(t *testing.T) {
	t.Parallel()
	s := shimstub.Start(t)
	resp := send(t, s.Socket, map[string]any{
		"id":     "r2",
		"method": "tools/call",
		"name":   "nope",
	})
	msg, _ := resp["error"].(string)
	if !strings.Contains(msg, "no handler for nope") {
		t.Errorf("error = %q, want no handler message", msg)
	}
}

// TestShimstub_HandlerErrorRelayed covers the handler-returns-err branch.
func TestShimstub_HandlerErrorRelayed(t *testing.T) {
	t.Parallel()
	s := shimstub.Start(t)
	s.Register("bad", func(map[string]any) (any, error) {
		return nil, errors.New("deliberate")
	})
	resp := send(t, s.Socket, map[string]any{
		"id":     "r3",
		"method": "tools/call",
		"name":   "bad",
	})
	if resp["error"] != "deliberate" {
		t.Errorf("error = %v, want deliberate", resp["error"])
	}
}

// TestShimstub_UnknownMethod covers the default branch.
func TestShimstub_UnknownMethod(t *testing.T) {
	t.Parallel()
	s := shimstub.Start(t)
	resp := send(t, s.Socket, map[string]any{"id": "r4", "method": "mystery"})
	msg, _ := resp["error"].(string)
	if !strings.Contains(msg, "unknown method mystery") {
		t.Errorf("error = %q", msg)
	}
}

// TestShimstub_ToolsList covers SetTools + tools/list dispatch.
func TestShimstub_ToolsList(t *testing.T) {
	t.Parallel()
	s := shimstub.Start(t)
	s.SetTools([]shimstub.ToolDescriptor{
		{Name: "read_file", Description: "reads"},
	})
	resp := send(t, s.Socket, map[string]any{"id": "r5", "method": "tools/list"})
	tools, _ := resp["result"].([]any)
	if len(tools) != 1 {
		t.Fatalf("tools = %v, want 1", resp["result"])
	}
	first, _ := tools[0].(map[string]any)
	if first["name"] != "read_file" {
		t.Errorf("tools[0].name = %v, want read_file", first["name"])
	}
}

// TestShimstub_HelloHandshakeGatesTraffic covers RequireToken + hello.
func TestShimstub_HelloHandshakeGatesTraffic(t *testing.T) {
	t.Parallel()
	s := shimstub.Start(t)
	s.RequireToken("secret")
	s.Register("ping", func(map[string]any) (any, error) { return "pong", nil })

	// Wrong token: connection severed after the error.
	c := dial(t, s.Socket)
	writeLine(t, c, map[string]any{"method": "hello", "token": "wrong"})
	resp := readLine(t, c)
	if msg, _ := resp["error"].(string); !strings.Contains(msg, "bad token") {
		t.Errorf("bad-token error = %q", msg)
	}
	_ = c.Close()

	// No hello before a call: unauthorized.
	c = dial(t, s.Socket)
	writeLine(t, c, map[string]any{"id": "x", "method": "tools/call", "name": "ping"})
	resp = readLine(t, c)
	if msg, _ := resp["error"].(string); !strings.Contains(msg, "unauthorized") {
		t.Errorf("unauth error = %q", msg)
	}
	_ = c.Close()

	// Good hello, then call.
	c = dial(t, s.Socket)
	defer c.Close()
	writeLine(t, c, map[string]any{"method": "hello", "token": "secret"})
	if r := readLine(t, c); r["result"] != "ok" {
		t.Fatalf("hello result = %v, want ok", r["result"])
	}
	writeLine(t, c, map[string]any{"id": "y", "method": "tools/call", "name": "ping"})
	if r := readLine(t, c); r["result"] != "pong" {
		t.Errorf("call result = %v, want pong", r["result"])
	}
}

// TestShimstub_MalformedRequest covers the json.Unmarshal error branch;
// the shim keeps the connection open and we can send a valid request next.
func TestShimstub_MalformedRequest(t *testing.T) {
	t.Parallel()
	s := shimstub.Start(t)
	s.Register("ping", func(map[string]any) (any, error) { return "pong", nil })
	c := dial(t, s.Socket)
	defer c.Close()
	if _, err := c.Write([]byte("}}}this is not json\n")); err != nil {
		t.Fatalf("write bad: %v", err)
	}
	if r := readLine(t, c); !strings.Contains(r["error"].(string), "malformed") {
		t.Errorf("malformed error = %v", r["error"])
	}
	writeLine(t, c, map[string]any{"id": "ok", "method": "tools/call", "name": "ping"})
	if r := readLine(t, c); r["result"] != "pong" {
		t.Errorf("recovery result = %v, want pong", r["result"])
	}
}

// TestShimstub_CloseIsIdempotent covers the second-Close branch.
func TestShimstub_CloseIsIdempotent(t *testing.T) {
	t.Parallel()
	s := shimstub.Start(t)
	s.Close()
	s.Close() // must not panic
}

// --- helpers ---

func send(t *testing.T, sock string, req map[string]any) map[string]any {
	t.Helper()
	c := dial(t, sock)
	defer c.Close()
	writeLine(t, c, req)
	return readLine(t, c)
}

func dial(t *testing.T, sock string) net.Conn {
	t.Helper()
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatalf("dial %q: %v", sock, err)
	}
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	return c
}

func writeLine(t *testing.T, c net.Conn, v map[string]any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if _, err := c.Write(append(b, '\n')); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func readLine(t *testing.T, c net.Conn) map[string]any {
	t.Helper()
	line, err := bufio.NewReader(c).ReadBytes('\n')
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(line, &m); err != nil {
		t.Fatalf("unmarshal %q: %v", line, err)
	}
	return m
}
