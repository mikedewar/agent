#set document(title: "Go Agent Harness — Architecture Design", author: "Architecture proposal")
#set page(paper: "a4", margin: (top: 20mm, bottom: 20mm, left: 22mm, right: 22mm))
#set text(font: "Libertinus Serif", size: 10pt, lang: "en")
#set par(justify: true, leading: 0.68em)
#set heading(numbering: "1.")
#set table(stroke: 0.5pt + luma(190), inset: 5pt, align: left)
#show heading.where(level: 1): set text(size: 18pt, weight: "bold", fill: rgb("17365D"))
#show heading.where(level: 2): set text(size: 13pt, weight: "bold", fill: rgb("24527A"))
#show heading.where(level: 3): set text(size: 11pt, weight: "bold", fill: rgb("24527A"))

#import "@preview/merman:0.7.0": mermaid

#align(center)[
  #v(28mm)
  #text(size: 27pt, weight: "bold", fill: rgb("17365D"))[Go Agent Harness]
  #v(4pt)
  #text(size: 16pt, fill: rgb("456B8A"))[Architecture Design Document]
  #v(12pt)
  #line(length: 65%, stroke: 1.5pt + rgb("3B82F6"))
  #v(12pt)
  #text(size: 11pt)[Version 1.12 — Proposed architecture]
  #text(size: 10pt, fill: gray)[30 December 2026]
  #v(30mm)
  #block(width: 82%, inset: 12pt, radius: 4pt, fill: rgb("F1F5F9"))[
    A lightweight, headless, event-driven agent runtime written in Go, using Claude Code as its sole AI execution interface, NATS JetStream for durable messaging, SQLite-backed RDF world models with SHACL constraints, and Rex as the initial terminal interface.
  ]
]
#pagebreak()

#outline(title: "Contents", depth: 2)
#pagebreak()

= Changes from v1.11

This version updates v1.11 (27 Dec 2026) with decisions taken during Phase 0 planning. The acceptance criteria below are matched by `tools/acceptance` against `docs/acceptance-matrix.md`; changes here must be reflected there in the same commit.

#table(columns: (0.4fr, 1.1fr, 2.5fr),
  [*ID*], [*Topic*], [*Change*],
  [D1], [Conversation state], [The harness owns conversation state and rebuilds the Claude prompt each turn from its own stored history and checkpoints. Claude Code's `--resume` is not used. See § _Claude agent runtime_.],
  [D2], [World-model update], [`update_world_model` is an in-turn MCP tool; the Go runtime validates and stages the proposed graph, then commits at turn end. No extra out-of-band Claude call. See § _Session world model_.],
  [D3], [Knowledge representation], [OWL is removed. The world model is an RDF graph serialised as Turtle, with constraints expressed as SHACL shapes. No reasoner. Asserted/inferred distinction is removed. See § _Session world model_ and § _Acceptance criteria_.],
  [D4], [SHACL engine], [A Go-native SHACL Core subset runs in-process on the backend. No Python or JVM dependency on the Pi.],
  [D5], [Rex workspace], [Panes run as plain Go programs inside Rex-native sessions/splits; keybindings live in `init.lua`. Bubble Tea is used only for the ontology pane. Other panes are line/ANSI programs.],
  [D6], [Backend topology], [A single `agentd` binary is launched as separate processes per service (`api`, `router`, `worker`, `scheduler`, `admin`), each a systemd unit. A standalone `nats-server` runs alongside them.],
  [D7], [Network and auth], [The client API listens only on the Tailscale interface with a Tailscale-issued HTTPS certificate; clients authenticate with a bearer token stored in the Rex host's secure storage. Admin UI uses separate credentials and binds privately.],
  [D8], [Development topology], [Backend code is built and tested on the Raspberry Pi; the Rex client is cross-compiled for `darwin/arm64`. Work that requires macOS or the Rex app runs on a local macOS agent via `needs-local-device` issues.],
)

Working assumptions used throughout:

#table(columns: (0.4fr, 1.1fr, 2.5fr),
  [*ID*], [*Topic*], [*Assumption*],
  [A1], [Worker layout], [One `agentd worker` process hosts every session as an in-process actor; per-session ordering comes from a JetStream pull consumer with `MaxAckPending=1`.],
  [A2], [Added NATS subjects], [`agent.sessions.delete`, `agent.scheduler.commands` and `agent.client.outbox.{client}` are added so that admin and agent-driven actions flow over NATS rather than through direct database writes.],
  [A3], [Tool surface], [Ten tools: four file/shell tools from v1.11, `get_world_model` and `update_world_model` for the session world model, and four scheduling tools. All served by a single registry.],
  [A4], [Admin UI], [Server-rendered Go `html/template` plus htmx. No SPA build chain.],
  [A5], [SQLite driver], [`modernc.org/sqlite` (pure Go) in WAL mode. Each owning service has its own DB file and other services open it read-only.],
  [A6], [Module path], [The Go module is `github.com/mikedewar/agent`.],
)

= Purpose

Build a lightweight, headless, event-driven agent runtime in Go, capable of running multiple independent Claude-powered agent sessions concurrently.

The system provides:
- Multiple persistent, independent agent sessions.
- Intelligent routing of incoming messages to the appropriate session.
- Durable asynchronous messaging through NATS JetStream.
- Independent session execution and recovery.
- Graceful handling of a single shared Anthropic token quota.
- Agent-created one-off and recurring scheduled messages.
- A comprehensive administrative web interface.
- Rex terminal as the initial chat interface.
- Reliable operation on a Raspberry Pi or comparable Linux host.

The architecture prioritises reliability, observability, recoverability and simplicity over feature breadth.

= Architectural principles

1. *Claude is the sole AI provider.* Do not introduce multiple LLM providers or additional AI suppliers initially.
2. *Sessions are independent actors.* Each session owns its conversation, execution state and dedicated message queue.
3. *NATS is the communication mechanism.* Services communicate through published messages and subscriptions, not direct service-to-service calls.
4. *There is one shared Claude subscription allowance.* Router and sessions may make concurrent Claude Code requests and may independently encounter usage limits.
5. *Error handling is decentralised.* Each service understands errors, manages its own state and responds to events independently.
6. *Coordination emerges from events.* There is no central quota manager or service orchestrating other services' recovery.
7. *Messages are durable.* Work must not be lost because a process stops, restarts or encounters an API error.
8. *The router is not an agent.* It makes bounded routing decisions and does not undertake general-purpose work.
9. *Everything important is observable.* The administrative interface exposes system, queue and session state.
10. *Agents can schedule future work.* Scheduling is a runtime capability, not an agent-side sleep operation.
11. *Rex is initially the chat client, not the runtime.* Agent execution, routing and persistence remain in the Go platform.
12. *The execution journal is authoritative history of work performed.* It is distinct from the user conversation and the session world model.
13. *Each session owns a formal world model.* Its current RDF graph, constrained by SHACL shapes, is authoritative knowledge for that session.

= High-level architecture

The system consists of Ingress, Message Router, NATS and JetStream, independent session workers, Scheduler, Notification Delivery, Administrative Web Application, persistent storage and a Rex terminal client.

Diagrams are authored directly in this Typst source as Mermaid definitions and rendered to vector artwork during compilation. No external diagram image files are required. The document uses Merman 0.7.0 and therefore requires Typst 0.15.0 or newer; the first compile requires access to the Typst package registry.

