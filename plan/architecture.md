# Architecture & component designs

Part of the [implementation plan](README.md).

## 1. Claude Code adapter (`internal/claudecode`)
- Invocation per turn: `claude -p --output-format stream-json --verbose --mcp-config <generated.json> --strict-mcp-config --allowedTools "mcp__harness__*" --disallowedTools <all native tools> --append-system-prompt …`, with the prompt on stdin. **Exact flags must be verified against the deployed CLI (2.1.x)** in spike S1 and pinned in a version table.
- Parses stream-json events into typed events (assistant text, tool_use, tool_result, result/usage, error), and every event is journaled.
- Error classifier → `{ok, quota_exhausted(reset_at?), auth_error, transient, fatal}`. Reset-time extraction happens only when the CLI output reliably contains one; otherwise `reset_at=unknown`.
- Startup self-test: a short scripted invocation that lists effective tools. Diagnostics are recorded. If any native file or shell tool is reachable, the session refuses to start.
- Never uses Anthropic API keys; the environment passed to `claude` is constructed explicitly.
- Structured output mode for the router (JSON schema), validated in Go.

## 2. MCP tool path (`internal/mcpshim`, `internal/tools`)
- `claude` spawns `agentd mcp-shim --socket <path> --token <exec-token>` over stdio.
- The shim is stateless. It forwards `tools/list` and `tools/call` to the worker over a per-execution unix socket and holds no policy (doc: "must not become a second source of policy").
- The worker binds each request to `(session_id, execution_id, call_id)`, validates it against the registry JSON schema, checks policy, executes, journals (request → authz → start → completion/uncertain), and returns a structured result.
- Late results after cancellation are discarded by the execution-token check.
- File tools: path resolution with `filepath.EvalSymlinks` + prefix check against the workspace, done on every path component. Size and type limits. Atomic write (temp + rename).
- `run_command`: `exec.CommandContext` with `Setpgid`, killing the whole process group on timeout or cancel. Constructed env, cwd = workspace, stdout and stderr captured separately with truncation markers, configurable denylist. Runs as a dedicated low-privilege user (`agent-tools`) on the Pi.
- Crash during a side-effecting call ⇒ on recovery the journal has `started` without `completed`, so the call is marked `uncertain` and surfaced. It is never retried automatically.

## 3. Session actor (`internal/session`)
- Outer loop: fetch 1 from `SESSION_<id>_INBOX` (pull, `MaxAckPending=1`), dedupe on message ID, run the turn, then ack only after the durable commits (WM commit → conversation persist → outbox publish with `Nats-Msg-Id` → journal `turn_completed` → ack).
- State machine: `idle → working → (waiting_for_tool) → idle`, plus `waiting_for_quota`, `waiting_for_retry`, `blocked`, `unavailable`. Transitions are published to `agent.system.events` and journaled.
- **Long holds without dead-lettering:** while in `waiting_for_quota`, the actor stops fetching and keeps the in-flight message alive with periodic `InProgress()` (every AckWait/2). Inbox consumers use `MaxDeliver=-1`, and a harness-level failure counter in SQLite (non-quota failures only) decides dead-lettering. This is validated in spike S3.
- Recovery on start: read the journal tail. If the last turn has no `turn_completed`, reconcile it (WM revision present? output published? uncertain tools?) and resume or complete the turn idempotently.

## 4. Conversation store & prompt rebuild (`internal/convo`) — D1
- SQLite `conversation_entries` (session, seq, role, content, tool summaries, execution_id, journal_seq) plus `checkpoints` (summary text, covers up to seq N, journal_seq).
- The prompt builder assembles, in order: system prompt, session instructions, the world-model context block (§5), the latest checkpoint summary, recent entries verbatim, then the new message. Tool results from earlier turns are reduced to summaries.
- Token budget from a configurable estimate. When it's exceeded, a **compaction turn** (a separate `claude -p` call) produces a new checkpoint. It's journaled, and it's rebuildable because it's derived from the journal.
- `agentd worker rebuild-convo --session X` rebuilds the conversation tables from the journal, which proves the "rebuildable/verifiable" requirement.

