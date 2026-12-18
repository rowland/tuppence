# Tuppence semantic lookup: index facts, not answers

## Assignment (completed locally)

Work in `/home/brent/tuppence-semantic-indexes`, branch `feature/semantic-indexes`, forked from local `feature/body-foundation` at `1439b9a6930bd1a00d27f5855a16db1307dd60d2`. The foundation includes the C backend and concurrent array work. Do not start from main, create another worktree, merge, rebase or push. Check the branch, status and history before editing. Preserve other checkouts. The baseline benchmark remains runnable. See [handback results](#handback-results).

Complete the milestones below autonomously. Read `AGENTS.md`, `IR_DESIGN.md` (identity, ownership and snapshots), `IR_PUNCHLIST.md` and `BODY_FOUNDATION.md` for context. Consult `SPECIFICATION.md` and `tup.ebnf` if semantics are unclear. Raise only material design conflicts. Work test-first: show the relevant failure or excess work, then a passing fix. Split each category into small green commits. Independently review the exact staged tree (`git write-tree`, `git diff --cached`) before each commit, fix blockers and re-review changed trees. Record evidence and remaining boundaries in this document. Do not change syntax, semantic rules, IR serialization, backend capabilities or runtime. No cross-edit caching, optimizer, wholesale IR rewrite or changes to overload ranking.

## Failure and reproduction

`findCallCandidates` (`tup/ir/function_lookup.go`) loops over Functions. Before the name prefilter it calls `DeclarationTable.Find`, which scans Declarations from the beginning. For F functions and D declarations that costs up to O(F·D) per query before applicability work. A declaration position map alone leaves an O(F) scan. The current `test-call-work` counter measures expensive helpers after the prefilter, not all visits before it.

The fixture is `tup/compiler/lookup_scale_test.go`, using helpers from `checked_body_scale_test.go`. From `tup/` run:

```sh
go test ./compiler -run '^$' -bench '^BenchmarkUnrelatedFunctions$' -benchtime=100ms -count=2
```

On linux/amd64, nanoseconds per FindCallCandidates query, two runs:

| Extra functions | Run 1 | Run 2 |
|---:|---:|---:|
|0|887.2|863.6|
|64|5339|5379|
|256|28494|33944|
|1024|393551|393876|
|2048|1628211|1697332|

The fixture uses the real checker, one typed parameter call `take(x)`, one viable function, fixed lexical depth, no core, no literal conversion. Every iteration verifies the selected ID. All rows allocated 16 bytes in two allocations. This excludes loading, checking and validation; it does not measure whole compilation. These timings are baselines, not CI thresholds.

## Initial scan inventory

Paths below are relative to `tup/ir/`. Confirm reachability and frequency with counters; a whole-table iteration **once** for collection, dumping or validation is not itself a bug. Follow nested helpers, not just loops in the top-level resolver.

| Baseline sites | Repeated work to investigate | Destination |
|---|---|---|
| `declaration_table.go`, `function_table.go`, `scope_table.go`, `type_table.go`, `module_table.go`, `calls.go` | Linear `Find` by identity inside other loops | M2 position indexes |
| `binding_table.go`, `expression_table.go`, `defaults.go`, `type_aliases.go`, `type_constructor_table.go`, `source_files.go` | Other identity/composite-key scans | M2 audit; migrate hot uses, justify cold exclusions |
| `function_lookup.go`: `findCallCandidates`, `callScan`, `functionVisibilityDistance`, `shadowsProlog` | Functions, aliases and ancestry per call or per candidate | M3 scoped buckets and blockers |
| `function_lookup.go`: `FindTypeCandidates`; `type_resolve.go`, `value_lookup.go`, `bounded_selectors.go` | Constructor preflight even for plain calls; entries, imports, types and ancestry | M3 shared lexical facts |
| `parsed_call_sites.go`, `semantic.go` | Existing scoped grouping, repeated identity joins, snapshot checks | M2–M3 reuse grouping where sound; never skip validation |
| `call_resolution.go`, `callable_arguments.go`, `rest_calls.go`, `result_type_constructors.go` | Parallel candidate loops, probe cloning, constructor existence and fresh IDs | M4 share query machinery and isolate speculative writes |
| `integer_local.go`: `templateFunction`; `tuple_return_call_lower.go`: `functionBodyScope`, `nextCallExprID` | Recovering owners by span, scopes and high-water marks | M4 carry known context or maintain derived facts if hot |

## Cost contract

Let N include table rows, name bytes, scope entries, parameters, and explicit import/overload edges. Build once per stable phase in expected O(N) time and O(N) auxiliary space. Use expected O(1) hash probes for an identity or a name at one scope. For a call, H is lexical depth and K counts relevant bucket entries and alias edges across those scopes, including duplicates. Aim for expected O(H + K) collection before restoring order; allow O(K log K) for deterministic order. Hash costs assume bounded identifier lengths or account separately for bytes hashed. Matching, ranking, generic evidence and argument costs are additional. For Q ordinary calls with bounded H and K, target expected O(N + Q) index construction plus discovery, not O(Q·N). This is not an O(1) promise for arbitrary overload sets or an O(N log N) promise for the compiler.

## Representation and ownership

Keep ordered slices authoritative. Introduce a private query view over one stable program and derived indexes. Build identity -> row position for declarations, functions, scopes, types, modules and call expressions; add declaration -> function position and declaration -> type as needed. Use typed keys and positions, not pointers into growing slices, raw ID offsets or max-ID-sized arrays. Handle sparse IDs, reordered storage, missing rows and duplicates; validation must reject duplicates, never silently overwrite. Preserve existing raw table fallback behavior for isolated callers.

Reuse `scopedFunctionName` from parsed call discovery. Build in table order:

- (scope, spelling) -> ordered direct function positions; (owner declaration, member spelling) -> ordered owned positions. Do not put every `new` into one bucket.
- (scope, spelling) -> all scope entries, parameter blockers, module import bindings and alias records by local name. Retain counts, kinds, source and provenance, including conflicts. Include a canonical-name route only where the old visibility predicate admits one. Index explicit alias membership, not the cross product of every scope and every visible name.
- (module, exported name) -> qualified candidates. Resolve module aliases in the caller. Preserve export and ownership checks. Index type and type-alias names as well: even a nonconstructor first attempts type lookup.

Pass the same view down all hot helpers, including nested applicability queries. Do not build it inside each public call or each body. Expose an explicit reusable query handle for repeated external callers while raw slices remain mutable; keep the unindexed API as a compatibility path and test oracle during migration. Benchmark both, naming them separately. The production checker must use the indexed path. A hidden persistent cache on a copied `IndexedProgram` is unsafe: callers can reorder or replace rows without changing length. `Valid` must build a fresh view from the actual input, after structural checks, once per validation. Do not trust a prior check's derived state. Do not serialize indexes.

Start with read-only phases. During lowering, centralize appends and update affected positions, high-water marks and buckets together. `constructorProbe` currently isolates appended rows: use a read-only base plus small probe-local additions. Discard losing additions, publish selected rows through the builder exactly once, and prohibit in-place key edits during a query. Avoid copying every scope for every probe. Never rebuild the entire view after each new constructor. No process-global cache or memoized overload winners.

## Preserve the resolver

Collect a superset along the lexical parent chain. Include outer overloads when a nearer overload is inapplicable, but respect intervening parameter blockers and non-callable prolog shadows. Handle selective imports, renamed aliases, prolog aliases, qualified members, `T(...)`, `T.new(...)` and constructed default constructors as distinct routes. Preserve the original declaration identity, nearest eligible distance and table order. Deduplicate by function identity, not signature. For multiple buckets, retain all relevant visibility routes before deduplication, then sort positions, never IDs or map keys. Avoid rescanning aliases or walking all parents for each candidate: collect binding facts and potential distances while walking once. Leave applicability, selector, rest, curry, adaptation, generic requirement diagnostics and ranking rules unchanged. Compare full results, including failures, evidence and their order, not just the winner.

## Independently reviewable milestones

- [x] **M1 — characterization.** Reproduce the curve above. Instrument actual function rows visited and declaration comparisons before filtering; prove the new guard fails on the old path. Count index builds separately. Add slow-reference differential tests before changing selection.
- [x] **M2 — identity.** Add the identity view, thread it through read-only resolution and validation. Test sparse, shuffled, duplicate, invalid and missing identities; mutate a same-length copy between validations. Confirm the nested declaration scan disappears. Expect a residual linear function scan.
- [x] **M3 — discovery.** Add scoped name and type buckets. Migrate ordinary calls, aliases, qualified calls and owned calls in separate slices. Differential-test same spelling in unrelated modules, misses, ambiguity, inner fallback, ordered diagnostics, prolog shadowing and generated owners. Ensure no silent global fallback on a miss.
- [x] **M4 — builders and probes.** Share discovery with callable argument recording, rest and constructor probes, plus remaining repeated lookup sites. Test probe isolation, before/after materialization, unrelated peer calls and concurrent read-only views. Measure growth work as well as queries.
- [x] **M5 — acceptance.** Gate the real checker. Vary unrelated declarations independently of call count, same-name overload count and depth. Hold one axis fixed at a time. For fixed depth and candidates, require constant query row visits including misses; index builds must be bounded by phases, not calls. Count setup separately and compare extra work for additional uses on small and large providers. Mutation-test the guard by reintroducing a full scan. Keep `make test-call-work`, binding benchmarks and native trace. Report paired query, build, preloaded Check, Valid, memory and full-core CLI measurements. Run all module tests/vet and repository goldens. No backend change.

## Testing matrix

| Axis | Cases | Evidence required |
|---|---|---|
| Identity and ownership | Empty, zero, gaps, large IDs, reversed tables, duplicate IDs, dangling references, same IDs in distinct snapshots, cycles | No panic or hang; validation rejects corruption even after a prior good query; no allocation proportional to maximum ID |
| Lexical and module lookup | Hit, miss, same spelling in unrelated scopes, parameter and non-callable blockers, nested overload fallback, aliases, prolog exclusions, qualified exports, private members | Compare ordered IDs, distances where observable, diagnostics and source spans with the baseline; do not confuse ownership with qualification |
| Resolution composition | Exact vs slice arrays, defaults, rest, curry, named arguments, selectors, generic witnesses and failures, owned and anonymous constructors, ambiguous float peers, integer range failures | Compare full candidate records, selected plans, adaptations and ordered evidence. No changed golden output merely to accommodate indexing |
| Phase boundaries | Successful, rejected and sibling probes, generated declarations, unchanged-length mutation between validations, parallel readers | No speculative leaks, stale winners, shared mutable query state or snapshot pollution; include race tests |
| Scale | 0/64/256/1024/2048 unrelated functions; independently vary uses, relevant overloads, lexical depth and aliases. Repeat minimal and embedded core binding workloads | Measure fixed setup, query, Check, Valid and memory separately. Include misses and same spelling in unreachable scopes. Verify fixture sizes and actual results outside timed setup |
| End to end | `TestManyMixedBindingsInScope`, `TestManyLiveBindingsNative`, existing body/array/prolog fixtures and CLI | Verify real selected calls and native stdout, not only exit status. No skipped native tests counted as passes |

## Handback gate

Run from the repository root, with Go, `cc` and the repository build prerequisites. Keep the baseline benchmark runnable; add clearly named indexed and build-only benchmarks and document their commands here. Run the new deterministic guard in a standard test target. Do not weaken existing guards to make them pass; if helper names change, migrate the instrumentation and prove it still detects a deliberate regression.

```sh
set -eu
for m in tup lib tools/tupls; do
  (cd "$m" && go test ./... -count=1 && go vet ./...)
done
make test-ir-goldens test-goldens test-error-goldens test test-call-work
(cd tup && go test -race ./ir ./compiler &&
 go test . -run 'TestManyLiveBindingsNative|TestBodyNative' -count=1 -v &&
 go test ./compiler -run '^$' -bench '^BenchmarkUnrelatedFunctions$' -benchmem -benchtime=100ms -count=3 &&
 go test ./compiler -run '^$' -bench '^BenchmarkCheckedBodyScale$' -benchmem -benchtime=1x -count=3)
git diff --check 1439b9a
git diff --exit-code 1439b9a -- tup/cgen tup/compiler/primary_main.go
git status -sb
```

- [x] Report per-milestone commits and independent review outcomes, commands, environment, baseline and final measurements, allocations, retained index size estimate and remaining scans. Update `IR_DESIGN.md` and `IR_PUNCHLIST.md` to reflect what actually shipped.
- [x] Demonstrate bounded unrelated work on production paths, not just an isolated fast API. Show the guard going red on the old scan or a deliberate mutation and green after restoring the fix. Explain any retained compatibility scans and their callers. No machine-specific time thresholds.
- [x] Confirm formatting, full gates, native execution, clean worktree and unchanged backend. State any limitations honestly. Stop before merging or pushing.

## Handback results

All implementation slices passed independent review. M1–M3 are listed in the log below; M3 owned discovery landed as `5a653b1`. M4: body owners and call IDs `f66abd1`, callable/rest/constructor discovery `e6cd094`, arrays and operations `9dbe139`, adaptation `b69f9f2`, constructor deltas `10d9ced`, activation `73e7914`, publication joins `a258255`. M5: production guard `9c59d6b`, benchmarks `f1a0a95`. Activation initially exposed a leaked speculative winner in `array_multiuse_chain`; array context inference now has its own trial. Nested publication and full post-publication route checks were strengthened after review.

The gate above passed on the implementation tree, including all module tests/vet, race, goldens, mixed bindings and three native tests (no skips). `gofmt -l` reported no changed Go files needing formatting. Backend diff empty, clean local branch, no push or merge. Additional commands:

```sh
(cd tup && go test ./compiler -run TestManyMixedBindingsInScope -count=1 -v &&
 go test ./compiler -run '^$' -bench '^BenchmarkUnrelatedFunctions(Indexed)?$' -benchmem -benchtime=100ms -count=3)
# Expected failure; only the temporary overlay changes:
python3 tools/check-work.py --mutate -run '^TestProductionCheckWork$/(hit|miss)$'
make test-call-work
```

At 2,048 unrelated functions and nine sites the mutation visited 38,950 raw function rows on hits and 94,254 on misses. Restored: zero scan rows, zero linear declaration comparisons during collection through publication. Three builds per fixture Check (two nonempty), not per call. One to nine uses: direct visits 3 to 19 on hits, zero on misses, independent of provider size. Nine sites with three additional peers visited 76 direct rows; three extra lexical levels raised parent visits from 38 to 95. The guard also varies unreachable same-spelled functions, and counts one installation for repeated construction versus nine for distinct owners. Earlier phase costs remain: the 2,048-provider hit fixture counted 10,525,722 total declaration comparisons at **both** one and nine uses. The initial activation still added 32,800 comparisons for eight uses there. Extending through publication and replacing the remaining body joins removed that slope.

Paired measurements on the M1 host, second of three runs, times in **ns/op**. Check uses a preloaded graph. Retained bytes are approximate live heap differences across 64 handles after GC, excluding the shared program.

|Extra|Raw hit|Indexed hit|Indexed miss|Build|Check|Valid|Retained B/index|
|---:|---:|---:|---:|---:|---:|---:|---:|
|0|2121|1485|1517|6703|233696|49186|6296|
|64|9095|1619|1461|133172|5303301|526739|42562|
|256|47630|1679|1461|848989|29954967|3858656|159809|
|1024|439433|1669|1608|3489370|182713551|13775250|623322|
|2048|1767729|1720|1583|6688720|1108736592|24087633|1242378|

Raw control now costs 632 B/6 allocations per hit (a regression from 16/2); indexed hit 32/3, miss 0/0. At 2,048, Build used 2,238,988 B/6,361 allocations, Check 34,819,600/123,963 and Valid 3,068,998/16,690. Reuse matters: one small query need not amortize construction.

At 1,024 bindings, minimal Check 641/545/474 ms (76.1 MB, 1,267,486 allocations in run two), Valid 151/206/155 ms (21 MB, 392,293); embedded Check 2198/2144/2121 ms (128.2 MB, 1,723,613), Valid 164/182/152 ms (24.1 MB, 436,569). Faster than the embedded baseline below but with more allocation traffic. Built CLI, same full-core `app` as baseline: `-s` 39/39/42 ms, `-t` 221/219/217 ms; `-o` executable printed 7, 12, 12, 7 on successive lines.

**Boundaries.** This bounds incremental ordinary discovery, not total compiler work. Raw APIs and forward array inference before stable signatures retain compatibility scans. UFCS receiver-module requirements can admit private or owned providers beyond lexical/export buckets. Crossing or empty source spans use raw owner lookup. Structural interning, applied tuple installation, pre-body declaration passes and specialized validation still traverse tables. Binding history, expression/default links, type-constructor metadata and source file provenance retain raw joins outside the measured ordinary path; large default-heavy or generic workloads need separate measurement. No cached winners or cross-edit reuse.

### Construction follow-up

The original slope check missed setup work repeated for each declaration.
`make test-call-work` now also bounds total raw declaration comparisons and
function, scope and type `Find` row visits in the measured `Graph.Check`.
Private functions exercise the tuple fallback, which previously scanned
functions and then declarations for every name. Reconciliation now retains
the first function per scoped spelling. Anonymous results are grouped before
installing constructors in the original scope and type order.

Signature resolution borrows positions from a private reader after scope
collection. Direct value bodies use a separate batch and remove speculative
scope positions on rollback. Neither reader is retained by the snapshot.
With 2,048 unrelated functions and one ordinary hit, `DeclarationTable.Find`
comparisons fell from 10,525,722 at `41ffa60` to zero. The nested hidden-hit
fixture went from 40,236,177 to 32,793 combined function/scope/type row visits.

Paired preloaded Check medians in ms (three single iterations per size):

| Extra functions | `41ffa60` | After |
|---:|---:|---:|
| 256 | 11.26 | 7.91 |
| 1024 | 160.41 | 82.00 |
| 2048 | 1091.27 | 104.56 |

At 2,048, allocated bytes per Check rose from 34,819,584 to 35,469,424
(medians). Run from `tup/` with `go test ./compiler -run '^$' -bench
'^BenchmarkUnrelatedFunctionsIndexed$/^extra=(256|1024|2048)$/^Check$'
-benchtime=1x -benchmem -count=3`. These guards bound specific identity
scans, not all loops or total compilation time. The fixtures keep module
count and the type inventory bounded.

### Module inventory

`make test-call-work` now includes `python3 tools/module-work.py`. The flat
fixture distributes 256 nominal types and 256 exported identity functions
across providers. One app imports them and makes one local call, without core.
Files and imports grow with providers. `BenchmarkInventory` separates Load,
preloaded Check and a standalone Valid; `types` varies diversity in one
provider, `joint` grows the three inventories together, and `uses` varies
effectful calls at eight providers. From `tup/`:

```sh
go test ./compiler -run '^$' -bench '^BenchmarkInventory$' -benchmem -benchtime=1x -count=3
```

Preloaded Check, medians of three uninstrumented single iterations on
linux/amd64, Go 1.24.7. Each pair is `444507b` then `3673cd3` production
code. These are cumulative allocations, not live heap or CI time limits.

| Providers | ms | Bytes | Allocations |
|---:|---:|---:|---:|
| 1 | 21.27 → 37.13 | 6,875,224 → 5,274,648 | 30,168 → 21,507 |
| 8 | 39.64 → 26.70 | 16,338,528 → 6,877,584 | 73,041 → 22,912 |
| 32 | 172.98 → 54.21 | 49,572,592 → 12,744,296 | 232,009 → 25,066 |
| 64 | 667.02 → 82.44 | 97,119,608 → 21,086,392 | 461,400 → 27,137 |
| 128 | 1,231.10 → 115.57 | 212,753,392 → 39,275,544 | 1,005,490 → 31,354 |
| 256 | 4,149.51 → 119.37 | 520,977,432 → 79,991,544 | 2,381,089 → 38,321 |

Small timings are noisy: the equivalent `types/256` case measured 35.05 →
27.48 ms. At 256 providers standalone validation took 6.22 → 3.58 ms but
allocated 1,161,776 → 1,254,216 bytes. No general speedup is implied.

The baseline did 257 discarded validations and 257 type transactions.
Removing only the former left 22,896,644 module and 8,520,321 source-file
Find visits in validation. The independent nominal path now makes two full
checks (base and union) and one additional body view: three query builds,
only one with functions, superseding the earlier setup count. At 256 providers
the two checks process 512 import edges and 514 ownership claims, with no raw
module, source-file or scope Find visits inside them. Whole-Check declaration
comparisons fell from 11,415,168 to zero. Selector grouping visits 258 pending
functions instead of also revisiting 33,152 old rows. Position-map builds
fell from 550 before signature phase reuse to 36; the phase itself processes
2,060 rows. `python3 tools/module-work.py --mutate` deliberately fails by
rebuilding signature state and validating once more per module.

`TestIndependentNominalBoundaries` compares each prefix with the original
installer. `TestModuleGraphs` checks real qualified and selective calls in
chain and diamond graphs with a split provider, an empty module and an
embedded-core control. A separate differential run compared 625 compiler
checks against `444507b`: serialized exported snapshot fields, dumps, validity,
diagnostic reports and errors matched after normalizing temporary and library
roots and disregarding independent case order in a map-driven test.

The pass budgets apply to the flat fixture, not dependent type batches,
prolog injection, speculative local aliases or preloaded overload families.
Raw TypeTable.Find work remains substantial: 99,720 → 99,464 visits for
one provider with 256 types. Signature staging still copies accumulated
tables, and import collection, origin discovery and result setup retain
scans. Do not infer linear compilation: joint allocated bytes rose from 23,420,920 at
128 to 79,934,312 at 256. The counters cover specific joins, not every loop.

### Final scaling pass

`ec6f83b` → `bccebb2`, Go 1.24.7 linux/amd64. Use the `BenchmarkInventory`
command above for timings and `python3 tools/construction-work.py` for
separate serial counts (also in `make test-call-work`). The latter resets
after Load and before verification. At joint/256 the largest measured
signature costs by **existing row payload** were:

| Table | Mechanism | Old rows before → after | Estimated bytes before → after |
|---|---|---:|---:|
| Functions | append growth | 33,153 → 270 | 11,935,080 → 97,200 |
| Declarations | append growth | 99,201 → 257 | 11,904,120 → 30,840 |
| Scopes | shallow clone | 132,098 → 514 | 11,624,624 → 45,232 |
| Type references | append growth | 66,304 → 576 | 7,426,048 → 64,512 |
| Root entries | clone + growth | 516 → 516 | 12,384 → 12,384 |

`Clip` moves nothing; count the old length only when append exceeds capacity.
`Clone` counts outer rows, not their nested arrays. The **42,902,256 →
250,168** bytes exclude suffix writes, spare capacity, allocator rounding,
maps and other work. In both cases the instrumented appends added 258 each
of declarations, functions and entries, plus 516 references; 257 prior root
headers changed. Scope counts include the initial phase copy. The probe
covers the explicit signature staging sites, not all constructor, alias or
body helper writes. It charges attempted work, including both rejected
installs in the separate rollback test (phase and standalone control).
The copied-row budget is six times final scopes, declarations, functions,
types and references combined plus 32, not a timing threshold. Before the
fix the 64/128/256 cases failed with 21,384/83,720/331,272 rows moved.

Of 99,464 raw type comparisons, signature term resolution accounted for
66,308, array-union preflight for 33,154, and array call resolution for two.
The 258 projection misses searched empty temporary tables; `bodyShape` did
no work. This is identity retrieval, not a reason to change shape equality.
At joint/256 Check now makes 1,817 `findType` requests and zero raw row
visits. The budget allows one raw visit per request plus eight; a separate
alternating hit/miss test on stable sparse prefixes requires zero scans or
rebuilds (previously 6,176/24,640/98,432 visits). Raw last-hit and miss
controls must still scan both full tables. Fixed inventory at 256 providers
still has two validations, three query builds and 36 position builds.

Median preloaded Check over three single iterations, cumulative allocation
traffic, not retained memory. Timing is noisy even for equivalent endpoints.

| Axis | ms before → after | B/op before → after | allocs/op before → after |
|---|---:|---:|---:|
| joint/64 | 7.60 → 5.02 | 6,718,488 → 1,722,784 | 10,269 → 10,016 |
| joint/128 | 32.89 → 38.12 | 23,420,792 → 3,434,928 | 19,653 → 19,144 |
| joint/256 | 94.01 → 67.27 | 79,969,400 → 6,885,856 | 38,324 → 37,294 |
| modules/1 | 31.35 → 39.22 | 5,274,664 → 5,208,752 | 21,507 → 21,494 |
| modules/256 | 114.45 → 88.38 | 79,992,024 → 6,908,336 | 38,327 → 37,295 |
| types/1 | 8.07 → 10.21 | 3,613,224 → 3,612,880 | 14,879 → 14,877 |
| types/256 | 21.48 → 36.00 | 5,275,320 → 5,208,752 | 21,510 → 21,494 |

Joint bytes grew 1.99× then 2.00×, down 91.4% at 256. Separate joint/256
Load and standalone Valid medians were 55.83 and 2.58 ms (3,650,304 and
1,247,816 bytes). Position values cost more than membership flags. No
whole-compiler complexity or uniform latency improvement is claimed.

`TestSignaturePhaseOwnership` compares full and spare-capacity inputs with
standalone installs. A scratch overlay also compared exported snapshot JSON,
dumps, validity, installation results and diagnostics with `ec6f83b` at all
11 ownership and rollback boundaries; all matched. From `tup/`:

```sh
go test ./compiler -run '^TestScalingComposition' -count=1 -v
go test -c ./compiler -o "$TMPDIR/stress.test"
# Run separately; inspect memory before increasing to 1024, 2048, declarations.
TUP_SCALING_STRESS=512 GOMEMLIMIT=768MiB timeout 165s prlimit --as=3221225472 -- \
  "$TMPDIR/stress.test" -test.run='^TestScalingStress$' -test.v -test.timeout=150s
```

Uninstrumented Go test binary, one local call, no core. Linux child peak RSS
includes loading and verification; runtime allocation deltas surround Check only.

| Providers | Final declarations | Check bytes | Peak RSS KiB |
|---:|---:|---:|---:|
| 512 | 1,027 | 14,003,888 | 18,140 |
| 1,024 | 2,051 | 29,318,928 | 24,252 |
| 2,048 | 4,099 | 59,520,432 | 36,612 |
| 100 | 10,003 | 116,913,632 | 52,280 |

The composition tests verify recorded frontend calls and plans, not execution
of nested template reads. A separate serial overlay sampled Check only:
the embedded resolved case visited 1,572 declaration rows in prolog injection,
23,808 function rows in receiver-based operation discovery and 320,722 raw
type rows overall. The exported receiver diamond used four dependent installer
calls and four validations, with 12 receiver function visits. Both local alias
cases staged two aliases; the late duplicate discarded them. These paths,
preloaded selector families, complex-body scope copies, structural interning,
trial suffix searches, import and origin scans remain outside the flat bounds.
Do not expand this pass to optimize them.

### Execution log

M2 `2c891b7` and M3 type preflight `ee348f4`, ordinary `4235303`, alias validation `3cb45be`, alias routes `e7aa550`, qualified `951a5f1` passed independent review. Ordinary review caught a cyclic-scope mismatch: now stop at first repeat, preserving earlier matches (regression red then green and re-reviewed). At all five sizes one indexed hit visits one function and a miss none. Tests compare positions, distances and complete resolution with raw scans, including permuted declaration order on both sides. Owned discovery separates a resolved owner/member bucket from the exact default declaration of a constructed type. Production phase integration follows in M4.

M1 `0f043fd` passed independent review. M2: `Query()` borrows stable slices; `Valid` creates a fresh view after structural checks. The overlay initially saw seven comparisons even with the handle, then zero across all sizes after migrating joins (still 2–2050 function visits). Probe copies deliberately drop positions pending M4. Baseline built CLI with two live integers 7 and 12 and four forward/reverse debug calls: `-s` 39/39/40 ms, `-t` 472/509/488 ms. Embedded-core 1024 bindings: Check 6.74/6.49/5.87 s (~74.8 MB, 1208653–55 allocs); Valid 747/763/791 ms (~15 MB, 347985–86 allocs).

M1: Go 1.24.7 linux/amd64 i7-4870HQ, GCC 16.2.1. Repeated baseline (ns, 16 B/2 allocs): 882/900, 5887/5466, 27964/27914, 409432/393306, 1802156/1551323. `python3 tools/lookup-work.py` overlay: a one-row/no-linear-comparisons limit failed (hit rows/comparisons 2/7 to 2050/2106375; miss 2/5 to 2050/2104325). Keep the raw positive control. Both golden suites now compare full results and plans with reversed declaration storage.
