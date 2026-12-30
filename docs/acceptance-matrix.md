# Acceptance matrix

Every acceptance criterion in [`docs/design-v1.12.typ`](design-v1.12.typ) § _Acceptance criteria_ maps to one or more named tests. CI runs `go run ./tools/acceptance` on every PR; it fails if:

- any criterion from the design doc has no matching row,
- any referenced L0/L1 test does not exist or did not pass in the run,
- any referenced L2/L3/L4 test is missing/failing in the latest recorded results under `tools/acceptance/testdata/recorded/<level>-results.json`.

**Status values.** `pending` (criterion not yet implemented), `in-progress` (tests exist but not all passing), `passing` (every listed test exists and passed in the latest run), `failing` (a listed test failed). A `pending` row may list no tests; a `pending` row that does list tests still has them verified.

**Level values.** L0 unit, L1 component/integration, L2 Pi system, L3 real-Claude canary, L4 Mac acceptance.

Rows reference the phase that will deliver the tests. The issue column points at the tracking issue where known; phases 1–4 are already closed but their test lists are known from the plan.

| ID | Section | Criterion | Tests | Level | Issue | Status |
|----|---------|-----------|-------|-------|-------|--------|
| AE-1 | Agent execution | Multiple sessions execute concurrently. |  | L1 | phase 3 | pending |
| AE-2 | Agent execution | Each session has independent conversation state and an append-only execution journal. |  | L1 | phase 1 | pending |
| AE-3 | Agent execution | Each session has its own durable inbox. |  | L1 | phase 3 | pending |
| AE-4 | Agent execution | Messages within a session execute sequentially. |  | L1 | phase 3 | pending |
| RX-1 | Routing and Rex | Incoming messages from Rex can be routed automatically or pinned to a manually selected session. |  | L1 | phase 4 | pending |
| RX-2 | Routing and Rex | Manual pinning persists until explicitly changed and bypasses only the routing decision model. |  | L1 | phase 4 | pending |
| RX-3 | Routing and Rex | A session can be manually created in Rex using standard defaults; deletion is admin-only. |  | L1 | phase 5 | pending |
| RX-4 | Routing and Rex | Ambiguous messages can trigger clarification delivered back to Rex. |  | L1 | phase 4 | pending |
| RX-5 | Routing and Rex | Router communication with other services occurs exclusively through NATS. |  | L1 | phase 4 | pending |
| RX-6 | Routing and Rex | Rex disconnection does not lose queued messages or stop agent execution. |  | L1 | phase 5 | pending |
| RX-7 | Routing and Rex | Rex can run on a separate machine from the backend; the backend continues operating when Rex is disconnected or powered off. |  | L2 | #32 | pending |
| RX-8 | Routing and Rex | The Rex host requires no local Claude CLI, agent worker, NATS broker, backend database or session workspace. |  | L4 | #46 | pending |
| RX-9 | Routing and Rex | The Rex adapter communicates through an authenticated encrypted client API; it does not connect directly to NATS or access backend files/databases. |  | L1 | #29 | pending |
| RX-10 | Routing and Rex | Responses and observable events can be recovered after a temporary client/network disconnection using durable identifiers or cursors. |  | L1 | #30 | pending |
| RX-11 | Routing and Rex | Backend services, Claude Code and all authoritative session data can be deployed on a headless Raspberry Pi/Linux host independently of Rex. |  | L2 | #47 | pending |
| RX-12 | Routing and Rex | Responses can be correlated with the originating Rex conversation. |  | L1 | #29 | pending |
| WM-1 | World model | Each session has one authoritative RDF/Turtle world model stored in SQLite, with constraints expressed as SHACL shapes. |  | L1 | phase 2 | pending |
| WM-2 | World model | Every turn assesses and, where necessary, validates and commits a world-model revision before completion. |  | L1 | phase 2 | pending |
| WM-3 | World model | The journal records model revision changes and can reconcile crashes with SQLite. |  | L1 | phase 2 | pending |
| WM-4 | World model | The Rex world-model inspector is read-only, expandable, live-updating and follows the inspected session independently of chat routing. |  | L1 | #44 | pending |
| WM-5 | World model | Relationship selection navigates to the related entity, expanding the relevant branches. |  | L1 | #44 | pending |
| RI-1 | Rex interface | The main chat is the only user interaction point for sending messages. |  | L4 | #46 | pending |
| RI-2 | Rex interface | Automatic routing and persistent manual session pinning are supported. |  | L1 | #31 | pending |
| RI-3 | Rex interface | Session inspection is read-only and shows a live execution timeline. |  | L1 | #43 | pending |
| RI-4 | Rex interface | Inbox and journal status are separately visible for every session. |  | L1 | #42 | pending |
| RI-5 | Rex interface | Panels have fixed positions, can be resized and collapsed, and cannot be reordered. |  | L4 | #46 | pending |
| RI-6 | Rex interface | Panel sizes and collapsed states survive Rex restarts. |  | L4 | #46 | pending |
| RI-7 | Rex interface | Manual session creation uses defaults; deletion is admin-only and audited. |  | L1 | #40 | pending |
| RI-8 | Rex interface | No experimental Rex features or browser-overlay dependency is required. |  | L4 | #46 | pending |
| QE-1 | Quota exhaustion | Router and sessions use the same Claude Code account allowance; there is no quota manager or global concurrency controller. |  | L1 | #33 | pending |
| QE-2 | Quota exhaustion | A session encountering exhaustion handles it locally, publishes no quota-control message, and retains its unprocessed message. |  | L1 | #34 | pending |
| QE-3 | Quota exhaustion | The router handles exhaustion locally and stops consuming/routing ingress; it publishes no quota-control message. |  | L1 | #34 | pending |
| QE-4 | Quota exhaustion | Services do not use quota-control messages to coordinate pauses or recovery. |  | L1 | #34 | pending |
| QE-5 | Quota exhaustion | Sessions that have not encountered the error remain independent; the router pause does not stop already queued session work. |  | L1 | #34 | pending |
| QE-6 | Quota exhaustion | The router stops consuming ingress. |  | L1 | #33 | pending |
| QE-7 | Quota exhaustion | New incoming messages accumulate safely. |  | L1 | #33 | pending |
| QE-8 | Quota exhaustion | The user receives one clear explanation. |  | L1 | #33 | pending |
| QE-9 | Quota exhaustion | The router and sessions wait until refresh plus 60 seconds. |  | L1 | #33 | pending |
| QE-10 | Quota exhaustion | Original unprocessed messages are replayed. |  | L1 | #33 | pending |
| QE-11 | Quota exhaustion | No message is silently lost. |  | L1 | #33 | pending |
| SC-1 | Scheduling | An agent can schedule a one-off message. |  | L1 | #35 | pending |
| SC-2 | Scheduling | An agent can create a recurring cron schedule. |  | L1 | #35 | pending |
| SC-3 | Scheduling | Schedules survive restarts. |  | L2 | #35 | pending |
| SC-4 | Scheduling | Messages are delivered to the correct dedicated session inbox. |  | L1 | #36 | pending |
| SC-5 | Scheduling | Duplicate schedule execution is prevented. |  | L1 | #35 | pending |
| AD-1 | Administration | Every NATS stream and consumer is inspectable. |  | L1 | #39 | pending |
| AD-2 | Administration | Every session's status is visible. |  | L1 | #40 | pending |
| AD-3 | Administration | Pending messages can be inspected. |  | L1 | #39 | pending |
| AD-4 | Administration | Quota state and recovery timing are visible. |  | L1 | #40 | pending |
| AD-5 | Administration | Scheduled messages can be inspected and managed. |  | L1 | #40 | pending |
| AD-6 | Administration | Administrative actions are audited. |  | L1 | #38 | pending |
| BT-1 | Backend topology | The backend runs as separate systemd-managed processes (`api`, `router`, `worker`, `scheduler`, `admin`) built from one `agentd` binary, alongside a standalone `nats-server`. |  | L2 | #53 | pending |
| BT-2 | Backend topology | Each service communicates with others only through NATS, except where a read-only SQLite file is explicitly owned by one service and opened read-only by another. |  | L2 | #53 | pending |
| BT-3 | Backend topology | Restarting any single service does not lose durable work or require restarting the others. |  | L2 | #53 | pending |
| NA-1 | Network and auth | The client API listens only on the Tailscale interface and presents a Tailscale-issued HTTPS certificate. |  | L2 | #53 | pending |
| NA-2 | Network and auth | Clients authenticate with a per-client bearer token stored in the Rex host's secure storage; admin UI uses separate credentials. |  | L2 | #53 | pending |
| NA-3 | Network and auth | NATS/JetStream, SQLite files and session workspaces are not reachable from the Rex host over the tailnet. |  | L2 | #53 | pending |
| RE-1 | Reliability | Restarting a session does not lose its inbox. |  | L2 | #34 | pending |
| RE-2 | Reliability | Restarting the router does not lose ingress messages. |  | L2 | #50 | pending |
| RE-3 | Reliability | Restarting the scheduler does not lose schedules. |  | L2 | #35 | pending |
| RE-4 | Reliability | Duplicate delivery does not cause duplicate execution. |  | L1 | phase 3 | pending |
| RE-5 | Reliability | A failed session does not stop unrelated sessions. |  | L1 | phase 3 | pending |
| RE-6 | Reliability | Broker interruption does not silently discard durable work. |  | L2 | #50 | pending |

## Updating this file

- When an issue adds a test that proves a criterion, list the test's bare name (no package path) in the `Tests` column of that row, and bump the status from `pending` to `passing` once CI shows it green.
- When a new acceptance criterion is added to the design doc, add a row. CI's `TestMatrix_EveryDesignDocCriterionHasARow` enforces one-row-per-criterion.
- Never rephrase a row's `Criterion` text without a matching edit in the design doc — they are matched by exact string.
