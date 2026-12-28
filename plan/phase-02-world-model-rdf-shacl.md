# Phase 2 — World model (RDF + SHACL)

Part of the [implementation plan](README.md). Relevant design: [architecture.md](architecture.md) §5.

## Where the work happens

See [development-environment.md](development-environment.md).

**Pi agent only.**

## Testing

Test first, per [testing-strategy.md](testing-strategy.md): each issue in this phase lists its required tests, and they're written and seen failing before implementation. The coverage gates and full regression suite apply to every PR.

## Scope

- Turtle parse/serialise, `agent:` vocabulary and base shapes, SHACL subset validator, `get_world_model` / `update_world_model` tools, staged commit at turn end, revision history, context summariser, crash reconciliation.

**Tests / exit criteria:** W3C SHACL core test-suite subset for implemented constraints; malformed or invalid candidates never replace the current one; stale `base_revision` is rejected; "unchanged" is journaled when the tool isn't called; crash after the SQLite commit and before the journal event is reconciled.

---

← [Phase 1 — Single-session runtime (no router, local CLI driver)](phase-01-single-session-runtime.md) · [Plan index](README.md) · [Phase 3 — NATS integration & multiple sessions](phase-03-nats-and-multiple-sessions.md) →
