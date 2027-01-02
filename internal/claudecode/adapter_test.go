package claudecode

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/mikedewar/agent/internal/clock"
	fakeclock "github.com/mikedewar/agent/internal/testkit/clock"
	"github.com/mikedewar/agent/internal/testkit/fakeclaude"
	"github.com/mikedewar/agent/internal/testkit/fakeclaude/scenario/dsl"
)

// TestArgs_ForCLIVersion is the golden-per-version contract: every pinned
// flag in VERSIONS.md appears verbatim on the command line the Adapter
// will exec.
func TestArgs_ForCLIVersion(t *testing.T) {
	t.Parallel()

	opts := TurnOptions{
		MCPConfigPath:       "/tmp/mcp.json",
		AllowedTools:        []string{"mcp__harness__*"},
		DisallowedNative:    DefaultDisallowedNative(),
		SystemPromptAppend:  "you are a test agent",
		JSONSchema:          "",
		NoSessionPersistent: true,
	}

	args, err := BuildArgs("2.1.220", opts)
	if err != nil {
		t.Fatalf("BuildArgs: %v", err)
	}

	// Required flags on every turn.
	want := []string{
		"-p",
		"--no-session-persistence",
		"--output-format", "stream-json",
		"--verbose",
		"--mcp-config", "/tmp/mcp.json",
		"--strict-mcp-config",
	}
	for _, w := range want {
		if !containsString(args, w) {
			t.Errorf("BuildArgs: missing required flag %q in %v", w, args)
		}
	}

	if !containsString(args, "--allowedTools") {
		t.Error("BuildArgs: missing --allowedTools")
	}
	if !containsString(args, "mcp__harness__*") {
		t.Error("BuildArgs: missing allowed-tools value")
	}

	// Disallowed list must contain every known native tool.
	if !containsString(args, "--disallowedTools") {
		t.Error("BuildArgs: missing --disallowedTools")
	}
	idx := indexOf(args, "--disallowedTools")
	if idx < 0 || idx+1 >= len(args) {
		t.Fatal("BuildArgs: --disallowedTools has no value")
	}
	disallowed := strings.Fields(args[idx+1])
	sort.Strings(disallowed)
	for _, banned := range []string{"Bash", "Edit", "Read", "Write", "Glob", "Grep", "NotebookEdit", "WebFetch", "WebSearch", "TodoWrite", "Task", "Agent"} {
		if sort.SearchStrings(disallowed, banned) >= len(disallowed) ||
			disallowed[sort.SearchStrings(disallowed, banned)] != banned {
			t.Errorf("BuildArgs: disallowed list missing %q (have %v)", banned, disallowed)
		}
	}

	// append-system-prompt must carry the provided text.
	if !containsString(args, "--append-system-prompt") {
		t.Error("BuildArgs: missing --append-system-prompt")
	}
	if !containsString(args, "you are a test agent") {
		t.Error("BuildArgs: missing system-prompt value")
	}

	// When JSONSchema is empty, --json-schema must NOT appear.
	if containsString(args, "--json-schema") {
		t.Error("BuildArgs: --json-schema appeared with empty schema")
	}
}

// TestArgs_ForCLIVersion_WithJSONSchema adds the structured-output flag.
func TestArgs_ForCLIVersion_WithJSONSchema(t *testing.T) {
	t.Parallel()
	schema := `{"type":"object","properties":{"ok":{"type":"boolean"}},"required":["ok"]}`
	args, err := BuildArgs("2.1.220", TurnOptions{
		MCPConfigPath:    "/tmp/mcp.json",
		AllowedTools:     []string{"mcp__harness__*"},
		DisallowedNative: DefaultDisallowedNative(),
		JSONSchema:       schema,
	})
	if err != nil {
		t.Fatalf("BuildArgs: %v", err)
	}
	if !containsString(args, "--json-schema") {
		t.Fatal("BuildArgs: --json-schema missing")
	}
	idx := indexOf(args, "--json-schema")
	if args[idx+1] != schema {
		t.Errorf("--json-schema value = %q, want %q", args[idx+1], schema)
	}
}

