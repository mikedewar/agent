# agent

A lightweight, headless, event-driven agent runtime written in Go. It runs many independent Claude-powered agent sessions concurrently on a small Linux host such as a Raspberry Pi 5, and uses Rex on a separate desktop machine as its chat client.

> **Status:** planning. See the [implementation plan](plan/README.md). No code yet.

## What it does

- Runs multiple persistent, independent agent sessions. Each has its own conversation, tools, execution journal and world model.
- Routes each incoming message to the right session, creates a new one, or asks the user to clarify.
- Delivers work durably, so nothing is lost when a process restarts, the network drops or the Claude usage allowance runs out.
- Lets agents schedule one-off and recurring future messages for themselves.
- Provides an administrative web UI for queues, sessions, schedules and quota state, plus a multi-pane Rex workspace for chat and inspection.

## Design principles

### Event driven
- **NATS JetStream is the backbone.** Services communicate only by publishing and consuming messages. They never call each other directly.
- **Sessions are independent actors.** Each session has exactly two durable streams: an *inbox* (work waiting to be done) and an *execution journal* (the authoritative record of what happened). Within a session, messages are processed one at a time in order. Different sessions run in parallel.
- **At-least-once delivery with idempotency.** Every message has a stable ID. A message is acknowledged only after its outcome has been durably committed.
- **No central orchestrator or quota manager.** Each service handles the errors it actually receives. When a service hits the shared Claude usage limit, it pauses only its own consumer, keeps its message, and retries after the reset time. It sends no control messages to other services.

### Router
- **The router is not an agent.** It makes one bounded decision per message: *route* to an existing session, *create* a new one, or *clarify* with the user.
- Deterministic cases are handled first: explicit references, and a session the user has manually *pinned*. Ambiguous cases use a Claude structured-output call that is validated against a schema. When the router is unsure, it asks for clarification instead of guessing.
- There is one destination per message and no automatic broadcast. If the router runs out of quota, it stops consuming ingress and new messages queue safely, while sessions keep working through their own inboxes.

### World model
- **Each session owns a formal world model:** an RDF graph serialised as Turtle and stored in SQLite as the authoritative, revisioned record of what the session knows.
- **SHACL shapes constrain it.** Every fact carries provenance, confidence, epistemic status (user-asserted, tool-observed, hypothesis, superseded …) and timezone-aware timestamps.
- During a turn, Claude proposes updates through an `update_world_model` tool. The Go runtime parses and SHACL-validates each candidate and commits it atomically at the end of the turn. An invalid model never replaces the last valid one.
- A compact summary of the relevant facts is included in the context for each turn. The model can be browsed read-only from a Rex pane.

### Other principles
- **Claude Code is the only AI interface.** The Claude Code CLI runs headless, and its usage-limit handling sits behind a version-aware adapter. The harness owns conversation state and rebuilds the prompt each turn.
- **Tools are a runtime responsibility.** A deliberately small tool set (`read_file`, `write_file`, `edit_file`, `run_command`, plus world-model and scheduling tools) is served to Claude over MCP. The Go runtime validates, authorises, sandboxes and journals every call, and Claude Code's native tools are disabled.
- **Thin, replaceable client.** Rex talks to the backend through an authenticated, encrypted API with resumable event streams. The client host runs no agents and stores no authoritative data.
- **Everything important is observable.** Every stream, consumer, session, schedule and quota state can be inspected, and every administrative action is audited.

## Architecture at a glance

```
 Mac (Rex host)                          Raspberry Pi 5 (headless backend)
┌──────────────────────┐   HTTPS over   ┌───────────────────────────────────────────────┐
│ Rex panes:           │   Tailscale    │ api ─▶ ingress ─▶ router ─▶ session inboxes   │
│  chat · sessions ·   │◀──────────────▶│                    │            │             │
│  timeline · ontology │   SSE cursors  │               NATS JetStream   worker ─▶ claude│
└──────────────────────┘                │                    │            │   (MCP)     │
                                        │ scheduler ─────────┘   tools · journal · RDF  │
                                        │ admin web UI           SQLite                 │
                                        └───────────────────────────────────────────────┘
```

## Implementation plan

The plan is split into an overview, an architecture document and one file per delivery phase:

- [Plan overview, decisions and risks](plan/README.md)
- [Architecture & component designs](plan/architecture.md)
- Phases [0](plan/phase-00-foundations-and-spikes.md) · [1](plan/phase-01-single-session-runtime.md) · [2](plan/phase-02-world-model-rdf-shacl.md) · [3](plan/phase-03-nats-and-multiple-sessions.md) · [4](plan/phase-04-router.md) · [5](plan/phase-05-client-api-and-rex-slice.md) · [6](plan/phase-06-quota-handling.md) · [7](plan/phase-07-scheduler.md) · [8](plan/phase-08-admin-web-app.md) · [9](plan/phase-09-full-rex-workspace.md) · [10](plan/phase-10-hardening-and-deployment.md)

## License

[Apache License 2.0](LICENSE)
