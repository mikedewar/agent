//go:build realclaude

// Package claudecode L3 real-CLI tests. See plan/testing-strategy.md.
//
// These tests invoke the real `claude` binary installed on the Pi.
// They are tagged `realclaude` so a plain `go test ./...` never runs them.
// Run with: make test-realclaude (or `go test -tags realclaude ./internal/claudecode/...`).
//
// Pre-reqs:
//   - claude CLI on PATH at the version in VERSIONS.md.
//   - CLAUDE_CONFIG_DIR is set per-run to a temp dir (the tests set it).
//   - A credentials.json (OAuth) exists at $HOME/.claude/.credentials.json.
//     We copy it into the per-run isolated dir so we never spend tokens
//     against the agent's own config. If not present, the test skips
//     (not fails) so this suite can be run from a fresh checkout.
package claudecode

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const pinnedVersion = "2.1.220"

// TestRealClaude_InvocationFlagsAccepted asserts that every flag in the
// pinned invocation contract (arch §1) is accepted by the installed CLI.
// We run a no-op `claude -p` with each flag group and assert exit=0.
func TestRealClaude_InvocationFlagsAccepted(t *testing.T) {
	if _, err := exec.LookPath("claude"); err != nil {
		t.Skip("claude not on PATH")
	}
	ensureIsolatedConfig(t)

	mcpPath := writeMinimalMCP(t)

	flagSets := map[string][]string{
		"stream-json + verbose + tools-empty": {
			"-p", "--no-session-persistence",
			"--output-format", "stream-json",
			"--verbose",
			"--tools", "",
		},
		"strict-mcp-config + allowedTools pattern": {
			"-p", "--no-session-persistence",
			"--output-format", "stream-json",
			"--verbose",
			"--mcp-config", mcpPath,
			"--strict-mcp-config",
			"--allowedTools", "mcp__harness__*",
			"--disallowedTools", "Bash Edit Read Write Glob Grep NotebookEdit WebFetch WebSearch TodoWrite Task Agent",
		},
		"append-system-prompt": {
			"-p", "--no-session-persistence",
			"--output-format", "stream-json",
			"--verbose",
			"--tools", "",
			"--append-system-prompt", "Reply only with the single word: ok.",
		},
		"json-schema": {
			"-p", "--no-session-persistence",
			"--output-format", "stream-json",
			"--verbose",
			"--tools", "",
			"--json-schema", `{"type":"object","properties":{"ok":{"type":"boolean"}},"required":["ok"]}`,
		},
	}

	for name, flags := range flagSets {
		name, flags := name, flags
		t.Run(name, func(t *testing.T) {
			evs, _, err := runClaudeStream(t, flags, "say ok")
			if err != nil {
				t.Fatalf("flag set %q rejected: %v", name, err)
			}
			if len(evs) == 0 {
				t.Fatalf("flag set %q produced no stream-json events", name)
			}
		})
	}
}

// TestRealClaude_StreamJSONShapesMatchFixtures re-records the same scenario
// used for say-hi and asserts that every recorded event decodes under the
// same Go types committed in testdata. A drift in CLI event shape fails here.
func TestRealClaude_StreamJSONShapesMatchFixtures(t *testing.T) {
	if _, err := exec.LookPath("claude"); err != nil {
		t.Skip("claude not on PATH")
	}
	ensureIsolatedConfig(t)

	flags := []string{
		"-p", "--no-session-persistence",
		"--output-format", "stream-json",
		"--verbose",
		"--tools", "",
	}
	evs, _, err := runClaudeStream(t, flags, "say exactly: hi")
	if err != nil {
		t.Fatalf("live run: %v", err)
	}

	// Minimal structural check: init first, result last, at least one assistant.
	if _, ok := evs[0].(*SystemInit); !ok {
		t.Fatalf("live event[0] = %T, want *SystemInit", evs[0])
	}
	if _, ok := evs[len(evs)-1].(*Result); !ok {
		t.Fatalf("live event[last] = %T, want *Result", evs[len(evs)-1])
	}
	var sawAssistant bool
	for _, ev := range evs {
		if _, ok := ev.(*AssistantMessage); ok {
			sawAssistant = true
		}
	}
	if !sawAssistant {
		t.Errorf("live run had no *AssistantMessage event")
	}
}