#figure(
  mermaid(
    ```mermaid
    flowchart TB
  subgraph CLIENT["Desktop / Mac — Rex host"]
    REX["Rex terminal"]
    ADAPTER["Local Rex adapter"]
    REX <--> ADAPTER
  end

  subgraph BACKEND["Raspberry Pi 5 — headless backend"]
    API["Authenticated client API"]
    INGRESS["Ingress"]
    ROUTER["Message router"]
    NATS[("NATS + JetStream")]
    SESSIONS["Independent session workers"]
    CLAUDE["Claude Code CLI"]
    TOOLS["Go tool execution / MCP"]
    SCHEDULER["Scheduler"]
    ADMIN["Administrative web app"]
    SQLITE[("SQLite")]
    WORKSPACES[("Session workspaces")]
    WORLDS[("RDF / Turtle world models + SHACL shapes")]

    API --> INGRESS
    INGRESS --> ROUTER
    ROUTER <--> NATS
    NATS <--> SESSIONS
    SESSIONS <--> CLAUDE
    SESSIONS <--> TOOLS
    SESSIONS --> SQLITE
    SESSIONS --> WORKSPACES
    SESSIONS --> WORLDS
    SCHEDULER <--> SQLITE
    SCHEDULER --> NATS
    ADMIN <--> SQLITE
    ADMIN <--> NATS
  end

  ADAPTER <-->|"HTTPS over Tailscale"| API
    ```.text,
    theme: "studio",
    appearance: "light",
    width: 100%,
  ),
  caption: [Logical architecture and remote deployment topology.]
)

== Rex terminal integration

Rex terminal is the initial user-facing chat interface. Users interact with the agent platform through Rex rather than a bespoke web chat application in the first release.

The integration is implemented as a client/adapter boundary:
- Rex submits user messages to the runtime ingress interface.
- The runtime routes messages and executes the selected session independently of Rex.
- Session responses and user-facing notifications are delivered back to the appropriate Rex conversation.
- Streaming output is supported where the Rex interface permits it.
- Connection loss or Rex restarts must not lose messages or interrupt durable session execution.
- Correlation identifiers associate a Rex conversation/message with the runtime message and resulting session activity.

The Rex workspace is composed from Rex-native features only. Decision D5: Rex sessions and splits (with ratio sizing, zoom, resize and server-persistent sessions) host the panes; keybindings live in `init.lua`. Each pane is a plain Go program the launcher starts; only the ontology pane is a Bubble Tea TUI. The other panes are line/ANSI programs that stream events. The architecture must not assume an undocumented Rex API. Keep the adapter replaceable so other clients can be added later without changing the agent runtime. The initial implementation uses only documented, non-experimental Rex capabilities; it does not depend on experimental custom blocks or third-party browser overlays.

The administrative web application is a separate operational interface; it is not the initial chat interface.

== Remote deployment topology

The architecture MUST support Rex running on a different machine from the agent platform. The reference deployment is Rex on a desktop/laptop (macOS) and the complete agent backend on a separate Raspberry Pi 5 running headless Linux. A same-machine installation may be convenient for development, but it is not an architectural assumption or requirement.

In the split deployment, responsibilities are deliberately separated:
- *Rex host:* Rex terminal and a thin, replaceable local adapter/integration component. This component translates between documented Rex capabilities and the runtime's client API, manages the client connection and presents the multi-panel interface. It does not run agent workers or own authoritative application state.
- *Agent host:* Go runtime services, ingress and router, NATS/JetStream, scheduler, Claude Code CLI and its supported authentication, session workers, MCP/tool execution, SQLite databases, conversation checkpoints, session workspaces, RDF/Turtle world models with their SHACL shape sets, and the administrative web application. These components remain operational when the Rex host disconnects or is shut down.

The Rex-side adapter communicates with a client-facing API exposed by the Go backend over the network. The transport is authenticated and encrypted; it supports message submission, correlation identifiers, delivery of responses and notifications, streaming where supported, read-only session/stream inspection, world-model inspection and the required session-creation operation. The precise endpoint and streaming protocol are fixed against documented Rex integration mechanisms. The client API provides resumable observation after reconnect, using durable message/event identifiers or sequence cursors so a temporary network outage does not lose responses or timeline updates.

NATS and JetStream are backend-internal infrastructure. They are not exposed to the Rex host or the public network, and the Rex adapter is not a NATS client. The adapter does not read or write backend SQLite databases, session workspaces, journal files or other Raspberry Pi filesystem paths. It does not invoke Claude Code locally or require the Claude CLI, runtime binaries or backend credentials to be installed on the Rex machine. All authoritative state and agent execution remain on the agent host.

== Backend process topology

Decision D6: the backend ships as a single `agentd` binary launched as separate processes per service. Each service is its own systemd unit so it can be restarted, observed and resource-limited independently:

#table(columns: (1fr, 2.4fr),
  [*systemd unit*], [*Responsibility*],
  [`agentd-api.service`], [Authenticated client API, SSE streaming with cursors, bearer-token auth, session pinning state.],
  [`agentd-router.service`], [Routes `agent.ingress` to the right session via deterministic rules plus Claude structured outputs.],
  [`agentd-worker.service`], [Hosts every session as an in-process actor (A1); one JetStream pull consumer per session with `MaxAckPending=1` guarantees in-session ordering.],
  [`agentd-scheduler.service`], [Persists schedules, calculates due times, publishes to session inboxes, deduplicates and skips missed occurrences.],
  [`agentd-admin.service`], [Server-rendered admin web app (A4), audit log writer, operator controls.],
  [`nats-server.service`], [Standalone NATS JetStream broker; backend-private.],
)

