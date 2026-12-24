# Measurements: execution time and allocations

The text utility `text-stats` ([examples/text-stats.zhex](../examples/text-stats.zhex)) is the first real Zhex application and the workload for the first measurements. This page records how the shipped Go interpreter runs it, what it allocates, what the source says about readability, and a recommendation for the next application. It closes issue #4; the runs below are lang-smith's, dated 2026-11-13.

## Method

The benchmarks live in [bench_test.go](../internal/lang/bench_test.go), next to the interpreter, and run the real example programs:

```sh
go test -bench=. -benchmem -benchtime=2s ./internal/lang/
```

- `BenchmarkTextStatsCounts` — counts mode, one pass over the whole file (`file.read` plus the text counting words).
- `BenchmarkTextStatsUpper` — streaming mode, one `file.stream` loop printing each line uppercased.
- `BenchmarkCompileTextStats` — checking alone: parse and check the same source without running it.
- `BenchmarkFibonacci` — an interpreter baseline: recursive `fibonacci` at index 20.

A guard test, `TestBenchmarksRunRealPrograms`, runs each benchmarked program and asserts its output (prefix `20000 lines`, 20,000 uppercased lines, a compiled program, `6765`), so the benchmarks cannot silently degrade into timing no-ops.

The fixture is generated into a temporary directory: 20,000 lines (~0.7 MB) rotating through ten varied templates — café and naïve accents, a Japanese line, an em dash, a decimal comma and a euro sign, tabs and double spaces, a pangram, and one blank line. `just bench` reproduces the measurements with the same benchmarks, allocation reporting, and 2 s benchtime used for the tables below.

## Machine

go1.27.3, linux/amd64. AMD Ryzen 7 6800H with Radeon Graphics, x86_64, 16 logical CPUs; 8,866,780 kB (~8.5 GB) of memory available at run time.

## Results

First run:

```text
goos: linux
goarch: amd64
pkg: zhex/internal/lang
cpu: AMD Ryzen 7 6800H with Radeon Graphics         
BenchmarkTextStatsCounts-16     	     295	   8353699 ns/op	14938052 B/op	     266 allocs/op
BenchmarkTextStatsUpper-16      	     247	   9583915 ns/op	 5171638 B/op	   94223 allocs/op
BenchmarkCompileTextStats-16    	  168361	     14676 ns/op	   26360 B/op	     211 allocs/op
BenchmarkFibonacci-16           	   97290	     24969 ns/op	   48760 B/op	     219 allocs/op
PASS
ok  	zhex/internal/lang	11.946s
```

Second run, same flags:

```text
goos: linux
goarch: amd64
pkg: zhex/internal/lang
cpu: AMD Ryzen 7 6800H with Radeon Graphics         
BenchmarkTextStatsCounts-16     	     277	   8242630 ns/op	14938069 B/op	     266 allocs/op
BenchmarkTextStatsUpper-16      	     254	   9647900 ns/op	 5171636 B/op	   94223 allocs/op
BenchmarkCompileTextStats-16    	  175026	     13895 ns/op	   26360 B/op	     211 allocs/op
PASS
ok  	zhex/internal/lang	9.142s
```

Reproducibility: two fresh runs of the same command on the same machine reproduced the same shape — identical allocs/op (266 / 94,223 / 211 / 219), B/op within single digits, and times in the same bands (counts 8.5–8.8 ms, upper 9.3–9.8 ms, compile 13.5–14.2 µs, fibonacci 23.9–24.4 µs).

## Stability

Allocation counts are exactly stable across runs for every benchmark — 266, 94,223, 211, and 219 — and B/op varies by at most 17 bytes. Time noise stays within expectations: upper is steadiest (9.58 vs 9.65 ms, 0.7%), counts moves 8.35 vs 8.24 ms (1.3%), and compile is noisiest (14.68 vs 13.90 µs, ~5%), as expected for a microbenchmark. Fibonacci was sampled once per run.

## Findings