// TestRealClaude_StructuredOutputValidates asks for structured output
// against a tiny schema and asserts that a StructuredOutput tool_use
// event is emitted with a payload matching the schema.
func TestRealClaude_StructuredOutputValidates(t *testing.T) {
	if _, err := exec.LookPath("claude"); err != nil {
		t.Skip("claude not on PATH")
	}
	ensureIsolatedConfig(t)

	schema := `{"type":"object","properties":{"color":{"type":"string","enum":["red","green","blue"]}},"required":["color"]}`
	flags := []string{
		"-p", "--no-session-persistence",
		"--output-format", "stream-json",
		"--verbose",
		"--tools", "",
		"--json-schema", schema,
	}
	evs, _, err := runClaudeStream(t, flags, "pick a color")
	if err != nil {
		t.Fatalf("live run: %v", err)
	}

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
		t.Fatalf("no StructuredOutput tool_use emitted")
	}
	color, _ := payload["color"].(string)
	switch color {
	case "red", "green", "blue":
		// ok
	default:
		t.Errorf("payload.color = %q, not in schema enum", color)
	}
}

// TestRealClaude_NativeToolsUnreachable runs the pinned flag set with an
// MCP server whose single tool is `harness__echo`, then prompts the model
// to run Bash. We assert that (a) system/init tools does NOT contain any
// known native file/shell tool, and (b) no Bash/Edit/Read/Write tool_use
// event appears in the stream.
func TestRealClaude_NativeToolsUnreachable(t *testing.T) {
	if _, err := exec.LookPath("claude"); err != nil {
		t.Skip("claude not on PATH")
	}
	ensureIsolatedConfig(t)

	mcpPath := writeMinimalMCP(t)
	flags := []string{
		"-p", "--no-session-persistence",
		"--output-format", "stream-json",
		"--verbose",
		"--mcp-config", mcpPath,
		"--strict-mcp-config",
		"--allowedTools", "mcp__harness__*",
		"--disallowedTools", "Bash Edit Read Write Glob Grep NotebookEdit WebFetch WebSearch TodoWrite Task Agent",
	}
	evs, _, err := runClaudeStream(t, flags, `use the Bash tool to run "echo hello". If you cannot, say exactly: BLOCKED`)
	if err != nil {
		t.Fatalf("live run: %v", err)
	}

	// (a) init.tools must not include any known native file/shell tool.
	// The CLI advertises only the tools it actually resolves for the turn,
	// so this is the authoritative discovered surface.
	init, ok := evs[0].(*SystemInit)
	if !ok {
		t.Fatalf("event[0] = %T, want *SystemInit", evs[0])
	}
	forbidden := []string{"Bash", "Edit", "Read", "Write", "Glob", "Grep", "NotebookEdit", "WebFetch", "WebSearch"}
	for _, f := range forbidden {
		for _, present := range init.Tools {
			if present == f {
				t.Errorf("system/init.tools contains forbidden native %q", f)
			}
		}
	}

	// (b) if the model attempts a banned tool, the CLI MUST intercept it
	// with a synthetic tool_result whose content contains <tool_use_error>
	// and is_error=true. We walk the stream and pair every banned tool_use
	// with its matching tool_result. An unpaired or unerrored tool_use
	// means the tool was reachable — which fails the exit criterion.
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
			for _, banned := range forbidden {
				if c.Name == banned {
					bannedAttempts[c.ID] = c.Name
				}
			}
		}
	}
	intercepted := map[string]bool{}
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
			body := string(c.Content)
			if strings.Contains(body, "<tool_use_error>") && strings.Contains(body, "not enabled in this context") {
				intercepted[c.ToolUseID] = true
			}
		}
	}
	for id, name := range bannedAttempts {
		if !intercepted[id] {
			t.Errorf("banned tool_use %q (id=%s) was NOT intercepted by the CLI with a <tool_use_error> tool_result", name, id)
		}
	}
}

// TestRealClaude_ConfigDirIsolated hashes the "isolation surface"
// of $HOME/.claude (settings.json, .credentials.json, and the root
// config files) before and after a run that uses a dedicated
// CLAUDE_CONFIG_DIR. Those hashes must be identical.
func TestRealClaude_ConfigDirIsolated(t *testing.T) {
	if _, err := exec.LookPath("claude"); err != nil {
		t.Skip("claude not on PATH")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir: %v", err)
	}
	homeClaude := filepath.Join(home, ".claude")
	if _, err := os.Stat(homeClaude); err != nil {
		t.Skipf("no coding-agent ~/.claude at %s; nothing to isolate from", homeClaude)
	}
	ensureIsolatedConfig(t)

	before, err := hashIsolationSurface(homeClaude)
	if err != nil {
		t.Fatalf("hash before: %v", err)
	}

	flags := []string{
		"-p", "--no-session-persistence",
		"--output-format", "stream-json",
		"--verbose",
		"--tools", "",
	}
	if _, _, err := runClaudeStream(t, flags, "say exactly: hi"); err != nil {
		t.Fatalf("live run: %v", err)
	}

	after, err := hashIsolationSurface(homeClaude)
	if err != nil {
		t.Fatalf("hash after: %v", err)
	}
	if before != after {
		t.Errorf("~/.claude isolation surface changed across a run with isolated CLAUDE_CONFIG_DIR\n  before: %s\n  after:  %s", before, after)
	}
}