Services communicate only through NATS (except for the admin and API processes, which read from their respective service's SQLite DB in read-only mode, A5). A process crash restarts only the affected unit; durable work persists in JetStream and SQLite. Ordering, retries and acknowledgement are enforced per session actor inside the worker process.

== Network and authentication

Decision D7: the Pi exposes the client-facing API only on its Tailscale network interface. The listener binds to the Tailscale IP, not `0.0.0.0`. HTTPS uses a Tailscale-issued certificate so the browser and Rex host trust the endpoint without additional CA setup. Clients authenticate with a per-client bearer token issued by the admin UI; on the Rex host the token lives in macOS Keychain (or the host's equivalent secure storage) and is read by the Rex adapter on launch.

NATS/JetStream, SQLite files and session workspaces remain private to the Pi filesystem and are not reachable over the tailnet. The admin UI binds to loopback or the private tailnet with its own separate credentials, distinct from Rex bearer tokens. Admin credentials are not interchangeable with Rex credentials, and neither is interchangeable with Claude provider credentials. Rate limits, server-side input validation and audit logging apply to every API operation.

Network loss leaves accepted work durable on the backend; after reconnect the client recovers current session state and missed user-visible events using the sequence cursors described in § _Message delivery semantics_.

The backend is deployable and operable without a graphical desktop or an active Rex process. The Rex client is installable and usable without co-locating backend files or processes. Deployment configuration for the two hosts is kept separate; the backend address, trust/authentication setup, supported network arrangement and client/backend version compatibility are documented in `deploy/pi`.

== Development topology

Decision D8: all backend code is developed, built and tested on the Raspberry Pi. The coding agent works directly on the Pi; it has every tool it needs there, including the Claude Code CLI, a live NATS broker for tests, Go, SQLite and the test harness. The Rex host client (`cmd/agent`) is cross-compiled for `darwin/arm64` from the Pi. Work that specifically requires macOS or the Rex application — Rex layout and keybinding verification, Keychain integration, client-side packaging — is triaged as `needs-local-device` and handed to a local macOS agent. The two agents share a GitHub repository; CI runs on GitHub-hosted Linux runners and is the authoritative source for coverage and acceptance gates. See `plan/development-environment.md` for the day-to-day workflow.

== Technology choices

#table(
  columns: (1.25fr, 2fr),
  [*Concern*], [*Technology*],
  [Implementation language], [Go],
  [AI execution], [Claude Code CLI and its supported authentication],
  [Routing decisions], [Claude structured outputs],
  [Messaging], [NATS + JetStream],
  [Session metadata], [SQLite],
  [Execution history], [Per-session JetStream journal],
  [World model], [RDF graph serialised as Turtle in SQLite, constrained by SHACL shapes],
  [SHACL engine], [Go-native SHACL Core subset (D4)],
  [Conversation state], [Harness-owned prompt and checkpoints rebuilt each turn (D1)],
  [Scheduling], [Go scheduler with SQLite persistence],
  [Initial chat interface], [Rex terminal (native sessions, splits and Lua keybindings per D5)],
  [Administrative interface], [Go HTTP server with `html/template` + htmx (A4)],
  [Client streaming], [Server-Sent Events over HTTPS on the tailnet (D7)],
  [Deployment], [Headless Linux backend built from the Pi (D8), independently deployable Rex client],
)

Kafka, Kubernetes, Redis and additional AI providers are out of scope for the initial implementation.

= Claude agent runtime

The agent runtime provides the execution environment for individual sessions. Each session has its own:
- Claude conversation history, owned by the harness (D1).
- System prompt.
- Tool registry and permissions.
- Execution state.
- Context management and compaction strategy.
- Dedicated message inbox.
- Event stream.
- Scheduled messages.

== Conversation state

Decision D1: the harness is the sole owner of conversation state. Every turn invokes a fresh `claude -p` process; Claude Code's own `--resume` session persistence is not used. The harness stores conversation turns, assistant responses, tool calls and checkpoints in its own persistence layer, and rebuilds the full prompt for every turn from that record. Context budgeting and compaction are harness responsibilities: before rebuilding the prompt, the harness selects which history to include, summarises older material against size budgets, and attaches a context-oriented view of the world model. This costs more tokens than `--resume` on long sessions, so compaction thresholds are tuned on real workloads rather than being hard-coded. Testing that the conversation is faithfully recovered after process restart is part of the single-session runtime phase.

== Agent loop

Each session has two nested loops. The *outer session loop* consumes its inbox sequentially and starts one message execution at a time. The *inner agentic loop* belongs to that execution: it iteratively calls Claude Code, handles tool requests/results and continues until the turn is complete. The inner loop is not a separate queue or worker. The outer loop waits for it to finish before taking the next inbox message.

For each message:
1. Receive one message from the session inbox.
2. Load the harness-owned conversation state (D1) and the current world-model revision.
3. Build Claude Code input, including a concise context-oriented representation of relevant world-model facts.
4. Run the inner agentic loop, recording each request, response, tool call and result in the journal. During the loop Claude may call `update_world_model` (D2); the runtime validates and stages each proposed graph against the SHACL shape set.
5. Produce the final user-facing response and updated conversation state.
6. Commit the staged world-model update, if any, as a new authoritative revision; record the revision/hash and outcome in the execution journal. If `update_world_model` was never called in the turn, record "assessed, unchanged".
7. Persist conversation/checkpoint state and durably publish the response/completion event.
8. Acknowledge the original inbox message only after all required durable commits succeed.

The runtime supports streaming where the CLI/interface permits it, tool execution, context cancellation, timeouts, bounded retries, conversation persistence, error classification, execution tracing and recovery after process restart. Claude Code CLI invocation, authentication, output parsing and quota/error classification are isolated behind a version-aware adapter. Do not add direct Anthropic API credentials or an API fallback.

== Initial toolset

The runtime exposes ten tools (A3): four file and shell tools, two world-model tools and four scheduling tools. These are implemented by the Go runtime and registered per session with explicit permissions; a session cannot register new executable handlers.

#table(
  columns: (1.3fr, 2.3fr),
  [*Tool*], [*Purpose*],
  [`read_file`], [Read files and inspect supported image files.],
  [`run_command`], [Execute shell commands in the session's configured working environment.],
  [`edit_file`], [Apply precise, bounded text edits to existing files.],
  [`write_file`], [Create files or replace their contents.],
  [`get_world_model`], [Return a context-oriented view of the current world-model revision for this session.],
  [`update_world_model`], [Propose a replacement Turtle graph; the runtime validates against SHACL shapes and stages the update for commit at turn end (D2).],
  [`schedule_message`], [Schedule a one-off future message to a session inbox.],
  [`schedule_recurring_message`], [Create a recurring schedule using a cron expression and explicit timezone.],
  [`list_scheduled_messages`], [List the agent's own scheduled messages.],
  [`cancel_scheduled_message`], [Cancel a previously scheduled one-off or recurring schedule.],
)

File tools must enforce the session's allowed workspace and path policy. Command execution must use a controlled working directory, environment, timeout, output limit and cancellation context. Tool calls and results must be recorded in the execution journal.

Keep the initial surface intentionally small. `run_command` provides broad capability; the file-specific tools give Claude predictable, structured operations; the world-model and scheduling tools expose runtime capabilities that would otherwise require out-of-band Claude calls. Do not add specialised search, browser, Git or device-control tools until a real workflow demonstrates the need.

== Tool use architecture

Tool execution is a runtime responsibility, not an unrestricted capability of the Claude process. Claude decides which available tool is appropriate and supplies its arguments; the Go runtime remains the authority that validates, authorises and performs the operation.

The initial integration exposes the ten harness tools to Claude Code through its supported Model Context Protocol (MCP) client integration. The Go runtime hosts the corresponding MCP server over stdio for a child process managed by the session worker. The exact Claude Code CLI configuration and process lifecycle are verified against the deployed CLI version and kept behind the Claude Code adapter. The MCP server is an adapter to the Go tool registry; it must not become a second source of tool policy or session state.

Configure Claude Code so that the harness tools are available and the equivalent unrestricted native tools cannot bypass the harness. In particular, disable or deny native file and shell tools where they would provide an alternate path around `read_file`, `write_file`, `edit_file` and `run_command`. The effective tool list is tested at session startup and recorded in diagnostics. Claude Code permission settings are defence in depth only: every request is independently checked by the Go runtime.

== Invocation lifecycle

A tool invocation follows this sequence:
1. Claude selects a registered tool and emits a structured MCP tool request with arguments.
2. The Go MCP adapter identifies the calling session and active execution, validates the tool name and arguments against the registered schema, and rejects unknown or malformed requests.
3. The runtime checks the session's effective permission policy and validates all resource references, paths and command constraints.
4. The tool implementation executes with the session's identity, workspace and cancellation context.
5. The runtime captures a structured result, including success or failure, output, exit status where relevant, and any bounded diagnostic information.
6. The MCP adapter returns the result to Claude Code, which may continue its agentic loop and make further tool calls.
7. The runtime records the request, authorisation decision, execution outcome and result metadata in the session's execution journal.

Tool calls are synchronous from the agent's perspective: Claude waits for the result before deciding what to do next. Long-running work must be bounded by a timeout or represented by a separately designed asynchronous capability; the initial toolset does not introduce a general background-job system. The outer session inbox loop remains occupied until the complete agentic turn finishes.

== Tool registry and schemas

The Go runtime maintains a central implementation registry and a per-session effective tool set. Each registration defines:
- A stable tool name and version.
- A concise description for Claude.
- A machine-readable argument schema with required fields, types, bounds and validation rules.
- The implementation handler.
- The permission category and resource scope.
- Default timeout and output limits.
- Whether the operation is read-only, modifies files or may cause external side effects.

The session's effective tool set is assembled from the global registry and its session-specific policy. A session must not be able to register new executable handlers, widen its own permissions or alter the runtime's tool policy by editing files in its workspace. Tool definitions supplied to Claude and the runtime's actual validation schema must derive from the same registry definition to avoid schema drift.

== Permissions and isolation

The runtime enforces permissions at the point of execution, regardless of what Claude requests or what the CLI configuration permits. Policies are assigned by the host or administrator and are scoped to the session. The initial default policy permits the ten tools only within the session's configured workspace, world-model scope and command environment; broader access must be an explicit configuration change.

For file operations:
- Resolve paths against the session workspace and reject paths that escape it, including traversal and symlink-based escapes.
- Apply the same path policy to reads, writes, edits and image inspection.
- Reject unsupported file types or excessive file sizes and bound returned content.
- Write changes safely, avoiding partial replacement where atomic file replacement is available.

For command execution:
- Use a controlled working directory and explicitly constructed environment; do not inherit the full host environment by default.
- Apply execution deadlines, cancellation, output-size limits and process-tree termination.
- Capture exit code, stdout and stderr separately, truncating output with an explicit indication when limits are reached.
- Apply configurable command restrictions and deny access to runtime secrets, credentials, host configuration and other sessions' workspaces.
- Treat shell commands as potentially side-effecting. Do not automatically repeat a command after an uncertain outcome caused by a crash.

The Go process must not rely on the session workspace as a security boundary by itself. Use operating-system isolation and least-privilege service accounts where practical. The Raspberry Pi deployment must remain lightweight, but a tool must never receive broader host privileges merely for implementation convenience.

== Errors, retries and cancellation

Return structured tool errors that distinguish invalid arguments, permission denial, missing resources, execution failure, timeout, cancellation and unavailable dependencies. Error messages should be useful to Claude without exposing secrets, host internals or sensitive environment values.

Do not automatically retry arbitrary tool calls. A retry is safe only when the operation is known to be idempotent or has a stable operation identifier and deduplication mechanism. Read-only operations may generally be retried within bounded limits. A write or shell command whose outcome is unknown after interruption must be marked as uncertain and surfaced for agent or administrative recovery rather than blindly repeated.

When a turn is cancelled or its deadline expires, propagate cancellation to the MCP request and underlying operation. The runtime must terminate child processes where possible, record whether the operation completed, failed or has an uncertain outcome, and prevent a late result from being applied to a different execution.

== Observability and audit

Every tool call is associated with session ID, message ID, execution ID, tool name/version, call ID and timestamps. The execution journal records the validated request (with secrets and sensitive values redacted), permission outcome, start/completion events, duration, result status, exit code where relevant, output references or bounded output, and any retry or uncertain-outcome marker. The live Rex timeline and admin session explorer display tool activity and results, but do not expose hidden model reasoning or secret values.

Tool logs are diagnostic records, not an alternative execution queue. The journal remains the authoritative history. A tool call that has started but has no recorded completion after a crash must be reconciled as an in-progress or uncertain operation during recovery; it must not be assumed to have failed safely.

== Future extension

New tools are added through the registry and MCP adapter, with schemas, permissions, resource limits, audit behaviour and recovery semantics defined before they are exposed to Claude. Add tools only for a demonstrated workflow. Specialised search, browser, Git, device-control and cross-session tools remain out of scope initially. Any future tool that accesses another session or external system requires an explicit authority model; it must not inherit access merely because it is available to one agent.

The initial implementation includes integration tests proving that Claude can discover and invoke each of the ten tools, that denied tools cannot be reached through native Claude Code alternatives, and that workspace escape, permission denial, timeout, cancellation, oversized output, duplicate delivery and crash-during-side-effect cases behave as specified.

== Concurrency

Different sessions execute concurrently. Within an individual session, turns execute sequentially. A session must never process two messages simultaneously against the same mutable conversation history. Per-session single-flight processing is enforced by the worker's JetStream pull consumer with `MaxAckPending=1` (A1).

= Message routing

The router determines which session should receive each incoming message. It uses Claude Code to produce a structured routing response that the runtime validates against a defined schema; it does not use a separate decision-model provider.

Routing inputs include the incoming message, available session identifiers, human-readable session descriptions, relevant recent session context and routing instructions.

#table(columns: (1fr, 2.2fr), [*Outcome*], [*Meaning*], [route], [Deliver to an existing session.], [create], [Create a new session.], [clarify], [Ask the user for clarification.])

The router first handles deterministic cases such as explicit session references. Claude Code handles ambiguous references and contextual decisions, returning a structured result that is validated before routing. The Rex main chat panel supports two routing modes: automatic routing, where the router makes the decision, and a manual session override. A manual override pins the chosen session until the user explicitly returns to automatic routing or chooses another session. Pinning only bypasses the decision-model call; delivery otherwise follows the normal ingress, router, session inbox, queueing, retry and availability path. It does not create priority or special session lifecycle behaviour.

The router publishes its routing result through NATS. It must not call session workers directly, access session databases directly, modify session state directly, invoke session tools or bypass NATS to deliver messages.

There is one primary destination per incoming message. Automatic broadcast is prohibited. Explicit delegation is permitted through session-published messages. Uncertain routing must result in clarification rather than an arbitrary selection. Manual session creation is also available from Rex. It creates a session with standard defaults and no name or initial instructions; configuration is performed afterwards through the session configuration interface. Router-created sessions use the same defaults. Session deletion is an administrative web operation only, with confirmation and audit; the admin interface publishes `agent.sessions.delete` (A2) rather than writing directly to the worker's database. Rex does not expose start/stop controls.

= NATS messaging architecture

NATS JetStream provides the durable messaging backbone. Use JetStream for messages that must survive process restarts. Core NATS may be used for transient progress updates where loss is acceptable.

== Subject structure

#table(columns: (1.8fr, 2fr), [*Subject*], [*Purpose*],
  [`agent.ingress`], [Incoming user messages from Rex or other clients.],
  [`agent.router.events`], [Router lifecycle events.],
  [`agent.router.decisions`], [Routing decisions.],
  [`agent.sessions.create`], [Session creation requests.],
  [`agent.sessions.delete`], [Admin-driven session deletion requests to the worker (A2).],
  [`agent.sessions.{id}.inbox`], [Dedicated session inbox.],
  [`agent.sessions.{id}.journal`], [Append-only execution journal for that session.],
  [`agent.scheduler.commands`], [Scheduler commands from worker or admin (A2).],
  [`agent.scheduler.events`], [Scheduling lifecycle events.],
  [`agent.client.outbox.{client}`], [Responses and notifications destined for a specific client (A2).],
  [`agent.notifications`], [User-facing notifications.],
  [`agent.system.events`], [System-wide lifecycle events.]
)

== Dedicated session queues

Every session must have exactly two dedicated durable JetStream streams: an inbox stream and an execution-journal stream. The inbox is the work waiting to be done; the journal is the durable record of what happened. Each has its own retention and consumer configuration appropriate to its role. Every session has a durable inbox consumer. For example:
- Session A: `agent.sessions.A.inbox`
- Session B: `agent.sessions.B.inbox`
- Session C: `agent.sessions.C.inbox`

Each session reads exclusively from its own inbox. Each inbox has independent delivery and acknowledgement state. Messages remain queued when the session worker is unavailable. Session messages are processed in order. A failed message remains available for retry. One session's failure must not block another session's inbox.

Use durable consumers and explicit acknowledgement. Configure one active worker per session (or equivalent single-flight processing) to preserve ordering (A1 uses `MaxAckPending=1`).

== Message delivery semantics

Use at-least-once delivery with application-level idempotency. Exactly-once execution must not be assumed.

Every message has a stable unique identifier. Services recognise messages they have already committed, particularly when a process crashes after publishing an output but before acknowledging the input.

= Claude Code usage limits

#figure(
  mermaid(
    ```mermaid
    flowchart TB
  subgraph ROUTER["Router"]
    R1["Claude routing request"]
    R2{"Quota exhausted?"}
    R3["Leave ingress message unacknowledged"]
    R4["Pause ingress consumer"]
    R5["Wait until refresh + 60 seconds"]
    R6["Test Claude request"]
    R7["Resume and retry original message"]

    R1 --> R2
    R2 -->|No| DONE["Continue routing"]
    R2 -->|Yes| R3 --> R4 --> R5 --> R6
    R6 -->|Still exhausted| R5
    R6 -->|Success| R7
  end

  subgraph SESSION["Individual session"]
    S1["Claude / tool agent loop"]
    S2{"Quota exhausted?"}
    S3["Leave inbox message unacknowledged"]
    S4["Pause this session's consumer"]
    S5["Wait until refresh + 60 seconds"]
    S6["Test Claude request"]
    S7["Resume and retry original message"]

    S1 --> S2
    S2 -->|No| SDONE["Continue execution"]
    S2 -->|Yes| S3 --> S4 --> S5 --> S6
    S6 -->|Still exhausted| S5
    S6 -->|Success| S7
  end

  R4 -.->|"No quota-control messages"| NOTE["Other sessions remain independent"]
    ```.text,
    theme: "studio",
    appearance: "light",
    width: 100%,
  ),
  caption: [Independent quota handling: each service reacts locally to quota errors; the router pauses ingress routing when it encounters exhaustion.]
)

