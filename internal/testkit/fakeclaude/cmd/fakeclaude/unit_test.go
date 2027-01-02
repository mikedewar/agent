package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mikedewar/agent/internal/testkit/fakeclaude/scenario"
)

func TestFirstNonEmpty(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   []string
		want string
	}{
		{[]string{"", "b"}, "b"},
		{[]string{"a"}, "a"},
		{[]string{"", "", ""}, ""},
		{nil, ""},
	}
	for _, tc := range cases {
		if got := firstNonEmpty(tc.in...); got != tc.want {
			t.Errorf("firstNonEmpty(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestEmitOutcome(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		outcome  scenario.Outcome
		wantExit int
		wantSub  string
		wantAny  []string // substrings the event must contain; "" to mean no event emitted
	}{
		{"ok", scenario.Outcome{Kind: "ok"}, 0, "success", []string{`"is_error":false`}},
		{"quota_no_reset", scenario.Outcome{Kind: "quota_exhausted"}, 1, "usage_limit", []string{`"usage limit reached"`}},
		{"quota_with_reset", scenario.Outcome{Kind: "quota_exhausted", ResetAt: 1700}, 1, "usage_limit", []string{`"reset_at":1700`}},
		{"auth_error", scenario.Outcome{Kind: "auth_error"}, 2, "auth_error", []string{`"authentication failed"`}},
		{"transient_error", scenario.Outcome{Kind: "transient_error"}, 1, "transient", []string{`"transient error"`}},
		{"crash_default", scenario.Outcome{Kind: "crash"}, 139, "", nil},
		{"crash_custom", scenario.Outcome{Kind: "crash", CrashCode: 7}, 7, "", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			buf := &bytes.Buffer{}
			w := bufio.NewWriter(buf)
			got := emitOutcome(w, scenario.Scenario{SessionID: "s", Outcome: tc.outcome})
			_ = w.Flush()
			if got != tc.wantExit {
				t.Errorf("exit = %d, want %d", got, tc.wantExit)
			}
			if tc.wantSub != "" && !strings.Contains(buf.String(), tc.wantSub) {
				t.Errorf("output %q missing subtype %q", buf.String(), tc.wantSub)
			}
			for _, s := range tc.wantAny {
				if !strings.Contains(buf.String(), s) {
					t.Errorf("output %q missing %q", buf.String(), s)
				}
			}
			if tc.wantSub == "" && buf.Len() != 0 {
				t.Errorf("expected no event, got %q", buf.String())
			}
		})
	}
}

func TestRandIDProducesHex(t *testing.T) {
	t.Parallel()
	a := randID()
	b := randID()
	if a == b {
		t.Errorf("randID produced identical values %q", a)
	}
	if len(a) != 16 {
		t.Errorf("randID len = %d, want 16", len(a))
	}
}

func TestEmit_WritesJSONLine(t *testing.T) {
	t.Parallel()
	buf := &bytes.Buffer{}
	w := bufio.NewWriter(buf)
	emit(w, map[string]any{"type": "tick"})
	_ = w.Flush()
	if !strings.HasSuffix(buf.String(), "\n") {
		t.Errorf("emit did not append newline: %q", buf.String())
	}
	if !strings.Contains(buf.String(), `"type":"tick"`) {
		t.Errorf("emit missing payload: %q", buf.String())
	}
}

// envMap returns a getenv func backed by a map so tests stay hermetic.
func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

// writeScenario writes a Scenario as JSON to a fresh temp file and returns the path.
func writeScenario(t *testing.T, s scenario.Scenario) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "scenario.json")
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	return path
}

func TestRun_MissingEnv(t *testing.T) {
	t.Parallel()
	var out, errw bytes.Buffer
	code := run(envMap(nil), &out, &errw)
	if code != 2 {
		t.Errorf("exit = %d, want 2", code)
	}
	if !strings.Contains(errw.String(), "FAKECLAUDE_SCENARIO not set") {
		t.Errorf("stderr %q missing diagnostic", errw.String())
	}
}

