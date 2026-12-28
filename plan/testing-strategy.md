# Testing strategy

Part of the [implementation plan](README.md). It applies to every phase and every issue. Read it together with [development-environment.md](development-environment.md).

## Rules

1. **Test first, always.** Every change starts with tests that describe the required behaviour, and they must be seen failing before implementation begins. A pull request (PR) shows this in its history: the first commit(s) add the failing tests (`test:` prefix), and later commits make them pass. CI checks that any change to non-test Go code comes with test changes (see [CI pipeline](#ci-pipeline)).
2. **Every bug gets a regression test first.** A bug fix starts with a test named `TestRegression_<issue>_<short_name>` that reproduces the bug and fails. The fix makes it pass. Regression tests are never deleted or weakened; changing one requires an explicit note in the PR explaining why.
3. **The whole suite is the regression suite.** Every PR runs every L0 and L1 test (below) under the race detector. Nothing merges with a red, skipped-without-reason or quarantined test that it introduced.
4. **High coverage is required and ratcheted** (see [Coverage](#coverage)).
5. **Each issue lists the tests it needs.** Its "Tests required (write first)" section names them. The issue is done when those tests exist, pass in CI (and on the Pi where marked), and the coverage and regression gates are green.
6. **Each acceptance criterion maps to a test.** Every acceptance criterion in the design doc maps to one or more named tests in [`docs/acceptance-matrix.md`](../docs/acceptance-matrix.md) (created by #59). CI fails if a listed test name doesn't exist.

## Test levels

Every issue's "Tests required (write first)" section tags each test with its level.

| Level | What | Runs where | When | Tools |
|---|---|---|---|---|
| **L0 Unit** | One package, no I/O beyond temp dirs. Pure logic: parsers, validators, state machines, policies, renderers. | GitHub Actions (amd64 + arm64) | Every push/PR | `go test -race`, fake clock, table tests, golden files, Go fuzz seeds |
| **L1 Component / integration** | Several packages wired together in-process: embedded nats-server with JetStream, temp SQLite files, `fakeclaude`, real MCP shim, real API over `httptest`. | GitHub Actions (amd64 + arm64) | Every push/PR | `internal/testkit` |
| **L2 Pi system** | Real binaries as separate processes on the Pi: standalone nats-server, the `agentd` services under a dev instance (or systemd dev units), real filesystem permissions and users, arm64 timings and resource measurements. | The Pi, run by the Pi agent | Before merging any PR marked `pi-system`, plus nightly | `make test-pi`, `internal/testkit/pisystem` |
| **L2-slow / chaos** | Long holds (> 2 h `InProgress()`), quota waits on the real wall clock, chaos (kill -9, NATS restart, disk full), soak, extended fuzzing. | The Pi | Nightly (systemd timer) | `make test-nightly` |
| **L3 Real Claude** | A small, budgeted set against the real Claude Code CLI: invocation contract, stream-json shapes, MCP tool discovery, native-tool lockout, structured output, quota error shape. | The Pi | On CLI version change, before each phase exit, and a weekly canary | `-tags realclaude`, `make test-realclaude` |
| **L4 Mac acceptance** | Rex rendering, layout, Keychain, Mac → Pi network path. | The Mac, by the local agent | At each handover | `needs-local-device` issues with scripted checklists |

Rules by level:
- L0/L1 must be **deterministic**. Use the fake clock and random ports, never call real sleeps, and share no state between tests. `t.Parallel()` is the default.
- L2 tests carry the build tag `pisystem` and L3 tests the tag `realclaude`, so a plain `go test ./...` never runs them.
- Wherever possible, a behaviour proven at L2/L3/L4 also has an L0/L1 test, so regressions are caught in CI.

## Coverage

Statement coverage is measured with `go test -coverpkg=./... -coverprofile` over L0 + L1, and **gated in CI**:

| Scope | Minimum |
|---|---|
| Whole module (excluding exemptions) | **90 %** |
| Safety-critical packages: `tools`, `mcpshim`, `session`, `bus`, `quota`, `shacl`, `worldmodel`, `scheduler`, `api` (auth and cursors), `admin` (auth and audit) | **95 %** |
| Every other package | **85 %** |
| `internal/testkit` | 80 % (testkit is tested too) |

- **Ratchet:** total and per-package coverage may not fall below the value recorded on `main` (`coverage/baseline.json`, updated automatically on merge). A PR that lowers coverage fails, even if it's above the minimum.
- **Exemptions:** only `cmd/*/main.go` wiring of at most 30 lines, generated code, and lines marked `//coverage:ignore <reason>`, which CI counts and reports. Each exemption is justified in review.
- **Branch quality:** coverage is the floor, not the goal. Error paths, cancellation, timeouts and crash-recovery branches each need their own tests; reviewers check this against the issue's test list.

## Regression protection

- **Full suite on every PR** (L0 + L1, `-race`, amd64 and arm64).
- **Golden files** for anything rendered or serialised: prompts, world-model summaries, Turtle output, SHACL reports, ANSI pane output, Bubble Tea views, admin HTML fragments, API JSON. Updating goldens needs `-update` and shows up in review.
- **Recorded fixtures** of real Claude Code stream-json (`internal/claudecode/testdata/<cli-version>/`). The **weekly L3 canary** re-records against the installed CLI and diffs the result against fixtures. If the shape drifts, it opens an issue labelled `regression` and the adapter's version table is updated test-first.
- **Fuzz corpora** (Turtle parser, SHACL validator, path resolution, cron parsing, API input decoding, stream-json parser) are committed under `testdata/fuzz`. Seeds run on every PR; extended fuzzing runs nightly on the Pi. Any crasher becomes a committed seed plus a `TestRegression_` test.
- **Nightly Pi run** (L2 + L2-slow + chaos) writes a report to `/var/lib/agentd-test/reports/` and opens or updates an issue labelled `regression` on failure.
- **Acceptance matrix** (`docs/acceptance-matrix.md`): CI checks that every referenced test exists and passed in the run.
- **Flaky tests:** a flaky test is a bug. It may be quarantined (`testkit.Quarantine(t, "#<issue>")`) only with an open `bug` issue, for at most 7 days. Quarantined tests still run and are reported, and CI fails if a quarantine outlives its deadline.

## Determinism conventions

- **Time:** all code takes a `clock.Clock` (`internal/testkit/clock` provides the fake one). A CI lint rejects `time.Now`, `time.Sleep`, `time.After` and `time.NewTimer` outside `internal/clock`.
- **IDs and randomness:** generated through injectable sources, so tests can fix them.
- **Ports and dirs:** tests use random free ports and `t.TempDir()`. L2 uses the dev-instance isolation from development-environment.md (own data dir, NATS port, API port, `CLAUDE_CONFIG_DIR`), with a per-run suffix so parallel runs can't collide.
- **Processes:** subprocess tests (shell tool, shim, fakeclaude) assert there are no leaked child processes at the end of each test (`testkit.AssertNoLeakedProcesses`). Goroutine leaks are checked with `goleak`.

## Test harness components

| Component | Purpose | Issue |
|---|---|---|
| `internal/testkit/embeddednats` | In-process JetStream server per test | #2 |
| `internal/testkit/fakeclaude` | Scripted `claude` replacement: emits stream-json, calls MCP tools through the real shim, simulates quota/auth/transient errors and crashes | #2, scenario DSL in #56 |
| `internal/clock` + `internal/testkit/clock` | Real and fake clocks plus the lint rule | #55 |
| `internal/testkit/sqlitetest`, `natstest`, `journaltest` | Temp DBs, stream assertions, journal event matchers | #56 |
| `internal/testkit/subjectspy` | Records every NATS subject published during a test (used to prove no quota-control messages) | #56 |
| `internal/testkit/crash` | Fault-injection points (`crash.Point("after_wm_commit")`) that kill or abort the process in tests | #56 |
| `internal/testkit/fakeapi` + `teatest` goldens | Client-side tests for the panes and `agent chat` without a backend | #60 |
| `internal/testkit/pisystem` | Starts real nats-server and `agentd` processes on the Pi with isolation; kill/restart helpers for chaos | #58 |
| `tools/acceptance` | Checks the acceptance matrix against `go test -json` output | #59 |
| `tools/coverage` | Coverage gates and the ratchet | #54 |
| L3 runner, fixture recorder, weekly canary | Budgeted real-CLI runs and drift detection | #57 |

## CI pipeline

CI runs on GitHub-hosted runners: `ubuntu-latest` (amd64) and `ubuntu-24.04-arm` (arm64, free for public repos). **No self-hosted runner on the Pi:** the repo is public, so fork PRs could run code on it. The Pi agent runs Pi-only levels locally instead and records the results.

Jobs on every push and PR:
1. `lint`: `gofmt`, `go vet`, `staticcheck`, clock lint, the `//coverage:ignore` count.
2. `test`: L0 + L1 with `-race -shuffle=on`, on amd64 and arm64.
3. `coverage`: gates and ratchet.
4. `test-first`: fails if non-test `.go` files change with no `_test.go` changes, unless the PR has the label `no-test-needed` (docs and config only), which reviewers verify.
5. `fuzz-seeds`: runs every fuzz target on its seed corpus.
6. `acceptance`: checks the matrix.
7. `build`: `linux/arm64` `agentd` and `agent`, and `darwin/arm64` `agent` uploaded as an artifact.

PR template checklist:
- failing tests committed first, with a link to the failing CI run or the local output;
- issue test list complete;
- `make test-pi` result pasted when the PR is labelled `pi-system`;
- goldens reviewed;
- acceptance matrix updated.

## Pi-side runs

- `make test-pi`: L2 suite against an isolated dev instance. It's required before merging PRs labelled `pi-system`: anything touching processes, systemd, nats-server config, filesystem permissions, `run_command`, or the Claude Code adapter.
- `make test-nightly`: L2-slow, chaos, extended fuzz, and performance measurements (stream count overhead, turn latency, memory) against the budgets in [`docs/performance-budgets.md`](../docs/performance-budgets.md) (created by #58). It's run by a systemd timer for the dev instance (`deploy/pi/agentd-test-nightly.timer`).
- `make test-realclaude`: L3. It stays within a per-run budget of Claude invocations (default 20), runs sequentially, and never retries in a loop.

## Mac acceptance (L4)

Each handover issue contains a numbered, scripted checklist with expected output. Before opening one, the Pi agent must have the equivalent L1 tests green, for example the SSE resume tests before asking the Mac to test reconnect. That way the Mac only verifies what Linux can't. Results are recorded in the issue and summarised in the acceptance matrix.
