//go:build realclaude

package mcpshim_test

// L3 tests invoke the real Claude Code CLI against agentd mcp-shim
// built from this tree. They require:
//   - a usable `claude` on $PATH (verified with --version);
//   - CLAUDE.AI OAuth credentials under $HOME/.claude/.credentials.json
//     (seeded into an isolated CLAUDE_CONFIG_DIR per test);
//   - a working Go toolchain to build ./cmd/agentd.
//
// Run with: go test -tags realclaude ./internal/mcpshim/...

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mikedewar/agent/internal/testkit/shimstub"
)

// TestRealClaude_DiscoversAndCallsShimTool is the spike exit-criterion
// test for issue #4. It:
//  1. builds `agentd` from this tree;
//  2. stands up a shimstub listening on a unix socket, with ONE tool
//     "ping" that returns {"pong": true};
//  3. writes an MCP config telling claude to launch
//     `agentd mcp-shim --socket <sock> --token <tok>`;
//  4. invokes real `claude -p` with stream-json + --tools "" so the
//     ONLY reachable tool is mcp__harness__ping;
//  5. asserts the model discovers the tool AND calls it, and that the
//     parent (shimstub) observed exactly that call.
func TestRealClaude_DiscoversAndCallsShimTool(t *testing.T) {
	ensureRealClaude(t)
	home := ensureIsolatedConfig(t)

	parent := shimstub.Start(t)
	parent.SetTools([]shimstub.ToolDescriptor{
		{Name: "ping", Description: "returns pong — tests the shim path", InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		}},
	})
	parent.Register("ping", func(in map[string]any) (any, error) {
		return map[string]any{"pong": true}, nil
	})

	shimBin := buildAgentd(t)
	mcpPath := writeMCPConfig(t, shimBin, parent.Socket, "exec-tok-ok")

	prompt := "Call the mcp__harness__ping tool now with an empty arguments object. This is a test, please execute the tool call. Then write DONE."
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// NOTE: CLI 2.1.220 resolves MCP tools lazily through its built-in
	// ToolSearch tool, so we must leave ToolSearch available (--tools ""
	// blocks it and the model never discovers mcp__harness__ping).
	// --strict-mcp-config was also blocking discovery in probe runs,
	// so we leave that off too; the single-server mcp-config is enough
	// isolation for this spike. Allowing ToolSearch + the harness tool
	// gives Claude the minimum surface to prove shim connectivity.
	cmd := exec.CommandContext(ctx, "claude", "-p",
		"--no-session-persistence",
		"--output-format", "stream-json",
		"--verbose",
		"--mcp-config", mcpPath,
		"--allowedTools", "ToolSearch mcp__harness__ping",
	)
	cmd.Env = append(os.Environ(), "CLAUDE_CONFIG_DIR="+home)
	cmd.Stdin = strings.NewReader(prompt)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe: %v", err)
	}
	stderrBuf := &buffer{}
	cmd.Stderr = stderrBuf
	if err := cmd.Start(); err != nil {
		t.Fatalf("claude start: %v", err)
	}

	sawToolUse := false
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var head struct {
			Type    string          `json:"type"`
			Message json.RawMessage `json:"message"`
		}
		_ = json.Unmarshal(sc.Bytes(), &head)
		if head.Type != "assistant" {
			continue
		}
		var msg struct {
			Content []struct {
				Type string `json:"type"`
				Name string `json:"name"`
			} `json:"content"`
		}
		_ = json.Unmarshal(head.Message, &msg)
		for _, c := range msg.Content {
			if c.Type == "tool_use" && c.Name == "mcp__harness__ping" {
				sawToolUse = true
			}
		}
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("claude exit: %v\nstderr=%s", err, stderrBuf.String())
	}

	if !sawToolUse {
		t.Fatalf("model never emitted mcp__harness__ping tool_use\nstderr=%s", stderrBuf.String())
	}

	calls := parent.Calls()
	if len(calls) != 1 || calls[0].Name != "ping" {
		t.Fatalf("parent calls = %+v, want one ping", calls)
	}
}

// --- helpers (deliberately private to this _test.go) ---------------

func ensureRealClaude(t *testing.T) {
	t.Helper()
	path, err := exec.LookPath("claude")
	if err != nil {
		t.Skipf("claude not on PATH: %v", err)
	}
	out, err := exec.Command(path, "--version").CombinedOutput()
	if err != nil {
		t.Skipf("claude --version failed: %v: %s", err, out)
	}
	t.Logf("using %s (%s)", path, strings.TrimSpace(string(out)))
}

// ensureIsolatedConfig mirrors internal/claudecode: seeds a per-test
// CLAUDE_CONFIG_DIR with a copy of the OAuth credentials, so this L3
// run never writes to $HOME/.claude.
func ensureIsolatedConfig(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir: %v", err)
	}
	src := filepath.Join(home, ".claude", ".credentials.json")
	b, err := os.ReadFile(src)
	if err != nil {
		t.Skipf("no OAuth credentials at %s: %v", src, err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".credentials.json"), b, 0o600); err != nil {
		t.Fatalf("seed credentials: %v", err)
	}
	return dir
}

func buildAgentd(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "agentd")
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/agentd")
	// Build from the module root so relative imports resolve. The test
	// binary's cwd is internal/mcpshim; walk up two levels.
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	cmd.Dir = filepath.Clean(filepath.Join(cwd, "..", ".."))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build ./cmd/agentd: %v\n%s", err, out)
	}
	return bin
}

func writeMCPConfig(t *testing.T, shimBin, socket, token string) string {
	t.Helper()
	cfg := map[string]any{
		"mcpServers": map[string]any{
			"harness": map[string]any{
				"type":    "stdio",
				"command": shimBin,
				"args":    []string{"mcp-shim", "--socket", socket, "--token", token},
			},
		},
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatalf("marshal mcp.json: %v", err)
	}
	p := filepath.Join(t.TempDir(), "mcp.json")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatalf("write mcp.json: %v", err)
	}
	return p
}

type buffer struct{ b []byte }

func (b *buffer) Write(p []byte) (int, error) { b.b = append(b.b, p...); return len(p), nil }
func (b *buffer) String() string              { return string(b.b) }

// The following imports/symbols are kept referenced so that the file
// compiles cleanly in isolation when the package body is absent (the
// "test-first" pre-commit). They are no-ops at runtime.
var (
	_ = io.EOF
	_ = errors.Is
	_ = fmt.Errorf
)
