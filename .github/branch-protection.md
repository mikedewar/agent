# main branch protection

Protection on `main` is set via the GitHub API, not via a workflow
(workflows can't edit their own required-checks list).

## Required status checks

Once CI has run green on `main` at least once with every job present,
set the required-checks list. Run from a shell with `gh` authed as a
repo admin:

```sh
.github/set-required-checks.sh
```

The script below encodes the full list from
`plan/testing-strategy.md` § CI.

## Order

1. Land this PR (it adds the jobs but doesn't require them).
2. CI runs on `main` after merge; wait for every job to appear green
   at least once.
3. Run `set-required-checks.sh`. It is idempotent.

Running the script before step 2 will fail: GitHub rejects required
checks that have never been observed.

## Current state

- Protection: on (`enforce_admins`, no force-push, no deletions).
- Required approving reviews: 0 (solo-maintainer repo).
- Required status checks: none yet. The script below is the manual
  follow-up after the first green CI run on `main`.
