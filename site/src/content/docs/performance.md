---
title: Profiling and benchmarking
description: Profile word timings and allocations, emit pprof graphs, watch slow runs with heartbeats, benchmark scaling inputs, and inspect static cost notes.
section: Tools
order: 125
---

Zhex treats performance as an observable report, never a diagnostic: profiling, heartbeats, trace summaries, and cost notes never change a program's exit code and add zero cost when off. Every mode ships a machine-readable JSON form alongside its human table. This workflow is also packaged as an installable [agent skill](agent-skills.html).

## Profile a run (`--profile`)

Add `--profile` to `zhex run` to print a per-word table on standard error after program output (and before any diagnostic, so even a crashing run shows where its time went):

```sh
zhex run day03.zhex --profile < data/day03.txt
```

```text
   calls     allocs      bytes    self µs   total µs  word
   31514      28090      28090      47091      58654  is-tree
     141      28090      28090      12101      52165  tree-columns
     141      29775      48000      11237      83399  count-from-row
   28090      28090      28090       9536       9536  text.slice
   31656          0          0       2035       2035  list.length
```

- **`calls`**: exact invocation count for both user words and built-ins (`text.slice`, `list.length`, `list.slice`, etc.).
- **`allocs` / `bytes`**: deterministic interpreter-level allocation count and byte size rolled up through callers (without double-counting recursion). A `calls == allocs` row on a helper points straight at a per-call allocation such as `text.slice`, while `bytes` shows which word allocates the most memory.
- **`self µs` / `total µs`**: self time excludes callees; total time includes them.
- **`--profile=json`**: emits a JSON array of `{word, file, line, calls, allocs, alloc_bytes, self_ns, total_ns}` rows on stderr for agents and scripts.

## Caller/callee graphs with `go tool pprof`

Emit a standard gzipped pprof profile directly from the interpreter:

```sh
zhex run day03.zhex --profile=pprof=cpu.pb.gz < data/day03.txt
go tool pprof -top -sample_index=cpu cpu.pb.gz
go tool pprof -top -sample_index=allocs cpu.pb.gz
go tool pprof -top -sample_index=alloc_space cpu.pb.gz
go tool pprof -http=:8080 cpu.pb.gz
```

`--profile=pprof` (without `=<path>`) writes the gzipped protobuf to standard error. Each sample carries four value types — `calls`, `cpu` (nanoseconds), `allocs` (count), and `alloc_space` (bytes) — with Zhex words and built-ins as functions.

## Trace diet and call counts

Full `--trace` streams every event (including `binding` events) with monotonic `t` timestamps (µs since run start). On larger inputs, trim the stream or aggregate it:

```sh
# Keep word-call, word-return, flow-step, with-step (drop bindings):
zhex run program.zhex --trace=words

# Emit no stream during the run; print one event/word count summary at exit:
zhex run program.zhex --trace=count

# Same summary as JSON on stderr:
zhex run program.zhex --trace=count --report=json
```

See [diagnostics and tracing](diagnostics.html) for the full event vocabulary.

## Live heartbeats for slow or waiting runs (`--heartbeat`)

When a run takes several seconds — or appears stuck — `--heartbeat=<duration>` prints one stderr line every interval (accepting Go durations like `5s` or `500ms`, or plain seconds like `5`):

```sh
zhex run day03.zhex --heartbeat=5s < data/day03.txt
```

```text
heartbeat 5s: day03.zhex:31 count-from-row, 1,204,318 word calls
heartbeat 5s: waiting on read-line at day03.zhex:40
```

Heartbeats distinguish an active loop from a program waiting on `read-line` with empty stdin, use lock-free atomics with zero allocations per call, and never write to stdout.

## Benchmark across inputs (`zhex bench`)

`zhex bench` compiles a file once, runs 1 warm-up pass plus `N` measured runs (default 7), and adds one profiled pass for exact call counts and the hottest word:

```sh
zhex bench day03.zhex --stdin samples/day03.txt --stdin data/day03.txt -n 7
zhex bench day03.zhex --stdin data/day03.txt -n 5 --report=json
```

Passing several `--stdin` files prints one scaling table (`input`, `median ms`, `min ms`, `peak MB`, `alloc MB`, `calls`, `top word`). `peak MB` (`peak_bytes` in JSON) tracks live heap high-water mark above baseline during an unprofiled pass, and `alloc MB` (`total_alloc_bytes` in JSON) reports cumulative bytes allocated by the runtime (GC pressure).

## Static cost notes (`--cost`)

`--cost` runs an opt-in static pass over the checked program and prints structural observations on stderr without changing the exit code:

```sh
zhex run day03.zhex --cost < samples/day03.txt
zhex run day03.zhex --cost --report=json < samples/day03.txt
```

A loop is `while`, any `for` (over a range, a collection, `file.stream`, or `console.lines`), or a `for` clause of a `collect` block or comprehension. A `while` condition counts as inside its loop.

It flags four patterns:
- **Nested loops (`loop-depth`)**: loops nested 3 or more levels deep with calls in the innermost body.
- **Linear scans in loops (`linear-in-loop`)**: `list.contains`, `list.find`, `list.any`, `list.all`, `text.index-of`, or `text.contains` inside a loop.
- **Allocation idioms (`single-char-slice`, `alloc-in-loop`)**: `text.slice(x, i, i + 1)` (suggesting `text.code-at`) and `list.slice` inside loops.
- **Per-element partials (`partial-per-element`)**: a partial `_` passed to `list.map`, `list.filter`, `list.fold`, `list.find`, `list.any`, `list.all`, `list.sort-by`, `list.try-map`, `list.map-indexed`, `list.zip-with`, or `list.sort-with`.

## Performance-oriented standard library words

- `text.code-at(text: String, index: Int) -> Int` — allocation-free Unicode code-point read at 0-based character index (`-1` when out of bounds), replacing `text.slice(row, x, x + 1)`.
- `int.popcount(value: Int) -> Int` and `int.count-trailing-zeros(value: Int) -> Int` — hardware-accelerated 128-bit two's-complement bitset operations (`count-trailing-zeros(0)` returns `128`).
- `duration.between(start: Instant, end: Instant) -> Duration` and `duration.to-milliseconds(duration: Duration) -> Int` — measure elapsed time inside a program beside `instant.now()`; `duration.from-milliseconds(milliseconds: Int) -> Duration` and `duration.sleep(duration: Duration) -> Result<Unit, Error>` pace retries and backoff without busy-waiting (interpreter and native; fenced in compiled WebAssembly and the browser engine).
- `console.err(text: String) -> Unit` — write a line to standard error without exiting (unlike `console.fail`).
- `buffer.append(buffer, text)` and `buffer.append-bytes(buffer, bytes)` — accumulate text or bytes in one byte-backed `Buffer` with amortized linear growth (doubling capacity, one copy per reallocation) instead of re-concatenating a string per chunk; `buffer.to-bytes` and `buffer.to-text`/`buffer.to-text-lossy` extract once at the end. See [buffers](buffers.html) and the #342 table in `docs/measurements.md` (100,000 append pairs: 0.21 s interpreted, 0.11 s wasm under node, 15 ms native).