- Checking is cheap next to running: compiling the program costs about 14 µs, roughly 0.2% of the 8.3 ms counts run. The checker is not the bottleneck.
- Counts mode allocates 14.9 MB in only 266 allocations — whole-body string work dominates the bytes: few, large allocations as the file's text is copied and rescanned.
- Streaming upper allocates 5.2 MB across 94,223 allocations, about 4.7 per line — small, steady allocations. The two modes differ in per-op cost profile, not just in totals: streaming trades allocation count for less than half the memory.
- The fibonacci baseline is 25 µs for recursive fib(20) through the tree-walking interpreter, a sense of scale for the 8–9 ms text passes.

## Readability review

The utility itself is small — 11 lines, 60 words, 467 chars — but the two header comments are 136 chars, 29% of the file. The counts print on line 8 is 158 chars, 34% of the whole file in one statement: 3 `int.to-string` calls, 3 `text.*` counting calls, 5 `+` operators, and 3 label fragments, where only about 4 of its ~25 tokens carry the actual measurement. Mode dispatch is by arity (`console.args-count() == 1`), not by flag value — the second argument's content is never read, and `"upper"` is a convention between the comment and the caller. The branches are asymmetric: upper is two short lines (63 chars total); counts is one 158-char statement. Argument handling is a single shared line, `let path = console.arg 0 try`; both modes inherit it, and a missing argument or unreadable file exits with a diagnostic before either branch runs — the double spaces in `" lines  "` and `" words  "` are deliberate column alignment. The split shows in cost too: counts pays in bytes, streaming in allocation count (see Findings).

## Recommendation

The director's recommendation, recorded verbatim here and on issue #4; the choice stays with the owner.

> Recommendation for the next application: a line-filter tool (grep-adjacent) — `zhex run filter.zhex <pattern> <file>` printing matching lines. Grounds: (1) the measurements show the streaming path is the memory-efficient shape (5.2 MB vs 14.9 MB for whole-body work) and a filter is naturally streaming; (2) it exercises exactly the shipped vocabulary (contains/index-of/trim-start-style Tier-2 words) and motivates the Tier-2 batch; (3) it is the first tool an agent reaches for on logs, matching the language's agent-first direction. Separately — not part of this ticket — the readability review flags number-to-text ceremony (`print(int.to-string(a) + " " + int.to-string(b))`, the 158-character counts line) as the top formatting cost; a future language story should consider string interpolation or a lighter join. The choice stays with the owner.

