package claudecode

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestFixtures_Decode_SayHi walks the simplest recorded transcript
// (plain assistant text, no tool use) and asserts that every event
// decodes into a typed value with the expected shape.
//
// Written first, intentionally failing until streamjson.go lands.
func TestFixtures_Decode_SayHi(t *testing.T) {
	t.Parallel()
	evs := loadFixture(t, "2.1.220", "say-hi")

	if len(evs) != 4 {
		t.Fatalf("want 4 events in say-hi fixture, got %d", len(evs))
	}

	init, ok := evs[0].(*SystemInit)
	if !ok {
		t.Fatalf("event[0]: want *SystemInit, got %T", evs[0])
	}
	if init.CLIVersion != "2.1.220" {
		t.Errorf("init.CLIVersion = %q, want 2.1.220", init.CLIVersion)
	}
	if len(init.Tools) != 0 {
		t.Errorf("init.Tools = %v, want empty (--tools \"\" was passed)", init.Tools)
	}

	rl, ok := evs[1].(*RateLimit)
	if !ok {
		t.Fatalf("event[1]: want *RateLimit, got %T", evs[1])
	}
	if rl.Status != "allowed" {
		t.Errorf("rate_limit.Status = %q, want allowed", rl.Status)
	}
	if rl.ResetsAt.IsZero() {
		t.Errorf("rate_limit.ResetsAt is zero")
	}

	a, ok := evs[2].(*AssistantMessage)
	if !ok {
		t.Fatalf("event[2]: want *AssistantMessage, got %T", evs[2])
	}
	if len(a.Content) != 1 {
		t.Fatalf("assistant.Content len = %d, want 1", len(a.Content))
	}
	if a.Content[0].Type != "text" {
		t.Errorf("assistant.Content[0].Type = %q, want text", a.Content[0].Type)
	}
	if a.Content[0].Text != "hi" {
		t.Errorf("assistant.Content[0].Text = %q, want hi", a.Content[0].Text)
	}

	r, ok := evs[3].(*Result)
	if !ok {
		t.Fatalf("event[3]: want *Result, got %T", evs[3])
	}
	if r.IsError {
		t.Errorf("result.IsError = true, want false")
	}
	if r.Subtype != "success" {
		t.Errorf("result.Subtype = %q, want success", r.Subtype)
	}
}

// TestFixtures_Decode_MCPToolCall covers the full round trip:
// assistant emits a tool_use for an MCP tool, the shim replies with a
// tool_result, and the assistant then emits text.
func TestFixtures_Decode_MCPToolCall(t *testing.T) {
	t.Parallel()
	evs := loadFixture(t, "2.1.220", "mcp-tool-call")

	var sawToolUse, sawToolResult bool
	for _, ev := range evs {
		switch v := ev.(type) {
		case *AssistantMessage:
			for _, c := range v.Content {
				if c.Type == "tool_use" && c.Name == "mcp__harness__echo" {
					sawToolUse = true
					if _, ok := c.Input["text"]; !ok {
						t.Errorf("tool_use input missing 'text': %v", c.Input)
					}
				}
			}
		case *UserMessage:
			for _, c := range v.Content {
				if c.Type == "tool_result" && c.ToolUseID != "" {
					sawToolResult = true
				}
			}
		}
	}
	if !sawToolUse {
		t.Errorf("no mcp__harness__echo tool_use event in fixture")
	}
	if !sawToolResult {
		t.Errorf("no tool_result event in fixture")
	}
}

