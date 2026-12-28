# Phase 1 — Single-session runtime (no router, local CLI driver)

Part of the [implementation plan](README.md). Relevant design: [architecture.md](architecture.md) §1, §2, §3, §4.

## Where the work happens

See [development-environment.md](development-environment.md).

**Pi agent only.** Create `deploy/pi/dev.env` and use the dev environment (`AGENTD_ENV=dev`) and the fake `claude` by default; the runtime's `claude` uses its own `CLAUDE_CONFIG_DIR`.

## Testing

Test first, per [testing-strategy.md](testing-strategy.md): each issue in this phase lists its required tests, and they're written and seen failing before implementation. The coverage gates and full regression suite apply to every PR.

## Scope

- Claude Code adapter, MCP shim, tool registry and the 4 file/shell tools with policies, session actor (outer and inner loop), conversation store and prompt rebuild, compaction, per-session JetStream journal, state machine, error classification, cancellation and timeouts.
- `agentd worker --single <session>` + `agentd dev send "<msg>"` for manual runs.

**Tests / exit criteria:** tool discovery for all four tools; native tools unreachable; workspace escape (`..`, symlink); permission denial; timeout and process-group kill; oversized output truncation; crash between tool start and completion ⇒ `uncertain`; conversation rebuild from journal equals the stored state.

---

← [Phase 0 — Foundations & spikes (de-risk first)](phase-00-foundations-and-spikes.md) · [Plan index](README.md) · [Phase 2 — World model (RDF + SHACL)](phase-02-world-model-rdf-shacl.md) →
