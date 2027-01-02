// Command fakeclaude is a stand-in for the Claude Code CLI used by tests.
// It replays a scripted scenario file into stdout as line-delimited stream-json
// events. When the scenario contains a tool_use event, it round-trips the call
// via a unix socket (FAKECLAUDE_MCP_SOCKET) so the real MCP shim path is
// exercised end-to-end.
package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"time"

	"github.com/mikedewar/agent/internal/clock"
	"github.com/mikedewar/agent/internal/testkit/fakeclaude/scenario"
)

func randID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func main() {
	os.Exit(run(os.Getenv, os.Stdout, os.Stderr))
}

// run is the testable core of main. Returns the intended exit code so the
// caller can wrap it in os.Exit (or drive it from a unit test).
// A return of -1 means a mid-stream crash has already called os.Exit itself.
func run(getenv func(string) string, stdout, stderr io.Writer) int {
	scenarioPath := getenv("FAKECLAUDE_SCENARIO")
	if scenarioPath == "" {
		fmt.Fprintln(stderr, "fakeclaude: FAKECLAUDE_SCENARIO not set")
		return 2
	}
	raw, err := os.ReadFile(scenarioPath)
	if err != nil {
		fmt.Fprintf(stderr, "fakeclaude: read scenario: %v\n", err)
		return 2
	}
	var s scenario.Scenario
	if err := json.Unmarshal(raw, &s); err != nil {
		fmt.Fprintf(stderr, "fakeclaude: parse scenario: %v\n", err)
		return 2
	}
	if err := s.Validate(); err != nil {
		fmt.Fprintf(stderr, "fakeclaude: validate scenario: %v\n", err)
		return 2
	}

	out := bufio.NewWriter(stdout)
	defer out.Flush()

	initEvent := map[string]any{
		"type":                "system",
		"subtype":             "init",
		"session_id":          s.SessionID,
		"model":               firstNonEmpty(s.Model, "claude-fake"),
		"cwd":                 getenv("PWD"),
		"claude_code_version": firstNonEmpty(s.CLIVersion, "fake"),
	}
	if len(s.InitTools) > 0 {
		tools := make([]any, 0, len(s.InitTools))
		for _, t := range s.InitTools {
			tools = append(tools, t)
		}
		initEvent["tools"] = tools
	}
	if !s.NoInit {
		emit(out, initEvent)
	}

	for _, e := range s.Events {
		switch e.Kind {
		case "assistant_text":
			emit(out, map[string]any{
				"type":       "assistant",
				"session_id": s.SessionID,
				"message": map[string]any{
					"id":   "msg_" + randID(),
					"type": "message",
					"role": "assistant",
					"content": []any{map[string]any{
						"type": "text",
						"text": e.Text,
					}},
				},
			})
		case "tool_use":
			toolUseID := "toolu_" + randID()
			emit(out, map[string]any{
				"type":       "assistant",
				"session_id": s.SessionID,
				"message": map[string]any{
					"id":   "msg_" + randID(),
					"type": "message",
					"role": "assistant",
					"content": []any{map[string]any{
						"type":  "tool_use",
						"id":    toolUseID,
						"name":  e.ToolName,
						"input": e.ToolInput,
					}},
				},
			})
			result, isError := callShim(getenv, toolUseID, e.ToolName, e.ToolInput)
			emit(out, map[string]any{
				"type":       "user",
				"session_id": s.SessionID,
				"message": map[string]any{
					"role": "user",
					"content": []any{map[string]any{
						"type":        "tool_result",
						"tool_use_id": toolUseID,
						"is_error":    isError,
						"content":     result,
					}},
				},
			})
		case "tool_result":
			// Allowed in scenarios for completeness but a no-op from the
			// fake's perspective — real tool_result events come from
			// callShim above.
		case "sleep_ms":
			// fakeclaude is a child binary and must sleep for real
			// between scripted events; the clock interface still
			// lets it do that and keeps clocklint satisfied.
			clock.System().Sleep(time.Duration(e.SleepMs) * time.Millisecond)
		case "crash":
			code := e.CrashCode
			if code == 0 {
				code = 139
			}
			out.Flush()
			os.Exit(code)
		}
	}

	return emitOutcome(out, s)
}

// emitOutcome writes the terminal result event (or none, for a crash) and
// returns the exit code.
func emitOutcome(out *bufio.Writer, s scenario.Scenario) int {
	switch s.Outcome.Kind {
	case "ok":
		emit(out, map[string]any{
			"type":       "result",
			"subtype":    "success",
			"session_id": s.SessionID,
			"is_error":   false,
		})
		return 0
	case "quota_exhausted":
		ev := map[string]any{
			"type":       "result",
			"subtype":    "usage_limit",
			"session_id": s.SessionID,
			"is_error":   true,
			"result":     "usage limit reached",
		}
		if s.Outcome.ResetAt != 0 {
			ev["reset_at"] = s.Outcome.ResetAt
		}
		emit(out, ev)
		return 1
	case "auth_error":
		emit(out, map[string]any{
			"type":       "result",
			"subtype":    "auth_error",
			"session_id": s.SessionID,
			"is_error":   true,
			"result":     "authentication failed",
		})
		return 2
	case "transient_error":
		emit(out, map[string]any{
			"type":       "result",
			"subtype":    "transient",
			"session_id": s.SessionID,
			"is_error":   true,
			"result":     "transient error",
		})
		return 1
	case "crash":
		code := s.Outcome.CrashCode
		if code == 0 {
			code = 139
		}
		return code
	default:
		fatal("unknown outcome.kind %q", s.Outcome.Kind)
		return 1 // unreachable
	}
}

// callShim dials FAKECLAUDE_MCP_SOCKET, calls the named tool and returns the
// raw result (or the error message) plus a flag for the tool_result event.
func callShim(getenv func(string) string, id, name string, input map[string]any) (any, bool) {
	sock := getenv("FAKECLAUDE_MCP_SOCKET")
	if sock == "" {
		return map[string]any{"error": "FAKECLAUDE_MCP_SOCKET not set"}, true
	}
	c, err := net.Dial("unix", sock)
	if err != nil {
		return map[string]any{"error": "dial shim: " + err.Error()}, true
	}
	defer c.Close()

	req := map[string]any{"id": id, "method": "tools/call", "name": name, "input": input}
	if err := json.NewEncoder(c).Encode(req); err != nil {
		return map[string]any{"error": "encode: " + err.Error()}, true
	}

	var resp struct {
		ID     string `json:"id"`
		Result any    `json:"result"`
		Error  string `json:"error"`
	}
	if err := json.NewDecoder(bufio.NewReader(c)).Decode(&resp); err != nil {
		return map[string]any{"error": "decode: " + err.Error()}, true
	}
	if resp.Error != "" {
		return map[string]any{"error": resp.Error}, true
	}
	return resp.Result, false
}

func emit(w *bufio.Writer, v map[string]any) {
	buf, err := json.Marshal(v)
	if err != nil {
		fatal("marshal event: %v", err)
	}
	if _, err := w.Write(buf); err != nil {
		fatal("write event: %v", err)
	}
	if err := w.WriteByte('\n'); err != nil {
		fatal("write event: %v", err)
	}
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "fakeclaude: "+format+"\n", args...)
	os.Exit(2)
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}