func TestRun_ReadError(t *testing.T) {
	t.Parallel()
	var out, errw bytes.Buffer
	code := run(envMap(map[string]string{"FAKECLAUDE_SCENARIO": "/nonexistent/path"}), &out, &errw)
	if code != 2 {
		t.Errorf("exit = %d, want 2", code)
	}
	if !strings.Contains(errw.String(), "read scenario") {
		t.Errorf("stderr %q missing diagnostic", errw.String())
	}
}

func TestRun_ParseError(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errw bytes.Buffer
	code := run(envMap(map[string]string{"FAKECLAUDE_SCENARIO": path}), &out, &errw)
	if code != 2 {
		t.Errorf("exit = %d, want 2", code)
	}
	if !strings.Contains(errw.String(), "parse scenario") {
		t.Errorf("stderr %q missing diagnostic", errw.String())
	}
}

func TestRun_ValidateError(t *testing.T) {
	t.Parallel()
	// missing session_id → validate fails
	path := writeScenario(t, scenario.Scenario{Outcome: scenario.Outcome{Kind: "ok"}})
	var out, errw bytes.Buffer
	code := run(envMap(map[string]string{"FAKECLAUDE_SCENARIO": path}), &out, &errw)
	if code != 2 {
		t.Errorf("exit = %d, want 2", code)
	}
	if !strings.Contains(errw.String(), "validate scenario") {
		t.Errorf("stderr %q missing diagnostic", errw.String())
	}
}

