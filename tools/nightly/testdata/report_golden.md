# Nightly report — FAIL

Host: `pi-diane`  
Commit: `ddb42a6`  
Started: `2026-12-30T02:00:00Z`  
Ended:   `2026-12-30T02:17:42Z`  

## Suites

| Suite | Pass | Fail | Skip | Duration |
|---|---:|---:|---:|---:|
| `test-pi` | 37 | 0 | 1 | 3m04s |
| `test-nightly-slow` | 4 | 1 | 0 | 2h01m01s |
| `fuzz-extended` | 6 | 0 | 0 | 30m00s |

## Performance budgets

| Budget | Observed | Budget | Tolerance | Status |
|---|---:|---:|---:|:---:|
| `boot_time_ms` | 820 | 1000 | ±100 | ✅ |
| `turn_overhead_ms` | 142 | 120 | ±15 | ❌ |
| `stream_overhead_bytes` | 168 | 200 | ±20 | ✅ |
| `mem_per_session_mb` | 46 | 50 | ±4 | ✅ |

## Failing tests

- `test-nightly-slow` / `TestPiJetStream_InProgressHoldsTwoHours` — redelivered after 7201s (expected no redelivery)

