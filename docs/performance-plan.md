# Performance insight plan: finding the hot path in a Zhex program

The diagnostics plan made failures observable: every diagnostic carries a code, a caret, a hint, and a machine-readable report, and `--trace` streams the steps a run takes. Performance has no such surface. When a program is slow, the only tools are a wall clock and a 200 MB event dump. This plan records what the day-3 Advent of Code session actually needed, what exists today, and the phases that close the gap — in the diagnostics plan's spirit: tap the interpreter where it already walks, never redesign it, and keep the default path untouched.

## 1. The session that motivated this

Day 3 counts grid-aligned squares with trees at all four corners of a 141×141 map (8.5% trees). The solver walks each row's tree columns in pairs — every square has exactly one top edge — and checks the two corners one side-length below. The real input takes 0.13 s, of which ~0.05 s is process startup. Nothing needed optimizing. But answering the questions that followed — *is it stuck, where is the bottleneck, where can it be optimized, how do we find out* — took three hand-rolled methods and one Python one-liner, and that is the problem this plan addresses.

What the hands-on work established, with numbers:

- **Time is pairs × 4.4 µs.** Dense all-tree grids of 50, 100, 150, and 200 rows (61k, 495k, 1.7M, 4.0M pairs) ran in 0.28, 2.0, 6.9, and 17.4 s — strictly linear in the pair count, cubic in N. The real input is 10,581 pairs.
- **The hot word is a five-step built-in chain.** `--trace` on a 5×5 grid counted 105 `is-tree` calls out of ~120 word calls. Each `is-tree` is a `list.length` call, a row index, a `text.slice` that allocates a one-character string, and a compare — twice per pair.
- **A constant-factor change is worth 2.5×.** Precomputing rows once as `Set<Int>` tree columns, or as code-point lists with `row[x] == 35` corner checks, ran dense150 in 2.7 s instead of 6.5 s and sparse400 in 1.6 s instead of 4.3 s, with identical answers on every input including a 1.1M-square grid.
- **The algorithm was already right.** The alternative — every row pair times an intersection — costs `N²·k` against the pair walk's `N·k²`, never better since `k ≤ N`. The next step in a systems language is bitsets, which Zhex cannot express: there is no popcount.
- **"Stuck" was stdin.** The only `while` in the program is the stdin reader, which exits on end-of-input in 0.05 s with an empty or closed stdin. What looked like a hang was `read-line("")` with an empty prompt waiting for a terminal that had nothing piped into it.

## 2. What exists today