## 5. World model: RDF + SHACL (`internal/worldmodel`, `internal/shacl`) — D2–D4
- Base vocabulary `agent:` (in Turtle, versioned): `agent:Entity`, `agent:Decision`, `agent:Observation`, `agent:source`, `agent:confidence` (xsd:decimal 0–1), `agent:epistemicStatus` (`user_asserted | tool_observed | inferred_by_agent | hypothesis | superseded`), `agent:validFrom/validTo`, `agent:learnedAt` (xsd:dateTimeStamp), `agent:supersededBy`. Classes are plain `rdfs:Class` / `rdf:type`, with no OWL semantics.
- **Base SHACL shapes** enforce provenance and confidence on facts, datatypes and timezone-aware timestamps, the epistemic-status enumeration, and IRIs in the session namespace. Sessions can add domain shapes; they are stored per session and edited via admin only.
- SHACL Core subset implemented: `sh:NodeShape`, `sh:PropertyShape`, `sh:targetClass`, `sh:targetNode`, `sh:targetSubjectsOf`, `sh:path` (predicate and inverse only), `sh:minCount`, `sh:maxCount`, `sh:datatype`, `sh:class`, `sh:nodeKind`, `sh:in`, `sh:pattern`, `sh:minLength`, `sh:maxLength`, `sh:minInclusive`, `sh:maxInclusive`, `sh:node`, `sh:hasValue`, `sh:closed`. Produces a validation report (focus node, path, message) that is returned to Claude as the tool error so it can fix the candidate.
- `update_world_model(turtle, base_revision)` checks, in order: parse, session-namespace ownership, SHACL validation, base_revision equals current. It then **stages** the candidate (last call wins) and commits at turn end in one SQLite transaction: `wm_revisions(session, rev, turtle, sha256, schema_version, execution_id, journal_seq, created_at)` and `wm_current`.
- The context summariser groups triples by type, renders a compact list of entities, facts and relationships with IRIs, and records the revision used.
- Crash consistency: on recovery, compare `wm_current.rev/hash` with the journal's last `wm_committed` event and write the missing journal event if needed. A newer valid revision is never rolled back.

## 6. Messaging (`internal/bus`)
| Stream | Subjects | Retention | Notes |
|---|---|---|---|
| `INGRESS` | `agent.ingress` | WorkQueue | durable `router` consumer |
| `ROUTER` | `agent.router.events`, `agent.router.decisions` | Limits | observational |
| `SESSIONS_CTL` | `agent.sessions.create`, `agent.sessions.delete` | WorkQueue | worker consumes |
| `SESSION_<id>_INBOX` | `agent.sessions.<id>.inbox` | WorkQueue | one durable consumer, MaxAckPending=1 |
| `SESSION_<id>_JOURNAL` | `agent.sessions.<id>.journal` | Limits (size/age by config) | observational consumers only |
| `OUTBOX` | `agent.notifications`, `agent.client.outbox.>` | Limits | API serves SSE from stream sequence ⇒ resumable cursor |
| `SCHED` | `agent.scheduler.events`, `agent.scheduler.commands` | Limits / WorkQueue | |
| `SYSTEM` | `agent.system.events` | Limits | lifecycle |
| `DLQ` | `agent.dlq.>` | Limits | admin-inspectable |

Every publish sets `Nats-Msg-Id = stable message ID` (broker dedup window), and consumers also keep a `processed_messages` table for dedup beyond that window. `nats-server` listens on loopback only.

## 7. Router (`internal/router`)
- Pipeline: explicit session reference / pin header (`X-Agent-Pin`) ⇒ deterministic route. Otherwise a Claude structured-output call (schema `{outcome: route|create|clarify, session_id?, question?, confidence}`) whose input is the message, session descriptions and recent context.
- `create` ⇒ publish to `agent.sessions.create` with defaults. `clarify` ⇒ publish a question to the client outbox. Low confidence ⇒ clarify.
- Acks ingress only after the decision and the destination publish are durable.
- Quota: local `waiting_for_quota`. Holds the unacked ingress message via `InProgress()` and stops fetching. Waits until reset + 60 s plus jitter, runs a probe call, and then retries the original message first. Sends one user notification. Publishes no control messages.

