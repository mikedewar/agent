# Phase 8 — Administrative web app

Part of the [implementation plan](README.md). Relevant design: [architecture.md](architecture.md) §10.

## Where the work happens

See [development-environment.md](development-environment.md).

**Pi agent only.** Test the admin UI from the Pi with HTTP-level tests; a browser check over the tailnet is optional and can be done by the user.

## Testing

Test first, per [testing-strategy.md](testing-strategy.md): each issue in this phase lists its required tests, and they're written and seen failing before implementation. The coverage gates and full regression suite apply to every PR.

## Scope

- All pages and actions in §10, audit, auth.

**Tests / exit criteria:** handler tests, an audit row for every mutation, purge or delete requires confirmation, the admin view never caches queue state (reads JetStream live).

---

← [Phase 7 — Scheduler](phase-07-scheduler.md) · [Plan index](README.md) · [Phase 9 — Full Rex workspace](phase-09-full-rex-workspace.md) →
