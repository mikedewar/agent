# agent

A lightweight, headless, event-driven agent runtime written in Go. It runs many independent Claude-powered agent sessions concurrently on a small Linux host such as a Raspberry Pi 5, and uses Rex on a separate desktop machine as its chat client.

> **Status:** planning. See the [implementation plan](plan/README.md). No code yet.

## What it does

- Runs multiple persistent, independent agent sessions. Each has its own conversation, tools, execution journal and world model.
- Routes each incoming message to the right session, creates a new one, or asks the user to clarify.
- Delivers work durably, so nothing is lost when a process restarts, the network drops or the Claude usage allowance runs out.
- Lets agents schedule one-off and recurring future messages for themselves.
- Provides an administrative web UI for queues, sessions, schedules and quota state, plus a multi-pane Rex workspace for chat and inspection.

## Core principles

- **Event driven.** Components coordinate only by exchanging durable messages, never by calling each other directly, and there is no central orchestrator. Each session is an independent actor that processes its own queue of work in order and keeps an append-only record of what it did. Work is acknowledged only after its outcome is safely stored, so nothing is lost or done twice when something fails. Each component handles the failures it actually sees on its own.
- **Routing, not reasoning.** The router makes one bounded decision per message: deliver it to an existing session, create a new session, or ask the user to clarify. It never guesses or broadcasts, and the user can pin a session to skip the routing decision.
- **Formal, validated world model.** Each session keeps an authoritative, versioned model of what it knows. Every fact records its source, confidence and status, and constraints are enforced on every update. Changes are validated and committed atomically at the end of each turn, so an invalid model never replaces a valid one.
- **Everything important is observable.** Every queue, session, schedule and usage-limit state can be inspected, and every administrative action is audited.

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
