package claudecode

import (
	"strings"
	"testing"
	"testing/iotest"
)

// TestParse_MalformedLineIsReportedAndStreamContinues asserts the decoder
// flags a malformed JSON line but keeps walking the rest of the stream.
// This is the safety of the journal handoff: one bad line can't lose the
// result event that tells us how the turn ended.
func TestParse_MalformedLineIsReportedAndStreamContinues(t *testing.T) {
	t.Parallel()
	stream := strings.Join([]string{
		`{"type":"system","subtype":"init","session_id":"s","model":"m","claude_code_version":"2.1.220"}`,
		`this-is-not-json`,
		`{"type":"assistant","session_id":"s","message":{"content":[{"type":"text","text":"hi"}]}}`,
		`{"type":"result","subtype":"success","is_error":false,"session_id":"s"}`,
	}, "\n")

	evs, errs, err := DecodeStreamTolerant(strings.NewReader(stream))
	if err != nil {
		t.Fatalf("DecodeStreamTolerant: %v", err)
	}
	if len(errs) != 1 {
		t.Fatalf("errs = %d, want 1 malformed-line error (errs=%v)", len(errs), errs)
	}
	if len(evs) != 3 {
		t.Fatalf("evs = %d, want 3 (init + assistant + result)", len(evs))
	}
	if _, ok := evs[0].(*SystemInit); !ok {
		t.Errorf("evs[0] = %T, want *SystemInit", evs[0])
	}
	if _, ok := evs[2].(*Result); !ok {
		t.Errorf("evs[2] = %T, want *Result", evs[2])
	}
}

// TestParse_TruncatedStream covers the mid-line truncation case: the CLI
// died after writing half a JSON line. The decoder returns everything it
// parsed cleanly plus an error describing the truncation.
func TestParse_TruncatedStream(t *testing.T) {
	t.Parallel()
	stream := `{"type":"system","subtype":"init","session_id":"s","model":"m","claude_code_version":"2.1.220"}
{"type":"assistant","session_id":"s","message":{"content":[{"type":"text","tex`

	evs, errs, err := DecodeStreamTolerant(strings.NewReader(stream))
	if err != nil {
		t.Fatalf("DecodeStreamTolerant: %v", err)
	}
	if len(evs) < 1 {
		t.Fatal("expected at least the init event")
	}
	if _, ok := evs[0].(*SystemInit); !ok {
		t.Errorf("evs[0] = %T, want *SystemInit", evs[0])
	}
	if len(errs) == 0 {
		t.Error("expected at least one decode error for the truncated line")
	}
}

// TestParse_ScannerErrorIsReturned covers the rarely-hit branch where the
// underlying reader fails (not EOF). We use iotest.TimeoutReader to make
// bufio.Scanner surface an error after one successful read.
func TestParse_ScannerErrorIsReturned(t *testing.T) {
	t.Parallel()
	good := `{"type":"system","subtype":"init","session_id":"s","model":"m","claude_code_version":"2.1.220"}` + "\n"
	r := iotest.TimeoutReader(strings.NewReader(good))
	_, _, err := DecodeStreamTolerant(r)
	if err == nil {
		t.Fatal("DecodeStreamTolerant with failing reader: want error, got nil")
	}
}

// FuzzParseStreamJSON makes sure arbitrary inputs don't crash the
// tolerant decoder. The seed corpus is the recorded fixtures.
func FuzzParseStreamJSON(f *testing.F) {
	seeds := []string{
		`{"type":"system","subtype":"init","session_id":"s","model":"m","claude_code_version":"2.1.220"}`,
		`{"type":"assistant","session_id":"s","message":{"content":[{"type":"text","text":"hi"}]}}`,
		`{"type":"rate_limit_event","session_id":"s","rate_limit_info":{"status":"allowed","resetsAt":1700000000}}`,
		`{"type":"result","subtype":"success","is_error":false}`,
		``,
		`garbage`,
		`{"type":"user","session_id":"s","message":{"content":[{"type":"tool_result","tool_use_id":"x","is_error":false,"content":[]}]}}`,
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		_, _, _ = DecodeStreamTolerant(strings.NewReader(s))
	})
}
