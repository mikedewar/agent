# Implementation plan

Derived from the Go Agent Harness architecture design document v1.11 ([`docs/go-agent-harness-design-v1.11.typ`](../docs/go-agent-harness-design-v1.11.typ), 27 Dec 2026). Plan date: 28 Dec 2026.

## Contents

- [Development environment, deployment targets and handover](development-environment.md): **read first**. The backend runs on a remote Raspberry Pi where the coding agent works; only the Rex integration runs on the local Mac.
- [Testing strategy](testing-strategy.md): test first, coverage gates, regression protection, test levels and harness
- [Architecture & component designs](architecture.md)
- [Phased delivery](#phased-delivery)
- [Decisions taken in addition to / instead of v1.11](#decisions-taken-in-addition-to--instead-of-v111)
- [Repository layout](#repository-layout)
- [Risks and open items](#risks-and-open-items)
- [Design-doc changes to make (v1.12)](#design-doc-changes-to-make-v112)

## Phased delivery

Each phase ends with its listed tests green. Testing is test first throughout, with coverage gates and a full regression suite on every PR; see [testing-strategy.md](testing-strategy.md). "Fake claude" = `testkit/fakeclaude`, a scripted binary that emits recorded stream-json, invokes MCP tools via the real shim, and can simulate quota errors. Most tests run without spending quota; a small `-tags realclaude` suite runs against the real CLI.

| Phase | Title |
|---|---|
| 0 | [Foundations & spikes (de-risk first)](phase-00-foundations-and-spikes.md) |
| 1 | [Single-session runtime (no router, local CLI driver)](phase-01-single-session-runtime.md) |
| 2 | [World model (RDF + SHACL)](phase-02-world-model-rdf-shacl.md) |
| 3 | [NATS integration & multiple sessions](phase-03-nats-and-multiple-sessions.md) |
| 4 | [Router](phase-04-router.md) |
| 5 | [Client API + thin Rex vertical slice](phase-05-client-api-and-rex-slice.md) |
| 6 | [Decentralised quota handling](phase-06-quota-handling.md) |
| 7 | [Scheduler](phase-07-scheduler.md) |
| 8 | [Administrative web app](phase-08-admin-web-app.md) |
| 9 | [Full Rex workspace](phase-09-full-rex-workspace.md) |
| 10 | [Hardening & Pi deployment](phase-10-hardening-and-deployment.md) |

## Decisions taken in addition to / instead of v1.11

| # | Topic | Decision | Effect on the design doc |
|---|---|---|---|
| D1 | Conversation state | **Harness owns it.** Every turn is a fresh `claude -p` invocation; the harness rebuilds the prompt from its own stored conversation + checkpoints. Claude Code's own session persistence (`--resume`) is not used. | Harness must implement its own context budgeting and compaction (architecture §4). |
| D2 | World-model update | **In-turn MCP tool.** Claude calls `update_world_model` during the turn; the Go runtime validates and stages it, then commits at turn end. No call ⇒ journal "assessed, unchanged". | No extra Claude call per turn. |
| D3 | Knowledge representation | **Remove OWL entirely.** World model is an RDF graph serialised as Turtle; constraints are expressed as **SHACL** shapes. No reasoner, no inferred relationships. | In the design doc, rewrite the cover text, principle 13, §§ "Session world model", "Ontology inspection", acceptance criteria. Drop "asserted vs inferred" requirement. |
| D4 | SHACL engine | **Go-native SHACL Core subset** (see architecture §5). | No Python/JVM on the Pi. |
| D5 | Rex workspace | **Use Rex's native features** (sessions, splits with ratios, zoom, resize, Lua keybindings in `init.lua`, server-persistent sessions) for the panel system. Panes run plain Go programs. **Bubble Tea is used only for the ontology pane.** | Other panes are line/ANSI programs, not TUIs. |
| D6 | Backend topology | **One `agentd` binary, separate processes** per service (`api`, `router`, `worker`, `scheduler`, `admin`), each a systemd unit, plus a standalone `nats-server`. | Matches "independent services". |
| D7 | Network | **Tailscale + bearer token.** Client API listens only on the tailnet interface with a Tailscale HTTPS cert; per-client token kept in macOS Keychain. Admin UI uses separate credentials. | |
| D8 | Development topology | **The coding agent works on the Pi.** It builds and tests the whole backend and all client code there (the client is cross-compiled for `darwin/arm64`). Only work that needs macOS or the Rex app is handed to a local agent via `needs-local-device` GitHub issues. | See [development-environment.md](development-environment.md). |

### Working assumptions

- **A1. Worker process layout:** one `agentd worker` process hosts every session, one goroutine actor per session. Per-session ordering is guaranteed by a JetStream pull consumer with `MaxAckPending=1`. A crash in one session's turn is recovered inside its goroutine. A process crash restarts all actors, and their work is durable.
- **A2. Extra subjects:** `agent.sessions.delete` (admin → worker), `agent.scheduler.commands` (worker/admin → scheduler) and `agent.client.outbox.{client}` (responses/notifications → API) are added so that admin and agent actions still flow over NATS rather than through direct DB writes.
- **A3. Tool surface:** the four file/shell tools from the doc, plus `get_world_model` / `update_world_model` (D2) and the four scheduling tools from the doc's scheduler section. That's 10 tools, all served by the same registry.
- **A4. Admin UI:** server-rendered Go `html/template` + htmx. No SPA build chain.
- **A5. SQLite driver:** `modernc.org/sqlite` (pure Go, so it cross-compiles to linux/arm64 cleanly). WAL mode. **Each owning service has its own DB file**, and other services open it read-only.
- **A6. The plan lives in this folder;** the Go module is created here as `github.com/mikedewar/agent`.

---

## Repository layout

```
cmd/
  agentd/            # backend: api | router | worker | scheduler | admin | mcp-shim | migrate
  agent/             # Rex-host client: chat | sessions | timeline | ontology | workspace
internal/
  claudecode/        # version-aware Claude Code CLI adapter (invoke, stream parse, error/quota classify)
  mcpshim/           # stdio MCP server spawned by claude; proxies to worker over unix socket
  tools/             # registry, schemas, policies, read_file/write_file/edit_file/run_command, sched + wm tools
  session/           # actor, outer loop, turn executor, state machine
  convo/             # conversation store, prompt builder, compaction
  journal/           # per-session JetStream journal writer/reader, event types
  worldmodel/        # Turtle parse/serialise, graph, revision store, context summariser
  shacl/             # SHACL Core subset validator
  router/            # deterministic rules + Claude structured routing
  scheduler/         # one-off + cron, occurrences, missed-run skipping, dedup
  bus/               # NATS/JetStream setup, stream/consumer provisioning, publish w/ Msg-Id, idempotency
  quota/             # local waiting state machine (per service, no shared control)
  api/               # client HTTPS API, SSE with cursors, auth tokens, pinning
  admin/             # admin web (handlers, templates, htmx), audit
  store/             # SQLite helpers, migrations per DB
  clientui/          # client-side panes (plain) + ontology Bubble Tea pane
  clock/             # Clock interface (real); time is never read directly
  testkit/           # fake claude, embedded nats, fake clock, helpers, crash points, fakeapi, pisystem
deploy/
  pi/                # systemd units, nats-server.conf, tailscale notes, install script, dev.env (isolated dev instance)
  rex/               # workspace launcher, init.lua snippet (keybindings)
tools/
  coverage/          # coverage gates + ratchet
  acceptance/        # acceptance-matrix checker
  lint/clocklint/    # forbids direct time calls
  recordfixtures/    # real-CLI fixture recorder
coverage/baseline.json
docs/
  acceptance-matrix.md
  performance-budgets.md
  design-v1.12.typ   # updated design reflecting D1–D8
```

Core libraries: `github.com/nats-io/nats.go` (+ `jetstream` package), `github.com/nats-io/nats-server/v2` (tests only), `github.com/modelcontextprotocol/go-sdk` (MCP stdio server), `github.com/robfig/cron/v3` (parser only), `modernc.org/sqlite`, `log/slog`, `github.com/charmbracelet/bubbletea` (ontology pane only). The Turtle parser still has to be chosen; see spike S5.

## Risks and open items

1. **Claude Code CLI surface** may change between versions; all of it is isolated in `internal/claudecode` with a version table, and S1 fixtures are re-recorded on upgrade.
2. **Quota error detection** depends on CLI output; if no reset time is reported, the fallback is exponential backoff capped at for example 30 min, with the notification saying "unknown".
3. **Per-turn prompt rebuild (D1)** spends more tokens than `--resume`; compaction thresholds need tuning on real workloads.
4. **Full-Turtle replacement per update** grows costly as models get large; a future delta tool is possible, but full replacement matches the doc for v1.
5. **Rex resize/collapse via CLI** may be limited (the `rex resize` command has no documented flags yet); S4 decides between native resize, zoom, or a Lua action.
6. **Stream count on the Pi:** 2 streams per session; S3 measures memory and file-handle cost.
7. **SQLite across processes:** mitigated by one writer service per DB file (A5).

## Design-doc changes to make (v1.12)
- Replace OWL with RDF + SHACL throughout (cover, principle 13, technology table, world-model chapter, ontology pane, persistence, acceptance criteria). Remove the asserted/inferred and reasoner requirements.
- State that the harness owns conversation state and rebuilds the prompt each turn.
- Add the world-model and scheduling tools to the tool table, and the added subjects (A2).
- Specify the process topology (D6), network/auth (D7) and the Rex pane implementation (D5).