## 8. Scheduler (`internal/scheduler`)
- SQLite: `schedules` (definition: one-off or cron + IANA TZ, target, content, expiry, creator, status) and `occurrences` (schedule_id, due_at, status: pending|delivered|skipped|failed, msg_id).
- Deterministic message ID = `sched:<schedule_id>:<due_at>` ⇒ duplicate delivery is impossible across restarts.
- On startup, past-due recurring occurrences are recorded as `skipped` and the next future one is scheduled. Past-due one-off messages within their expiry are delivered (one-off ≠ backlog).
- Commands arrive over `agent.scheduler.commands` from worker tools and admin, with permission checks for cross-session targets.

## 9. Client API (`agentd api`) and Rex client (`agent`)
**API (HTTPS on tailnet):**
- `POST /v1/messages` (idempotency key, returns correlation ID).
- `GET /v1/stream?cursor=` (SSE; `Last-Event-ID` = OUTBOX/journal sequence).
- `GET /v1/sessions`, `GET /v1/sessions/{id}` (inbox and journal stats from JetStream).
- `GET /v1/sessions/{id}/timeline?cursor=` (SSE from journal).
- `GET /v1/sessions/{id}/world-model` (Turtle and a parsed tree JSON, live via SSE on commit).
- `POST /v1/sessions` (create with defaults).
- `GET/PUT /v1/routing` (auto or pinned; persisted server-side per client).

Bearer token per client, rate limits, server-side validation. No NATS, files or DB exposure.

The client is plain Go, built and unit-tested on the Pi and cross-compiled for `darwin/arm64`. Only checks that need the Rex app are handed to the local agent (see [development-environment.md](development-environment.md)).

**Client panes, built on Rex primitives (D5):**
| Pane | Program | Kind |
|---|---|---|
| Chat (main, the only input) | `agent chat` | line REPL (readline-style), header shows `→ auto` or `→ pinned: <id>`; commands `/pin <id>`, `/auto`, `/new` |
| Sessions | `agent sessions` | ANSI table, redrawn on SSE events; inbox vs journal columns |
| Timeline | `agent timeline` | append-only stream for the *inspected* session |
| Ontology | `agent ontology` | **Bubble Tea**: class → entity → properties tree, Enter on a relationship navigates, `/` filter, detail view with provenance, confidence and history |

- **Inspection context** (independent of the chat pin) is stored in `~/.config/agent/state.json`. `agent inspect <id>` or a Rex keybinding sets it, and the timeline and ontology panes watch the file.
- **Layout:** `agent workspace up` creates the Rex session with fixed positions via `rex new` / `rex split --ratio`. Resizing is native Rex. Collapse/expand is a Lua keybinding in `init.lua` (resize to minimum and back, or zoom). Rex's server keeps the session across app restarts. For full server restarts, `agent workspace save|up` stores and restores ratios and collapsed flags in `~/.config/agent/layout.json`. Exact resize/collapse mechanisms are verified in spike S4.
- Token in macOS Keychain (`security` / `go-keyring`).

## 10. Admin (`agentd admin`)
- Pages: Dashboard, NATS explorer (streams/consumers live from JetStream API; browse, inspect headers and payloads, pause/resume consumer, safe redeliver, DLQ, purge with confirmation), Sessions (status, timeline, conversation, inbox, journal, config, per-session SHACL domain shapes (view and edit, validated before saving), **delete** via `agent.sessions.delete` with confirmation), Scheduler (pause/edit/cancel via commands), Quota (per-service observed state from lifecycle events; read-only), and Audit log.
- Auth: local admin accounts (argon2id), session cookie, CSRF tokens, tailnet-only bind. Every mutating action is written to `audit.db` before it executes and updated after.