== Shared account allowance and independent errors

The runtime uses Claude Code and the user's supported Claude authentication/subscription. Router and session processes share the practical account allowance, but there is no quota manager and no global concurrency controller. Concurrent requests are permitted. One request may succeed while another receives a usage-limit error; each service reacts only to the error it actually receives. Do not treat consumer subscription usage and Anthropic API billing as interchangeable.

== No dedicated quota manager or quota-control messages

There must be no central quota manager and no shared quota-control event stream. Each service understands Anthropic usage-limit errors and manages its own local state, waiting and recovery. A service that encounters exhaustion does not publish a control message asking other services to stop or resume.

Coordination is deliberately not imposed through a global quota controller. Services respond independently to the errors they actually receive and to the ordinary work and lifecycle messages on their own queues. Lifecycle reporting is observational only; it must not become an indirect quota-control mechanism.

== Router behaviour

The message router is the ingress protection boundary for work that has not yet been routed. When the router itself encounters a Claude usage-limit error:
1. It leaves the current ingress message unacknowledged.
2. It records its local `waiting_for_quota` state and the error/reset information.
3. It stops consuming and routing messages from `agent.ingress`.
4. New incoming messages accumulate safely in the durable ingress queue.
5. It waits until 60 seconds after the reported refresh time, where available.
6. It performs a controlled recovery check.
7. Once its own Claude request succeeds, it resumes routing and retries the original unprocessed ingress message first.

