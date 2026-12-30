# Developer workflow for the agent repo.
# CI invokes most of these targets directly; local devs see `make help`.

.DEFAULT_GOAL := help

# Where coverage artefacts land.
COVER_PROFILE ?= coverage.out
COVER_BASELINE ?= plan/coverage-baseline.json

# PR_LABELS is a comma-separated list; CI sets it from the PR event
# payload. Locally it defaults to empty, so the full gate runs.
PR_LABELS ?=

# GO_TEST_FLAGS carries -race / -shuffle / -timeout etc. Override from
# the environment or the command line to tune a run.
GO_TEST_FLAGS ?= -race -shuffle=on -timeout=120s

.PHONY: help
help: ## Show this help.
	@awk 'BEGIN{FS=":.*?## "; printf "\nTargets:\n"} /^[a-zA-Z0-9_-]+:.*?##/{printf "  \033[36m%-20s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)
	@echo

.PHONY: build
build: ## Build the primary binaries.
	go build ./cmd/...

.PHONY: lint
lint: vet clocklint ## Run every static check.

.PHONY: vet
vet: ## go vet.
	go vet ./...

.PHONY: clocklint
clocklint: ## Fail if time.Now/Sleep/After/Tick/NewTimer leaks outside internal/clock.
	go run ./tools/lint/clocklint/cmd/clocklint ./...

.PHONY: test
test: ## Run unit tests with the race detector and random ordering.
	go test $(GO_TEST_FLAGS) ./...

.PHONY: coverage
coverage: ## Run tests with coverage and enforce the gate + ratchet.
	go test $(GO_TEST_FLAGS) -coverprofile=$(COVER_PROFILE) ./...
	go run ./tools/coverage/cmd/coverage -profile=$(COVER_PROFILE) -baseline=$(COVER_BASELINE) -root=. -ratchet-only

.PHONY: coverage-strict
coverage-strict: ## Enforce the full target thresholds (90/95/85/80). Will fail during Phase 0.
	go test $(GO_TEST_FLAGS) -coverprofile=$(COVER_PROFILE) ./...
	go run ./tools/coverage/cmd/coverage -profile=$(COVER_PROFILE) -baseline=$(COVER_BASELINE) -root=.

.PHONY: coverage-update
coverage-update: ## Rewrite the coverage baseline from the current profile.
	go test $(GO_TEST_FLAGS) -coverprofile=$(COVER_PROFILE) ./...
	go run ./tools/coverage/cmd/coverage -profile=$(COVER_PROFILE) -baseline=$(COVER_BASELINE) -update -ratchet-only

.PHONY: test-first
test-first: ## Fail if production Go code changed without a matching _test.go change.
	go run ./tools/testfirst/cmd/testfirst -base=origin/main -head=HEAD -labels='$(PR_LABELS)'

.PHONY: quarantinecheck
quarantinecheck: ## Fail if any quarantine.Quarantine deadline is in the past.
	go run ./tools/quarantinecheck/cmd/quarantinecheck -root=.

.PHONY: fuzz-seeds
fuzz-seeds: ## Run every fuzz target against its seed corpus (no-op until #59).
	@echo "fuzz-seeds: no fuzz targets registered yet (tracked in #59)"

.PHONY: acceptance
acceptance: ## Verify every acceptance-matrix row has a passing test (placeholder until #59).
	@echo "acceptance: placeholder until docs/acceptance-matrix.md lands via #59"

# -- Pi-only targets (L2/L3). Driven by the Pi runner, not GitHub CI.

# Pi system tests opt in with the `pisystem` build tag — see
# plan/testing-strategy.md § Pi-side runs. The Pi test suite is NOT run
# against -race (the Pi 5's Go race-detector VMA range is too small for
# the embedded nats-server); TEST_PI_FLAGS carries the rest.
# `-short` skips the L2-slow / 2h-hold tests; those run under
# `make test-nightly` on the systemd timer.
TEST_PI_FLAGS ?= -count=1 -timeout=10m -short

.PHONY: test-pi
test-pi: ## L2 Pi system tests (requires a Pi-class linux host with /tmp writable).
	@echo "test-pi: running L2 suite under -tags=pisystem"
	go test -tags=pisystem $(TEST_PI_FLAGS) ./...

# Nightly layers L2-slow and chaos on top of test-pi. The driver lives
# in tools/nightly/cmd/nightly — it runs each suite, formats a Markdown
# report, and on failure opens or updates a single `regression`
# GitHub issue. The systemd timer in deploy/pi/agentd-test-nightly.timer
# invokes this target on the Pi.
.PHONY: test-nightly
test-nightly: ## L2-slow + chaos + extended fuzz; writes a Markdown report and opens a regression issue on failure.
	go run ./tools/nightly/cmd/nightly \
	  -report-dir $${AGENTD_REPORT_DIR:-$$PWD/.pr-evidence/nightly} \
	  -budgets docs/performance-budgets.md \
	  $${AGENTD_NIGHTLY_FLAGS:-}

.PHONY: test-realclaude
test-realclaude: ## L3 canary against the real Claude CLI.
	@if [ -z "$$CLAUDE_CONFIG_DIR" ]; then \
		echo "test-realclaude: CLAUDE_CONFIG_DIR must be set to an isolated config dir"; \
		echo "  (refuses to run against the agent's own ~/.claude)"; \
		exit 2; \
	fi
	go test -tags realclaude -count=1 ./internal/claudecode/...
