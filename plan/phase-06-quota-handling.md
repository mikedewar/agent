# Phase 6 — Decentralised quota handling

Part of the [implementation plan](README.md). Relevant design: [architecture.md](architecture.md) §3, §7.

## Where the work happens

See [development-environment.md](development-environment.md).

**Pi agent only.** Quota tests use the fake `claude`; at most one deliberate real-CLI check.

## Testing

Test first, per [testing-strategy.md](testing-strategy.md): each issue in this phase lists its required tests, and they're written and seen failing before implementation. The coverage gates and full regression suite apply to every PR.

## Scope

- `internal/quota` local state machine used by the router and each session; wait until reset + 60 s (with jitter, and backoff when the reset time is unknown); probe call; single user notification (deduplicated per incident); lifecycle observations only.

**Tests / exit criteria (fake claude):** session A exhausted while B continues; router exhausted ⇒ ingress accumulates while queued session work continues; wait longer than AckWait ⇒ no redelivery storm or dead-letter; original message processed first after recovery; no quota-control messages on any subject (asserted by a subject spy).

---

← [Phase 5 — Client API + thin Rex vertical slice](phase-05-client-api-and-rex-slice.md) · [Plan index](README.md) · [Phase 7 — Scheduler](phase-07-scheduler.md) →
