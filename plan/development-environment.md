# Development environment, deployment targets and handover

Part of the [implementation plan](README.md). **Read this first if you are a coding agent working on this repository.**

## Where the system runs

The system has two deployment targets on two different machines:

| Target | Machine | What runs there |
|---|---|---|
| **Backend** | Remote **Raspberry Pi 5**: headless Linux, `linux/arm64`, reached over Tailscale | Everything authoritative. `agentd` services (api, router, worker, scheduler, admin, mcp-shim), `nats-server`, the Claude Code CLI used by the runtime, SQLite databases, session workspaces, world models, systemd units. |
| **Rex client** | The user's **local desktop**: macOS, `darwin/arm64` | Rex, the `agent` client binary (chat, sessions, timeline and ontology panes, workspace launcher), the Rex `init.lua` keybinding snippet, and the client token in the macOS Keychain. |

The backend is the product, and the client is a thin integration around it. Apart from the Rex integration, **everything is built, run and tested on the Pi.**

## Where development happens

The primary coding agent runs **on the Pi**, in a checkout of this repository. That puts it on the backend's own target: same OS, architecture, filesystem layout, systemd and Claude Code installation. It owns almost all of the work.

A secondary **local agent** on the Mac is used only for work that needs macOS, Rex or a physical view of the Rex app. The Pi agent hands that work over explicitly (see [Handover protocol](#handover-protocol)).

### What the Pi agent builds and verifies

- All backend code, tests and tooling (`cmd/agentd`, `internal/*`, `tools/*`, `deploy/pi`).
- **All client code as well**, because the client is plain Go:
  - `cmd/agent` and `internal/clientui` compile and unit-test on Linux. Panes are ordinary terminal programs, so the Pi agent can run them in its own terminal against the local API to check output and behaviour.
  - Bubble Tea models for the ontology pane are tested with model-level unit tests (input messages → state/view), not by looking at a screen.
  - It cross-compiles the client for macOS: `GOOS=darwin GOARCH=arm64 go build ./cmd/agent`. It publishes the binary as a CI artifact or GitHub release asset for the local agent to install.
- The client API, tested end to end from the Pi itself (loopback, and the tailnet address) with the real `agent chat` binary built for Linux.
- `deploy/rex/` files (workspace launcher script, `init.lua` snippet) as **source only**. The Pi agent writes them and lints them (`shellcheck`, `luac -p` if available), and does not run them.
- Pi deployment: systemd units, nats-server config, Tailscale serve/cert setup, install script, backups. All of this is exercised on the Pi.

### What must be handed over to a local agent

The local agent only does work that the Pi physically can't:

| Work | Why it needs the Mac | Phase |
|---|---|---|
| **Spike S4: Rex capabilities.** Splits with ratios, programmatic resize, collapse options, Lua keybindings, layout persistence across app/server restarts, `rex session inspect --json` layout data. | Needs the Rex app and its server | 0 |
| Install the darwin `agent` binary; store the client token in Keychain; confirm the Mac can reach the Pi API over Tailscale | macOS Keychain, the Mac's tailnet node | 5 |
| End-to-end chat run from a Rex pane on the Mac to the Pi; disconnect/reconnect test (sleep the Mac, drop Wi-Fi) with `Last-Event-ID` resume | Real network path and real Rex | 5 |
| Run `agent workspace up`, verify the fixed layout, resize/collapse keybindings, layout restore after Rex restart; capture screenshots or `rex capture` output | Rex app | 9 |
| Visual check of the ontology pane (Bubble Tea) and the other panes in Rex: colours, sizing, key handling | Rex terminal rendering | 9 |
| Client install/upgrade instructions verified from a clean Mac account; client/backend protocol version compatibility check | macOS | 10 |

Anything not in this table belongs on the Pi. If the Pi agent finds itself wanting to hand over something else, it should first try to make it testable on Linux, for example by extracting logic out of the Rex glue.

### Rules for the Pi agent

1. **Assume no Rex, no macOS and no GUI** on the Pi. Don't call `rex` or `security`, and don't open URLs. Code paths that use them sit behind small interfaces with Linux test doubles.
2. **Don't disturb the running system.** The Pi may also host a deployed instance of the backend. Development runs use their own data directory, NATS port and API port (`AGENTD_ENV=dev`, see `deploy/pi/dev.env`). They never touch the production systemd units, `/var/lib/agentd`, or production NATS.
3. **Keep the runtime's Claude Code separate from your own.** The runtime invokes `claude` itself. It must run with its own config dir (`CLAUDE_CONFIG_DIR=/var/lib/agentd/claude` or the dev equivalent) under the `agentd` user, so it never reads or rewrites the coding agent's own Claude Code settings, MCP config or session history.
4. **Test first, and follow [testing-strategy.md](testing-strategy.md)** for levels, coverage gates and the Pi-only runs (`make test-pi`, nightly, `make test-realclaude`).
5. **Quota is shared.** The coding agent, the runtime and any `-tags realclaude` tests all draw on the same Claude allowance. Default to the fake `claude` (`testkit/fakeclaude`). Run real-CLI tests deliberately, few at a time, and never in a loop.
6. **Mind the hardware.** Pi 5 builds are slower and memory is limited: use `go test -p 2` and avoid running the full chaos suite concurrently with other heavy work. Report timings that might matter on the target (for example stream counts, SQLite contention).
7. **Hand over early and specifically.** As soon as a handover item's prerequisites are on `main`, open the handover rather than batching it at the end of the phase.

## Handover protocol

Handovers between the Pi agent and the local agent use **GitHub issues** on this repository with the label `needs-local-device`. The Pi agent creates the label the first time it's needed.

The Pi agent opens one issue per handover item, containing:

```markdown
## Handover: <short title>
Phase: <n>    Blocking: <yes/no — what waits on it>
Commit: <sha on main>    Client artifact: <link to darwin/arm64 build, if any>

### Context
<one paragraph: what was built and why the Mac is needed>

### Steps
1. <exact commands to run on the Mac, including install/upgrade of the client binary>
2. ...

### Expected results
- <observable outcome per step>

### Report back
- Pass/fail per expected result
- `rex capture` output, screenshots or logs where relevant
- Any Rex behaviour that differs from the plan (for the S4 spike: the capabilities matrix)
```

The local agent:
- works only from the issue, the referenced commit and published artifacts, and doesn't need backend credentials beyond the client token;
- reports results as an issue comment. If client code must change, it opens a small PR against `main` that touches only client or `deploy/rex/` files, and the Pi agent reviews it;
- closes the issue when every expected result passes. Otherwise it leaves the issue open with findings, and the Pi agent fixes them and re-requests.

The Pi agent treats an open blocking handover as a dependency. It continues with unblocked backend work in the meantime, and records the dependency in the phase's exit checklist.