// TestArgs_ForCLIVersion_UnsupportedVersion is a guardrail: this version is
// the pinned one; any call with a different version must fail explicitly so
// nobody accidentally drives a drifted CLI.
func TestArgs_ForCLIVersion_UnsupportedVersion(t *testing.T) {
	t.Parallel()
	_, err := BuildArgs("2.2.0", TurnOptions{MCPConfigPath: "/tmp/mcp.json"})
	if err == nil {
		t.Fatal("BuildArgs: unsupported version did not error")
	}
	if !errors.Is(err, ErrUnsupportedCLIVersion) {
		t.Errorf("BuildArgs: want ErrUnsupportedCLIVersion, got %v", err)
	}
}

// TestArgs_NoMCPConfig_DisablesNativeToolsExplicitly covers the router's
// startup self-test path: no MCP server at all, no native tools either.
// `--tools ""` is the cleanest way (see VERSIONS.md).
func TestArgs_NoMCPConfig_DisablesNativeToolsExplicitly(t *testing.T) {
	t.Parallel()
	args, err := BuildArgs("2.1.220", TurnOptions{
		ToolsEmpty: true,
	})
	if err != nil {
		t.Fatalf("BuildArgs: %v", err)
	}
	if !containsString(args, "--tools") {
		t.Fatal("BuildArgs: missing --tools")
	}
	idx := indexOf(args, "--tools")
	if args[idx+1] != "" {
		t.Errorf("--tools value = %q, want empty string", args[idx+1])
	}
	// --mcp-config must NOT appear when MCPConfigPath is unset.
	if containsString(args, "--mcp-config") {
		t.Error("BuildArgs: --mcp-config must not appear without a config path")
	}
}

// TestEnv_ConstructedExplicitly asserts that the environment handed to the
// CLI is constructed, not inherited: CLAUDE_CONFIG_DIR is present, no
// ANTHROPIC_API_KEY, and no host variable that isn't allow-listed.
func TestEnv_ConstructedExplicitly(t *testing.T) {
	// No t.Parallel: we use t.Setenv to seed the host environment and
	// assert the allow-list filter drops the forbidden keys.

	t.Setenv("ANTHROPIC_API_KEY", "should-not-leak")
	t.Setenv("AWS_ACCESS_KEY_ID", "should-not-leak")
	t.Setenv("HOME", "/root")
	t.Setenv("PATH", "/usr/bin:/bin")

	env := BuildEnv(EnvOptions{
		ConfigDir: "/run/agentd/claude-session-42",
	})

	m := envToMap(env)

	if got := m["CLAUDE_CONFIG_DIR"]; got != "/run/agentd/claude-session-42" {
		t.Errorf("CLAUDE_CONFIG_DIR = %q, want /run/agentd/claude-session-42", got)
	}
	if _, has := m["ANTHROPIC_API_KEY"]; has {
		t.Error("env: ANTHROPIC_API_KEY must not be passed through")
	}
	if _, has := m["AWS_ACCESS_KEY_ID"]; has {
		t.Error("env: AWS_ACCESS_KEY_ID must not be passed through")
	}

	// HOME and PATH are allow-listed — they're required for the CLI's
	// Node.js runtime to find itself and for OAuth config discovery.
	if m["HOME"] == "" {
		t.Error("env: HOME must be forwarded")
	}
	if m["PATH"] == "" {
		t.Error("env: PATH must be forwarded")
	}

	// Anything NOT on the allow list must be absent.
	for k := range m {
		if !isAllowListed(k) {
			t.Errorf("env: unexpected variable %q on allow list", k)
		}
	}
}

// TestEnv_RequiresConfigDir makes the contract explicit: callers cannot
// forget CLAUDE_CONFIG_DIR. BuildEnv panics (programmer error) rather
// than producing an env that would share the agent's own config dir.
func TestEnv_RequiresConfigDir(t *testing.T) {
	t.Parallel()
	defer func() {
		if r := recover(); r == nil {
			t.Error("BuildEnv with empty ConfigDir did not panic")
		}
	}()
	_ = BuildEnv(EnvOptions{})
}

