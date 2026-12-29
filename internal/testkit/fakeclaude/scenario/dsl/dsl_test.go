package dsl_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mikedewar/agent/internal/testkit/fakeclaude"
	"github.com/mikedewar/agent/internal/testkit/fakeclaude/scenario"
	"github.com/mikedewar/agent/internal/testkit/fakeclaude/scenario/dsl"
)

// TestFakeClaudeDSL_MultiTurnToolScript builds a two-turn script: the first
// turn makes a tool call then ends OK, the second turn streams assistant
// text then ends OK. Each turn is a separate fakeclaude invocation and the
// test asserts both exit cleanly with the expected stream shapes.
func TestFakeClaudeDSL_MultiTurnToolScript(t *testing.T) {
	t.Parallel()
	script := dsl.New("sess-dsl-1").
		CLIVersion("fake-1.0").
		Model("claude-fake")
	script.Turn().
		ToolUse("read_file", map[string]any{"path": "/etc/hosts"}).
		AssistantText("I read the file").
		EndOK()
	script.Turn().
		AssistantText("OK done").
		EndOK()
	turns := script.Turns()
	if got := len(turns); got != 2 {
		t.Fatalf("Turns = %d, want 2", got)
	}
	for i, s := range turns {
		if err := s.Validate(); err != nil {
			t.Fatalf("turn %d validate: %v", i, err)
		}
		if s.SessionID != "sess-dsl-1" {
			t.Errorf("turn %d SessionID = %q, want sess-dsl-1", i, s.SessionID)
		}
	}
	if turns[0].Events[0].Kind != "tool_use" {
		t.Errorf("turn 0 first event = %q, want tool_use", turns[0].Events[0].Kind)
	}

	// Drive both turns through the real fakeclaude binary.
	bin := fakeclaude.Build(t)
	socket := startEchoShim(t)
	for i, s := range turns {
		stdout, exit := runFake(t, bin, socket, s)
		if exit != 0 {
			t.Errorf("turn %d exit = %d, want 0", i, exit)
		}
		if !strings.Contains(stdout, "\"session_id\":\"sess-dsl-1\"") {
			t.Errorf("turn %d stdout missing session id: %q", i, stdout)
		}
	}
}

// TestFakeClaudeDSL_CrashMidStream builds a script whose first turn emits
// assistant text, then crashes mid-stream (not via the terminal outcome).
// The fake process must exit non-zero and no `result` event must appear in
// stdout — the stream is cut off.
func TestFakeClaudeDSL_CrashMidStream(t *testing.T) {
	t.Parallel()
	script := dsl.New("sess-crash").Turn().
		AssistantText("about to crash").
		Crash(42).
		AssistantText("never emitted").
		EndOK().
		Turns()
	if len(script) != 1 {
		t.Fatalf("Turns = %d, want 1", len(script))
	}
	s := script[0]
	bin := fakeclaude.Build(t)
	socket := startEchoShim(t)
	stdout, exit := runFake(t, bin, socket, s)
	if exit == 0 {
		t.Errorf("exit = 0, want non-zero")
	}
	if !strings.Contains(stdout, "about to crash") {
		t.Errorf("stdout missing pre-crash event: %q", stdout)
	}
	if strings.Contains(stdout, "never emitted") {
		t.Errorf("stdout contains post-crash event: %q", stdout)
	}
	if strings.Contains(stdout, "\"type\":\"result\"") {
		t.Errorf("stdout emitted a result event after mid-stream crash: %q", stdout)
	}
}

// TestFakeClaudeDSL_StallTriggersTimeout builds a script that sleeps for
// longer than the host's chosen timeout. The runFake helper caps wall-clock
// wait so the test asserts the host can detect a stall; the check is on
// elapsed time, not on fake exit code.
func TestFakeClaudeDSL_StallTriggersTimeout(t *testing.T) {
	t.Parallel()
	script := dsl.New("sess-stall").Turn().
		AssistantText("starting").
		SleepMs(5000). // five seconds
		AssistantText("never seen under timeout").
		EndOK().
		Turns()
	if len(script) != 1 {
		t.Fatalf("Turns = %d, want 1", len(script))
	}
	bin := fakeclaude.Build(t)
	socket := startEchoShim(t)

	cmd := exec.Command(bin)
	cmd.Env = fakeEnv(t, socket, script[0])
	stdout, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatalf("start fake: %v", err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })

	start := time.Now()
	buf := make([]byte, 4096)
	got := &bytes.Buffer{}
	deadline := time.Now().Add(400 * time.Millisecond)
	for time.Now().Before(deadline) {
		stdout.(interface{ SetDeadline(time.Time) error }).SetDeadline(time.Now().Add(100 * time.Millisecond)) //nolint:errcheck // pipe may not support
		n, _ := stdout.Read(buf)
		if n > 0 {
			got.Write(buf[:n])
		}
		if strings.Contains(got.String(), "never seen under timeout") {
			t.Fatalf("stall emitted post-sleep event before timeout: %q", got.String())
		}
	}
	elapsed := time.Since(start)
	if elapsed > 2*time.Second {
		t.Errorf("stall detection took %v, want <2s", elapsed)
	}
	// The fake should still be running at this point (the script sleeps 5s).
	if cmd.ProcessState != nil {
		t.Errorf("fake exited during stall window")
	}
}

// runFake execs bin with scenario s and the FAKECLAUDE_MCP_SOCKET env set
// to socket, then returns combined stdout and exit code.
func runFake(t *testing.T, bin, socket string, s scenario.Scenario) (string, int) {
	t.Helper()
	cmd := exec.Command(bin)
	cmd.Env = fakeEnv(t, socket, s)
	out, err := cmd.CombinedOutput()
	exit := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			exit = ee.ExitCode()
		} else {
			t.Fatalf("run fake: %v", err)
		}
	}
	return string(out), exit
}

// fakeEnv writes s to a temp file and returns an env slice referring to it.
func fakeEnv(t *testing.T, socket string, s scenario.Scenario) []string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "scenario.json")
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create scenario: %v", err)
	}
	if err := json.NewEncoder(f).Encode(s); err != nil {
		t.Fatalf("encode scenario: %v", err)
	}
	f.Close()
	return []string{
		"FAKECLAUDE_SCENARIO=" + path,
		"FAKECLAUDE_MCP_SOCKET=" + socket,
		"PATH=" + os.Getenv("PATH"),
		"PWD=" + os.Getenv("PWD"),
	}
}

// startEchoShim starts a unix-socket server that answers every tool call
// with a canned success result. Used by the DSL tests so tool_use events
// don't error out.
func startEchoShim(t *testing.T) string {
	t.Helper()
	// t.TempDir() on macOS produces a path (/var/folders/.../TestName/001/)
	// that exceeds the 104-byte sun_path limit and bind(2) returns EINVAL.
	// A short os.MkdirTemp("", "fc-") path stays under the limit on every OS.
	dir, err := os.MkdirTemp("", "fc-")
	if err != nil {
		t.Fatalf("mktemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				br := bufio.NewReader(c)
				line, err := br.ReadBytes('\n')
				if err != nil && err != io.EOF {
					return
				}
				var req map[string]any
				_ = json.Unmarshal(line, &req)
				resp := map[string]any{
					"id":     req["id"],
					"result": map[string]any{"ok": true},
				}
				b, _ := json.Marshal(resp)
				_, _ = c.Write(append(b, '\n'))
			}()
		}
	}()
	return sock
}
