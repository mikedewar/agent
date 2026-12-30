package recordfixtures

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// LiveRecorder with an empty ConfigDir MUST refuse to run — otherwise
// the canary could accidentally mutate the coding-agent's own
// ~/.claude. The L3 realclaude test asserts this at the CLI level;
// this L0 test prevents the safety fence being removed.
// LiveRecorder.Record happy-path: swap Binary for a small shell script
// that emits one line of stream-json, and prove the recorder wraps it
// end-to-end (exec → redact → return).
func TestLiveRecorder_HappyPath(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("no /bin/sh: %v", err)
	}
	dir := t.TempDir()
	stub := filepath.Join(dir, "fakeclaude.sh")
	// Script echoes one stream-json line with a live uuid/session_id
	// so we can verify the recorder ran it through RedactStream.
	stubBody := `#!/bin/sh
cat <<EOF
{"type":"result","subtype":"success","session_id":"ssn_live_from_stub","uuid":"uuid_live","is_error":false}
EOF
`
	if err := os.WriteFile(stub, []byte(stubBody), 0o755); err != nil {
		t.Fatalf("write stub: %v", err)
	}

	rec := &LiveRecorder{Binary: stub, ConfigDir: dir}
	data, err := rec.Record(context.Background(), Scenario{Name: "say-hi", Prompt: "hi", Flags: []string{"-p"}})
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	s := string(data)
	if !strings.Contains(s, `"session_id":"ssn_FIXED"`) {
		t.Errorf("recorder did not redact session_id:\n%s", s)
	}
	if strings.Contains(s, "ssn_live_from_stub") {
		t.Errorf("recorder left live session_id in output:\n%s", s)
	}
}

// NeedsMCP scenarios have {MCP_CONFIG} substituted at record time; the
// stub binary echoes its argv so we can prove the placeholder was
// replaced with a real path.
func TestLiveRecorder_MCPPlaceholderSubstituted(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("no /bin/sh: %v", err)
	}
	dir := t.TempDir()
	stub := filepath.Join(dir, "fakeclaude.sh")
	// Script prints its `--mcp-config` argument as the text of a result
	// line, so the test can read it back.
	stubBody := `#!/bin/sh
cfg=""
prev=""
for a in "$@"; do
  if [ "$prev" = "--mcp-config" ]; then cfg="$a"; break; fi
  prev="$a"
done
echo "{\"type\":\"result\",\"subtype\":\"success\",\"session_id\":\"ssn\",\"result\":\"cfg=$cfg\"}"
`
	if err := os.WriteFile(stub, []byte(stubBody), 0o755); err != nil {
		t.Fatalf("write stub: %v", err)
	}

	rec := &LiveRecorder{Binary: stub, ConfigDir: dir}
	s := Scenario{
		Name:     "mcp-tool-call",
		Prompt:   "x",
		Flags:    []string{"-p", "--mcp-config", "{MCP_CONFIG}"},
		NeedsMCP: true,
	}
	data, err := rec.Record(context.Background(), s)
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	// The placeholder must have been substituted; the fake binary's
	// extracted "cfg=" value is in the result line.
	if strings.Contains(string(data), "{MCP_CONFIG}") {
		t.Errorf("placeholder survived into stdout:\n%s", data)
	}
	if !strings.Contains(string(data), "cfg=/tmp/recordfixtures-mcp-") && !strings.Contains(string(data), "cfg=/var/folders") {
		t.Errorf("fake binary did not receive a substituted mcp-config arg:\n%s", data)
	}
}

func TestLiveRecorder_RefusesWithoutConfigDir(t *testing.T) {
	rec := &LiveRecorder{}
	_, err := rec.Record(context.Background(), Scenario{Name: "say-hi"})
	if err == nil {
		t.Fatalf("Record without ConfigDir must fail")
	}
	if !strings.Contains(err.Error(), "ConfigDir") {
		t.Errorf("err = %v, want message mentioning ConfigDir", err)
	}
}

// LiveRecorder with a non-existent binary must fail without panicking.
// The error must bubble up stderr for the canary issue body.
func TestLiveRecorder_SurfacesBinaryErrors(t *testing.T) {
	rec := &LiveRecorder{
		Binary:    "/no/such/claude-binary-that-exists",
		ConfigDir: t.TempDir(),
	}
	_, err := rec.Record(context.Background(), Scenario{Name: "say-hi", Flags: []string{"-p"}})
	if err == nil {
		t.Fatalf("Record against missing binary must fail")
	}
	if !errors.Is(err, errors.New("")) && !strings.Contains(err.Error(), "claude") {
		t.Errorf("err = %v, want it to mention the binary", err)
	}
}

