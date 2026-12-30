# Performance budgets

The nightly suite (`make test-nightly`) compares measurements from the L2 Pi test harness against the budgets here. If any observed value exceeds `budget + tolerance` the nightly fails and opens or updates a single `regression`-labelled GitHub issue (see [tools/nightly](../tools/nightly) and [deploy/pi/agentd-test-nightly.service](../deploy/pi/agentd-test-nightly.service)).

Numbers below are seeded from the Phase 0 JetStream spike on **pi-diane** (Raspberry Pi 5, 8 GB, Debian bookworm aarch64, Go 1.27, `nats-server` v2.15.4 embedded) — see [deploy/pi/notes/jetstream-spike.md](../deploy/pi/notes/jetstream-spike.md). The S3 numbers set the baseline; the budgets add ±50 % headroom (per the spike's recommendation) so a routine Pi-OS kernel bump isn't a flaky alarm.

## Budget format

Each row is `Name | Budget | Tolerance | Unit | Test`. The `Test` column points at the authoritative test that produces the measurement.

The nightly's pass rule is:

    observed <= budget + tolerance

Tolerance covers measurement noise only, not a free raise of the ceiling — if observed values consistently sit above `budget`, update the budget here in the same PR that adjusts the ratchet.

## Budgets

| Name | Budget | Tolerance | Unit | Test |
|---|---:|---:|---|---|
| `jetstream_create_100_streams_ms` | 250 | ±50 | ms | `BenchmarkPiStreams_50Sessions` |
| `jetstream_open_fds_per_stream` | 1 | ±0 | fd | `BenchmarkPiStreams_50Sessions` |
| `jetstream_heap_delta_100_streams_mb` | 8 | ±1 | MB | `BenchmarkPiStreams_50Sessions` |
| `jetstream_sys_delta_100_streams_mb` | 10 | ±1 | MB | `BenchmarkPiStreams_50Sessions` |

Future phases will add budgets as their tests land:

- Phase 1 (bootstrap): `boot_time_ms` (`TestPiBoot_ColdStart`).
- Phase 3 (control plane): `turn_overhead_ms` excluding the real Claude call (`TestPiSession_TurnOverhead`).
- Phase 3: `mem_per_session_mb` (`BenchmarkPiSessionFootprint`).
- Phase 3: `stream_overhead_bytes` per published control message (`BenchmarkPiControlStreamOverhead`).

The nightly skips budget rows whose test does not yet produce a measurement — so an in-progress phase doesn't spuriously fail the nightly.

## Updating this file

- To raise or lower a budget, edit this file AND land a nightly green run.
- Budgets are intentionally repo-authoritative: changing them is reviewable code.
- Never rename an existing budget in-place; add the new budget and remove the old one as separate rows in the same PR, so an in-flight nightly report doesn't mis-join rows.

## References

- [plan/testing-strategy.md § Pi-side runs](../plan/testing-strategy.md)
- [deploy/pi/notes/jetstream-spike.md](../deploy/pi/notes/jetstream-spike.md)
- [tools/nightly](../tools/nightly)