func TestRun_OKAssistantText(t *testing.T) {
	t.Parallel()
	path := writeScenario(t, scenario.Scenario{
		SessionID:  "sid-1",
		CLIVersion: "fake-1.0",
		Model:      "claude-fake",
		Events: []scenario.Event{
			{Kind: "assistant_text", Text: "hello there"},
			{Kind: "tool_result"}, // no-op in the fake
			{Kind: "sleep_ms", SleepMs: 1},
		},
		Outcome: scenario.Outcome{Kind: "ok"},
	})
	var out, errw bytes.Buffer
	code := run(envMap(map[string]string{"FAKECLAUDE_SCENARIO": path, "PWD": "/tmp"}), &out, &errw)
	if code != 0 {
		t.Errorf("exit = %d (stderr=%q), want 0", code, errw.String())
	}
	s := out.String()
	for _, want := range []string{
		`"subtype":"init"`,
		`"claude_code_version":"fake-1.0"`,
		`"model":"claude-fake"`,
		`"cwd":"/tmp"`,
		`"text":"hello there"`,
		`"subtype":"success"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("stdout missing %q: %s", want, s)
		}
	}
}

func TestRun_QuotaOutcome(t *testing.T) {
	t.Parallel()
	path := writeScenario(t, scenario.Scenario{
		SessionID: "sid-q",
		Outcome:   scenario.Outcome{Kind: "quota_exhausted", ResetAt: 1800},
	})
	var out, errw bytes.Buffer
	code := run(envMap(map[string]string{"FAKECLAUDE_SCENARIO": path}), &out, &errw)
	if code != 1 {
		t.Errorf("exit = %d, want 1", code)
	}
	if !strings.Contains(out.String(), `"reset_at":1800`) {
		t.Errorf("stdout missing reset_at: %s", out.String())
	}
}

// TestRun_ToolUse_NoSocket exercises the callShim path without a running shim
// (FAKECLAUDE_MCP_SOCKET unset) — callShim should return an error payload and
// the fake should still finish cleanly with the configured outcome.
func TestRun_ToolUse_NoSocket(t *testing.T) {
	t.Parallel()
	path := writeScenario(t, scenario.Scenario{
		SessionID: "sid-tool",
		Events: []scenario.Event{
			{Kind: "tool_use", ToolName: "do_thing", ToolInput: map[string]any{"a": 1}},
		},
		Outcome: scenario.Outcome{Kind: "ok"},
	})
	var out, errw bytes.Buffer
	code := run(envMap(map[string]string{"FAKECLAUDE_SCENARIO": path}), &out, &errw)
	if code != 0 {
		t.Errorf("exit = %d (stderr=%q), want 0", code, errw.String())
	}
	if !strings.Contains(out.String(), `"is_error":true`) {
		t.Errorf("stdout missing tool_result error: %s", out.String())
	}
	if !strings.Contains(out.String(), "FAKECLAUDE_MCP_SOCKET not set") {
		t.Errorf("stdout missing socket-missing diagnostic: %s", out.String())
	}
}

// TestRun_ToolUse_ShimRoundtrip spins up a tiny unix-socket "shim" that
// answers one tools/call request and asserts the fake emits a tool_result
// whose content matches.
func TestRun_ToolUse_ShimRoundtrip(t *testing.T) {
	t.Parallel()
	dir, err := os.MkdirTemp("", "fcshim-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s")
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
		defer c.Close()
		dec := json.NewDecoder(bufio.NewReader(c))
		var req struct {
			ID     string         `json:"id"`
			Method string         `json:"method"`
			Name   string         `json:"name"`
			Input  map[string]any `json:"input"`
		}
		if err := dec.Decode(&req); err != nil {
			return
		}
		resp := map[string]any{"id": req.ID, "result": map[string]any{"echo": req.Name}}
		_ = json.NewEncoder(c).Encode(resp)
	}()

	path := writeScenario(t, scenario.Scenario{
		SessionID: "sid-rt",
		Events: []scenario.Event{
			{Kind: "tool_use", ToolName: "echo_tool", ToolInput: map[string]any{"x": 1}},
		},
		Outcome: scenario.Outcome{Kind: "ok"},
	})
	var out, errw bytes.Buffer
	code := run(envMap(map[string]string{
		"FAKECLAUDE_SCENARIO":   path,
		"FAKECLAUDE_MCP_SOCKET": sock,
	}), &out, &errw)
	if code != 0 {
		t.Errorf("exit = %d (stderr=%q), want 0", code, errw.String())
	}
	if !strings.Contains(out.String(), `"echo":"echo_tool"`) {
		t.Errorf("stdout missing echoed tool result: %s", out.String())
	}
	if !strings.Contains(out.String(), `"is_error":false`) {
		t.Errorf("stdout missing successful tool_result flag: %s", out.String())
	}
}

// TestCallShim_DialError covers the dial-failure branch when the socket path
// exists as a file (so os.Stat passes) but isn't a listener.
func TestCallShim_DialError(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "not-a-socket")
	if err := os.WriteFile(path, []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	getenv := envMap(map[string]string{"FAKECLAUDE_MCP_SOCKET": path})
	result, isErr := callShim(getenv, "id", "name", map[string]any{})
	if !isErr {
		t.Error("expected error flag true")
	}
	m, ok := result.(map[string]any)
	if !ok || !strings.Contains(m["error"].(string), "dial shim") {
		t.Errorf("result = %v, want dial-shim error", result)
	}
}

// TestCallShim_ServerError covers the branch where the shim answers with
// an {"error":"..."} payload.
func TestCallShim_ServerError(t *testing.T) {
	t.Parallel()
	dir, err := os.MkdirTemp("", "fcerr-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		var req map[string]any
		_ = json.NewDecoder(c).Decode(&req)
		_ = json.NewEncoder(c).Encode(map[string]any{"id": req["id"], "error": "nope"})
	}()
	getenv := envMap(map[string]string{"FAKECLAUDE_MCP_SOCKET": sock})
	result, isErr := callShim(getenv, "id", "name", nil)
	if !isErr {
		t.Error("expected error flag true")
	}
	m, _ := result.(map[string]any)
	if m["error"] != "nope" {
		t.Errorf("error = %v, want nope", m["error"])
	}
}
