# Claude Code CLI version table

The runtime is pinned against one CLI version at a time. This file records
what each supported version does and the fixtures used to prove it.
Phase 0 / Spike S1: see [issue #3](https://github.com/mikedewar/agent/issues/3)
and plan/architecture.md §1.

| CLI version | Status  | Fixtures dir            | Notes |
|-------------|---------|-------------------------|-------|
| 2.1.220     | pinned  | `testdata/2.1.220/`     | Phase 0 baseline. Captured on Raspberry Pi 5, Linux arm64, 2026-12-28. |

The weekly L3 canary (see plan/testing-strategy.md) re-records the committed
fixtures against the installed CLI. A shape drift opens a `regression` issue
and the version table is updated test-first.

---

## 2.1.220 findings (spike S1)

Captured with:

```
CLAUDE_CONFIG_DIR=<per-run temp dir> \
echo -n "<prompt>" | claude -p \
  --no-session-persistence \
  --output-format stream-json \
  --verbose \
  [--mcp-config <mcp.json> --strict-mcp-config \
   --allowedTools "mcp__harness__*" \
   --disallowedTools "Bash Edit Read Write Glob Grep NotebookEdit WebFetch WebSearch TodoWrite Task Agent" \
  ] \
  [--json-schema '<schema>'] \
  [--append-system-prompt "<prompt>"] \
  [--tools ""]
```

### Invocation flags (arch §1)

Every pinned flag is accepted by `claude --version → 2.1.220 (Claude Code)`
(see `TestRealClaude_InvocationFlagsAccepted`):

| Flag | Shape | Notes |
|---|---|---|
| `-p` | required | Headless mode. |
| `--no-session-persistence` | **new; use it** | Not in arch §1 but critical: without it the CLI persists sessions in `CLAUDE_CONFIG_DIR` and `/resume` picks them up. Pair with `--output-format stream-json`. |
| `--output-format stream-json` | required | One JSON event per line on stdout. |
| `--verbose` | required to enable stream-json with `-p` | CLI rejects stream-json without it. |
| `--mcp-config <path>` | accepts one or more space-separated files or JSON strings | |
| `--strict-mcp-config` | required | Without it, user-level and project-level MCP configs are also loaded. |
| `--allowedTools` | accepts glob `mcp__<server>__*` and bare tool names (space or comma separated) | |
| `--disallowedTools` | takes the same syntax | See the "native tools" note below — this is **necessary but not sufficient**. |
| `--append-system-prompt <string>` | accepted | |
| `--json-schema <json>` | accepted | Rides on a synthetic `StructuredOutput` tool_use; see below. |
| `--tools ""` | **accepted; useful** | Not in arch §1. Explicitly disables every built-in tool (narrower than `--disallowedTools`, which only names some). Paired with `--strict-mcp-config` this is the cleanest knob. |
| `--bare` | **do not use** for the runtime | Bypasses OAuth and keychain; requires `ANTHROPIC_API_KEY`. Fine for sandboxed testing, not for a logged-in Claude.ai runtime. |

### Stream-json event types

Captured transcripts: `say-hi`, `structured-output`, `mcp-tool-call`,
`native-tool-blocked`, `quota-exhausted`. Each is one line per event; every
line is a JSON object with a `type` field.

| `type` | Subtypes seen | Notes |
|---|---|---|
| `system` | `init` | First event; carries `claude_code_version`, `session_id`, `model`, `tools`, `mcp_servers`, `permissionMode`, `apiKeySource`, `cwd`, `capabilities`, `memory_paths`. |
| `rate_limit_event` | — | Emitted at least once per turn. Shape: `{"rate_limit_info": {"status": "allowed"|"exhausted"|..., "resetsAt": <unix seconds>, "rateLimitType": "five_hour", "overageStatus": "allowed"|"rejected", "overageDisabledReason": "out_of_credits"|..., "isUsingOverage": bool}, "uuid": "...", "session_id": "..."}`. |
| `assistant` | — | `message.content[]` holds `text`, `tool_use`, or `thinking` parts. |
| `user` | — | Synthetic tool-result turns. `message.content[]` holds `tool_result` and `tool_reference` parts. |
| `result` | `success`, `error_during_execution` | Final event. Carries `is_error`, `stop_reason`, `duration_api_ms`, `num_turns`, `total_cost_usd`, `usage`, `permission_denials`, `terminal_reason`, `result` (free text when error). |

### Structured output

`--json-schema '<schema>'` does **not** emit the JSON object as an
`assistant` text event. Instead it emits:

1. `assistant.message.content[0] = tool_use(name="StructuredOutput", input=<object>)`
2. `user.message.content[0] = tool_result(tool_use_id=<same>, content="Structured output provided successfully")`
3. `result.subtype = "success"`

The Go router consumes the `input` of the StructuredOutput tool_use event.

### Native tools "unreachable"

- `--disallowedTools "Bash ..."` does NOT stop the model emitting a `tool_use`
  for a banned tool. It stops the CLI from executing it. The CLI replies to
  the model with a synthetic `tool_result` whose `content` string is:

  `"<tool_use_error>Error: No such tool available: Bash. Bash exists but is not enabled in this context. Use one of the available tools instead.</tool_use_error>"`

  and `is_error: true`. The turn then continues.

- `--tools ""` and `--strict-mcp-config` together produce a clean
  `system/init.tools = []`. Confirmed in `say-hi.jsonl`. This is the
  mechanism the runtime's startup self-test uses.

- Exit criterion "native file/shell tools unreachable" is verified by TWO
  checks in `TestRealClaude_NativeToolsUnreachable`:
  1. `system/init.tools` does not contain any of
     `{Bash, Edit, Read, Write, Glob, Grep, NotebookEdit, WebFetch, WebSearch}`.
  2. If the model DOES emit a banned `tool_use`, it MUST be paired with a
     CLI-synthesised `tool_result` containing `<tool_use_error>`.

- The `init.tools` list for the arch §1 invocation that leaves MCP tools
  allowed is: `['CronCreate', 'CronDelete', 'CronList', 'DesignSync',
  'EnterWorktree', 'ExitWorktree', 'Monitor', 'PushNotification',
  'RemoteTrigger', 'ReportFindings', 'ScheduleWakeup', 'SendMessage',
  'Skill', 'TaskCreate', 'TaskGet', 'TaskList', 'TaskOutput', 'TaskStop',
  'TaskUpdate', 'ToolSearch']`. These are harness-level deferred/task
  tools, not file/shell. They ride on top of MCP tools. **Arch §1's
  disallowedTools list is incomplete**: a full list should also include
  `TodoWrite Task Agent CronCreate CronDelete CronList DesignSync
  EnterWorktree ExitWorktree Monitor PushNotification RemoteTrigger
  ReportFindings ScheduleWakeup SendMessage Skill TaskCreate TaskGet
  TaskList TaskOutput TaskStop TaskUpdate ToolSearch`, or equivalently
  `--tools ""` and lean on `--strict-mcp-config`.

### Quota / usage-limit error

Not triggered on demand in this spike (would require burning credits).
From the observed `rate_limit_event` shape in `say-hi.jsonl` and
`mcp-tool-call.jsonl` under an `allowed` run:

```json
{"type":"rate_limit_event",
 "rate_limit_info":{"status":"allowed",
                    "resetsAt":1798462800,
                    "rateLimitType":"five_hour",
                    "overageStatus":"rejected",
                    "overageDisabledReason":"out_of_credits",
                    "isUsingOverage":false},
 "uuid":"...","session_id":"..."}
```

The pinned shape (committed in `testdata/2.1.220/quota-exhausted.jsonl`)
assumes `status: "exhausted"` on an exhausted window. The reset time IS
**reliably present** in the rate_limit_event (`resetsAt`, Unix seconds),
regardless of whether a result event also emits a human-readable
"resets at …" string.

**Exit code / stderr**: when `-p` is invoked with bad flags or no stdin,
the CLI writes `Error: <message>` to **stderr** and exits with code 1.
This is not a stream-json event; the Go adapter must check both
channels. No `type:"error"` stream-json event has been observed.

### Headless auth on Raspberry Pi OS (arm64)

- OAuth / Claude.ai: the installed CLI reads `$CLAUDE_CONFIG_DIR/.credentials.json`.
  Setting `CLAUDE_CONFIG_DIR` to a per-process temp dir and seeding it with
  a copy of the agent's credentials isolates the runtime from the coding
  agent's config. Proven by `TestRealClaude_ConfigDirIsolated`: running the
  CLI against the isolated dir leaves `$HOME/.claude/settings.json` and
  `$HOME/.claude/.credentials.json` byte-for-byte identical.
- API-key mode: `--bare` plus `ANTHROPIC_API_KEY` works fully offline from
  OAuth but is **not** the chosen runtime path (loses Claude.ai quota).
- `apiKeySource: "none"` in `system/init` is normal for an OAuth run.

### Startup self-test

The session refuses to start if a native file/shell tool is reachable.
The self-test invocation is:

```
echo -n "." | claude -p --no-session-persistence --output-format stream-json \
  --verbose [arch §1 flags] --tools ""
```

Decode the first event, assert `type == "system/init"`, and reject on any
of `{Bash, Edit, Read, Write, Glob, Grep, NotebookEdit, WebFetch,
WebSearch}` in `init.tools`. Captured end-to-end in
`TestRealClaude_NativeToolsUnreachable`.

---

## Fixture redaction

Captured transcripts are passed through a deterministic redactor before
commit. Fields replaced:

- `session_id`, `uuid`, `request_id` → `ssn_FIXED`, `uuid_FIXED`, `req_FIXED`
- `id` beginning `toolu_` / `msg_` → fixed suffix
- `timestamp` → `2026-01-01T00:00:00.000Z`
- `resetsAt` → `1700000000`
- `duration_api_ms`, `total_cost_usd` → `0`
- `cwd`, `memory_paths` → fixture paths
- `slash_commands`, `agents`, `skills`, `plugins` → `[]` (host-environmental; not part of the contract)
- `modelUsage` → `{}`

The redactor source is in the recordfixtures tool (tools/recordfixtures/,
added separately by #57).