The router does not publish a quota-exhausted event, quota-available event or any other quota-control message. Its pause is local to the router. It does not directly pause session workers or their inbox consumers.

Suggested user notification, delivered through the normal notification path:

#quote(block: true)[I'm out of Claude tokens until approximately [time]. I've paused message routing and safely queued incoming messages. I'll automatically try again shortly after the quota refreshes.]

If the refresh time is unknown, the notification must say so rather than inventing a time.

Pausing the router prevents additional ingress messages from being routed to sessions. It does not cancel Claude requests already in flight, stop sessions processing messages already in their inboxes, or guarantee that another session will not independently encounter the same shared limit. Those sessions handle any quota errors they receive locally.

== Session behaviour

When a session encounters a Claude usage-limit error:
1. Do not acknowledge the message being processed.
2. Record the error, reset information and `waiting_for_quota` state locally.
3. Stop consuming that session's dedicated inbox.
4. Preserve the current unprocessed message and leave subsequent messages queued.
5. Wait until 60 seconds after the reported refresh time, if known.
6. Independently perform a controlled recovery check.
7. Resume its own inbox and process the original unacknowledged message first.

A session does not publish a quota-exhausted control message. It does not tell the router or other sessions to stop. A session that has not itself encountered a quota error remains unaware of another service's local quota state and continues according to its own work queue and error handling.

== Independent recovery

Each service that encounters a quota error waits until the reported refresh time plus 60 seconds, where available, and then performs its own controlled recovery check. Recovery attempts should be bounded and staggered to avoid a thundering herd.

A successful request by one service does not prove that every other service can resume. Each service resumes only its own work after its own recovery check succeeds. If it encounters the quota error again, it returns to its local waiting state.

== User communication and observability

The router may notify the user when it pauses routing because it encountered quota exhaustion. A session may expose its own `waiting_for_quota` state and error details through its ordinary session lifecycle/diagnostic stream. These are observational records, not instructions to other services. Avoid repeated or contradictory user notifications.

== Provider-specific caveat

The implementation must classify the actual Claude Code CLI failure modes and extract reset information only when the CLI provides reliable information. Claude Code version-specific behaviour belongs in the adapter. Do not assume that a successful interactive CLI session proves that a headless `claude -p` request will succeed, or that a consumer subscription allowance is interchangeable with Anthropic API billing.

= Scheduler and future messages

Agents can publish messages for future delivery. An agent schedules work, finishes its current turn and relies on the runtime to deliver the future message.

== One-off messages

A scheduled message contains a schedule ID, target session ID, message content, execution timestamp, optional expiry timestamp, creation timestamp, creator identity and delivery status.

Example: "Run the integration tests again in 30 minutes."

== Recurring messages

Support standard cron expressions and explicit timezones.

```text
*/15 * * * *     Every 15 minutes
0 8 * * 1-5      Weekdays at 08:00
0 9 * * 1        Every Monday at 09:00
```

== Agent scheduling tools

The scheduling tools (listed in § _Initial toolset_) are:
- `schedule_message`
- `schedule_recurring_message`
- `list_scheduled_messages`
- `cancel_scheduled_message`

