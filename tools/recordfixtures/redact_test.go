// Tests for the fixture-redactor.
//
// Issue #57: the recorder drives the real CLI, then passes each
// stream-json line through Redact so committed fixtures are
// deterministic and carry no secrets. The redaction contract is
// documented in internal/claudecode/VERSIONS.md ("Fixture redaction").

package recordfixtures

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestRecorder_RedactsSecrets(t *testing.T) {
	// A realistic, if small, stream-json transcript with values that a
	// live run would have populated. Every value we expect to be redacted
	// is here.
	raw := strings.Join([]string{
		`{"type":"system","subtype":"init","session_id":"ssn_live_abcd","uuid":"4f3a-live","claude_code_version":"2.1.220","cwd":"/home/mikedewar/.openclaw/workspace","model":"claude-sonnet-5","tools":[],"mcp_servers":[],"slash_commands":["/foo","/bar"],"agents":["Explore"],"skills":["a","b"],"plugins":["p"],"memory_paths":{"auto":"/home/mikedewar/.claude/memory"}}`,
		`{"type":"rate_limit_event","session_id":"ssn_live_abcd","uuid":"rl-live","rate_limit_info":{"status":"allowed","resetsAt":1735566000,"rateLimitType":"five_hour","overageStatus":"rejected","overageDisabledReason":"out_of_credits","isUsingOverage":false}}`,
		`{"type":"assistant","session_id":"ssn_live_abcd","uuid":"am-live","timestamp":"2026-12-30T11:52:20.123Z","request_id":"req_live_xyz","message":{"id":"msg_live_01","type":"message","role":"assistant","content":[{"type":"text","text":"hi"}],"usage":{"input_tokens":2,"output_tokens":4},"modelUsage":{"claude-sonnet-5":{"inputTokens":2}}}}`,
		`{"type":"user","session_id":"ssn_live_abcd","uuid":"um-live","timestamp":"2026-12-30T11:52:21.000Z","message":{"content":[{"type":"tool_use","id":"toolu_live_99","name":"echo","input":{"text":"hi"}}]}}`,
		`{"type":"result","subtype":"success","is_error":false,"session_id":"ssn_live_abcd","num_turns":1,"duration_api_ms":1234,"total_cost_usd":0.0123}`,
	}, "\n")

	out, err := RedactStream([]byte(raw))
	if err != nil {
		t.Fatalf("RedactStream: %v", err)
	}

	// The redacted stream MUST decode as JSON line-by-line.
	for i, line := range bytes.Split(bytes.TrimRight(out, "\n"), []byte("\n")) {
		var v any
		if err := json.Unmarshal(line, &v); err != nil {
			t.Fatalf("line %d does not round-trip as JSON: %v\n%s", i, err, string(line))
		}
	}

	s := string(out)

	// Every live value must be gone, every placeholder must be present.
	mustNotContain := []string{
		"ssn_live_abcd", "4f3a-live", "rl-live", "am-live", "um-live",
		"req_live_xyz", "msg_live_01", "toolu_live_99",
		"/home/mikedewar", "1735566000",
		"2026-12-30T11:52:20.123Z", "2026-12-30T11:52:21.000Z",
		`"duration_api_ms":1234`, `"total_cost_usd":0.0123`,
	}
	for _, needle := range mustNotContain {
		if strings.Contains(s, needle) {
			t.Errorf("redacted output still contains %q\n--- output ---\n%s", needle, s)
		}
	}
	mustContain := []string{
		`"session_id":"ssn_FIXED"`,
		`"uuid":"uuid_FIXED"`,
		`"request_id":"req_FIXED"`,
		`"resetsAt":1700000000`,
		`"timestamp":"2026-01-01T00:00:00.000Z"`,
		`"cwd":"/fixture/cwd"`,
		`"duration_api_ms":0`,
		`"total_cost_usd":0`,
	}
	for _, needle := range mustContain {
		if !strings.Contains(s, needle) {
			t.Errorf("redacted output missing %q\n--- output ---\n%s", needle, s)
		}
	}

	// msg_* and toolu_* ids must be normalised to a fixed suffix.
	if !strings.Contains(s, `"id":"msg_FIXED"`) {
		t.Errorf(`msg_* id not normalised to "msg_FIXED":\n%s`, s)
	}
	if !strings.Contains(s, `"id":"toolu_FIXED"`) {
		t.Errorf(`toolu_* id not normalised to "toolu_FIXED":\n%s`, s)
	}

	// Environmental lists must be zeroed out (host-specific noise).
	for _, zeroField := range []string{`"slash_commands":[]`, `"agents":[]`, `"skills":[]`, `"plugins":[]`} {
		if !strings.Contains(s, zeroField) {
			t.Errorf("expected %q in redacted output (host-env lists must be empty)\n%s", zeroField, s)
		}
	}
	if !strings.Contains(s, `"modelUsage":{}`) {
		t.Errorf(`"modelUsage" must be redacted to {}:\n%s`, s)
	}
}

