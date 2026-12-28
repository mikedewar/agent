# Turtle spike (S5) — verdict

Spike for [issue #6](https://github.com/mikedewar/agent/issues/6). Picks the
library we'll build the per-session world model on
([plan/architecture.md §5](../../../plan/architecture.md)).

Measurements below are from **pi-diane** (Raspberry Pi 5, 8 GB RAM, Debian
bookworm aarch64, Go 1.27). The identical L0 corpus and round-trip tests
pass on ubuntu amd64/arm64 in CI.

## Verdict

**[`github.com/knakk/rdf`](https://github.com/knakk/rdf)**, wrapped behind
[`internal/worldmodel/turtle`](../turtle/).

- Streaming decoder (triple-at-a-time via `TripleDecoder.Decode()`), so
  large session graphs don't have to fully materialise in memory before
  the world model sees them.
- Passes the full committed W3C-subset positive corpus and rejects every
  negative one.
- ~4.3× faster parse and ~6.7× less allocation than `rdf2go` on a
  session-sized graph (see numbers below).
- No cgo, zero non-stdlib runtime deps beyond itself.

Writing our own Turtle 1.1 parser was on the candidate list and is
**rejected**. Turtle 1.1 is a thousand lines of grammar with enough
corner cases (triple-quoted literals, numeric shortcuts, PN_LOCAL
escapes, blank-node structure, PREFIX/BASE in both `@` and SPARQL form)
that writing it would eat a week and we'd still want a conformance
corpus. `knakk/rdf` hands us all of that, and we keep the escape hatch:
the surface it's hidden behind is six exported identifiers.

## Why not `rdf2go`

Correctness is a tie — both libraries pass our 12 positive files and
reject all 5 negative files. `rdf2go` loses on three other axes:

1. **Graph-first API.** It parses into an in-memory `Graph` and
   you iterate it with `IterTriples()`. That's fine for small docs but
   forces a full materialisation before the first triple is observable
   — not what we want for streaming session logs into the model.
2. **Cost.** 4× slower and allocates 7× more on the same input (table
   below). On a Pi that matters.
3. **Heavier dependency surface.** Pulls in `deiu/gon3`,
   `linkeddata/gojsonld`, `rychipman/easylex`. More code to audit, more
   that can break. `knakk/rdf` is self-contained.

## Writing it ourselves — rejected

A hand-rolled parser would pay the complexity cost up front (Turtle 1.1
grammar is non-trivial — triple-quoted strings, numeric/boolean
shortcuts, PN_LOCAL escapes, two forms of `PREFIX`/`BASE`, blank-node
property lists, collection syntax) and we'd still need a conformance
corpus to trust it. We can revisit if we hit a `knakk/rdf` wall we
can't paper over in the adapter, but not for phase 2.

## License and maintenance notes

- **`knakk/rdf`:** the `LICENSE` file contains the single line
  `Do what thou wilt shall be the whole of the Law.` which is not an
  OSI-recognised licence. In practice the package is treated as public
  domain by the Go ecosystem (go-pkg lists it, it's widely vendored,
  and the author's intent is clearly permissive), but this is a **real
  risk flag**: if Mastercard legal touches this code we should pin a
  specific commit, vendor the source into `third_party/knakk-rdf/` with
  a note, and open an issue to ask the upstream author to clarify
  under a standard permissive licence (MIT/BSD/Apache-2.0). Tracked as
  a follow-up — not a blocker for phase 2.
- **`rdf2go`:** MIT, 2017 copyright, still actively maintained
  (last commit September 2026, CI green). Kept as the fallback
  candidate — if the `knakk/rdf` licence question goes the wrong way
  we have a working path in `parseRdf2go` already.

## Behaviours confirmed

All in [`internal/worldmodel/turtle_spike_test.go`](../turtle_spike_test.go):

| Behaviour | Test | Verdict |
|---|---|---|
| W3C-subset positive syntax parses to ≥1 triple | `TestTurtle_W3CPositiveSyntax` | ✅ 12/12 files, including PREFIX/BASE, triple-quoted literals, `a` shortcut, numeric/boolean shortcuts, blank nodes, lang-tagged and datatyped literals |
| W3C-subset negative syntax rejected | `TestTurtle_W3CNegativeSyntax` | ✅ 5/5 files errored at the parse step |
| Round-trip isomorphism (parse → serialise → parse) | `TestTurtle_RoundTripIsomorphic` | ✅ 12/12 files, compared by canonical triple multiset; blank-node files compared under a label-stripped signature (coarse — enough for the shapes we hit) |
| Fuzz with committed seeds | `FuzzTurtleParse` | ✅ 12 seeds (the positive corpus) pass with no panic |

The negative corpus is deliberately small — a spike's job is to tell
the "yes" from the "no", not to be a conformance suite. The 5 files
cover the error classes we're most likely to hit when the world model
is being hand-edited or regenerated from a buggy serialiser: missing
statement terminator, unknown prefix, unterminated string/IRI, literal
in subject position. A richer regression corpus is a phase 2 task.

## Session-sized graph — parse perf

Synthetic graph: 1000 subjects × 7 predicates = 7000 triples, 198 KB
on the wire. Mix of typed resources, `rdfs:label`, decimal, dateTime,
and predicate-object lists:

```
input size: 198481 bytes

knakk          20 iters in 517.133ms  (25.86 ms/op, 58 MB allocated across 20 parses)
rdf2go         20 iters in 2153.11ms  (107.66 ms/op, 388 MB allocated across 20 parses)
```

`go test -bench` on the same box with cold caches:

```
BenchmarkTurtleParse_SessionSizedGraph-4   100   31548909 ns/op   6.29 MB/s   3696534 B/op   90027 allocs/op
```

So ~32 ms/parse at 6.3 MB/s, 3.7 MB allocation / 90k allocs per 7000
triples on an arm64 Pi 5. That's **well inside** the budget — even if
the per-session graph grew ten-fold we'd still parse the whole thing
in ~300 ms once per session and never again. The round-trip tests
measure the serialiser implicitly; a dedicated serialise benchmark
belongs in the phase-2 world-model issue where the output shape
(prefix compression, blank-node sharing) is actually decided.

## What this spike does NOT do

- **Does not pick a wire format for the world model.** It picks the
  parser/serialiser library. The shape we serialise (prefix table,
  blank-node sharing, section ordering, change-tracking header) is a
  phase-2 design decision.
- **Does not implement a full blank-node isomorphism check.**
  `TestTurtle_RoundTripIsomorphic` uses a coarse label-stripped
  signature for files with blanks (see `strippedSignature` in the
  test file). It catches our fixtures but admits graphs that differ
  in how blanks are shared. The phase-2 world-model tests should use
  a proper blank-node canonicalisation (e.g. a rewrite of the
  standard "hash the structural signature" algorithm).
- **Does not benchmark the serialiser.** Round-trip tests exercise it;
  a dedicated benchmark is a phase-2 task.

## Follow-ups

- [ ] Clarify the `knakk/rdf` licence situation before phase 2 (legal +
      upstream) — track as a new issue.
- [ ] Phase-2 serialiser shape: prefix table, section ordering, blank
      sharing.
- [ ] Blank-node canonicalisation for a sharper round-trip check.
- [ ] L2 Pi system test: parse/serialise a real session graph from
      disk under measured RSS and time.
