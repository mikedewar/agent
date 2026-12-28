# Phase 9 — Full Rex workspace

Part of the [implementation plan](README.md). Relevant design: [architecture.md](architecture.md) §9.

## Where the work happens

See [development-environment.md](development-environment.md).

**Pi agent:** all pane programs, the ontology Bubble Tea model and its unit tests, `agent inspect`, the workspace launcher and `init.lua` snippet (source and lint only), and `darwin/arm64` builds. Run each pane in a Linux terminal against the dev API to check behaviour.

**Handover to local agent:** run `agent workspace up` in Rex, verify the fixed layout, resize/collapse keybindings and layout restore after Rex restarts, and check pane rendering, especially the ontology pane. Report with `rex capture` output or screenshots.

## Testing

Test first, per [testing-strategy.md](testing-strategy.md): each issue in this phase lists its required tests, and they're written and seen failing before implementation. The coverage gates and full regression suite apply to every PR.

## Scope

- Backend: `GET /v1/sessions/{id}/world-model` (Turtle plus parsed tree JSON) with an SSE push on each world-model commit, feeding the ontology pane.
- `agent sessions`, `agent timeline`, `agent ontology` (Bubble Tea), `agent inspect`, `agent workspace up|save`, `init.lua` keybindings, layout persistence.

**Tests / exit criteria:** manual acceptance checklist plus unit tests for the ontology tree model and navigation; layout survives a Rex restart.

---

← [Phase 8 — Administrative web app](phase-08-admin-web-app.md) · [Plan index](README.md) · [Phase 10 — Hardening & Pi deployment](phase-10-hardening-and-deployment.md) →
