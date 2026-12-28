# Phase 10 — Hardening & Pi deployment

Part of the [implementation plan](README.md). Relevant design: [architecture.md](architecture.md) all sections.

## Where the work happens

See [development-environment.md](development-environment.md).

**Pi agent:** all deployment, systemd, backups, chaos and security work, run on the Pi. Install production and dev side by side without interference.

**Handover to local agent:** a clean install and upgrade of the client from the documented instructions, plus the client/backend version-compatibility check. The acceptance walk-through needs both hosts.

## Testing

Test first, per [testing-strategy.md](testing-strategy.md): each issue in this phase lists its required tests, and they're written and seen failing before implementation. The coverage gates and full regression suite apply to every PR.

## Scope

- systemd units (Restart=always, separate users: `agentd`, `agent-tools`), nats-server config, log rotation, backup of SQLite and the JetStream store, install script, health endpoints.
- Chaos suite: kill -9 each process mid-turn, NATS restart, disk full, quota simulation, duplicate injection.
- Security review: token handling, path policy, env scrubbing, tailnet-only binds, admin CSRF.
- Walk the full acceptance criteria list from the design doc and record pass/fail.

---

← [Phase 9 — Full Rex workspace](phase-09-full-rex-workspace.md) · [Plan index](README.md)
