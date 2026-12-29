<!-- Fill in each section. Delete the ones that don't apply with a note. -->

## What
<!-- One or two sentences: what changed, and which issue it closes. -->

Closes #

## Why
<!-- Why this change and not another? Link the design doc / discussion. -->

## Test plan

- [ ] Failing tests committed first (link the RED CI run, or paste
      the local failing output below)
- [ ] Issue test list is complete — every bullet from the `## Tests
      required (write first)` block in the linked issue has a matching
      test in this PR
- [ ] `make coverage` passes locally (or CI run linked)
- [ ] Goldens reviewed when they changed
- [ ] Acceptance matrix updated for any user-visible behaviour change

### For PRs labelled `pi-system`
- [ ] `make test-pi` run and pasted below

```text
# paste `make test-pi` output here
```

### For PRs labelled `no-test-needed`
- [ ] Reviewer-verified: this PR genuinely has no behaviour change
      (docs, config, CI-only, whitespace). Otherwise remove the label
      and add tests.

## Notes for the reviewer
<!-- Anything unusual, follow-ups that will land in a separate PR, or
     areas you specifically want eyes on. -->
