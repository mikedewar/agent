# Phase 0 — Foundations & spikes (de-risk first)

Part of the [implementation plan](README.md). Relevant design: [architecture.md](architecture.md) §1, §2, §6.

## Where the work happens

See [development-environment.md](development-environment.md).

**Pi agent:** repo scaffold, CI, testkit, spikes S1 (Claude Code CLI on the Pi, which is the runtime's real target), S2, S3 (measure stream overhead on the Pi itself), S5.

**Handover to local agent:** spike S4 (Rex capabilities). Open the `needs-local-device` issue at the start of the phase so the results are ready for the Phase 5 and 9 design; the S4 results decide how panes are collapsed and restored.

## Testing

Test first, per [testing-strategy.md](testing-strategy.md): each issue in this phase lists its required tests, and they're written and seen failing before implementation. The coverage gates and full regression suite apply to every PR.

## Scope

- **S1 Claude Code CLI:** confirm the flags for headless `-p`, stream-json event shapes, `--mcp-config`/`--strict-mcp-config`, disabling native tools, structured JSON output for the router, the quota/usage-limit error text and exit code, whether a reset time is reported, and headless auth on Raspberry Pi OS (arm64). Record the results in `internal/claudecode/VERSIONS.md` with captured fixtures.
- **S2 MCP:** a Go SDK stdio server spawned by `claude`, round-tripping a tool call via a unix socket to a parent process.
- **S3 JetStream:** hold an unacked message for over 2 h with `InProgress()`, consumer pause/resume, `MaxDeliver=-1` behaviour, Msg-Id dedup window, many-streams overhead on a Pi (for example 50 sessions = 100 streams).
- **S4 Rex:** splits with ratios, programmatic resize, collapse options, Lua keybinding to run `agent inspect`, session persistence across app and server restarts, reading layout via `rex session inspect --json`.
- **S5 Turtle:** pick a parser/serialiser (evaluate `knakk/rdf`, `deiu/rdf2go`, or write a small Turtle 1.1 parser), and check round-trip fidelity against the W3C Turtle test suite subset.
- Repo scaffold, CI (`go test`, `go vet`, `staticcheck`, linux/arm64 cross-build), `testkit` (embedded nats-server, fake claude), migrations framework.
- **Test harness, built before any Phase 1 code:** CI gates with coverage ratchet and test-first check (#54), clock and determinism (#55), shared helpers including crash points and subject spy (#56), L3 runner and weekly canary (#57), Pi system and nightly harness with performance budgets (#58), acceptance matrix (#59).

**Exit criteria:** spike notes written. Design doc updated to v1.12 (D1–D7, A1–A6).

---

[Plan index](README.md) · [Phase 1 — Single-session runtime (no router, local CLI driver)](phase-01-single-session-runtime.md) →
