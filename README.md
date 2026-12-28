# agent

[![CI](https://github.com/mikedewar/agent/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/mikedewar/agent/actions/workflows/ci.yml)

A lightweight, headless, event-driven agent runtime written in Go. It runs many independent Claude-powered agent sessions concurrently on a small Linux host such as a Raspberry Pi 5, and uses Rex on a separate desktop machine as its chat client.

> **Status:** Phase 0 scaffold landed; implementation underway. See the [implementation plan](plan/README.md).

## What it does

- Runs multiple persistent, independent agent sessions. Each has its own conversation, tools, execution journal and world model.
- Routes each incoming message to the right session, creates a new one, or asks the user to clarify.
- Delivers work durably, so every message survives process restarts, network drops and pauses in the Claude usage allowance.
- Lets agents schedule one-off and recurring future messages for themselves.
- Provides an administrative web UI for queues, sessions, schedules and quota state, plus a multi-pane Rex workspace for chat and inspection.

## Core principles

- **Independent sessions.** Work happens in sessions: long-lived, independent actors that each own their conversation, tools, world model, queue of work and append-only record of what they did. A session processes its queue in order, and sessions run in parallel. A router assigns each incoming message to one session, delivering it to an existing session, creating a new session, or asking the user to clarify when the destination is uncertain.
- **Event driven.** A session wakes when a message arrives in its queue and emits events as it works: its progress, its results and messages it schedules for its future self or other sessions. A message is acknowledged once the session has safely stored its outcome, so every message is completed exactly once, even across failures or quota limits. Each session handles the failures it observes itself, and the system's behaviour emerges from these session events.
- **Per session world model.** Each session keeps an authoritative, versioned model of what it knows. Every fact records its source, confidence and status, and constraints are enforced on every update. Changes are validated and committed atomically at the end of each turn, so the current model is always the latest valid revision.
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
- [Testing strategy](plan/testing-strategy.md): test first, high coverage gates and regression protection throughout
- [Development environment and handover](plan/development-environment.md): the backend and its coding agent live on the Pi; only the Rex integration needs the local Mac
- [Architecture & component designs](plan/architecture.md)
- Phases [0](plan/phase-00-foundations-and-spikes.md) · [1](plan/phase-01-single-session-runtime.md) · [2](plan/phase-02-world-model-rdf-shacl.md) · [3](plan/phase-03-nats-and-multiple-sessions.md) · [4](plan/phase-04-router.md) · [5](plan/phase-05-client-api-and-rex-slice.md) · [6](plan/phase-06-quota-handling.md) · [7](plan/phase-07-scheduler.md) · [8](plan/phase-08-admin-web-app.md) · [9](plan/phase-09-full-rex-workspace.md) · [10](plan/phase-10-hardening-and-deployment.md)

## License

[Apache License 2.0](LICENSE)
