# internal/claudecode

A thin, version-aware adapter around the Claude Code CLI.

- **What it covers now (Phase 0 / Spike S1):** typed decoding of
  stream-json events + an error classifier. See
  [VERSIONS.md](VERSIONS.md) for the pinned CLI contract and
  `testdata/<cli-version>/` for captured fixtures.
- **What's next (Phase 1):** turn runner, prompt builder, journal
  publisher. Those build on the types here; the fixtures become the
  regression surface.

## Invocation contract (CLI 2.1.220)

Per turn:

```
echo -n "<prompt>" | claude -p \
  --no-session-persistence \
  --output-format stream-json \
  --verbose \
  --mcp-config <generated.json> \
  --strict-mcp-config \
  --allowedTools "mcp__harness__*" \
  --disallowedTools "<complete native-tool list>" \
  --append-system-prompt "<runtime system prompt>"
```

Full reasoning — including why `--no-session-persistence` and `--tools ""`
belong on the line even though arch §1 doesn't list them — is in
[VERSIONS.md](VERSIONS.md).

## Stream-json events

Five concrete types (see [streamjson.go](streamjson.go)):

- `*SystemInit` — the `{"type":"system","subtype":"init",...}` event.
- `*RateLimit` — `rate_limit_event`; carries `ResetsAt` as a `time.Time`.
- `*AssistantMessage` — `{"type":"assistant",...}`; `Content[]` is a
  union of text / tool_use / thinking.
- `*UserMessage` — `{"type":"user",...}`; synthetic tool-result turns.
- `*Result` — `{"type":"result","subtype":"success|error_during_execution",...}`.

Unknown types decode into `*Unknown` so the weekly canary spots drift.

## Classifier

`ClassifyRun(events) → {Kind, ResetAt, Reason}`, one of:

- `ClassOK` — turn succeeded.
- `ClassQuotaExhausted` — rate-limit event with `status="exhausted"` **or**
  a result-error mentioning usage/rate/quota. `ResetAt` is from the most
  recent `rate_limit_event.resetsAt` (Unix seconds).
- `ClassAuthError` — result-error mentioning authentication / not logged in.
- `ClassTransient` — stream truncated before a `result` event.
- `ClassFatal` — any other result-error.

## Test levels

- **L0** (`go test ./internal/claudecode/...`): decoding and classifier
  against the committed fixtures.
- **L3** (`go test -tags realclaude ./internal/claudecode/...`): invokes
  the installed `claude` binary with a per-test `CLAUDE_CONFIG_DIR`,
  seeded from `$HOME/.claude/.credentials.json`. Skips if no credentials.
  Budget: five scenarios ≈ 25 s total on a Pi 5.