// Non-string / non-numeric field values must pass through untouched;
// the redactor keys off the FIELD NAME only, so if the CLI changes a
// scalar to an object we want the drift detector to see the change,
// not a redactor crash.
func TestRedact_WrongTypeFallthrough(t *testing.T) {
	// session_id as a number (not a string) must NOT be rewritten to
	// FixedSessionID — the shape has changed and the canary should spot it.
	in := []byte(`{"session_id":42,"timestamp":null,"cwd":123,"resetsAt":"not a number"}` + "\n")
	out, err := RedactStream(in)
	if err != nil {
		t.Fatalf("RedactStream: %v", err)
	}
	s := string(out)
	for _, want := range []string{`"session_id":42`, `"timestamp":null`, `"cwd":123`, `"resetsAt":"not a number"`} {
		if !strings.Contains(s, want) {
			t.Errorf("wrong-type value changed by redactor: want %q in %s", want, s)
		}
	}
}

// memory_paths is a map — zero it to the canonical fixture shape so
// paths like /home/mikedewar/.claude/memory never leak into test data.
func TestRedact_MemoryPathsZeroed(t *testing.T) {
	in := []byte(`{"memory_paths":{"auto":"/home/mikedewar/.claude/memory","project":"/tmp"}}` + "\n")
	out, err := RedactStream(in)
	if err != nil {
		t.Fatalf("RedactStream: %v", err)
	}
	s := string(out)
	if !strings.Contains(s, `"memory_paths":{"auto":"/fixture/memory/"}`) {
		t.Errorf("memory_paths not zeroed: %s", s)
	}
	if strings.Contains(s, "/home/mikedewar") {
		t.Errorf("host path leaked: %s", s)
	}
}

// resetsAt arrives as json.Number if the caller used a Decoder with
// UseNumber. We don't use one, but a future refactor might; the
// json.Number branch must still redact.
func TestRedact_ResetsAtJSONNumber(t *testing.T) {
	// Feed redactValue a map with a json.Number directly, so we bypass
	// Unmarshal's default float64. This is the branch the main unit
	// test can't easily hit through RedactStream.
	val := map[string]any{
		"resetsAt": json.Number("1735566000"),
	}
	out := redactField("resetsAt", val["resetsAt"])
	if out != FixedResetsAt {
		t.Errorf("json.Number not redacted: got %v (%T), want %d", out, out, FixedResetsAt)
	}
}

// IDs that do NOT match msg_* or toolu_* prefixes must be preserved —
// e.g. "mcp_1" from an MCP tool handshake.
func TestRedact_IDPreservesNonMatchingPrefix(t *testing.T) {
	in := []byte(`{"id":"other_id_123"}` + "\n")
	out, err := RedactStream(in)
	if err != nil {
		t.Fatalf("RedactStream: %v", err)
	}
	if !strings.Contains(string(out), `"id":"other_id_123"`) {
		t.Errorf("non-matching id prefix was wrongly redacted: %s", out)
	}
}

// Redaction is idempotent: redacting an already-redacted fixture
// returns a byte-identical result. The weekly canary relies on this
// so a drift diff only fires on CLI-shape changes, not on redactor
// behaviour drift.
func TestRecorder_RedactIsIdempotent(t *testing.T) {
	in := []byte(`{"type":"system","subtype":"init","session_id":"ssn_FIXED","uuid":"uuid_FIXED","cwd":"/fixture/cwd","model":"claude-sonnet-5","tools":[],"mcp_servers":[],"slash_commands":[],"agents":[],"skills":[],"plugins":[]}` + "\n")
	first, err := RedactStream(in)
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	second, err := RedactStream(first)
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if !bytes.Equal(first, second) {
		t.Errorf("redact is not idempotent\nfirst:  %s\nsecond: %s", first, second)
	}
}