Agents may schedule work for themselves. Cross-session scheduling must be explicit and subject to permissions.

== Scheduler architecture

The Scheduler persists schedules, calculates future execution times, detects due messages, publishes them to the target session inbox, tracks execution and delivery status, handles missed schedules after downtime and prevents duplicate delivery. Admin and worker interactions with the scheduler go over `agent.scheduler.commands` (A2); the scheduler publishes its results back on `agent.scheduler.events`.

SQLite is the authoritative schedule store. NATS is the delivery mechanism. The scheduler itself must not require Claude. If its target session is waiting for quota or otherwise unavailable, the message remains in that session's inbox.

For recurring schedules, distinguish the recurring definition from each individual occurrence. If the service was down when occurrences were due, skip those missed occurrences, record that they were skipped, and resume with the next future occurrence. Do not enqueue a backlog of missed occurrences.

#figure(
  mermaid(
    ```mermaid
    flowchart TB
  A["User sends message"] --> B["Durable ingress"]
  B --> C["Router consumes message"]
  C --> D["Choose destination session"]
  D --> E["Publish to session inbox"]
  E --> F["Acknowledge ingress"]

  F --> G["Session consumes inbox"]
  G --> H["Start execution and journal events"]
  H --> I["Claude agentic loop"]
  I <--> J["Go tools / MCP"]

  I --> K{"Turn complete?"}
  K -->|No| I
  K -->|Yes| L["Commit staged world-model update, if any"]
  L --> M["Persist conversation state"]
  M --> N["Publish final response"]
  N --> O["Acknowledge inbox"]
  O --> P["Rex receives response"]

  I -.->|"Quota error"| Q["Retain inbox message; pause session"]
  Q -->|"Recovery succeeds"| G
    ```.text,
    theme: "studio",
    appearance: "light",
    width: 100%,
  ),
  caption: [Message processing and the acknowledgement boundary.]
)

= Session execution journal and recovery

Each session has its own append-only JetStream execution journal, separate from its inbox. The journal is the authoritative record of execution, not a queue of work. It records at least: message/turn start and completion, Claude Code request and response metadata, tool calls and results, checkpoints, state transitions, retries, errors, final response publication, and world-model revision commits. Record correlation IDs, timestamps, sequence numbers and stable execution IDs. Do not store private hidden reasoning; record observable requests, outputs and tool activity.

The journal is retained for replay, diagnosis and recovery. Journal consumers are observational and must not drive normal session execution. The inbox remains the source of pending work.

== Crash consistency

SQLite and JetStream do not share a transaction. Use stable execution IDs, monotonically increasing world-model revisions, content hashes and journal sequence references to reconcile a crash between a SQLite commit and its corresponding journal event. Recovery must inspect both stores, recognise an already committed revision and avoid duplicate logical updates or rolling back a valid newer model.

An external side effect may have an unknown outcome if the process crashes after performing it but before recording the result. Do not blindly repeat arbitrary shell commands. Record an explicit uncertain outcome and apply tool-specific idempotency or operator recovery where possible.

= Session world model

Each session maintains its own formal world model: a structured representation of what that session knows about its environment, projects, people, systems, decisions, entities and relationships. Decision D3: the model is an RDF graph serialised in Turtle, and its structural constraints are expressed as SHACL shapes. There is no OWL ontology and no reasoner; every fact in the graph is directly asserted. The current complete Turtle representation is stored as text in SQLite and is the authoritative current model. It is not an authoritative file in the session workspace.

== Graph content and shapes

The base vocabulary supports entities and classes, concepts/categories, properties and relationships, events/observations, decisions and rationale, source/provenance, confidence and epistemic status, and temporal validity/learned timestamps. Domain-specific classes and properties may extend it. Use stable identifiers and consistent namespace/URI conventions, explicit datatypes, language tags where appropriate, and timezone-aware timestamps.

Constraints that would previously have been expressed as OWL axioms — class membership, required properties, cardinality, datatype shape, allowed values and relationship targets — are expressed as SHACL shapes. A Go-native SHACL Core subset validator (D4) runs in-process on the backend, so the Pi does not need a Python or JVM dependency. The SHACL shape set lives alongside the base vocabulary and may be extended per session.

Store concise reusable knowledge rather than every conversation or tool output. Raw source material remains in its original store and is referenced by stable identifiers. Distinguish user-supplied facts, tool observations, hypotheses/uncertainty and superseded or corrected facts. Preserve provenance and confidence. A user correction takes precedence over an earlier agent assertion. Do not present unsupported assertions as established facts.

== Updates and validation

At the start of a turn, the session loads its current world-model revision and supplies a context-oriented summary to Claude Code via `get_world_model`. During the turn (D2), Claude may call `update_world_model` with a proposed replacement Turtle graph. The Go runtime parses the candidate, validates it against the SHACL shape set, confirms session ownership and revision metadata, and stages the result. A malformed or shape-violating candidate is rejected without replacing the last valid version, and the rejection is reported back to Claude.

At turn end, after the final user-visible response is produced, the staged update (if any) is committed as an atomic SQLite replacement/transaction that advances the revision and records session ID, SHACL shape-set version, timestamp, execution ID, journal sequence and content hash. Retain revision history where practical for audit and rollback. The journal records the revision change and outcome. If `update_world_model` was never called in the turn, the journal records "assessed, unchanged".

If world-model validation or commit fails, do not silently complete the turn and proceed to the next inbox message. Retain enough journal state to retry or recover safely. The world-model update is part of turn completion.

== Context construction

The Claude Code context includes a distinct, compressed representation of relevant graph knowledge: important entities, facts, relationships, decisions, constraints and unresolved uncertainties, with stable identifiers. The context builder records which model revision it used. It may select relevant portions for a particular task, but it must not alter the authoritative graph. Full Turtle remains available to runtime-mediated query and update operations via `get_world_model` and `update_world_model`. Claude is not given arbitrary SQLite access. A session may modify only its own world model; cross-session sharing is outside initial scope unless explicitly authorised later.

== World-model inspection in Rex

Rex includes a read-only world-model inspection pane for the currently inspected session. It presents an expandable hierarchy organised by class, with entities nested beneath their classes. Expanding an entity reveals its properties and relationships; selecting a relationship navigates to the related entity, expanding the relevant branches. The pane is a Bubble Tea TUI (D5), the only pane that is a TUI; the other Rex panes are plain line/ANSI programs. The pane provides search/filter by entity type and relationship, and exposes provenance, confidence and history in the detail view. Any SHACL validation errors affecting the current revision are shown in a dedicated section of the detail view.

The pane updates live when the inspected session commits a new authoritative world-model revision. It is strictly read-only. The session being inspected is independent of the session selected for the next chat message; changing inspection context never changes message routing.

= Rex user interface requirements

The Rex workspace is a multi-panel terminal interface using documented, non-experimental Rex capabilities only. Decision D5: panes are placed inside Rex-native sessions and splits, sized by ratio, with keybindings defined in `init.lua`. Panel positions are fixed: users may resize and collapse panels, but may not reorder them. Rex persists panel sizes and collapsed/expanded states between launches and restores the previous layout using its own server-persistent session mechanism.

== Main chat and routing

The main chat panel is the only place where the user sends messages or otherwise interacts with the agents. It clearly indicates which session is selected to respond. Routing can be automatic or manually pinned to a session. Pinning bypasses the routing decision model only; normal message delivery and queue semantics remain unchanged.

