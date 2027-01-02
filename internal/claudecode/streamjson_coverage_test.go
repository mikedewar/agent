package claudecode

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestEventKind_AllTypes exercises each eventKind() identifier so callers
// relying on the Event interface's discriminator get typed output.
func TestEventKind_AllTypes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		ev   Event
		want string
	}{
		{&SystemInit{}, "system/init"},
		{&RateLimit{}, "rate_limit_event"},
		{&AssistantMessage{}, "assistant"},
		{&UserMessage{}, "user"},
		{&Result{}, "result"},
		{&Unknown{Type: "widget"}, "unknown/widget"},
	}
	for _, tc := range cases {
		if got := tc.ev.eventKind(); got != tc.want {
			t.Errorf("eventKind for %T = %q, want %q", tc.ev, got, tc.want)
		}
	}
}

// TestDecodeEvent_UserMessage covers the `user` branch — synthetic
// tool-result turns in the CLI's stream.
func TestDecodeEvent_UserMessage(t *testing.T) {
	t.Parallel()
	line := []byte(`{"type":"user","session_id":"s1","uuid":"u1","timestamp":"t1",` +
		`"message":{"content":[{"type":"tool_result","tool_use_id":"tu1","content":null}]}}`)
	ev, err := decodeEvent(line)
	if err != nil {
		t.Fatalf("decodeEvent: %v", err)
	}
	u, ok := ev.(*UserMessage)
	if !ok {
		t.Fatalf("decodeEvent: got %T, want *UserMessage", ev)
	}
	if u.SessionID != "s1" || u.UUID != "u1" || u.Timestamp != "t1" {
		t.Errorf("decoded fields = %+v, want s1/u1/t1", u)
	}
	if len(u.Content) != 1 || u.Content[0].Type != "tool_result" {
		t.Errorf("UserMessage.Content = %+v, want [tool_result]", u.Content)
	}
}

// TestDecodeEvent_UnknownTopLevelType surfaces a type we haven't seen —
// kept as Unknown so the weekly canary can spot drift.
func TestDecodeEvent_UnknownTopLevelType(t *testing.T) {
	t.Parallel()
	line := []byte(`{"type":"widget","foo":1}`)
	ev, err := decodeEvent(line)
	if err != nil {
		t.Fatalf("decodeEvent: %v", err)
	}
	u, ok := ev.(*Unknown)
	if !ok {
		t.Fatalf("decodeEvent: got %T, want *Unknown", ev)
	}
	if u.Type != "widget" {
		t.Errorf("Unknown.Type = %q, want widget", u.Type)
	}
}

// TestDecodeEvent_SystemSubtypeOther: "system" + non-"init" subtype — the
// CLI has other system events (compact_boundary, etc); they land in Unknown.
func TestDecodeEvent_SystemSubtypeOther(t *testing.T) {
	t.Parallel()
	line := []byte(`{"type":"system","subtype":"compact_boundary"}`)
	ev, err := decodeEvent(line)
	if err != nil {
		t.Fatalf("decodeEvent: %v", err)
	}
	u, ok := ev.(*Unknown)
	if !ok {
		t.Fatalf("decodeEvent: got %T, want *Unknown", ev)
	}
	if u.Type != "system/compact_boundary" {
		t.Errorf("Unknown.Type = %q, want system/compact_boundary", u.Type)
	}
}

// TestDecodeEvent_HeaderParseError: garbage in, typed error out.
func TestDecodeEvent_HeaderParseError(t *testing.T) {
	t.Parallel()
	_, err := decodeEvent([]byte(`not json`))
	if err == nil {
		t.Fatal("decodeEvent: want error, got nil")
	}
	if !strings.Contains(err.Error(), "parse header") {
		t.Errorf("decodeEvent err = %v, want parse header", err)
	}
}

// TestDecodeEvent_PerTypeParseErrors: well-formed header, but the nested
// shape is wrong. Each branch returns a distinct typed error.
func TestDecodeEvent_PerTypeParseErrors(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		line string
		want string
	}{
		{"system_init", `{"type":"system","subtype":"init","uuid":[]}`, "system/init"},
		{"rate_limit", `{"type":"rate_limit_event","rate_limit_info":5}`, "rate_limit_event"},
		{"assistant", `{"type":"assistant","message":5}`, "assistant"},
		{"user", `{"type":"user","message":5}`, "user"},
		{"result", `{"type":"result","total_cost_usd":"not-a-number"}`, "result"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decodeEvent([]byte(tc.line))
			if err == nil {
				t.Fatalf("decodeEvent(%s): want error, got nil", tc.name)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("decodeEvent(%s) err = %v, want contains %q", tc.name, err, tc.want)
			}
		})
	}
}

// TestDecodeStream_MalformedLineIsFatal: DecodeStream (unlike the tolerant
// variant) bails on the first parse error.
func TestDecodeStream_MalformedLineIsFatal(t *testing.T) {
	t.Parallel()
	in := []byte("{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":\"s\"}\nNOT JSON\n")
	_, err := DecodeStream(bytesReader(in))
	if err == nil {
		t.Error("DecodeStream with malformed line returned no error")
	}
}

// TestDecodeStream_SkipsBlankLines covers the length-zero branch in
// DecodeStream — blank lines at file boundaries are a real occurrence.
func TestDecodeStream_SkipsBlankLines(t *testing.T) {
	t.Parallel()
	in := []byte("\n{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":\"s\"}\n\n")
	evs, err := DecodeStream(bytesReader(in))
	if err != nil {
		t.Fatalf("DecodeStream: %v", err)
	}
	if len(evs) != 1 {
		t.Errorf("events = %d, want 1", len(evs))
	}
}

// TestDecodeFile_RoundTrip writes a scratch file and parses it.
func TestDecodeFile_RoundTrip(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "stream.jsonl")
	body := []byte(`{"type":"system","subtype":"init","session_id":"s"}
{"type":"result","subtype":"success","is_error":false,"session_id":"s"}
`)
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	evs, err := DecodeFile(path)
	if err != nil {
		t.Fatalf("DecodeFile: %v", err)
	}
	if len(evs) != 2 {
		t.Errorf("DecodeFile: got %d events, want 2", len(evs))
	}
}

// TestDecodeFile_OpenError surfaces the os.Open error path.
func TestDecodeFile_OpenError(t *testing.T) {
	t.Parallel()
	_, err := DecodeFile(filepath.Join(t.TempDir(), "does-not-exist.jsonl"))
	if err == nil {
		t.Error("DecodeFile on missing path returned no error")
	}
}
