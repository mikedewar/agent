# internal/testkit

Fixtures and fakes used by every other package's tests. Nothing here is linked
into the production binaries.

## What's in here

| Path | What it does |
|------|-------------|
| `embeddednats/` | Starts an in-process NATS JetStream server on a random port with a per-test `StoreDir`. Exposes `Start(tb) *Server` with `URL`, `StoreDir`, `Close()`, and `Restart()` so tests can exercise reconnect behaviour against a real NATS, not a mock. |
| `fakeclaude/` | Builds and runs a fake Claude Code CLI binary. Tests write a scenario JSON file, call `fakeclaude.Build(t)` to get a cached binary path, then exec it with real `claude -p …` flags. The fake emits newline-delimited stream-json identical in shape to the real CLI and dials the MCP socket on `tool_use` events. |
| `fakeclaude/scenario/` | The on-disk scenario schema. One struct for the whole document, tagged-union `Event` types, and a terminal `Outcome`. `Validate()` rejects malformed scenarios so tests fail with a clear message instead of a mysterious stream. |
| `fakeclaude/cmd/fakeclaude/` | The fake binary itself. Reads `FAKECLAUDE_SCENARIO`, dials `FAKECLAUDE_MCP_SOCKET` on tool_use, replays events, exits with the code for `Outcome.Kind`. |
| `shimstub/` | A tiny stand-in for the real MCP shim that will land in Phase 1 (issue #9). Listens on a unix socket, accepts the same `{id,method,name,input}` / `{id,result\|error}` wire protocol the real shim will speak, and records every call so tests can assert dispatch. |
| `fixtures/` | Loads recorded stream-json transcripts under `testdata/fixtures/<cli-version>/<name>.jsonl`. Tests diff fakeclaude output against these so a change in the real CLI's wire shape shows up as a failing fixture rather than silent drift. |
| `testdata/fixtures/<cli-version>/*.jsonl` | Captured transcripts. One line per event. Re-record with `go run ./tools/recordfixtures` against a real `claude -p` run. |

## How a typical component test uses it

```go
func TestMyComponent(t *testing.T) {
    ns := embeddednats.Start(t)              // real NATS, random port
    shim := shimstub.Start(t)                // MCP shim stand-in
    shim.Register("read_file", func(in map[string]any) (any, error) {
        return map[string]any{"content": "hi"}, nil
    })

    s := scenario.Scenario{
        SessionID: "sess-42",
        Events: []scenario.Event{
            {Kind: "tool_use", ToolName: "read_file", ToolInput: map[string]any{"path": "/etc/hosts"}},
        },
        Outcome: scenario.Outcome{Kind: "ok"},
    }
    bin := fakeclaude.Build(t)
    // ...exec bin with claude -p flags, FAKECLAUDE_SCENARIO and
    // FAKECLAUDE_MCP_SOCKET pointing at shim.Socket, assert on stdout.
    _ = ns
    _ = bin
}
```

## Conventions

- Every helper takes `testing.TB` and schedules teardown via `t.Cleanup`;
  callers do not call `Close()` themselves.
- No network: everything binds to `127.0.0.1` or a unix socket under
  `t.TempDir()`.
- No wall-clock sleeps in production code paths; `scenario.sleep_ms` exists
  only for deterministic ordering tests and is used sparingly.
- Fixtures are version-pinned by CLI version so an upstream wire format
  change is a loud `go test` failure, not silent drift.