== Session overview

A session panel lists every session and its status. For each session, show the inbox and execution journal distinctly. For the inbox show stream health, consumer state, pending messages, unacknowledged messages, redeliveries and consumer lag. For the journal show stream health, latest sequence, event count, latest activity and storage/retention status. Include timestamps and sequence numbers for diagnostics.

== Session inspection

The user can switch the session being inspected without changing chat routing. Inspection is read-only. Its behaviour view is a live execution timeline showing current state/activity, inbox activity, Claude Code requests/responses, tool calls/results, retries/errors and turn completion. Do not expose hidden/private internal reasoning.

== Manual creation and deletion

Rex offers manual session creation using standard defaults only. The creation action is available from the Rex interface without adding configuration fields to the creation flow. It does not ask for a session name or initial instructions during creation; the session is configured afterwards. Session deletion is available only in the admin web application, with confirmation and audit logging; the admin publishes `agent.sessions.delete` (A2) to the worker. Rex has no start/stop controls.

== Layout persistence

Panel positions are fixed. Panels are resizable and collapsible, but cannot be reordered. Save panel dimensions and collapsed/expanded state and restore them on subsequent launches using Rex's server-persistent sessions (D5). Persist preferences per Rex user/client profile using Rex-supported mechanisms; do not make them part of session state or the world model.

= Administrative web application

A comprehensive administrative interface is a core system component. It is served by the Go application (A4: `html/template` + htmx) as the `agentd-admin.service` systemd unit and provides operational visibility without requiring SSH access.

== System dashboard

Show overall system health, locally observed Claude Code usage-limit state, router status, active/idle/waiting/failed session counts, NATS connectivity, JetStream health, pending message counts, failed and dead-letter messages, upcoming scheduled messages and recent system events.

== NATS queue explorer

For each stream and consumer, display stream name, subject filters, stored message count, pending messages, acknowledged messages, redelivery count, consumer lag, oldest pending message, dead-letter messages, consumer state and configuration.

Administrators can browse messages, inspect payloads and headers, view delivery and acknowledgement history, inspect consumer configuration, pause and resume consumers, replay or redeliver messages safely and inspect dead-letter queues.

Destructive actions, including purging streams, require confirmation and audit logging. JetStream is the source of truth for queue state; the admin interface must not maintain a separate representation that can drift from the broker.

== Session explorer

Display session ID, description, status, current task, last activity, queue depth, last error, quota state and next scheduled message.

Each session has a detailed event timeline containing incoming messages, routing decisions, Claude requests and responses, tool calls and results, scheduled messages, errors and retries, and state transitions.

Administrative actions include inspecting conversation history, inbox contents, journal entries and configuration. Session deletion is available only here, requires explicit confirmation and is audited; the admin process publishes `agent.sessions.delete` to the worker (A2). Session start/stop controls are not part of the initial lifecycle model; the runtime reports whether a session is active, idle, waiting, blocked or unavailable.

== Scheduler explorer

Display upcoming one-off messages, recurring schedules, past and failed executions, target sessions, next execution times and schedule ownership. Authorised administrators can pause, edit and cancel schedules; these actions are published as commands on `agent.scheduler.commands` (A2) rather than as direct writes to the scheduler's database.

== Quota visibility

Show each service's locally observed quota state, error source and time, reported refresh time, expected recovery time, services currently waiting, services with in-flight requests, time remaining, recovery attempts and messages waiting in ingress or session inboxes. These are independent observations, not a unified control state.

The admin interface observes system state. It does not become a quota manager, aggregate observations into a control signal or instruct services to pause/resume.

== Security

The administrative interface must be authenticated and must not be exposed publicly without appropriate access controls. Administrative actions must be authorised and audited. Rex chat credentials and admin credentials must be treated separately.

The client-facing API is a network security boundary, not a trusted local interface. Decision D7: it listens on the Tailscale interface only, with a Tailscale HTTPS certificate and per-client bearer tokens. Keep client credentials distinct from admin credentials and from Claude/provider credentials. Never send backend secrets, Claude authentication material, tool execution credentials or unrestricted filesystem capabilities to the Rex host. NATS/JetStream must remain private to the backend deployment.

= Persistence

Use separate persistence responsibilities. Per A5, each owning service has its own SQLite file; other services open it read-only.

- *SQLite:* session metadata, session configuration, lifecycle metadata, schedule definitions, schedule execution records and administrative audit records.
- *Per-session JetStream journal:* append-only execution record, including turn starts, Claude Code requests/responses, tool calls/results, checkpoints, state transitions, errors/retries, world-model commits, final outputs and completion.
- *SQLite:* the current authoritative Turtle serialisation of each session's RDF world model, plus revision metadata, the active SHACL shape-set version and optional retained revision history.
- *Conversation representation:* the harness-owned conversation state (D1) is persisted and rebuildable/verifiable against the execution journal and checkpoints; it is not a second execution journal.
- *JetStream:* durable ingress, routing, notifications, lifecycle/diagnostic events, scheduler commands/events, per-client outbox streams, and the dedicated inbox and execution-journal streams per session. There is no separate per-session event stream or quota-control event stream.

No component should assume JetStream alone is the complete application database.

= Reliability and recovery

The system must be designed for process crashes, API failures and broker interruptions.

== Message integrity

Use stable message IDs, idempotent processing, durable acknowledgement, no premature acknowledgement, explicit redelivery policy and bounded delivery attempts. An unacknowledged work message must not be dead-lettered merely because its expected quota-waiting period exceeds a normal acknowledgement timeout. Use a deliberate consumer pause/stop and redelivery strategy, and test it against the selected JetStream client and configuration.

== Session integrity

Enforce sequential message processing, persistent conversation state, recoverable in-progress work and isolated session failures.

== API resilience

Use error classification, bounded retries, request deadlines, cancellation, quota-aware waiting and no busy loops.

== Broker resilience

Use durable consumers, persistent streams, explicit acknowledgement, redelivery handling and dead-letter isolation.

== Observability

Use structured logs, event timelines, execution IDs, message correlation IDs, error classification and service health endpoints.

== Acknowledgement rule

A message is acknowledged only after its successful outcome has been durably committed.

For the router, the routing decision and destination publication must be durable before acknowledging ingress. For a session, conversation state and resulting output must be persisted and durably published before acknowledging the inbox message.

If a process crashes between publication and acknowledgement, idempotency prevents duplicate execution or duplicate user-visible output.

An exhausted-token error is not an ordinary retry. It transitions the service into a waiting state while retaining the original message.

= Lifecycle states

Suggested session states:

#table(columns: (1.25fr, 2.4fr), [*State*], [*Meaning*],
  [`idle`], [Waiting for work.],
  [`working`], [Executing a Claude turn.],
  [`waiting_for_tool`], [Waiting for an external tool.],
  [`waiting_for_quota`], [This service encountered a quota error.],
  [`waiting_for_retry`], [Temporary failure with retry scheduled.],
  [`blocked`], [Requires intervention.],
  [`unavailable`], [The worker or its required dependency is unavailable.]
)

The router has its own lifecycle states, including `active`, `waiting_for_quota` and `recovering`. State transitions are published as lifecycle events.

= Implementation sequence

Phase ordering mirrors `plan/README.md`:

