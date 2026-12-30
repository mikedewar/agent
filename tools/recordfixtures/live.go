package recordfixtures

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// LiveRecorder drives the real `claude` CLI and returns a
// redacted stream-json transcript for one Scenario.
//
// It is intentionally minimal: it does NOT manage credentials,
// NOR enforce the per-run invocation budget — those are the
// caller's job (tools/canary). The one responsibility here is
// "run the CLI with these flags, pipe this prompt, redact,
// return bytes".
type LiveRecorder struct {
	// Binary is the `claude` binary path. Defaults to "claude".
	Binary string
	// ConfigDir is the CLAUDE_CONFIG_DIR passed to the CLI. Required:
	// the live-CLI tests (see realclaude_test.go) enforce that the
	// canary MUST use an isolated config dir so it doesn't mutate the
	// agent's own ~/.claude. An empty value is rejected so a careless
	// caller can't accidentally run against the agent config.
	ConfigDir string
	// Env is extra env vars the CLI needs (merged on top of os.Environ).
	Env []string
}

// Record runs scenario under the real CLI and returns the redacted
// stream-json bytes.
func (r *LiveRecorder) Record(ctx context.Context, scenario Scenario) ([]byte, error) {
	if r.ConfigDir == "" {
		return nil, fmt.Errorf("recordfixtures: ConfigDir is required (refusing to run against the default CLAUDE_CONFIG_DIR)")
	}
	bin := r.Binary
	if bin == "" {
		bin = "claude"
	}
	flags := scenario.Flags
	var cleanup func()
	if scenario.NeedsMCP {
		cfgPath, cu, err := writeMinimalMCP()
		if err != nil {
			return nil, fmt.Errorf("mcp config: %w", err)
		}
		cleanup = cu
		flags = append([]string(nil), scenario.Flags...)
		for i, f := range flags {
			if f == "{MCP_CONFIG}" {
				flags[i] = cfgPath
			}
		}
	}
	if cleanup != nil {
		defer cleanup()
	}

	cmd := exec.CommandContext(ctx, bin, flags...)
	cmd.Env = append(append([]string{}, os.Environ()...), "CLAUDE_CONFIG_DIR="+r.ConfigDir)
	cmd.Env = append(cmd.Env, r.Env...)
	cmd.Stdin = strings.NewReader(scenario.Prompt)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("claude: %w (stderr=%s)", err, stderr.String())
	}
	return RedactStream(stdout.Bytes())
}

// writeMinimalMCP writes a one-tool stdio MCP config to a fresh tmp
// dir and returns the config path plus a cleanup fn. It mirrors the
// helper in internal/claudecode/realclaude_test.go.
func writeMinimalMCP() (string, func(), error) {
	dir, err := os.MkdirTemp("", "recordfixtures-mcp-")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }

	script := filepath.Join(dir, "mcp-echo.py")
	if err := os.WriteFile(script, []byte(mcpEchoPython), 0o755); err != nil {
		cleanup()
		return "", nil, err
	}
	cfg := filepath.Join(dir, "mcp.json")
	body := fmt.Sprintf(`{"mcpServers":{"harness":{"type":"stdio","command":"python3","args":[%q]}}}`, script)
	if err := os.WriteFile(cfg, []byte(body), 0o644); err != nil {
		cleanup()
		return "", nil, err
	}
	return cfg, cleanup, nil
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

// WriteFixture atomically writes redacted bytes to outPath, creating
// parent directories as needed. The weekly canary calls this after
// Record to persist fresh fixtures when it also updates the baseline.
func WriteFixture(outPath string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	tmp := outPath + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, bytes.NewReader(data)); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, outPath)
}