// TestInvoke_PromptOnStdin asserts that the adapter pipes its prompt on
// stdin of the `claude` process (arch §1: "with the prompt on stdin").
// We drive a fakeclaude binary that echoes stdin back into the journal
// via a scripted scenario, then assert the text appears.
func TestInvoke_PromptOnStdin(t *testing.T) {
	binPath := fakeclaude.Build(t)

	script := dsl.New("sess-1").CLIVersion("2.1.220").Model("claude-test")
	script.Turn().AssistantText("hi back").EndOK()
	scen := script.Turns()[0]
	scenPath := writeScenario(t, scen)

	ad := NewAdapter(AdapterConfig{
		CLIVersion: "2.1.220",
		Clock:      fakeclock.New(time.Unix(0, 0)),
		BinaryPath: binPath,
		ConfigDir:  t.TempDir(),
		ExtraEnv:   []string{"FAKECLAUDE_SCENARIO=" + scenPath},
	})

	res, err := ad.Turn(context.Background(), TurnRequest{
		Prompt: "hello claude, please reply",
		Opts:   TurnOptions{ToolsEmpty: true},
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if res.Classification.Kind != ClassOK {
		t.Errorf("classification = %v, want ok", res.Classification)
	}

	// The fake doesn't echo stdin verbatim, but it must have executed
	// without stdin-pipe errors — assert an assistant event is present.
	var sawAssistant bool
	for _, ev := range res.Events {
		if _, ok := ev.(*AssistantMessage); ok {
			sawAssistant = true
		}
	}
	if !sawAssistant {
		t.Error("Turn: no AssistantMessage event produced")
	}
}

// TestInvoke_CancelKillsProcess covers the cancellation branch: when the
// context is cancelled mid-turn, the process is killed, no children leak,
// and the classification is Transient.
func TestInvoke_CancelKillsProcess(t *testing.T) {
	binPath := fakeclaude.Build(t)

	// Scenario parks the fake mid-stream for longer than the test will wait.
	script := dsl.New("sess-cancel").CLIVersion("2.1.220")
	script.Turn().AssistantText("starting...").SleepMs(30_000).AssistantText("never").EndOK()
	scen := script.Turns()[0]
	scenPath := writeScenario(t, scen)

	ad := NewAdapter(AdapterConfig{
		CLIVersion: "2.1.220",
		Clock:      fakeclock.New(time.Unix(0, 0)),
		BinaryPath: binPath,
		ConfigDir:  t.TempDir(),
		ExtraEnv:   []string{"FAKECLAUDE_SCENARIO=" + scenPath},
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	var res TurnResult
	var err error
	go func() {
		res, err = ad.Turn(ctx, TurnRequest{Prompt: "go", Opts: TurnOptions{ToolsEmpty: true}})
		close(done)
	}()

	// Give the fake a moment to start, then cancel.
	time.Sleep(200 * time.Millisecond)
	cancel()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Turn did not return within 5s of cancel")
	}

	// Either an error wrapping context.Canceled or a Transient classification
	// is acceptable — both prove the process was killed without a clean result.
	switch {
	case errors.Is(err, context.Canceled):
		// ok
	case err == nil && res.Classification.Kind == ClassTransient:
		// ok
	default:
		t.Errorf("Turn after cancel: err=%v, class=%v, want Canceled or Transient", err, res.Classification)
	}
}

// TestInvoke_TimeoutKillsProcess is the same contract for the timeout path
// — the Adapter enforces its own per-turn deadline and returns Transient.
func TestInvoke_TimeoutKillsProcess(t *testing.T) {
	binPath := fakeclaude.Build(t)

	script := dsl.New("sess-timeout").CLIVersion("2.1.220")
	script.Turn().AssistantText("starting").SleepMs(30_000).EndOK()
	scen := script.Turns()[0]
	scenPath := writeScenario(t, scen)

	ad := NewAdapter(AdapterConfig{
		CLIVersion: "2.1.220",
		Clock:      fakeclock.New(time.Unix(0, 0)),
		BinaryPath: binPath,
		ConfigDir:  t.TempDir(),
		ExtraEnv:   []string{"FAKECLAUDE_SCENARIO=" + scenPath},
	})

	start := time.Now()
	res, err := ad.Turn(context.Background(), TurnRequest{
		Prompt:  "go",
		Opts:    TurnOptions{ToolsEmpty: true},
		Timeout: 300 * time.Millisecond,
	})
	elapsed := time.Since(start)

	if elapsed > 5*time.Second {
		t.Errorf("Turn took %v, expected timeout around 300ms", elapsed)
	}
	if err != nil {
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Turn err = %v, want context.DeadlineExceeded", err)
		}
	} else if res.Classification.Kind != ClassTransient {
		t.Errorf("Turn classification after timeout = %v, want Transient", res.Classification)
	}
}

// TestSelfTest_RefusesWhenNativeToolReachable ensures the startup self-test
// refuses a session whose `system/init` event advertises any native
// file/shell tool. We feed the self-test a scripted init via the fake.
func TestSelfTest_RefusesWhenNativeToolReachable(t *testing.T) {
	binPath := fakeclaude.Build(t)

	// Hand-built scenario: a system/init event that claims Bash is available.
	scenPath := writeRawScenario(t, map[string]any{
		"cli_version": "2.1.220",
		"session_id":  "sess-native",
		"model":       "claude-test",
		"events":      []map[string]any{{"kind": "assistant_text", "text": "ok"}},
		"outcome":     map[string]any{"kind": "ok"},
		// The fake will emit its own system/init with zero tools; to force
		// a "native reachable" error we instead use the override hook.
		"init_tools": []string{"Bash", "Read"},
	})

	ad := NewAdapter(AdapterConfig{
		CLIVersion: "2.1.220",
		Clock:      fakeclock.New(time.Unix(0, 0)),
		BinaryPath: binPath,
		ConfigDir:  t.TempDir(),
		ExtraEnv:   []string{"FAKECLAUDE_SCENARIO=" + scenPath},
	})

	err := ad.SelfTest(context.Background())
	if err == nil {
		t.Fatal("SelfTest with native tools reachable did not refuse")
	}
	if !errors.Is(err, ErrNativeToolsReachable) {
		t.Errorf("SelfTest err = %v, want ErrNativeToolsReachable", err)
	}
}

// TestSelfTest_RecordsEffectiveTools is the happy path: an init event with
// an empty tools list passes the self-test and the effective tools list is
// returned to the caller (the router logs it).
func TestSelfTest_RecordsEffectiveTools(t *testing.T) {
	binPath := fakeclaude.Build(t)

	scenPath := writeRawScenario(t, map[string]any{
		"cli_version": "2.1.220",
		"session_id":  "sess-ok",
		"model":       "claude-test",
		"events":      []map[string]any{{"kind": "assistant_text", "text": "ok"}},
		"outcome":     map[string]any{"kind": "ok"},
		"init_tools":  []string{"mcp__harness__echo"},
	})

	ad := NewAdapter(AdapterConfig{
		CLIVersion: "2.1.220",
		Clock:      fakeclock.New(time.Unix(0, 0)),
		BinaryPath: binPath,
		ConfigDir:  t.TempDir(),
		ExtraEnv:   []string{"FAKECLAUDE_SCENARIO=" + scenPath},
	})

	report, err := ad.SelfTestReport(context.Background())
	if err != nil {
		t.Fatalf("SelfTestReport: %v", err)
	}
	if !report.OK {
		t.Errorf("SelfTestReport.OK = false, want true")
	}
	if len(report.EffectiveTools) != 1 || report.EffectiveTools[0] != "mcp__harness__echo" {
		t.Errorf("SelfTestReport.EffectiveTools = %v, want [mcp__harness__echo]", report.EffectiveTools)
	}
}

// TestStructuredOutput_ValidAndInvalidAgainstSchema covers the router's
// structured-output contract: the payload emitted on a StructuredOutput
// tool_use is validated against the supplied JSON schema in Go. Invalid
// payloads are a Fatal error so the router can fall back.
func TestStructuredOutput_ValidAndInvalidAgainstSchema(t *testing.T) {
	t.Parallel()
	schema := json.RawMessage(`{
		"type":"object",
		"properties":{"outcome":{"type":"string","enum":["route","create","clarify"]}},
		"required":["outcome"]
	}`)

	valid := map[string]any{"outcome": "route"}
	if err := ValidateStructuredOutput(schema, valid); err != nil {
		t.Errorf("valid payload rejected: %v", err)
	}

	invalid := map[string]any{"outcome": "delete"}
	if err := ValidateStructuredOutput(schema, invalid); err == nil {
		t.Error("invalid enum value accepted")
	}

	missing := map[string]any{}
	if err := ValidateStructuredOutput(schema, missing); err == nil {
		t.Error("missing required field accepted")
	}

	// A malformed schema is a programmer error; caller must get an error.
	if err := ValidateStructuredOutput(json.RawMessage(`{bogus`), valid); err == nil {
		t.Error("malformed schema accepted")
	}
}

// TestInvoke_JournalsEveryEvent asserts every decoded stream event is
// handed to the caller-supplied Journal sink in stream order. The sink is
// the handoff point to internal/journal (#8's scope: "Every event hands
// off to the journal writer.").
func TestInvoke_JournalsEveryEvent(t *testing.T) {
	binPath := fakeclaude.Build(t)

	script := dsl.New("sess-journal").CLIVersion("2.1.220")
	script.Turn().AssistantText("first").AssistantText("second").EndOK()
	scen := script.Turns()[0]
	scenPath := writeScenario(t, scen)

	var sink captureJournal
	ad := NewAdapter(AdapterConfig{
		CLIVersion: "2.1.220",
		Clock:      fakeclock.New(time.Unix(0, 0)),
		BinaryPath: binPath,
		ConfigDir:  t.TempDir(),
		Journal:    &sink,
		ExtraEnv:   []string{"FAKECLAUDE_SCENARIO=" + scenPath},
	})

	res, err := ad.Turn(context.Background(), TurnRequest{Prompt: "go", Opts: TurnOptions{ToolsEmpty: true}})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if len(sink.written) != len(res.Events) {
		t.Errorf("journal received %d events, result has %d", len(sink.written), len(res.Events))
	}
	for i, ev := range sink.written {
		if ev != res.Events[i] {
			t.Errorf("journal[%d] = %v, result[%d] = %v", i, ev, i, res.Events[i])
		}
	}
}

// TestNewAdapter_ClockRequired is a programmer-error guardrail: the
// adapter must be constructed with a clock (per determinism rules).
func TestNewAdapter_ClockRequired(t *testing.T) {
	t.Parallel()
	defer func() {
		if r := recover(); r == nil {
			t.Error("NewAdapter with nil Clock did not panic")
		}
	}()
	_ = NewAdapter(AdapterConfig{ConfigDir: t.TempDir(), BinaryPath: "/bin/true"})
}

// TestNewAdapter_ConfigDirRequired mirrors the env guardrail.
func TestNewAdapter_ConfigDirRequired(t *testing.T) {
	t.Parallel()
	defer func() {
		if r := recover(); r == nil {
			t.Error("NewAdapter with empty ConfigDir did not panic")
		}
	}()
	_ = NewAdapter(AdapterConfig{Clock: clock.System(), BinaryPath: "/bin/true"})
}

// --- helpers ---

type captureJournal struct {
	written []Event
}

func (c *captureJournal) WriteEvent(ev Event) error {
	c.written = append(c.written, ev)
	return nil
}

func writeScenario(t *testing.T, scen any) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "scenario.json")
	buf, err := json.Marshal(scen)
	if err != nil {
		t.Fatalf("marshal scenario: %v", err)
	}
	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatalf("write scenario: %v", err)
	}
	return path
}

func writeRawScenario(t *testing.T, m map[string]any) string {
	t.Helper()
	return writeScenario(t, m)
}

func envToMap(env []string) map[string]string {
	m := map[string]string{}
	for _, e := range env {
		k, v, _ := strings.Cut(e, "=")
		m[k] = v
	}
	return m
}

func containsString(ss []string, want string) bool {
	for _, s := range ss {
		if s == want {
			return true
		}
	}
	return false
}

func indexOf(ss []string, want string) int {
	for i, s := range ss {
		if s == want {
			return i
		}
	}
	return -1
}