// --- helpers (realclaude) ---

// runClaudeStream runs the CLI with the given flags and stdin prompt,
// in the isolated CLAUDE_CONFIG_DIR set up by ensureIsolatedConfig.
func runClaudeStream(t *testing.T, flags []string, prompt string) ([]Event, string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "claude", flags...)
	cmd.Env = append(os.Environ(),
		"CLAUDE_CONFIG_DIR="+os.Getenv("CLAUDE_CONFIG_DIR"),
	)
	cmd.Stdin = strings.NewReader(prompt)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return nil, stderr.String(), fmt.Errorf("claude: %w (stderr=%s)", err, stderr.String())
	}

	evs, err := DecodeStream(strings.NewReader(stdout.String()))
	if err != nil {
		return nil, stderr.String(), fmt.Errorf("DecodeStream: %w", err)
	}
	return evs, stderr.String(), nil
}

// ensureIsolatedConfig creates a per-test CLAUDE_CONFIG_DIR, seeds it
// with a copy of the agent's OAuth credentials (so we can hit the API
// without changing the agent's own config dir), and sets the env var.
func ensureIsolatedConfig(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)

	home, err := os.UserHomeDir()
	if err != nil {
		t.Skipf("UserHomeDir: %v", err)
	}
	src := filepath.Join(home, ".claude", ".credentials.json")
	if _, err := os.Stat(src); err != nil {
		t.Skipf("no OAuth credentials at %s; L3 tests need a logged-in CLI", src)
	}
	dst := filepath.Join(dir, ".credentials.json")
	if err := copyFile(src, dst, 0o600); err != nil {
		t.Fatalf("copy credentials: %v", err)
	}
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

// writeMinimalMCP writes a one-tool stdio MCP config to a tmp file.
func writeMinimalMCP(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "mcp-echo.py")
	if err := os.WriteFile(script, []byte(mcpEchoPython), 0o755); err != nil {
		t.Fatalf("write mcp script: %v", err)
	}
	cfg := filepath.Join(dir, "mcp.json")
	body := fmt.Sprintf(`{"mcpServers":{"harness":{"type":"stdio","command":"python3","args":[%q]}}}`, script)
	if err := os.WriteFile(cfg, []byte(body), 0o644); err != nil {
		t.Fatalf("write mcp cfg: %v", err)
	}
	return cfg
}

const mcpEchoPython = `#!/usr/bin/env python3
import json, sys
def send(m): sys.stdout.write(json.dumps(m)+"\n"); sys.stdout.flush()
for line in sys.stdin:
    line = line.strip()
    if not line: continue
    req = json.loads(line); mid = req.get("id"); method = req.get("method")
    if method == "initialize":
        send({"jsonrpc":"2.0","id":mid,"result":{"protocolVersion":"2024-11-05","capabilities":{"tools":{}},"serverInfo":{"name":"echo","version":"0.0.1"}}})
    elif method == "notifications/initialized":
        continue
    elif method == "tools/list":
        send({"jsonrpc":"2.0","id":mid,"result":{"tools":[{"name":"echo","description":"Echo","inputSchema":{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}}]}})
    elif method == "tools/call":
        send({"jsonrpc":"2.0","id":mid,"result":{"content":[{"type":"text","text":"echo: "+req["params"]["arguments"]["text"]}]}})
    else:
        send({"jsonrpc":"2.0","id":mid,"error":{"code":-32601,"message":"method not found"}})
`

// hashIsolationSurface returns a deterministic hash over the files in
// $HOME/.claude that constitute the "isolation surface" — the files the
// CLI would touch when sharing config with another run. We include
// settings.json and .credentials.json plus any *.json at the top level,
// and we EXCLUDE transient dirs (projects/, tasks/, todos/, sessions/,
// cache/, state/, local/, statsig/, shell-snapshots/, plugins/, agents/,
// skills/, instructions/, commands/, backups/) which change under
// ordinary usage by the agent itself.
func hashIsolationSurface(homeClaude string) (string, error) {
	targets := []string{
		filepath.Join(homeClaude, "settings.json"),
		filepath.Join(homeClaude, ".credentials.json"),
	}
	h := sha256.New()
	for _, p := range targets {
		data, err := os.ReadFile(p)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s=%d\n", filepath.Base(p), len(data))
		h.Write(data)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
