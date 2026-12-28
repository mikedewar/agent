# internal/mcpshim — design notes (Phase 0 Spike S2 / issue #4)

The shim is the stdio child process `claude` spawns via its MCP config:

```
agentd mcp-shim --socket <parent.sock> --token <exec-token>
```

It forwards every tool call Claude issues over a unix-domain socket to
the parent worker. This document pins the wire format and the minimal
identity binding the spike enforces. Phase 1 (issue #9) fattens the
identifiers into the real `(session_id, execution_id, call_id)` tuple
described in `plan/architecture.md §2`.

## Process shape

```
 claude  <--- stdio (MCP, JSON-RPC 2.0) --->  agentd mcp-shim
                                                       |
                                       unix socket (newline-JSON)
                                                       v
                                               agent worker
                                             (parent process)
```

- The shim speaks MCP on stdin/stdout via `github.com/modelcontextprotocol/go-sdk`.
- The parent listens on a per-execution unix socket and speaks the
  tiny line-delimited JSON protocol below. In Phase 0 the "parent" is
  `internal/testkit/shimstub`; in Phase 1 it will be the worker.
- Both the socket path and the token are injected on the command line
  by whoever launches `claude`. Claude never sees the token.

## Parent-socket protocol

Newline-delimited JSON, one object per line, both directions.

### `hello`

Shim → parent (**always the first line**):
```json
{"method":"hello","token":"<execution-token>"}
```
Parent → shim:
```json
{"result":"ok"}
```
or:
```json
{"error":"bad token"}
```

The token is a per-execution opaque string minted by the worker when it
launches claude. The parent rejects the hello (and closes the socket)
if the token doesn't match the one it minted. This is the spike's only
auth boundary: it binds this shim process to this execution and nothing
else.

### `tools/list`

Shim → parent (once, immediately after hello):
```json
{"id":"shim-1","method":"tools/list"}
```
Parent → shim:
```json
{"id":"shim-1","result":[
  {"name":"read_file","description":"…","inputSchema":{"type":"object",…}},
  …
]}
```

Each entry becomes a dynamic tool registered on the MCP server. The
`inputSchema` is forwarded verbatim; the MCP SDK's `Tool.InputSchema`
is `any`, so a map survives the round-trip without translation.

### `tools/call`

For each MCP `tools/call` the model issues:

Shim → parent:
```json
{"id":"shim-<N>","method":"tools/call","name":"<tool>","input":{...}}
```
Parent → shim:
```json
{"id":"shim-<N>","result":<any>}
```
or:
```json
{"id":"shim-<N>","error":"<message>"}
```

- `result` may be a string (passed through as `TextContent`) or a JSON
  object/array (surfaced as both `StructuredContent` and a text blob
  — modern claude prefers the former).
- `error` becomes an `IsError: true` `CallToolResult` with the message
  as `TextContent`. This is the "structured error" path.

## IDs and (session_id, execution_id, call_id) binding — spike form

The spike uses a **single opaque id** (`shim-1`, `shim-2`, …) assigned
by the shim. It is scoped to one shim instance because:

- One shim → one execution → one parent socket.
- The shim owns the whole conversation on that socket and demuxes
  replies back to the pending in-flight callers by this id.
- Nothing else ever reads that socket.

Phase 1 will fatten this into the three-level tuple without changing
the wire shape — just the id string. The mapping planned for Phase 1:

| spike | phase 1                                              |
|-------|------------------------------------------------------|
| `shim-<N>` request id   | `<execution_id>:<call_id>`                 |
| socket path (per-exec)  | `<worker-socket-dir>/<execution_id>.sock`  |
| token (per-exec)        | HMAC over `(session_id, execution_id, ts)` |

- **session_id** is bound on the socket by the worker (the parent
  already knows which session this execution belongs to; the shim
  never sees it and never needs to).
- **execution_id** is bound by the socket path and the token. The
  worker verifies them together on hello.
- **call_id** is minted by the shim per `tools/call`. The worker uses
  the pair `(execution_id, call_id)` as its journal key.

Keeping the spike id opaque means the Phase 1 upgrade is a format
change at the ends of the wire — no shim-side logic changes.

## Disconnect semantics

The shim is designed to **never leave a `tools/call` hanging**:

- If hello fails, the shim latches `closed=true`. No tools are
  registered. The MCP server still comes up so claude can `initialize`
  and surface the empty catalog.
- If the parent socket closes mid-call, every pending `tools/call`
  wakes with a synthetic `{"id":…,"error":"mcpshim: parent
  disconnected"}` reply, which the handler translates into an
  `IsError:true` `CallToolResult`. Claude sees a tool error, not a
  transport failure.
- If the stdio peer (claude) closes, `server.Run` returns and the
  shim exits cleanly. The worker will notice the socket close.

Timeouts are bounded by `Config.DialTimeout` (default 3s, hello +
tools/list) and `Config.CallTimeout` (default 60s, each tools/call).

## Testing

- **L1** (`shim_test.go`): drives the shim in-process via
  `mcp.NewInMemoryTransports()`, with `shimstub` as the "parent". Four
  tests cover the happy path (list + call), wrong-token rejection, and
  mid-call parent disconnect.
- **L3** (`realclaude_test.go`, `//go:build realclaude`): spawns the
  built `agentd mcp-shim` from a real `claude -p`. Verifies the model
  emits `mcp__harness__ping` tool_use *and* the parent observes the
  call. Requires claude on PATH + usable OAuth credentials; skipped
  otherwise.

Known gotchas captured during the spike:

- `--tools ""` disables the CLI's internal `ToolSearch`, which is how
  claude discovers MCP tools lazily. Without ToolSearch the model
  never sees `mcp__harness__ping`. The L3 test allows
  `ToolSearch mcp__harness__ping`.
- `--strict-mcp-config` on CLI 2.1.220 also suppresses discovery in
  the no-`--tools` path. Left off.
- MCP SDK `Tool.InputSchema` is `any`; passing a `map[string]any`
  works. The `jsonschema.Schema` type lives at
  `github.com/google/jsonschema-go/jsonschema`, not under the MCP SDK
  module; we avoid the dep.

## Not in this spike

- Multiple concurrent executions / shim pooling (one shim per claude
  invocation; worker owns the pool).
- Auth beyond `hello` token (claims, rotation, HMAC).
- Resources or prompts (tools-only).
- Journal-side `(session_id, execution_id, call_id)` writes — that's
  Phase 1 §2.