1. *Foundations and spikes.*
2. *Single-session runtime:* Claude Code adapter (D1 rebuilds the prompt each turn), streaming where supported, tools, conversation state, journal persistence and error handling.
3. *World model:* RDF graph, SHACL validation (D3, D4), `get_world_model` and `update_world_model` tools (D2, A3), context summariser.
4. *NATS integration and multiple sessions:* dedicated durable inbox per session, independent state, parallel execution and sequential processing within each session (A1).
5. *Message router:* Claude structured outputs, session discovery, routing, session creation and clarification.
6. *Client API + thin Rex vertical slice:* Tailscale-bound API with bearer tokens (D7), SSE with cursors, minimal Rex integration.
7. *Decentralised quota handling:* local quota error classification, router ingress pause, independent session waiting, recovery at refresh plus 60 seconds and user notifications. No quota-control messages are published.
8. *Scheduler:* one-off messages, cron schedules, persistence, cancellation, missed-execution recovery, delivery deduplication, scheduler commands on NATS (A2).
9. *Administrative interface:* system dashboard, NATS explorer, session explorer, event timelines, quota visibility, scheduler explorer and operational controls (A4).
10. *Full Rex workspace:* Rex-native panes per D5, ontology Bubble Tea pane, server-persistent layout.
11. *Hardening and Pi deployment:* crash recovery, duplicate delivery, quota exhaustion simulation, broker interruption, session isolation, observability, security testing, systemd units per D6.

= Explicit non-goals

The initial implementation will not include multiple LLM providers, a dedicated quota manager, Kafka, Kubernetes, a central agent orchestrator, automatic broadcast to all sessions, a complex distributed database, a general-purpose agent marketplace, an OWL reasoner, or abstractions for speculative future requirements.

= Acceptance criteria

== Agent execution
- Multiple sessions execute concurrently.
- Each session has independent conversation state and an append-only execution journal.
- Each session has its own durable inbox.
- Messages within a session execute sequentially.

== Routing and Rex
- Incoming messages from Rex can be routed automatically or pinned to a manually selected session.
- Manual pinning persists until explicitly changed and bypasses only the routing decision model.
- A session can be manually created in Rex using standard defaults; deletion is admin-only.
- Ambiguous messages can trigger clarification delivered back to Rex.
- Router communication with other services occurs exclusively through NATS.
- Rex disconnection does not lose queued messages or stop agent execution.
- Rex can run on a separate machine from the backend; the backend continues operating when Rex is disconnected or powered off.
- The Rex host requires no local Claude CLI, agent worker, NATS broker, backend database or session workspace.
- The Rex adapter communicates through an authenticated encrypted client API; it does not connect directly to NATS or access backend files/databases.
- Responses and observable events can be recovered after a temporary client/network disconnection using durable identifiers or cursors.
- Backend services, Claude Code and all authoritative session data can be deployed on a headless Raspberry Pi/Linux host independently of Rex.
- Responses can be correlated with the originating Rex conversation.

== World model
- Each session has one authoritative RDF/Turtle world model stored in SQLite, with constraints expressed as SHACL shapes.
- Every turn assesses and, where necessary, validates and commits a world-model revision before completion.
- The journal records model revision changes and can reconcile crashes with SQLite.
- The Rex world-model inspector is read-only, expandable, live-updating and follows the inspected session independently of chat routing.
- Relationship selection navigates to the related entity, expanding the relevant branches.

== Rex interface
- The main chat is the only user interaction point for sending messages.
- Automatic routing and persistent manual session pinning are supported.
- Session inspection is read-only and shows a live execution timeline.
- Inbox and journal status are separately visible for every session.
- Panels have fixed positions, can be resized and collapsed, and cannot be reordered.
- Panel sizes and collapsed states survive Rex restarts.
- Manual session creation uses defaults; deletion is admin-only and audited.
- No experimental Rex features or browser-overlay dependency is required.

== Quota exhaustion
- Router and sessions use the same Claude Code account allowance; there is no quota manager or global concurrency controller.
- A session encountering exhaustion handles it locally, publishes no quota-control message, and retains its unprocessed message.
- The router handles exhaustion locally and stops consuming/routing ingress; it publishes no quota-control message.
- Services do not use quota-control messages to coordinate pauses or recovery.
- Sessions that have not encountered the error remain independent; the router pause does not stop already queued session work.
- The router stops consuming ingress.
- New incoming messages accumulate safely.
- The user receives one clear explanation.
- The router and sessions wait until refresh plus 60 seconds.
- Original unprocessed messages are replayed.
- No message is silently lost.

== Scheduling
- An agent can schedule a one-off message.
- An agent can create a recurring cron schedule.
- Schedules survive restarts.
- Messages are delivered to the correct dedicated session inbox.
- Duplicate schedule execution is prevented.

== Administration
- Every NATS stream and consumer is inspectable.
- Every session's status is visible.
- Pending messages can be inspected.
- Quota state and recovery timing are visible.
- Scheduled messages can be inspected and managed.
- Administrative actions are audited.

== Backend topology
- The backend runs as separate systemd-managed processes (`api`, `router`, `worker`, `scheduler`, `admin`) built from one `agentd` binary, alongside a standalone `nats-server`.
- Each service communicates with others only through NATS, except where a read-only SQLite file is explicitly owned by one service and opened read-only by another.
- Restarting any single service does not lose durable work or require restarting the others.

== Network and auth
- The client API listens only on the Tailscale interface and presents a Tailscale-issued HTTPS certificate.
- Clients authenticate with a per-client bearer token stored in the Rex host's secure storage; admin UI uses separate credentials.
- NATS/JetStream, SQLite files and session workspaces are not reachable from the Rex host over the tailnet.

== Reliability
- Restarting a session does not lose its inbox.
- Restarting the router does not lose ingress messages.
- Restarting the scheduler does not lose schedules.
- Duplicate delivery does not cause duplicate execution.
- A failed session does not stop unrelated sessions.
- Broker interruption does not silently discard durable work.

= Final architectural position

The result is a small, headless, event-driven agent platform written in Go, with a replaceable network-connected Rex client. The reference deployment places the backend on a Raspberry Pi/Linux host and Rex on a separate desktop machine; co-location is optional, not required.

Claude provides intelligence. NATS provides communication and durable delivery. Each session provides an independent execution environment. The router provides contextual message routing and protects the ingress boundary. The scheduler gives agents the ability to arrange future work. Rex terminal is the initial chat interface, communicating through an authenticated encrypted client API over Tailscale. The Rex host is a thin client and does not host agent execution or authoritative data. The backend (including Claude Code, NATS/JetStream, workers, tools, SQLite and RDF/SHACL world models) runs independently on a headless Linux machine. The administrative web application makes the platform observable and manageable.

The system has no central orchestration or quota-control authority. Each service owns its own state and error handling. Services communicate through durable work messages and ordinary lifecycle events over NATS; usage-limit errors are handled locally and do not generate inter-service control messages.

Router and sessions use the same Claude Code account allowance. The router simply stops consuming and routing ingress when it encounters a usage-limit error, then independently retries after the reset window. A session that encounters a usage-limit error pauses only its own inbox and independently retries. Neither publishes quota-control messages, and the router pause does not stop sessions processing work already in their queues.

The intended result is a platform that behaves predictably when agents fail, Claude becomes unavailable, messages accumulate or individual services restart — while keeping the user informed throughout.
