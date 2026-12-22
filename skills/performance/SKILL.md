---
name: zhex-performance
description: Performance investigation and optimization workflow for Zhex programs — use when a Zhex program is slow, appears stuck, or needs benchmarking, profiling, or allocation analysis.
---

# Zhex performance investigation guide

Performance surfaces in Zhex are observational reports: they never change exit codes, never fail `zhex test`, and add zero cost when off. Every mode ships a JSON form for agents.

## Triage workflow

1. **Is it stuck or working?** Run with a live heartbeat:
   ```sh
   zhex run <file.zhex> --heartbeat=5s < input.txt
   ```
   - `heartbeat 5s: waiting on read-line at file:line` → the program is blocked waiting on stdin.
   - `heartbeat 5s: file:line word, 1,204,318 word calls` → the program is actively executing inside `word`.

2. **Check static cost notes first (instant, before running):**
   ```sh
   zhex run <file.zhex> --cost --report=json < sample.txt
   ```
   Flags nested loops (`loop-depth >= 3` with calls), linear built-ins inside loops (`list.contains`, `list.find`, `list.any`, `list.all`, `text.index-of`, `text.contains`), single-character `text.slice(x, i, i + 1)` allocations, `list.slice` inside loops, and per-element partials.

3. **Find the hot word and allocation hot spot:**
   ```sh
   zhex run <file.zhex> --profile=json < input.txt
   # or human-readable table:
   zhex run <file.zhex> --profile < input.txt
   ```
   Read `{word, file, line, calls, allocs, alloc_bytes, self_ns, total_ns}` (includes both user words and built-ins).
   - High `calls == allocs` on a helper usually points to a per-call allocating built-in (`text.slice`, `list.slice`, `int.to-string`, string `+`); `alloc_bytes` shows which word allocates the most memory.
   - Need caller/callee breakdown or flamegraphs? Emit standard pprof:
     ```sh
     zhex run <file.zhex> --profile=pprof=cpu.pb.gz < input.txt
     go tool pprof -top -sample_index=cpu cpu.pb.gz
     go tool pprof -top -sample_index=allocs cpu.pb.gz
     go tool pprof -top -sample_index=alloc_space cpu.pb.gz
     ```

4. **Count calls without timing or inspect execution flow:**
   ```sh
   zhex run <file.zhex> --trace=count --report=json < input.txt
   zhex run <file.zhex> --trace=words < sample.txt
   ```
   `--trace=count` emits one compact JSON count summary at exit; `--trace=words` drops `binding` events while keeping `word-call`, `word-return`, `flow-step`, and `with-step` with monotonic `t` (µs) timestamps.

5. **Measure before and after across scaling inputs:**
   ```sh
   zhex bench <file.zhex> --stdin small.txt --stdin medium.txt --stdin large.txt -n 7 --report=json
   ```
   Runs 1 warm-up + `N` timed runs + 1 unprofiled memory pass + 1 profiled pass per `--stdin` file and reports `median_ns`, `min_ns`, `peak_bytes`, `total_alloc_bytes`, `calls`, `top_word`, `top_calls`, and `top_allocs`.

## Fast-path standard library vocabulary

- **`text.code-at(s, i) -> Int`**: allocation-free Unicode code-point read (`-1` out of bounds). Replace `text.slice(row, x, x + 1) == "#"` with `text.code-at(row, x) == 35`.
- **`int.popcount(n) -> Int`** and **`int.count-trailing-zeros(n) -> Int`**: 128-bit two's-complement bitset operations (`count-trailing-zeros(0) == 128`).
- **`Set<T>` / `Map<K, V>`**: replace `list.contains` scans inside loops with `set.contains`.
- **`for j in range(i + 1, list.length(xs))`**: replace `for item in list.slice(xs, i + 1)` inside hot loops to avoid copying a list per iteration.
- **`duration.between(start, end) -> Duration`** + **`duration.to-milliseconds(d) -> Int`** + **`console.err(s)`**: time sections inside a program and print progress to stderr without touching stdout.
- **`duration.from-milliseconds(ms) -> Duration`** + **`duration.sleep(d) -> Result<Unit, Error>`**: pace retries, polling, and animation with a real wait instead of a busy loop (handle the `Result` with `try`/`catch`; Ctrl-C interrupts a sleep under `zhex run`). Interpreter and native only — compiled WebAssembly and the browser engine fence `duration.sleep`.
- **Native compilation**: once the algorithm is right, `zhex compile <file.zhex> --target=native` compiles to a native Go binary (~10× faster than the interpreter, and natively supports `go tool pprof`).

## Reference

- Online guide: https://desireco.github.io/zhex/docs/performance.html
- Full language reference for agents: https://desireco.github.io/zhex/llms.txt
