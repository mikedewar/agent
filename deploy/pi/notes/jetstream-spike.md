# JetStream spike (S3) — findings

Spike for [issue #5](https://github.com/mikedewar/agent/issues/5). Validates
the JetStream behaviours the quota handling and session fan-out in
[plan/architecture.md](../../../plan/architecture.md) §3 and §6 rely on.

Measurements below are from **pi-diane** (Raspberry Pi 5, 8 GB RAM, Debian
bookworm aarch64, Go 1.27, `nats-server` v2.15.4 embedded). The identical
L1 tests pass on ubuntu amd64/arm64 in CI; the L2 numbers are the Pi ones.

## Verdict

Go / 2-stream-per-session (inbox + journal) with the behaviours below.
Nothing surprising; the plan stands.

## Behaviours confirmed

All in [`internal/bus/jetstream_test.go`](../../../internal/bus/jetstream_test.go):

| Behaviour | Test | Verdict |
|---|---|---|
| Unacked msg held past AckWait with periodic `InProgress()` is not redelivered | `TestJetStream_InProgressSuppressesRedelivery` | ✅ held 20s with `AckWait=2s`, no redelivery. The real 2h hold runs nightly on the Pi via `TestPiJetStream_InProgressHoldsTwoHours`. |
| Pull consumer pause/resume keeps in-flight message | `TestJetStream_ConsumerPauseResumeKeepsInFlight` | ✅ `Stream.PauseConsumer` + `ResumeConsumer`; `InProgress()` and `Ack()` both succeed while paused; next `Fetch` after resume returns the next message. |
| `MaxDeliver=-1` survives server restart | `TestJetStream_MaxDeliverUnlimitedAcrossServerRestart` | ✅ fetched → didn't ack → AckWait expired → `Server.Restart()` (same file store) → next `Fetch` returns the same message with `NumDelivered≥2`. |
| `Nats-Msg-Id` dedup inside the window suppresses a duplicate | `TestJetStream_MsgIdDedupWithinWindow` | ✅ stream `Duplicates=10s`, two publishes with the same id → `State.Msgs == 1`. |
| `Nats-Msg-Id` after the window delivers again | `TestJetStream_MsgIdDedupAfterWindowDelivers` | ✅ stream `Duplicates=500ms`, publish, sleep 700ms, publish → `State.Msgs == 2`. |

### AckWait notes

- `InProgress()` does **not** send an ack and does **not** change the
  consumer-side `AckWait`; it resets the server-side redelivery timer. The
  effective behaviour is "AckWait with a keep-alive".
- `AckWait` is on the **consumer**, not the stream. It can be updated with
  `CreateOrUpdateConsumer`.
- A paused consumer still accepts `InProgress()` and `Ack()` from the
  client; what pause blocks is the server-side delivery loop.

### Dedup window

- Default is 2 minutes server-side; override per-stream with
  `StreamConfig.Duplicates`. The spike uses 10 s and 500 ms.
- Window is per-stream, not per-subject-filter. Two streams on disjoint
  subjects dedup independently.
- The window is a **sliding** window on the server; it's safe to pick a
  value just over the longest retry budget of a single publisher.

### `MaxDeliver=-1`

- Durable consumer on a `FileStorage` stream — fine across server restart
  from the same store directory. `NumDelivered` continues to climb.
- It's still worth a redelivery-count telemetry hook in `internal/bus`
  (phase 3) so a stuck message is visible; unlimited redelivery is a
  policy, not a hope.

## Pi overhead — 50 sessions / 100 streams

[`BenchmarkPiStreams_50Sessions`](../../../internal/bus/pi_system_test.go)
creates two streams per session (inbox + journal) on a fresh embedded
nats-server backed by the Pi SD card:

```json
{
  "sessions":          50,
  "streams":           100,
  "elapsed_seconds":   0.077696081,
  "heap_alloc_delta":  3725032,
  "sys_delta":         4489216,
  "open_fds_delta":    100,
  "goos":              "linux",
  "goarch":            "arm64"
}
```

- **Wall-clock to create 100 streams:** 77 ms on a Pi 5 with the SD card.
- **Heap allocated for the server-side state:** ~3.7 MB after the 100
  streams land (measured on the Go runtime hosting the embedded server).
- **Open file descriptors:** +100 exactly (1 per stream). At 50 sessions
  the server is at 110 open FDs total, including the listener and the
  JetStream metadata files. Comfortably inside the default 1024
  `ulimit -n`.
- **Sys mem delta (process-wide):** +4.4 MB.

### What this tells us about the plan

- The "~100 streams at 50 sessions" number in #5 maps to ~4 MB of state
  and 100 FDs. Going to 200 sessions on a Pi is still fine from a
  descriptor budget (would land around 410 FDs); memory is dominated by
  file-store page cache, not Go heap.
- Startup time is irrelevant: 100 streams come up in under 80 ms, so a
  recovery after `agentd` restart won't block the session actor pool.
- **Go/no-go on 2-streams-per-session: GO.**

## Seeds for `docs/performance-budgets.md` (#58)

These are the baseline numbers #58 will ratchet against. Record them in
the budgets doc with ±50% headroom so a routine Pi-OS kernel bump doesn't
turn into a flaky alarm.

| Metric | Baseline (Pi 5, SD) | Proposed budget |
|---|---|---|
| Time to create 100 streams on startup | 78 ms | < 250 ms |
| Open FDs per stream | 1 | ≤ 1 |
| Heap allocated for 100 streams (server-side) | 3.7 MB | ≤ 8 MB |
| Sys mem delta for 100 streams (process-wide) | 4.5 MB | ≤ 10 MB |

The 2h-hold test has no "budget" — pass/fail. It exists so we notice if a
future NATS release changes the `InProgress()` contract.

## Feed into `internal/bus` (Phase 3)

The spike doesn't add wrapper code yet (Phase 0 is "measure, don't build"),
but it sets the choices Phase 3 should honour:

1. **Explicit-ack, durable pull consumers** with `AckWait=30s` and
   `MaxDeliver=-1`. Session workers keep the message alive with a
   `InProgress()` ticker at `AckWait/2`.
2. **Two streams per session.** `agent.session.<id>.inbox` (WorkQueue,
   file storage) and `agent.session.<id>.journal` (append-only, file
   storage). Keep the consumer on the inbox; the journal is read-only
   except for the session actor.
3. **Publish with `Nats-Msg-Id`** on every control-plane publish. Set
   `StreamConfig.Duplicates = 2 * max(retry_budget)`; keep it per-stream
   rather than global.
4. **Pause/resume via `Stream.PauseConsumer` / `ResumeConsumer`**, driven
   by the per-service `internal/quota` state machine (#33). The already-
   fetched message stays in flight; the handler decides when to ack.
5. Add a **redelivery-count metric** and alert on `NumDelivered ≥ 3` per
   message. Unlimited redelivery is a policy, not an "it'll work out".

## Reproducing

From a checkout, on a Pi:

```
# L1 behaviours (fast; also runs on amd64/arm64 CI)
go test -v -count=1 -run TestJetStream ./internal/bus/...

# L2 Pi overhead benchmark (90 s; writes JSON report to stdout)
go test -tags pisystem -bench=BenchmarkPiStreams_50Sessions -benchtime=1x \
  -run=^$ -timeout=5m ./internal/bus/...

# L2 2h hold (only in nightly)
go test -tags pisystem -v -run TestPiJetStream_InProgressHoldsTwoHours \
  -timeout=3h ./internal/bus/...
```

## References

- `nats-server` v2.15.4, `github.com/nats-io/nats.go` v1.56.0.
- [plan/architecture.md §3 (control plane)](../../../plan/architecture.md)
  and §6 (quota handling).
- [plan/testing-strategy.md](../../../plan/testing-strategy.md) — L levels
  and the `pisystem` build tag convention.