// TestFixtures_QuotaErrorShapeParses is the L0 named test from issue #3's
// test list. The quota-exhausted fixture is captured (or hand-recorded
// from the documented rate_limit_event shape when a real quota error
// can't be triggered on demand) and must parse into {quota_exhausted,
// reset_at=<observed>}.
func TestFixtures_QuotaErrorShapeParses(t *testing.T) {
	t.Parallel()
	evs := loadFixture(t, "2.1.220", "quota-exhausted")

	class := ClassifyRun(evs)
	if class.Kind != ClassQuotaExhausted {
		t.Fatalf("Classify.Kind = %v, want quota_exhausted", class.Kind)
	}
	if class.ResetAt.IsZero() {
		t.Fatalf("Classify.ResetAt is zero; want observed reset time")
	}
	// 1700000000 is the fixture's resetsAt (Nov 2023 UTC); classifier
	// must parse it as Unix seconds.
	want := time.Unix(1700000000, 0).UTC()
	if !class.ResetAt.Equal(want) {
		t.Errorf("Classify.ResetAt = %s, want %s", class.ResetAt, want)
	}
}

// TestFixtures_Decode_StructuredOutput asserts that structured-output
// mode is observed as a synthetic StructuredOutput tool_use whose
// input field holds the validated JSON object — NOT as a direct
// assistant text event. This shape pins the router design.
func TestFixtures_Decode_StructuredOutput(t *testing.T) {
	t.Parallel()
	evs := loadFixture(t, "2.1.220", "structured-output")

	var payload map[string]any
	for _, ev := range evs {
		a, ok := ev.(*AssistantMessage)
		if !ok {
			continue
		}
		for _, c := range a.Content {
			if c.Type == "tool_use" && c.Name == "StructuredOutput" {
				payload = c.Input
			}
		}
	}
	if payload == nil {
		t.Fatalf("no StructuredOutput tool_use in fixture")
	}
	if _, ok := payload["color"]; !ok {
		t.Errorf("StructuredOutput payload missing 'color': %v", payload)
	}
}

// TestFixtures_Decode_NativeToolBlocked pins the actual CLI behaviour: a
// --disallowedTools match does NOT stop the model emitting the tool_use;
// it stops the tool from executing. The CLI returns a synthetic
// tool_result with a <tool_use_error> body and is_error=true, and the
// turn continues. The runtime adapter's "native tools unreachable"
// check must be based on (a) init.tools and (b) this interception
// pattern — not on the absence of a tool_use event.
func TestFixtures_Decode_NativeToolBlocked(t *testing.T) {
	t.Parallel()
	evs := loadFixture(t, "2.1.220", "native-tool-blocked")

	bannedAttempts := map[string]string{} // tool_use_id → name
	for _, ev := range evs {
		a, ok := ev.(*AssistantMessage)
		if !ok {
			continue
		}
		for _, c := range a.Content {
			if c.Type != "tool_use" {
				continue
			}
			for _, banned := range []string{"Bash", "Edit", "Read", "Write"} {
				if c.Name == banned {
					bannedAttempts[c.ID] = c.Name
				}
			}
		}
	}
	if len(bannedAttempts) == 0 {
		t.Fatalf("fixture has no banned tool_use attempts — nothing to verify interception on")
	}
	for _, ev := range evs {
		u, ok := ev.(*UserMessage)
		if !ok {
			continue
		}
		for _, c := range u.Content {
			if c.Type != "tool_result" {
				continue
			}
			if _, banned := bannedAttempts[c.ToolUseID]; !banned {
				continue
			}
			if !bytesContainsAll(c.Content, "<tool_use_error>", "not enabled in this context") {
				t.Errorf("tool_result for banned tool_use %s lacks the interception marker: %s", c.ToolUseID, c.Content)
			}
			delete(bannedAttempts, c.ToolUseID)
		}
	}
	for id, name := range bannedAttempts {
		t.Errorf("banned tool_use %q (id=%s) was NOT intercepted by a tool_result", name, id)
	}
}

func bytesContainsAll(b []byte, subs ...string) bool {
	s := string(b)
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}

// loadFixture decodes testdata/<cliVersion>/<name>.jsonl into typed events.
func loadFixture(t *testing.T, cliVersion, name string) []Event {
	t.Helper()
	path := filepath.Join("testdata", cliVersion, name+".jsonl")
	evs, err := DecodeFile(path)
	if err != nil {
		t.Fatalf("DecodeFile(%s): %v", path, err)
	}
	return evs
}
