# Phase 5 — Client API + thin Rex vertical slice

Part of the [implementation plan](README.md). Relevant design: [architecture.md](architecture.md) §2.9.

## Scope

- `agentd api` (auth, messages, SSE with cursors, sessions, routing pin), `agent chat` only, Tailscale binding.
- First real end-to-end run: Mac Rex → Pi backend.

**Tests / exit criteria:** reconnect with `Last-Event-ID` ⇒ no missed or duplicated events; Rex host offline ⇒ backend continues; bad token or oversize input rejected.

---

← [Phase 4 — Router](phase-04-router.md) · [Plan index](README.md) · [Phase 6 — Decentralised quota handling](phase-06-quota-handling.md) →
