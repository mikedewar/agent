# Phase 4 — Router

Part of the [implementation plan](README.md). Relevant design: [architecture.md](architecture.md) §7.

## Where the work happens

See [development-environment.md](development-environment.md).

**Pi agent only.**

## Testing

Test first, per [testing-strategy.md](testing-strategy.md): each issue in this phase lists its required tests, and they're written and seen failing before implementation. The coverage gates and full regression suite apply to every PR.

## Scope

- Deterministic rules, pin header, Claude structured routing, create/clarify flows, router lifecycle states.

**Tests / exit criteria:** routing table fixtures (fake claude), invalid structured output ⇒ clarify, ack only after durable publish, router restart loses nothing.

---

← [Phase 3 — NATS integration & multiple sessions](phase-03-nats-and-multiple-sessions.md) · [Plan index](README.md) · [Phase 5 — Client API + thin Rex vertical slice](phase-05-client-api-and-rex-slice.md) →
