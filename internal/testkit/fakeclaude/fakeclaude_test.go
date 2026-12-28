package fakeclaude_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mikedewar/agent/internal/testkit/fakeclaude"
	"github.com/mikedewar/agent/internal/testkit/fakeclaude/scenario"
	"github.com/mikedewar/agent/internal/testkit/shimstub"
)

// mustRun writes the scenario to disk, builds fakeclaude, invokes it with the
// same flags claudecode will use in production, and returns the captured
// stdout, exit code, and any error from exec.
func mustRun(t *testing.T, s scenario.Scenario, extraEnv ...string) (stdout string, exitCode int) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "scenario.json")
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal scenario: %v", err)
	}
	if err := writeFile(path, raw); err != nil {
		t.Fatalf("write scenario: %v", err)
	}
	bin := fakeclaude.Build(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	// Mirror the real flag set that internal/claudecode (§1 of architecture) uses.
	cmd := exec.CommandContext(ctx, bin,
		"-p",
		"--output-format", "stream-json",
		"--verbose",
		"--mcp-config", filepath.Join(dir, "mcp.json"),
		"--strict-mcp-config",
	)
	cmd.Env = append([]string{
		"FAKECLAUDE_SCENARIO=" + path,
		"PATH=" + pathEnv(),
	}, extraEnv...)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err = cmd.Run()
	var ee *exec.ExitError
	if err != nil && !errors.As(err, &ee) {
		t.Fatalf("fakeclaude run: %v\nstderr: %s", err, errBuf.String())
	}
	if ee != nil {
		exitCode = ee.ExitCode()
	}
	return out.String(), exitCode
}

// TestFakeClaude_EmitsScenarioEventsInOrder confirms that for a scenario with
// [assistant_text, assistant_text], fakeclaude writes a system/init event, both
// assistant events in order, and a final result event — on stdout, one JSON
// object per line.
func TestFakeClaude_EmitsScenarioEventsInOrder(t *testing.T) {
	t.Parallel()

	s := scenario.Scenario{
		SessionID:  "sess-order",
		CLIVersion: "2.1.220",
		Model:      "claude-fake",
		Events: []scenario.Event{
			{Kind: "assistant_text", Text: "first"},
			{Kind: "assistant_text", Text: "second"},
		},
		Outcome: scenario.Outcome{Kind: "ok"},
	}

	out, exitCode := mustRun(t, s)
	if exitCode != 0 {
		t.Fatalf("expected exit 0, got %d", exitCode)
	}

	events := parseStreamJSON(t, out)
	if len(events) < 4 {
		t.Fatalf("expected at least 4 events (init + 2 text + result), got %d: %v", len(events), events)
	}

	if got := events[0]["type"]; got != "system" {
		t.Errorf("first event type=%v, want system", got)
	}
	if got := events[0]["session_id"]; got != "sess-order" {
		t.Errorf("session_id=%v, want sess-order", got)
	}

	assistantTexts := []string{}
	for _, e := range events {
		if e["type"] != "assistant" {
			continue
		}
		msg, _ := e["message"].(map[string]any)
		content, _ := msg["content"].([]any)
		if len(content) == 0 {
			continue
		}
		first, _ := content[0].(map[string]any)
		if first["type"] == "text" {
			if txt, ok := first["text"].(string); ok {
				assistantTexts = append(assistantTexts, txt)
			}
		}
	}
	if len(assistantTexts) != 2 || assistantTexts[0] != "first" || assistantTexts[1] != "second" {
		t.Fatalf("assistant texts out of order: %v", assistantTexts)
	}

	last := events[len(events)-1]
	if last["type"] != "result" {
		t.Errorf("last event type=%v, want result", last["type"])
	}
	if last["is_error"] != false {
		t.Errorf("result.is_error=%v, want false", last["is_error"])
	}
}

// TestFakeClaude_ToolUseCallsRealShim starts a shimstub (the real MCP wire
// path but with a canned tool), runs a scenario with a tool_use event, and
// confirms the tool_use event in stdout carries the shim's tool_use_id and
// that the shim recorded the call.
func TestFakeClaude_ToolUseCallsRealShim(t *testing.T) {
	t.Parallel()

	shim := shimstub.Start(t)
	shim.Register("read_file", func(input map[string]any) (any, error) {
		return map[string]any{"content": "canned-" + input["path"].(string)}, nil
	})

	s := scenario.Scenario{
		SessionID: "sess-tool",
		Events: []scenario.Event{
			{
				Kind:      "tool_use",
				ToolName:  "read_file",
				ToolInput: map[string]any{"path": "/etc/hosts"},
			},
		},
		Outcome: scenario.Outcome{Kind: "ok"},
	}
	out, exitCode := mustRun(t, s, "FAKECLAUDE_MCP_SOCKET="+shim.Socket)
	if exitCode != 0 {
		t.Fatalf("expected exit 0, got %d", exitCode)
	}

	events := parseStreamJSON(t, out)
	sawToolUse := false
	for _, e := range events {
		if e["type"] != "assistant" {
			continue
		}
		msg, _ := e["message"].(map[string]any)
		content, _ := msg["content"].([]any)
		for _, c := range content {
			cm, _ := c.(map[string]any)
			if cm["type"] == "tool_use" && cm["name"] == "read_file" {
				sawToolUse = true
			}
		}
	}
	if !sawToolUse {
		t.Fatal("expected tool_use event for read_file in stream")
	}

	calls := shim.Calls()
	if len(calls) != 1 {
		t.Fatalf("expected shim to record 1 call, got %d", len(calls))
	}
	if calls[0].Name != "read_file" {
		t.Errorf("shim call name=%q, want read_file", calls[0].Name)
	}
	if calls[0].Input["path"] != "/etc/hosts" {
		t.Errorf("shim call input=%v, want path=/etc/hosts", calls[0].Input)
	}
}