| Surface | What it does | Limits found in practice |
|---|---|---|
| `zhex run --trace` (diagnostics plan Phase A, #20) | Streams JSONL to stderr: `word-call` (with rendered args), `binding`, `flow-step`, `word-return`. Emitted from `internal/lang/trace.go` at the interpreter's existing word-call and return seams (`eval.go`); off means a `nil` writer and no cost. | No timing. No aggregation. Real input: 206,924 events, 69% bindings, 19.5 MB, 5× slower (0.13 → 0.68 s); dense150 would emit 18.6M events. **Built-ins are invisible**: the real-input trace shows 31,514 `is-tree` calls and not one of the ~63k `list.length` and `text.slice` calls underneath — two thirds of everything the program did. |
| `just bench` (`internal/lang/bench_test.go`, [measurements.md](measurements.md)) | Go benchmarks over four example programs with `-benchmem`: ns/op, B/op, allocs/op, guarded by output assertions. | Measures the interpreter on fixed programs. A user program cannot be benched this way without writing Go. |
| `performance/` (`just perf`, #190) | Six cross-language benchmarks, byte-verified outputs, median-of-five, peak memory. | Engine-vs-engine comparison, not word-level attribution inside a program. |
| `Instant` / `Duration` words | `instant.now`, `instant.add-duration`, `duration.new/parse/to-string`. | No elapsed-time word: two instants cannot be subtracted, so a program cannot time itself. |
| `console.fail` | The only writer to stderr. | Exits. A program cannot print progress or timing to stderr without ending. |
| The checker | Knows every loop, every call in a loop body, every built-in's signature. | Says nothing about cost. A three-deep loop with two calls in its innermost body checks identically to a straight line. |
| `zhex run <file> [args...]` | `console.arg`, `console.args-count`. | A program waiting on an empty-prompt `read-line` gives no sign it is waiting. |

The diagnostics plan's later phases (record and replay, DAP stepping) are Future. They would help *debug* a slow run; none of them *measure* one.

## 3. The gaps, each tied to the session

1. **No time anywhere.** The trace records what ran, never how long. The only way to find the hot spot was counting calls and knowing each call's shape.
2. **No aggregation.** Counting calls by word meant piping 207k lines through a Python one-liner.
3. **Volume kills the trace on real inputs.** Binding events are 69% of the stream; on the 17-second grid the trace would be 18.6M lines.
4. **Built-ins are dark.** The actual hot spot — `text.slice` allocating per character read — would not have appeared in any trace.
5. **No per-word summary** (calls, total time, self time) of the kind every profiler prints first.
6. **No caller/callee view** — which word makes another hot.
7. **No allocation view** for a user program; `just bench` has one only for the interpreter's own fixtures.
8. **No in-program clock** — no `duration.between(instant, instant)`.
9. **No stderr print** — progress would have to pollute stdout.
10. **No hang signal.** `while` has no limit by design; nothing reports that a program is still working or waiting on input.
11. **No static cost notes.** The checker sees the cubic loop shape and the allocation-per-read pattern and stays silent.
12. **No `zhex bench`** for a program with its stdin — the scaling runs were a shell loop.
13. **Vocabulary gaps block the fast shape**: no allocation-free character read (`text.code-at`), no popcount for bitsets.
14. **Cost knowledge is tribal.** Nothing documents that `text.slice` allocates and an index read does not, that `set.contains` beats a list scan, that a partial applied per element costs a call per element.

## 4. Principles

- **Tap, don't redesign.** The interpreter already calls into `traceWordCall` and `traceWordReturn` at the two seams every program-word crosses. Profiling is the same hooks with a clock and a stack.
- **One stream, many views.** Timing belongs in the trace stream (an additive `t` field), and summaries are aggregations of it — not a second instrumentation.
- **Performance is a report, never a diagnostic.** Nothing here changes an exit code or fails `just test`. `just perf` stays outside `just test`, and so does everything below.
- **Exact where possible, medians where not.** Call counts are deterministic and asserted in tests; times are reported as medians and never asserted.
- **Zero cost when off.** Every hook keeps the `nil`-writer fast path the trace has; the overhead of each mode is measured and recorded in [measurements.md](measurements.md).
- **Agents first.** Every mode has a JSON shape; the human table is a rendering of it.
- **Interpreter first.** The native target is a Go program and inherits `go tool pprof` for free; the wasm and engine targets get nothing until a need appears.

## 5. Phases

### Phase 1 — `--profile`: the per-word table

`zhex run file.zhex --profile` prints, after the program's output and before any diagnostic, a table on stderr:

```
calls     self µs    total µs   word
31514    118000      118000     is-tree
  141       900       120000    count-from-row
  141     21000        21000    tree-columns
    1        50        132000   main
```

`self` excludes time in called words; `total` includes it. `--profile=json` emits the same rows as `{word, file, line, calls, self_ns, total_ns}` for agents.

Implementation: `runtime` gains an optional profiler — a stack of `(word, start, child_ns)` pushed at the existing word-call seam (`eval.go`, where `traceWordCall` fires) and popped at the return seam. On pop, `self = now − start − child` accumulates into the word's row and `child` adds to the parent's. Rows key on the word declaration (`qualifiedName`, `pos`), so a flow-step partial of a word lands in that word's row. Output is written after the run completes; a diagnostic ends the run first and the table still prints, so a crash after 14 s of work still says where the 14 s went.

Cost: two clock reads per program-word call. The trace already costs 5× at ~94 bytes per event; two `time.Now()` calls should stay well under that, and the number goes into [measurements.md](measurements.md) when Phase 1 lands. If it exceeds ~15% on a call-heavy program, the clock becomes a sampled monotonic counter (one read per 64 calls, interpolated) — recorded as the fallback, not the default.

Tests: a Go test runs a fixture whose call counts are known exactly (a word called once per element over a three-element list is three rows with three calls) and asserts the `calls` column and the JSON shape; `self`/`total` are asserted only as `total ≥ self ≥ 0` and `total(parent) ≥ Σ total(children)`.

Day 3: the table names `is-tree` with 31,514 calls and ~90% of the run in one line — the whole "where is the bottleneck" answer without a Python one-liner.

### Phase 2 — Trace diet and summary

Two additive flags on the existing stream:

- `--trace=words` keeps `word-call`, `word-return`, `flow-step` and drops `binding`. The real input drops from 206,924 events to ~64k, and the 17-second grid from 18.6M to ~6M — the trace becomes readable on real inputs.
- `--trace=count` emits no events during the run and prints one `count` summary at exit — `event, word, n` rows — to stderr, with `--report=json` carrying them as an additive field. This is the Python one-liner as a flag, and it is what an agent asks for first: *what ran, how many times*, in a few hundred bytes.
- Every event gains `t`: microseconds since the run started, monotonic. One number turns the trace into a timeline: a 14-second gap between two `word-return` events is the hot loop, visible with `diff`.

The event vocabulary in `site/llms.txt` is regenerated; `t` is additive so no consumer breaks.

Day 3: `--trace=count` is exactly the call table the session built by hand, and `--trace=words` makes the real input's trace small enough to read.

### Phase 3 — Built-ins in the light

`traceWordCall` fires for program words; built-ins dispatched through `host.go` emit nothing. Phase 3 routes built-in calls through the same two seams when a trace or profile is active — as `word-call` events with `word: "text.slice"` and as rows in the profile table. The qualifier is already the naming convention (`math.gcd`, `list.append`), so no new shape is needed.

Day 3: the table would show `text.slice` 31,514 calls and `list.length` 31,514 calls beside `is-tree` — pointing at the allocation-per-read that the 2.5× variant removed. This is the single change that would have made the *real* hot spot visible, because the real hot spot was a built-in, not a word.

### Phase 4 — Allocations per word

`--profile` gains an `allocs` column: the count of heap allocations made while inside each word. Go's `runtime.ReadMemStats` stops the world and is too expensive per call; the interpreter allocates `value`s and host strings at a small number of known sites, so the counter lives at those sites — `text.slice`'s substring, `list.append`'s fresh header, `int.to-string`'s string — and is enabled only under the flag. The number is "allocations the interpreter made", which is the number that matters: it is exactly what `just bench` reports for the fixtures, brought to user programs.

Day 3: `is-tree` would read `31514 calls, 31514 allocs` — the one-allocation-per-call signature of `text.slice`, the fact that took a head-to-head variant to learn.

### Phase 5 — `zhex bench` and the clock word

- `zhex bench <file.zhex> [--stdin <file>] [-n 7]`: warm-up plus median-of-N wall time, min, calls per word (from the Phase 1 hooks, free), and peak RSS when available — [measurements.md](measurements.md)' method as a command. Several `--stdin` files run as one table, so a scaling law (N and N³ above) is one invocation.
- `duration.between(a: Instant, b: Instant) -> Duration` and `Duration` compare/`to-milliseconds` words, through [vocabulary-checklist.md](vocabulary-checklist.md): a program times its own sections and prints them. The temporal guide documents them beside `instant.now`.

Day 3: the four-row scaling table becomes `zhex bench day03.zhex --stdin d50 --stdin d100 --stdin d150 --stdin d200`.

### Phase 6 — The heartbeat

`zhex run --heartbeat=<seconds>` prints one stderr line every N seconds while the program runs:

```
heartbeat 5s: day03.zhex:31 count-from-row, 1,204,318 word calls
```

The interpreter knows the executing statement and the call depth; a counter and a timer are the whole implementation. It answers the session's first question — *is it stuck?* — for every kind of slow, including a `while` that by design has no limit, and for a `read-line` that is waiting it says `waiting on read-line at line 40` instead of silence. No signal is ever sent to stdout, and the flag off is the nil path. The bar only has to move once a run is long enough that its result is out of sight: a summary line printed when a part finishes is fine for a three-second run, and a three-minute one needs the line to move while it runs.

### Phase 7 — Vocabulary for performant code

Through the standard-library plan's story review, each following the checklist:

- `text.code-at(text, index) -> Int` — the code point at an index, no string allocated. `text.slice(row, x, x + 1)` is the idiom today and it allocates per read; the 2.5× variant existed only because `text.to-code-points` could stand in for it.
- `int.popcount(n) -> Int` — bitset algorithms: a 141-wide row fits in two `Int`s, and with popcount a row-pair check becomes a few words instead of a loop. `int.count-trailing-zeros` beside it for iteration over set bits.
- `console.err(text)` — a line to stderr that does not exit: progress and timing without touching stdout.
- The static notes below point at these by name once they exist.

Day 3: `text.code-at` alone is the 2.5× with no restructuring — `is-tree` keeps its shape and loses its allocation.

### Phase 8 — Static cost notes

`zhex run --cost` (and an additive `cost` field in `--report=json`) lists the checker's structural observations, never as errors:

- **Loop depth.** A word whose loops nest three deep with a word call in the innermost body gets `loop-depth 3: count-from-row — N·k·k iterations; at N = k = 141 that is 2.8M`. The checker already walks the statement tree; this is a depth counter and a call scan.
- **Linear built-in inside a loop.** `list.contains`, `list.find`, `list.any`, `text.index-of` inside a `for` body: `list.contains inside a loop is a scan per iteration`.
- **Known allocation idioms.** `text.slice(x, i, i + 1)` → `allocates a string per read; text.code-at reads a code point` (the note lands with Phase 7's word).
- **Partial applied per element.** `list.map(xs, f(_, c))` → `the partial is invoked once per element`.

The notes carry positions like diagnostics and use the same literal voice: state the shape, name the action. They are not hints attached to codes — no code, no `learn:` line — because nothing is wrong. Their value is that the session's cubic-shape finding and the allocation-per-read finding both come out of the checker before the program runs at all.

### Phase 9 — `go tool pprof` output

Phase 1's call stack is the data a pprof profile needs. `--profile=pprof` writes the protobuf with Zhex words as functions and the file:line of each call site, so `go tool pprof -top`, `-list`, `-web`, and flamegraph tools all work unchanged — caller/callee, the one view the flat table lacks, for the cost of a serializer. This lands after Phase 3 so built-ins appear as frames.

## 6. What each phase would have shown on day 3

| Question asked in the session | Hand-rolled answer | Phase that answers it directly |
|---|---|---|
| Is it stuck in an endless loop? | Timeouts with three stdin shapes; reading the one `while` | 6 heartbeat: `waiting on read-line` vs `count-from-row, 1.2M calls` |
| Where is the bottleneck? | `--trace` + Python one-liner: `is-tree` 105 of 120 calls | 1 profile table; 3 adds the `text.slice` rows underneath |
| Where can it be optimized? | Two hand-written variants, 2.5× | 4 allocs column (`31514 allocs`); 7 `text.code-at`; 8 the two notes |
| How can we determine that? | Scaling runs in a shell loop | 5 `zhex bench` with several `--stdin`; 2 `--trace=count` |

## 7. Non-goals

- No automatic optimization or rewrite suggestion beyond the Phase 8 notes.
- No per-statement timing: the observer effect dominates and the per-word table is where decisions are made.
- No timing of the checker or compiler — [measurements.md](measurements.md) covers `BenchmarkCompileTextStats`.
- No performance gate in `just test`; `just perf` and `zhex bench` are reports.
- No wasm or engine profiling until a program on those targets needs it; the native target already profiles as Go.

## 8. Order

Smallest-first, each one Inbox ticket after a split review, each green on `just test` with its overhead recorded in [measurements.md](measurements.md):

1. **Phase 2** — trace diet, counts, `t`. A filter and an aggregator over the existing stream; nothing new is measured yet, and agents get their first tool.
2. **Phase 1** — the profile table. The clock and the stack at the two seams.
3. **Phase 3** — built-ins through the same seams. Small, and it is where the real hot spots hide.
4. **Phase 6** — the heartbeat. Independent of the others; answers the most common question first.
5. **Phase 7** — `text.code-at`, then `console.err`, `duration.between`, `int.popcount` as reviewed stories.
6. **Phase 4, Phase 5** — allocations and `zhex bench`, once the table exists to carry them.
7. **Phase 9** — pprof output.
8. **Phase 8** — static notes, last because the voice and the threshold decisions need the profiles from the earlier phases to calibrate.

## 9. Risks

- **Observer effect.** Two clock reads per word call is the whole cost of Phase 1; it is measured on the dense150 fixture before landing and the sampled clock is the recorded fallback.
- **Nondeterministic times.** JSON carries exact counts and medians; tests assert counts and inequalities, never durations.
- **Stream contention.** Profile and count summaries print after the program's output and before any diagnostic on stderr; `--report=json` carries them as additive fields so the diagnostics contract in [diagnostics-plan.md](diagnostics-plan.md) is unchanged.
- **Note fatigue.** Phase 8 is off by default, has no codes, and lists shapes, not rules; if a note is wrong the fix is to delete it, not to widen it.
