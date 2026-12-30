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
.PHONY: test-pi
test-pi: ## L2 integration suite against the dev instance (Pi-only; wiring lands with #58).
	@echo "test-pi: Pi system tests wired by issue #58"
	@exit 1

.PHONY: test-nightly
test-nightly: ## L2-slow + chaos + extended fuzz (Pi systemd timer; wired by #58).
	@echo "test-nightly: wired by issue #58"
	@exit 1

.PHONY: test-realclaude
test-realclaude: ## L3 canary against the real Claude CLI.
	@if [ -z "$$CLAUDE_CONFIG_DIR" ]; then \
		echo "test-realclaude: CLAUDE_CONFIG_DIR must be set to an isolated config dir"; \
		echo "  (refuses to run against the agent's own ~/.claude)"; \
		exit 2; \
	fi
	go test -tags realclaude -count=1 ./internal/claudecode/...
