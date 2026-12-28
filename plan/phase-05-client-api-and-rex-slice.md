# Phase 5 — Client API + thin Rex vertical slice

Part of the [implementation plan](README.md). Relevant design: [architecture.md](architecture.md) §9.

## Where the work happens

See [development-environment.md](development-environment.md).

**Pi agent:** the API, Tailscale binding on the Pi, `agent chat`. Test `agent chat` end to end from the Pi (loopback and tailnet address) and publish a `darwin/arm64` build.

**Handover to local agent:** install the client on the Mac, store the token in Keychain, run chat in a Rex pane against the Pi, and test disconnect/reconnect with cursor resume. The phase isn't complete until that handover passes.

## Testing

Test first, per [testing-strategy.md](testing-strategy.md): each issue in this phase lists its required tests, and they're written and seen failing before implementation. The coverage gates and full regression suite apply to every PR.

## Scope

- `agentd api` (auth, messages, SSE with cursors, sessions, routing pin), `agent chat` only, Tailscale binding.
- First real end-to-end run: Mac Rex → Pi backend.

**Tests / exit criteria:** reconnect with `Last-Event-ID` ⇒ no missed or duplicated events; Rex host offline ⇒ backend continues; bad token or oversize input rejected.

---

← [Phase 4 — Router](phase-04-router.md) · [Plan index](README.md) · [Phase 6 — Decentralised quota handling](phase-06-quota-handling.md) →
