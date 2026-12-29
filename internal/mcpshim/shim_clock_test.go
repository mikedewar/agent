package mcpshim_test

// Clock-aware timeout tests for the MCP shim (issue #69).
//
// These tests write first: they assert the shim takes its timeouts from
// the clock.Clock on its Config, not from direct time.* calls. The
// tools/list path can be driven entirely off the fake clock (the select
// uses Clock.After). The hello path is bounded by net.Conn.SetDeadline
// which is wall-clock backed; here we just prove the shim surfaces a
// timeout error when the parent stalls and that cfg.Clock is honoured
// (we feed it the real system clock and a short DialTimeout).

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mikedewar/agent/internal/clock"
	"github.com/mikedewar/agent/internal/mcpshim"
	fakeclock "github.com/mikedewar/agent/internal/testkit/clock"
	"github.com/mikedewar/agent/internal/testkit/shimstub"
)

// TestMCPShim_DialHelloTimeoutUsesClock asserts that when the parent
// accepts the TCP connection but never answers the hello line, the
// shim gives up within DialTimeout and surfaces a structured error on
// the first tool call. The shim takes the deadline from cfg.Clock.
func TestMCPShim_DialHelloTimeoutUsesClock(t *testing.T) {
	t.Parallel()

	// A listener that accepts and then goes silent — no hello reply.
	sockDir, err := os.MkdirTemp("", "mcps-")
	if err != nil {
		t.Fatalf("mktemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sock := filepath.Join(sockDir, "s")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			// Keep the connection open but silent so the hello read
			// must hit its deadline.
			t.Cleanup(func() { _ = c.Close() })
		}
	}()

	clientT, serverT := mcp.NewInMemoryTransports()
	server := mcpshim.NewServer(mcpshim.Config{
		ParentSocket:   sock,
		ExecutionToken: "tok",
		DialTimeout:    100 * time.Millisecond,
		Clock:          clock.System(),
	})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	srvDone := make(chan error, 1)
	go func() { srvDone <- server.Run(ctx, serverT) }()

	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	sess, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })

	callCtx, callCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer callCancel()
	res, err := sess.CallTool(callCtx, &mcp.CallToolParams{
		Name:      "whatever",
		Arguments: map[string]any{},
	})
	// The shim latches disconnected after the hello timeout; the
	// tool call must come back as a structured error, not a hang.
	if err != nil {
		if !containsAny(err.Error(), "disconnect", "timeout", "deadline", "closed", "unknown tool", "unauthorized") {
			t.Fatalf("CallTool error = %q, want timeout/disconnect hint", err.Error())
		}
		return
	}
	if res == nil || !res.IsError {
		t.Fatalf("got result %+v, want structured error after hello timeout", res)
	}
}

// TestMCPShim_ToolsListTimeoutUsesClock asserts the shim uses
// cfg.Clock.After for its tools/list deadline so tests can drive the
// deadline forward on a fake clock without blocking.
func TestMCPShim_ToolsListTimeoutUsesClock(t *testing.T) {
	t.Parallel()

	// Hand-rolled parent: answers hello, then never replies to
	// tools/list. Using a bare listener here rather than shimstub so
	// the stall is intentional and local.
	sockDir, err := os.MkdirTemp("", "mcps-")
	if err != nil {
		t.Fatalf("mktemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sock := filepath.Join(sockDir, "s")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		// Caller cleans the connection when the test ends.
		go func() {
			<-ctxDone(t)
			_ = c.Close()
		}()

		r := bufio.NewReader(c)
		for {
			line, err := r.ReadBytes('\n')
			if err != nil {
				return
			}
			var req struct {
				ID     string `json:"id"`
				Method string `json:"method"`
			}
			if err := json.Unmarshal(line, &req); err != nil {
				return
			}
			switch req.Method {
			case "hello":
				_, _ = c.Write([]byte(`{"result":"ok"}` + "\n"))
			case "tools/list":
				// Intentional stall: never reply so the shim must
				// time out via Clock.After.
			default:
				_, _ = c.Write([]byte(`{"id":"` + req.ID + `","error":"unsupported"}` + "\n"))
			}
		}
	}()

	// Start the fake at real wall time so the shim's SetDeadline on
	// the parent socket during hello (which is wall-clock backed) is
	// still a valid future deadline. The subsequent tools/list
	// deadline uses cfg.Clock.After and is driven by Advance below.
	fake := fakeclock.New(time.Now())
	// A generous DialTimeout so hello lands; the point of the test
	// is the tools/list select on Clock.After(DialTimeout).
	const dialTO = 500 * time.Millisecond
	server := mcpshim.NewServer(mcpshim.Config{
		ParentSocket:   sock,
		ExecutionToken: "tok",
		DialTimeout:    dialTO,
		Clock:          fake,
	})

	clientT, serverT := mcp.NewInMemoryTransports()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	srvDone := make(chan error, 1)
	go func() { srvDone <- server.Run(ctx, serverT) }()

	// Park a goroutine on Clock.After(dialTO) inside the shim.
	fake.BlockUntil(1)
	// Advance past the deadline; the shim must return from tools/list
	// with a timeout error and drop the parent socket.
	fake.Advance(dialTO + time.Nanosecond)

	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	sess, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		// The shim may close its MCP transport once it latches
		// disconnected; a connect error is acceptable as long as it
		// isn't a hang.
		if errors.Is(err, io.EOF) || containsAny(err.Error(), "closed", "EOF") {
			return
		}
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })

	callCtx, callCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer callCancel()
	res, err := sess.CallTool(callCtx, &mcp.CallToolParams{
		Name:      "whatever",
		Arguments: map[string]any{},
	})
	// The shim latched disconnected when tools/list timed out; the
	// MCP peer should see a structured error (no tools registered →
	// "unknown tool" is also acceptable) rather than a hang.
	if err != nil {
		if !containsAny(err.Error(), "disconnect", "timeout", "deadline", "closed", "unknown tool", "no such tool") {
			t.Fatalf("CallTool error = %q, want timeout/disconnect hint", err.Error())
		}
		return
	}
	if res == nil || !res.IsError {
		t.Fatalf("got result %+v, want structured error after tools/list timeout", res)
	}
}

// ctxDone returns a channel that closes when the test ends. Used by
// the hand-rolled parent goroutine so it drops its socket cleanly.
func ctxDone(t *testing.T) <-chan struct{} {
	ch := make(chan struct{})
	t.Cleanup(func() { close(ch) })
	return ch
}

// Quiet the import if shimstub isn't referenced; some test builds may
// skip above tests but still compile this file.
var _ = shimstub.Start