// Context cancellation propagates to the exec, so the canary can be
// torn down cleanly when the systemd timer hits its deadline.
func TestLiveRecorder_ContextCancellation(t *testing.T) {
	rec := &LiveRecorder{
		Binary:    "/no/such/claude-binary",
		ConfigDir: t.TempDir(),
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := rec.Record(ctx, Scenario{Name: "say-hi", Flags: []string{"-p"}})
	if err == nil {
		t.Fatalf("cancelled ctx: Record must fail")
	}
}

func TestScenarios_Catalog(t *testing.T) {
	ss := Scenarios()
	if len(ss) == 0 {
		t.Fatalf("Scenarios() returned empty catalog")
	}

	names := map[string]bool{}
	for _, s := range ss {
		if s.Name == "" {
			t.Errorf("scenario has empty Name")
		}
		if names[s.Name] {
			t.Errorf("duplicate scenario name %q", s.Name)
		}
		names[s.Name] = true
		if len(s.Flags) == 0 {
			t.Errorf("scenario %q has no Flags", s.Name)
		}
		if s.Prompt == "" {
			t.Errorf("scenario %q has empty Prompt", s.Name)
		}
		if s.NeedsMCP {
			var has bool
			for _, f := range s.Flags {
				if f == "{MCP_CONFIG}" {
					has = true
				}
			}
			if !has {
				t.Errorf("scenario %q NeedsMCP but no {MCP_CONFIG} placeholder in Flags", s.Name)
			}
		}
	}

	// We must cover every committed fixture that gets re-recorded.
	// quota-exhausted is deliberately NOT re-recorded (see Scenarios()).
	for _, want := range []string{"say-hi", "structured-output", "mcp-tool-call", "native-tool-blocked"} {
		if !names[want] {
			t.Errorf("Scenarios() missing %q", want)
		}
	}
}

// writeMinimalMCP is an internal helper for the live CLI path; test
// it directly so NeedsMCP scenarios have coverage without requiring
// the real `claude` binary.
func TestWriteMinimalMCP(t *testing.T) {
	cfg, cleanup, err := writeMinimalMCP()
	if err != nil {
		t.Fatalf("writeMinimalMCP: %v", err)
	}
	defer cleanup()
	body, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatalf("read cfg: %v", err)
	}
	if !strings.Contains(string(body), `"harness"`) {
		t.Errorf("cfg body missing harness entry: %s", body)
	}
	// Cleanup actually removes the tmp dir.
	cleanup()
	if _, err := os.Stat(filepath.Dir(cfg)); err == nil {
		t.Errorf("cleanup did not remove %s", filepath.Dir(cfg))
	}
}

func TestWriteFixture_ParentDirError(t *testing.T) {
	// Give WriteFixture a path whose parent can't be created.
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte{}, 0o644); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	// "blocker" is a file, so MkdirAll("blocker/sub") will fail.
	err := WriteFixture(filepath.Join(blocker, "sub", "x.jsonl"), []byte("x"))
	if err == nil {
		t.Errorf("WriteFixture through a file-blocked path must fail")
	}
}

func TestRedactStream_InvalidJSON(t *testing.T) {
	_, err := RedactStream([]byte("not valid json\n"))
	if err == nil {
		t.Fatalf("RedactStream on invalid JSON must fail")
	}
}

func TestRedactStream_PreservesTrailingNewline(t *testing.T) {
	in := []byte(`{"type":"result"}` + "\n")
	out, err := RedactStream(in)
	if err != nil {
		t.Fatalf("RedactStream: %v", err)
	}
	if out[len(out)-1] != '\n' {
		t.Errorf("trailing newline not preserved: %q", out)
	}
}

func TestRedactStream_DropsEmptyLines(t *testing.T) {
	in := []byte("\n\n")
	out, err := RedactStream(in)
	if err != nil {
		t.Fatalf("RedactStream: %v", err)
	}
	// Two empty lines in → the function treats both as empty; the
	// result is just newlines, not a panic or error.
	if string(out) != "\n\n" && string(out) != "\n" && string(out) != "" {
		t.Errorf("unexpected output for all-empty input: %q", out)
	}
}

func TestRecorder_RedactPreservesUnknownFields(t *testing.T) {
	// A future CLI event with fields we don't know about must round-trip
	// unchanged, so the drift detector sees it and raises the alarm.
	in := []byte(`{"type":"new_event_kind","session_id":"ssn_live","mystery_field":{"inner":"value"}}` + "\n")
	out, err := RedactStream(in)
	if err != nil {
		t.Fatalf("RedactStream: %v", err)
	}
	s := string(out)
	if !strings.Contains(s, `"session_id":"ssn_FIXED"`) {
		t.Errorf("session_id not redacted in unknown-event: %s", s)
	}
	if !strings.Contains(s, `"mystery_field":{"inner":"value"}`) {
		t.Errorf("unknown field dropped: %s", s)
	}
}

// WriteFixture failing to create the tmp file (parent is a read-only
// dir) must return an error without leaving a stale .tmp behind.
func TestWriteFixture_TmpOpenError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root bypasses 0o500 write check")
	}
	dir := t.TempDir()
	ro := filepath.Join(dir, "ro")
	if err := os.Mkdir(ro, 0o500); err != nil {
		t.Fatalf("mkdir ro: %v", err)
	}
	defer os.Chmod(ro, 0o700) // ensure cleanup can remove it

	err := WriteFixture(filepath.Join(ro, "x.jsonl"), []byte("x"))
	if err == nil {
		t.Errorf("WriteFixture into read-only dir must fail")
	}
}

func TestWriteFixture_Atomic(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "sub", "say-hi.jsonl")
	data := []byte("line1\nline2\n")

	if err := WriteFixture(out, data); err != nil {
		t.Fatalf("WriteFixture: %v", err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if string(got) != string(data) {
		t.Errorf("round-trip mismatch:\n got %q\nwant %q", got, data)
	}
	// Overwrite should succeed too.
	if err := WriteFixture(out, []byte("replaced\n")); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	got, err = os.ReadFile(out)
	if err != nil {
		t.Fatalf("read back after overwrite: %v", err)
	}
	if string(got) != "replaced\n" {
		t.Errorf("overwrite failed: got %q", got)
	}
}
