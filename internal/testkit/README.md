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
| `clock/` | Deterministic clock + token source for tests that need to assert exact timestamps/ULIDs/IDs. See `clock.FixedClock` and `clock.SequenceIDs`. |
| `sqlitetest/` | Per-test SQLite databases (`modernc.org/sqlite`, WAL, foreign keys). `Open(tb)` returns a `*DB` under `t.TempDir()`; `OpenShared(tb, orig)` returns a second handle at the same path for multi-process-style tests; `ApplyMigrations(tb, db, fs.FS)` runs every `*.sql` in lexical order. |
| `natstest/` | JetStream stream/consumer assertions. `Expect(tb, nc, stream).MessageCount(n).Pending(consumer, n).Redeliveries(consumer, n).EveryMessageHasMsgID()` chained via `*Expecter`; each failure uses `tb.Errorf` so callers see every mismatch. |
| `journaltest/` | Append-only in-memory event log + sequence matchers. `Journal.Add(kind, fields)` records; `ExactSequence(tb, j, kinds...)` requires an exact match; `SequenceInOrder(tb, j, kinds...)` requires each kind appears in order, extras allowed. |
| `subjectspy/` | Subscribes to `>` on a NATS connection and records every published subject + headers. Used to prove control subjects don't leak onto the public bus. `AssertNoSubjectMatching` understands NATS wildcards. |
| `crash/` | Named fault-injection registry. `crash.Point("name")` is a no-op in the default build; under `-tags=crashtest` it aborts via `os.Exit(139)` when `SetArmed("name")` has been called. `NewHarness(tb, binPath).RunToPoint("name")` runs a prebuilt binary with `FAULT_POINT=name` and asserts non-zero exit; `Restart()` runs it with no fault and asserts clean exit. |
| `leakcheck/` | `NewTracker(tb).Track(cmd)` records subprocesses and `Assert` (auto-scheduled on `t.Cleanup`) fails if any are still alive. `AssertNoLeakedGoroutines(tb)` wraps `go.uber.org/goleak` for one-line goroutine-leak checks; `MustCheckNow(tb)` runs the check immediately as a sync point for tests that can't rely on cleanup order. |
| `quarantine/` | `quarantine.Quarantine(tb, issue, deadline)` records the record then skips the test with a visible issue/deadline so quarantined tests show up as skipped rather than silently failing or passing. |
| `fakeclaude/scenario/dsl/` | Fluent builder for multi-turn scenarios. `New(sessionID).Turn().AssistantText(…).ToolUse(…).EndOK()` → `Turns()` returns a `[]scenario.Scenario`, one per `Turn()`. `.Crash(code)` injects a mid-stream crash; `.SleepMs(ms)` injects a stall; `.EndQuotaExhausted(reset)` / `.EndCrash(code)` set terminal outcomes. |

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
