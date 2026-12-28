# Phase 7 — Scheduler

Part of the [implementation plan](README.md). Relevant design: [architecture.md](architecture.md) §8.

## Where the work happens

See [development-environment.md](development-environment.md).

**Pi agent only.**

## Testing

Test first, per [testing-strategy.md](testing-strategy.md): each issue in this phase lists its required tests, and they're written and seen failing before implementation. The coverage gates and full regression suite apply to every PR.

## Scope

- Service, persistence, cron with TZ, occurrences, missed-run skip, dedup IDs, the four agent tools, cross-session permission.

**Tests / exit criteria:** fake clock; restart across due times; DST transitions; duplicate-prevention under scheduler crash after publish.

---

← [Phase 6 — Decentralised quota handling](phase-06-quota-handling.md) · [Plan index](README.md) · [Phase 8 — Administrative web app](phase-08-admin-web-app.md) →
