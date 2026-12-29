#!/usr/bin/env bash
# Install required status checks on `main`. Run AFTER each job in
# .github/workflows/ci.yml has posted at least one green run on main;
# GitHub rejects required checks it has never seen.
#
# Idempotent: re-running updates the list in place.
set -euo pipefail

REPO="${REPO:-mikedewar/agent}"
BRANCH="${BRANCH:-main}"

# Context strings must match the `name:` of each job (plus the matrix
# suffix when applicable). Keep in sync with ci.yml.
contexts=(
  "lint (gofmt, go vet, staticcheck, clocklint)"
  "test (ubuntu-latest)"
  "test (ubuntu-24.04-arm)"
  "coverage (gate + ratchet)"
  "test-first (paired _test.go changes)"
  "quarantinecheck (deadlines)"
  "fuzz-seeds"
  "acceptance (matrix check)"
  "cross-build"
)

jq_input=$(printf '%s\n' "${contexts[@]}" | jq -R . | jq -s '{strict: true, contexts: .}')

echo "setting required status checks on $REPO@$BRANCH:"
printf '  - %s\n' "${contexts[@]}"

gh api \
  --method PATCH \
  -H "Accept: application/vnd.github+json" \
  "repos/$REPO/branches/$BRANCH/protection/required_status_checks" \
  --input <(printf '%s' "$jq_input") >/dev/null

echo "done"