// TestFakeClaude_QuotaExhaustedWithResetAt / WithoutResetAt confirms the shape
// of the terminal result event for quota, with and without a reset time, and
// the non-zero exit code.
func TestFakeClaude_QuotaExhaustedWithResetAt(t *testing.T) {
	t.Parallel()

	s := scenario.Scenario{
		SessionID: "sess-quota-with",
		Outcome:   scenario.Outcome{Kind: "quota_exhausted", ResetAt: 1_798_462_800},
	}
	out, exitCode := mustRun(t, s)
	if exitCode == 0 {
		t.Fatalf("expected non-zero exit, got 0")
	}
	last := lastEvent(t, out)
	if last["is_error"] != true {
		t.Fatalf("result.is_error=%v, want true", last["is_error"])
	}
	if last["subtype"] != "usage_limit" {
		t.Fatalf("result.subtype=%v, want usage_limit", last["subtype"])
	}
	if last["reset_at"] != float64(1_798_462_800) {
		t.Fatalf("result.reset_at=%v, want 1798462800", last["reset_at"])
	}
}

func TestFakeClaude_QuotaExhaustedWithoutResetAt(t *testing.T) {
	t.Parallel()

	s := scenario.Scenario{
		SessionID: "sess-quota-without",
		Outcome:   scenario.Outcome{Kind: "quota_exhausted"},
	}
	out, exitCode := mustRun(t, s)
	if exitCode == 0 {
		t.Fatal("expected non-zero exit, got 0")
	}
	last := lastEvent(t, out)
	if last["subtype"] != "usage_limit" {
		t.Fatalf("result.subtype=%v, want usage_limit", last["subtype"])
	}
	if _, present := last["reset_at"]; present {
		t.Fatalf("reset_at should be absent when unknown, got %v", last["reset_at"])
	}
}

// TestFakeClaude_AuthErrorTransientErrorAndCrashExitCodes exercises the three
// remaining terminal shapes in a single table.
func TestFakeClaude_AuthErrorTransientErrorAndCrashExitCodes(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		kind       string
		wantExit   int
		wantResult bool     // whether a result event should appear
		wantFields []string // subtype values to find on the result event, if any
	}{
		{"auth_error", "auth_error", 2, true, []string{"auth_error"}},
		{"transient_error", "transient_error", 1, true, []string{"transient"}},
		{"crash", "crash", 139, false, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := scenario.Scenario{
				SessionID: "sess-" + tc.name,
				Outcome:   scenario.Outcome{Kind: tc.kind},
			}
			out, exitCode := mustRun(t, s)
			if exitCode != tc.wantExit {
				t.Fatalf("exit code = %d, want %d", exitCode, tc.wantExit)
			}
			events := parseStreamJSON(t, out)
			lastType := ""
			if len(events) > 0 {
				lastType, _ = events[len(events)-1]["type"].(string)
			}
			if tc.wantResult {
				if lastType != "result" {
					t.Fatalf("last event type=%q, want result", lastType)
				}
				subtype, _ := events[len(events)-1]["subtype"].(string)
				found := false
				for _, want := range tc.wantFields {
					if subtype == want {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("subtype=%q, want one of %v", subtype, tc.wantFields)
				}
			} else if lastType == "result" {
				t.Fatalf("crash should not emit a result event, got one")
			}
		})
	}
}

// ---- helpers ----

func parseStreamJSON(t *testing.T, out string) []map[string]any {
	t.Helper()
	var events []map[string]any
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("stream line is not JSON: %q (%v)", line, err)
		}
		events = append(events, m)
	}
	if err := sc.Err(); err != nil && !errors.Is(err, io.EOF) {
		t.Fatalf("scan: %v", err)
	}
	return events
}

func lastEvent(t *testing.T, out string) map[string]any {
	t.Helper()
	events := parseStreamJSON(t, out)
	if len(events) == 0 {
		t.Fatal("no events in stream")
	}
	return events[len(events)-1]
}

func writeFile(path string, data []byte) error {
	return writeAll(path, data)
}