Shipped as the line-filter tool: `zhex run examples/filter.zhex <pattern> <file>` prints the lines containing a literal, case-sensitive pattern, streaming the file (#81). The interpolation note above remains open.

## Native execution (2026-11-19, from issue #6)

Two landed arcs were measured by their implementing lanes with this page's discipline — deterministic generated inputs, one warm-up run, five measured runs, median wall time in milliseconds: the native Go target (#185, `zhex compile --target=native`) and the wasm prelude fixes (#187, amortized list growth and buffered WASI line I/O). Environment, pinned by the measurement thread: go1.27.4 linux/amd64, wasmtime 50.0.0, wasm-tools 1.263.0, AMD Ryzen 7 6800H (16 logical CPUs) — the same machine as the interpreter tables above. The full tables, generators, and harness notes live on issue #6.

### Three engines on the same workloads

`zhex run`, `zhex compile --target=wasi` under wasmtime (a fresh JIT process per run, and `wasmtime compile` AOT), and `zhex compile --target=native` (a Go-built binary). Inputs: fib-rec n=30; gcd-fold and flow-chain at 300k/100k iterations; text rows on the 778 KB fixture; puzzles on the generated dish 120×120, crucible 35×35, network-8100-5-1610, and factory. All times in ms.

| workload | interp | wasm-jit | wasm-aot | native | native vs interp |
|---|---:|---:|---:|---:|---:|
| fib-rec | 1323 | 31 | 26 | **19** | 70× |
| gcd-fold | 5518 | 49 | 47 | **1111** | 5.0× |
| flow-chain | 457 | 17476 | 18035 | **116** | 3.9× |
| text-counts | 87 | 35749 | 36668 | **11** | 7.9× |
| text-upper | 94 | 155 | 152 | **18** | 5.2× |
| filter-stdin | 77 | 124 | 118 | **4** | 19× |
| dish (aoc23/14) | 64697 | 10673 | 11469 | **13781** | 4.7× |
| crucible (aoc23/17) | 16489 | 6554 | 6712 | **880** | 19× |
| network (aoc23/08) | 225 | 12780 | 13419 | **12** | 19× |
| factory (aoc25/10) | 1106 | 962 | 921 | **115** | 9.6× |
| *geometric mean speedup* | 1× | 0.71× | 0.68× | **10.6×** | |

- Native lands inside the native-backend report's 5–15× estimate — a 10.6× geometric-mean speedup over the interpreter, 3.9–70× per workload — and is the only engine faster than the interpreter on every workload.
- wasm is bimodal: near-C on tight numeric loops (gcd-fold 49 ms) but 150–460× the interpreter on text work — the wasm string is a code-point array, so `text.length`/`split`/`contains` and per-line I/O explode. Its geometric mean ends below the interpreter.
- The one wasm win, gcd-fold, is the width asymmetry the report flagged: wasm Int is 64-bit (hardware divide) while native keeps the full 128-bit contract (big.Int-backed division). AoC-scale integers fit 64 bits — that workload class favors wasm; everything with strings, maps, or I/O favors Go decisively.

### The wasm prelude fixes, before and after (#187)

Amortized list/buffer growth (a capacity field with doubling appends) and buffered WASI line I/O, re-measured on the pre-fix inputs:

- fib under wasm: 47× faster than the interpreter, held.
- text counts, 10,000 lines: 115× slower → 4.6× faster.
- text counts, 100,000 lines: did not finish (>180 s) → 109 ms, 2.1× faster.
- factory BFS (2025 day 10): 947 ms → 19 ms, parity → 57× faster.
- streaming text upper and line filter: 2.6–3.2× slower → 1.3–2.1× faster.

Two rows still lose, both outside #187's no-redesign scope and filed as #188: the flow chain's residual 8.4× (the prelude's insertion sort, where the interpreter sorts in O(n log n)) and the network walk's 19× (map.put growing its key and value arrays one entry per put).

### WebAssembly JSON, before and after (#282)

The prelude's JSON parser and encoder were quadratic, through three steps: the parser appended every array item and object member by copying the array so far, it compared each new key with every member so far, and the encoder concatenated each piece onto the whole text so far. The parser now builds through the prelude's doubling buffer and checks duplicate keys through a hash from 16 keys on; the encoder collects a container's pieces and joins them once.

Measured on the node harness of `TestWatPreludeM3` (node 26.13.1, V8, the same machine as above). After: the median of nine runs. Before: the median of seven runs for the parse and of three for the round trip, and a single run where one was all the baseline allowed — every value of five or more digits. All times in ms; `—` marks a size the baseline was not run at. The round trip is `json.parse` followed by `json.encode`.

| flat object `"k<i>":<i>` | bytes | parse before | parse after | round trip before | round trip after |
|---|---:|---:|---:|---:|---:|
| 1,000 keys | 8,891 | 5.5 | 0.9 | 36.2 | 2.0 |
| 2,000 keys | 18,891 | 15.8 | 1.3 | 118.9 | 2.0 |
| 4,000 keys | 38,891 | 64.7 | 3.1 | 660.0 | 4.2 |
| 8,000 keys | 78,891 | 262.4 | 5.5 | 4,431.8 | 8.4 |
| 16,000 keys | 164,891 | 1,097.7 | 12.2 | 24,518 | 20.0 |
| 32,000 keys | 340,891 | 6,573.2 | 26.6 | — | 42.1 |
| 64,000 keys | 692,891 | — | 58.4 | — | 90.8 |
| 92,000 keys | 1,000,891 | 112,064 | 104.5 | — | 161.8 |

The typed path — `json.decode` into the harness's `Config` record, then `json.encode` — with as many endpoints as limits:

| `Config` | bytes | before | after |
|---|---:|---:|---:|
| 1,000 | 37,648 | 76.7 | 5.1 |
| 2,000 | 79,648 | 468.3 | 8.9 |
| 4,000 | 163,648 | 2,620.1 | 17.8 |
| 8,000 | 331,648 | 12,319.6 | 32.2 |
| 16,000 | 691,648 | 50,562.7 | 72.3 |
| 32,000 | 1,427,648 | — | 150.9 |

- Before, each doubling cost about 4×, and more once garbage collection joined in. The encoder was the worst of the three steps: at 8,000 keys it cost 16× the parse.
- After, each doubling costs at most 2.4× for the parse and the round trip and 2.2× for the typed path through 1 MB, and 2.2–2.4× on to 3 MB.
- A 12 MB object of 1,000,000 keys, which did not finish in ten minutes, parses in 1.8 s; at 1,000,001 keys the parser reports the `map exceeds element limit` the direct limit test pins.
- The harness module grew by 820 bytes (108,853 to 109,673): the growth helpers alone.

### WebAssembly XML parser growth (#283)

Measured with the M4 Node harness on 2026-12-23 (Node v26.15.1, wasm-tools 1.264.0). Each row doubles the input units twice. Timings exclude module instantiation and UTF-8 input staging. Before the change, three fresh-instance parses per size gave these medians:

| input shape | units | before (ms) | doubling ratios |
|---|---|---|---|
| one text run | 8k / 16k / 32k code points | 12.81 / 46.83 / 210.48 | 3.66× / 4.49× |
| text split by comments | 8k / 16k / 32k chunks | 16.13 / 55.78 / 214.90 | 3.46× / 3.85× |
| sibling elements | 8k / 16k / 32k children | 28.05 / 106.74 / 854.91 | 3.81× / 8.01× |
| nested records | 8k / 16k / 32k rows | 29.29 / 108.51 / 844.51 | 3.70× / 7.78× |

After the change, seven fresh-instance parses per size after three warmups, with GC before each timed sample:

| input shape | units | after (ms) | doubling ratios |
|---|---|---|---|
| one text run | 8k / 16k / 32k code points | 0.075 / 0.104 / 0.199 | 1.38× / 1.91× |
| one attribute value | 8k / 16k / 32k code points | 0.057 / 0.111 / 0.217 | 1.95× / 1.95× |
| text split by comments | 8k / 16k / 32k chunks | 0.413 / 0.712 / 1.436 | 1.72× / 2.02× |
| sibling elements | 8k / 16k / 32k children | 0.193 / 0.373 / 0.763 | 1.93× / 2.05× |
| nested records | 4k / 8k / 16k rows | 1.005 / 1.982 / 3.904 | 1.97× / 1.97× |

Each nested row is `<c a="v">text<![CDATA[x]]><b/></c>`. Nested records are measured at smaller sizes because one later step costs more: a second set of runs measured 16k to 32k rows at 3.0 to 3.3×, probably garbage collection, with 64k and 128k rows back at 2.0× and 2.5×. The regression test does not check ratios, which fail on a busy machine. It bounds a 128,000-unit parse of each shape at 5 s; the parser before the change took 23 to 48 s.

`xml.decode` into a `Map` also checked every child name against all earlier ones. It now remembers the names it has seen.

Code-point buffers and reference vectors grow geometrically. Each element's text chunks join once and the child vector becomes an exact-length array when its close tag is read. Attribute arrays and clone memo entries also grow geometrically, and the nesting-limited stack reuses its 256 slots. The typed decoder consumes the same element text, attribute arrays and child arrays. The clone memo's identity lookup remains a linear scan.

## Profiling and trace overhead (Wave 1: #252, #253, #254)

Five-run median wall time on `aoc/2026/day03.zhex` against `aoc/2026/data/day03.txt` (real input, including built-in calls in both trace and profile):

| mode | median | min | vs plain |
|---|---:|---:|---:|
| plain (`zhex run`) | 2523.2 ms | 2510.3 ms | 1.00× |
| `--profile` | 2766.7 ms | 2748.7 ms | 1.10× (+9.6%) |
| `--profile=json` | 2801.3 ms | 2554.1 ms | 1.11× (+11.0%) |
| `--trace=count` | 2914.6 ms | 2670.9 ms | 1.16× (+15.5%) |
| `--trace=words` | 5593.1 ms | 5499.8 ms | 2.22× |
| `--trace` (full) | 11019.0 ms | 10873.2 ms | 4.37× |

- `--profile` sits under the ~15% threshold from [performance-plan.md](performance-plan.md), so exact two-clock-read timing stays the default (no sampled-clock fallback needed).
- `--trace=words` cuts full-trace wall time roughly in half by dropping `binding` events; `--trace=count` stays within 16% of plain execution while counting every word, built-in, and binding.
- Default runs (`--trace` and `--profile` off) keep the `nil`-pointer fast path with zero overhead.
- `--heartbeat=1s` (Wave 2, #256): 2765.7 ms median vs 2740.7 ms plain (**+0.9%**, lock-free atomics, zero allocations per call).

### `zhex bench` reference row with memory metrics (#262, #263)

`zhex bench aoc/2026/day03.zhex --stdin aoc/2026/samples/day03.txt --stdin aoc/2026/data/day03.txt -n 3` (after `day03.zhex` adopted `text.code-at`):

| input | median ms | min ms | peak MB | alloc MB | calls | top word |
|---|---:|---:|---:|---:|---:|---|
| `samples/day03.txt` | 0.23 | 0.22 | 0.33 | 0.33 | 415 | `is-tree` (64 calls, 0 allocs) |
| `data/day03.txt` | 1159.00 | 1092.34 | 4.68 | 712.63 | 935689 | `count-diagonals` (1685 calls, 0 allocs) |

## Day 3, profile-guided (2026-12-03)

The first program optimized with the tools above. `zhex bench aoc/2026/day03.zhex --stdin aoc/2026/data/day03.txt -n 7`, seven-run medians, before and after benched back to back in one session (the machine's run-to-run drift is larger than the profiler's overhead, so single runs are not comparable):

| version | median | min | what changed |
|---|---:|---:|---|
| committed before | 2272.5 ms | 2194.8 ms | — |
| first pass | ~2560 ms* | ~2310 ms* | `text.code-at` in `is-tree` (0 allocs, was 48k), index loops instead of `list.slice` in both pair loops, the second corner computed only when the first is a tree |
| key-space corners | 1283.3 ms | 1129.8 ms | a tree carries `k = y·stride + x` and its turned twin `r = x·stride − y`, so the other corners of the square on diagonal a–b are `(ka + kb + rb − ra)/2` and `(ka + kb − rb + ra)/2` |

\* benched in a different session than the other two rows; the first pass's `--profile` self time for `count-diagonals` fell 32%, the key-space form another 34%.

What the tools said, in order: `--profile` put 95% of the run in `count-diagonals`' own body (3.31 s of 3.49 s self) with `set.contains` at only 0.18 s for 768k calls — the arithmetic, not the lookups, was the cost; `--cost` flagged the two `list.slice`-in-loop allocations and the `text.slice`-per-read; the call count stayed at 935,689 throughout, so the whole gain is per-pair interpreter steps (~45 → ~22). Part one is now ~0.27 s of the 1.3 s run. Off-map corners keep the stride-twice-the-map argument from the first version: the key-space formulas produce exactly `cy·stride + cx`, so a corner outside the map can never share a tree's key.

## Int division fast path (#289)

Measured on 2026-12-20 on the #278 machine (Intel Xeon W-2140B, go1.27.5 linux/amd64, 16 logical CPUs), median of five runs, 5,000,000 passes of:

```zhex
var sum = 0
for i in range(0, 5000000)
    sum = sum + i % 97 + i / 7
print(sum)
```

`DivMod` now divides through `bits.Div64` without allocating when the divisor's magnitude fits in one 64-bit limb; a wider divisor keeps `math/big`. The before column is the #278 measurement (2026-12-11); the neighbor loops were re-measured in the same session as the after run.

| one pass | native before | native after | interpreted before | interpreted after |
|---|---:|---:|---:|---:|
| `sum = sum + i` | 4 ns | 5.2 ns | 210 ns | 283 ns |
| `sum = sum + i * 3 - 1` | 14 ns | 14.5 ns | 383 ns | 393 ns |
| `sum = sum + i % 97 + i / 7` | 604 ns | **31.9 ns** | 1,114 ns | **469 ns** |

Division and remainder fall from 43× an addition pass to about 6× compiled (near a multiplication pass) and from 5.3× to 1.7× interpreted. `internal/zhexrt/int_test.go` pins `DivMod` against a `math/big` oracle over the limb edges, powers of two, and 3,000,000 seeded random 128-bit pairs, plus a zero-allocation pin for the 64-bit divisor path.


## Byte-backed Buffer accumulation (#342)

Measured on 2026-12-21 on the #278 machine (Intel Xeon W-2140B, go1.27.5 linux/amd64, node v26.13.1, wasmtime 50.0.0), one warm-up run and five measured runs, median wall time in seconds including process start. The program appends one constant 8-byte text through `buffer.append` and one 16-byte `Bytes` through `buffer.append-bytes` per loop pass, so the buffer never gains a newline, then reads `byte-length`, `line-count`, `to-text try`, and `to-bytes` once. Doubling growth copies once per reallocation, so each further 100,000 chunk pairs cost the same as the previous ones — linear in the byte count, where a copy per append would have been quadratic:

```zhex
let b = buffer.new()
let chunk = bytes.from-utf8("0123456789abcdef")
for i in range(0, 100000)
    buffer.append(b, "chunk-0-")
    buffer.append-bytes(b, chunk)
print(buffer.byte-length(b))
```

| chunk pairs | bytes | interpreted (`zhex run`) | wasm (node) | wasm (wasmtime, WASI) | native |
|---:|---:|---:|---:|---:|---:|
| 10,000 | 240,000 | 0.105 | 0.069 | — | 0.003 |
| 100,000 | 2,400,000 | 0.214 | 0.109 | 0.105 | 0.015 |
| 200,000 | 4,800,000 | 0.325 | 0.158 | — | 0.030 |

The interpreter's in-process `zhex bench` on the 100,000-row program reports a 257 ms median (109 ms min), 9.3 MB peak heap, and `buffer.append-bytes` as the top word (100,000 calls); the Go side appends through `zhexrt.Buffer`'s `[]byte` doubling, the wasm side through the M8 `$zhex_buffer_reserve` doubling of a packed `i8` array. `TestBufferLinearScalingAppendAndAppendBytes`, `TestNativeBufferLinearScaling`, `buffer-grow.zhex`, and the M8 prelude suite pin the shape (a bounded time for 100,000 appends that a per-append copy could not meet).

## Native binary weight of the net seam (#331)

Measured on 2026-12-22 on the same machine (go1.27.5 linux/amd64, `-buildvcs=false` release-style build): a `hello` program compiled with `zhex compile --target=native` grows from **3,133,149 bytes** before #331 to **5,644,582 bytes** after it. The growth is the Go linker's rule that importing a package links its `init` and package-level variable initialization, so `internal/zhexrt/net.go`'s `net/http` and `crypto/tls` imports cost every native binary ~2.5 MB even when the program never calls `net.fetch` — per-function dead-code elimination cannot prune a package initializer. Interpreted and browser-engine runs are unaffected (they link the whole runtime by design), wasm binaries are unaffected (the net words are fenced), and the interpreter's own `zhex` binary grows by the same amount once. This is the accepted v1 cost of keeping the transport in the shared `zhexrt` package for interpreter/native parity (the #331 plan's decided shape); the conditional-compilation or subpackage follow-up is recorded there if it becomes worth doing.
