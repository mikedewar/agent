# Phase 3 — NATS integration & multiple sessions

Part of the [implementation plan](README.md). Relevant design: [architecture.md](architecture.md) §3, §6.

## Where the work happens

See [development-environment.md](development-environment.md).

**Pi agent only.** Run nats-server for dev on its own port and data directory.

## Testing

Test first, per [testing-strategy.md](testing-strategy.md): each issue in this phase lists its required tests, and they're written and seen failing before implementation. The coverage gates and full regression suite apply to every PR.

## Scope

- Stream/consumer provisioning, ingress → inbox (temporary direct mapping), worker hosting N actors, dedup tables, outbox, session create/delete handling, acknowledgement rule end to end.

**Tests / exit criteria:** parallel sessions run concurrently; ordering within a session; duplicate delivery ⇒ single execution and single output; kill worker mid-turn ⇒ resumed correctly; one failing session does not block others.

---

← [Phase 2 — World model (RDF + SHACL)](phase-02-world-model-rdf-shacl.md) · [Plan index](README.md) · [Phase 4 — Router](phase-04-router.md) →
