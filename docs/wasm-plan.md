# WebAssembly: run Zhex in WASM, then compile Zhex to WASM

There are two different WASM stories and they are frequently conflated. This document separates them, records the findings verified on 2026-11-14, and lays out the detailed plan for [#7](https://github.com/desireco/zhex/issues/7) — compiling Zhex programs to WASM. All decisions in Part 5 were ratified in the owner review on 2026-11-14.

- **Track A — interpreter in WASM — shipped.** Compile the existing Go interpreter to a wasm module; Zhex source goes in, output comes out. The engine (#91), the browser playground (#88), and the interactive read-line seam (#122) are live; see Part 4.
- **Track B — Zhex to WASM.** Compile Zhex *programs* to standalone `.wasm` artifacts (the ROADMAP Future item, #7). Months.

The tracks stack: A's browser shell and site UX survive unchanged when B's engine replaces A's interpreter.

## Part 1 — Verified findings (2026-11-14)

All checked against the working tree; nothing below is speculation.

- `GOOS=js GOARCH=wasm go build ./...` and `GOOS=wasip1 GOARCH=wasm go build ./...` both compile **clean, zero changes**. The one raw syscall (`file.free-space` → `syscall.Statfs`) is already isolated behind build tags (`internal/lang/freespace_unix.go` / `_other.go` / `_windows.go`).
- Full CLI as a wasm module: **7.1 MB raw, 1.9 MB gzipped**. That is the Go runtime floor; fine for a lazy-loaded "Try it" button, wrong for an eager script tag. TinyGo could shrink it 5–10× but risks the interpreter's runtime use — rejected for v1.
- Runtime proof under Node (`wasm_exec.js`): the module boots, parses args, writes stdout (the REPL banner prints), and produces the correct `not implemented on js` diagnostic when asked to open a file. The only missing piece is an entry point that takes **source as a string instead of a file path**.
- The seam is already clean: `run(args, io.Reader, io.Writer, io.Writer)` at `cmd/zhex/main.go:29` takes IO injected; the only `os.ReadFile` calls in the CLI load the source itself.
- Compiler-side assets: the checker (`internal/lang/check.go`, 2,081 lines) is fully reusable unchanged; `eval.go` (797 lines) is the size reference for an emitter; `examples/*.zhex` is a ready-made differential test suite.
- Later on 2026-11-14: wabt 1.0.42 cannot assemble WasmGC *instructions* — `(type (struct ...))` parses under `--enable-gc`, but every GC mnemonic (`struct.new`, `array.get`, `ref.i31`, …) fails even with `--enable-all` — so the assembler was repinned from wat2wasm to wasm-tools (`wasm-tools parse in.wat -o out.wasm`; `internal/wasm/DESIGN.md`, Surprises 1).

## Part 2 — Why Zhex compiles cleanly

The properties that make language backends hard are, mostly by design, absent:

- **Checked and monomorphic.** The checker assigns one concrete type to every expression before anything runs. No generics, no implicit conversions, no dynamic dispatch, no reflection. The checked tree tells the emitter exactly what to emit.
- **No floating point.** The language is `Int`-only, and `Json.Number` carries its literal as a `String`. The entire float-formatting/dtoa class of wasm pain does not exist here.
- **No concurrency.** No threads means no wasm atomics, no shared memory, no memory-model questions.
- **Recursion is bounded (256).** Depth handling is already a language diagnostic, not a wasm trap to explain after the fact.
- **Closed surface.** Nominal choices with checked-exhaustive `match`, a fixed ~110-word builtin list, `Option`/`Result` built in.

## Part 3 — Where the work lives (ranked)

1. **Runtime library — the most code.** WASM gives arithmetic and memory; Zhex's promises on top must be written: the UTF-8 `text.*` suite (the biggest chunk with temporal gone), a hash map for `Map`, integer formatting, buffer semantics.
2. **Data representation — the most thinking.** WasmGC vs linear memory + own GC (Part 5, D1).
3. **Codegen mechanics — tame for Zhex.** `Int` → `i64` (division by zero traps natively; **overflow needs explicit checks** since the language promises it is an error). Records → GC structs, choices → tagged refs, function values → typed funcrefs. Runtime errors must format as Zhex diagnostics through a runtime call — never surface as raw wasm traps.

    **Int width boundary (#167; ruled design 2026-11-19).** The interpreter's `Int` is signed 128-bit; compiled builds carry `i64` **by design** — WebAssembly has no 128-bit integer type, and one Zhex Int per `i64` is the chosen mapping. A literal outside the signed 64-bit range refuses at emission with `not-available-in-build` ("integers beyond the signed 64-bit range"), computed arithmetic reports `integer-overflow` at the 64-bit bound (the interpreter computes the same product), and `text.to-int` failures name the build's own width. A stitched i64-pair/GC-struct widening was scoped and declined (#178 closed not-planned; the analysis stays on that ticket should the design ever be revisited).
4. **Host contract — the most external risk.** `file.*`, `read-line`, buffers need imports (JS imports for browser, WASI for standalone). `docs/forth-implementation-research.md` already names this correctly: the instruction format is not the work; the host API is.

## Part 4 — Track A plan (interpreter in WASM)

| Step | Work | Effort | Ticket |
|---|---|---|---|
| A1 | Wasm entry point: build-tagged `main` exposing `runSource(source, stdin) → {output, report, trace}` via `syscall/js`; unsupported words (`file.*`, `read-line`, `console.arg`) return coded diagnostics | 1–2 days | [#91](https://github.com/desireco/zhex/issues/91) |
| A2 | Website playground: editor pane, run button, output pane, diagnostics with carets (renders `--report=json` + spans client-side), example preloading, lazy-load behind a click | 1–2 weeks, mostly site/UX |
| A3 | WASI build as a sandboxed runner (preopen one directory; `file.*` words work against it). Runtime-tested: the wasmtime-based differential gates run compiled WASI modules inside `just test` (since 2026-11-15), comparing stdout, stderr, and exit status against the interpreter. Not carried yet: environment variables (wasmtime passes none without `--env`) and networking (no path at all) | shipped as test gates; see status below |

Track A is ticketed: the engine itself is [#91](https://github.com/desireco/zhex/issues/91) (A1), and the site demos that consume it are the browser playground [#88](https://github.com/desireco/zhex/issues/88), live docs snippets [#89](https://github.com/desireco/zhex/issues/89), and the Game of Life demo [#90](https://github.com/desireco/zhex/issues/90). The playground is the top of the funnel per `docs/language-presentation-research.md` (Rust and Gleam both treat the browser trial that way) and it demos the diagnostics thesis directly.

**Status: A1 and A2 shipped.** A1 landed as `cmd/zhex/engine` (#91, merge d487e89) — the interpreter as a browser wasm module with one-shot `runSource`, REPL sessions with continuation probes, coded `not-available-in-build` fencing of filesystem and argument words, and the Node differential gate inside `just test`. A2 landed as the playground page (#88, commit 1d87eeb) — run and REPL modes, caret diagnostics from the report envelope, lazy load behind the cover click, example preloading with module resolution, and share links. [#122](https://github.com/desireco/zhex/issues/122) (merge 08a9316) added the interactive read-line seam that wakes the paused engine on browser input. A3's runtime verification shipped on 2026-11-15 (commit f34b61c): compiled WASI modules are executed under the wasmtime CLI inside `just test` by `runWasmtime` in `internal/wasm/compile_test.go` — the fixture root preopened at `/`, environment pairs passed with `--env`, stdin from a file — and `TestCorpusGate` (`internal/wasm/corpus_test.go`) plus the `TestDifferential*` and WASI scratch-isolation gates compare stdout, stderr, and exit status against the interpreter; the gates skip themselves when wasmtime is not on PATH, and the Verification workflow installs wasmtime precisely so they run. What the gates do not cover is tracked in [#275](https://github.com/desireco/zhex/issues/275): environment variables need `--env`, and there is no networking path (the #331 `net.*` HTTP client seam is fenced `not-available-in-build` in both WebAssembly skins).

## Part 5 — Decisions (ratified 2026-11-14)

- **D1 GC strategy — WasmGC.** Garbage-collected structs/arrays inside the wasm engine (all evergreen browsers since ~late 2024; how Go/Kotlin/Dart ship now). No collector to write; the trade — no pre-2024/older-embedded engines — was accepted.
- **D2 Emission route — WAT text + wasm-tools.** Emit WebAssembly text, assemble with `wasm-tools parse <in.wat> -o <out.wasm>`; debuggable, no binary-encoder code. (Repinned from wabt's `wat2wasm` on 2026-11-14 — wabt cannot assemble WasmGC instructions; see Part 1.) Hand-emitted binary only if the external tool dependency ever hurts. The C route (`clang --target=wasm32`, already installed) stays deferred to the native-backend story.
- **D3 Temporal — Duration-only.** `duration.` ships in the compiled target (pure computation, no database). `date.`/`time.`/`instant.`/`timezone.`/`zoned.` stay interpreter-only in v1; using them in a compiled program is a coded not-available-in-this-build diagnostic. The tz database stays out of every artifact.
- **D4 Host contract — browser first, WASI at M3.** Browser: JS imports; unsupported words fail with stable diagnostic codes (same family as A1). Standalone arrives at M3 as WASI with preopened directories, `file.*` against the sandbox only. Two import skins, one runtime.
- **D5 Sequencing — independent tracks.** No ordering constraint between Track A (#91) and Track B (#7); the board sets priority ticket by ticket.
- **D6 CLI surface — `zhex compile`.** `zhex compile file.zhex -o file.wasm` is the public command (since #517 the default target is native, and a module needs `--target=browser` or `--target=wasi`); pairs with `zhex run` (check + interpret). The name is decided now; the subcommand ships with M1's first usable output and follows the vocabulary checklist when it does. **Missing-tool diagnostic (owner-required):** if `wasm-tools` is not installed, `zhex compile` stops with a coded diagnostic stating what is missing and a one-line install hint per platform — never a raw internal error; the exact message is pinned in `internal/wasm/DESIGN.md` §8. Users install wasm-tools via cargo (`cargo install wasm-tools`), a release binary from the BytecodeAlliance releases, or a package manager (`pacman -S wasm-tools`, `brew install wasm-tools`); the getting-started and compile docs state the wasm-tools requirement openly with those paths. Milestone 3's docs name a wasm runner (e.g. wasmtime) for standalone artifacts.
- **D7 Ticket structure — per-milestone tickets.** #7 is the umbrella (plan, decisions, artifacts, final close); each milestone M1–M4 becomes its own ticket when it starts, so no ticket sits In Progress unattended across the ~2–3 month arc.

## Part 6 — Track B milestones (#7)

Differential testing is the acceptance method throughout: the same program runs through the interpreter and the compiled artifact; outputs must match **byte for byte**. The `examples/` corpus is the test suite. Per D7, each milestone becomes its own ticket when it starts; #7 is the umbrella.

| Milestone | Scope | Acceptance | Effort |
|---|---|---|---|
| **M1 — first light** | `Int`/`Bool`/`String`/`Unit` arithmetic and comparisons, `let`/`var`/`if`/`match`, words + recursion (depth counter), `flow`, `for`/`range`, `List`/`Array` as GC arrays, `Option`/`Result`, `print` via import | `fib`-class programs run in a browser with output identical to the interpreter; a missing `wasm-tools` fails `zhex compile` with the coded diagnostic and install hint from D6 | 2–4 weeks |
| **M2 — text and maps** | UTF-8 `text.*` suite, `list.*` callbacks via typed funcrefs, `Map` (hash map in the runtime), `sort`/`sort-by` | corpus programs without file access (e.g. `times-table`, `edit-distance`) differential-pass | 2–3 weeks |
| **M3 — host interface** | JS imports + WASI for `file.*`/`read-line`/`buffer.*` within D4; unsupported-word diagnostics with stable codes; `duration.*` runtime (D3); `json` | `text-stats` and `file-work`-style examples pass under wasm against a sandboxed FS | 2–3 weeks |
| **M4 — parity** | Full-corpus differential gate (a `just` target, separate from `just test`), artifact size report, overflow and depth diagnostics verified | every `examples/*.zhex` produces byte-identical output, interpreter vs compiled | 1–2 weeks |

With these decisions ratified, the total is roughly **2–3 months part-time** for a credible v1.

## Part 7 — Explicitly out of scope for v1

`date.`/`time.`/`instant.`/`timezone.`/`zoned.` in the compiled target (D3 — `duration.` ships), `--trace` instrumentation of compiled code, pre-WasmGC engine support, TinyGo, the native backend (separate ROADMAP line), and optimizer work beyond what wasm-tools' flags provide.

## Part 8 — Risks

- **WasmGC emitter immaturity in Go** — mitigated by the WAT text route (D2); no binary encoding code needed for v1.
- **Host-contract scope creep** — M3 is fenced; new host words get their own tickets.
- **Byte-identical discipline** — no floats and JSON literals-as-strings remove the classic divergence sources; string sort order and map traversal order are the remaining ones to pin in tests.
- **WASI version churn** — pin a preview level per release and record it in the artifact report.

## Part 9 — Artifact sizes (measured at milestone 4)

Measured once at milestone 4 on the `wasm-m1` branch — the numbers are branch-measured, not regenerated in CI. Method: `zhex compile <file> --target=browser` (wasm-tools assembles; the browser was the default target then, native is since #517), then `wc -c` for raw bytes and `gzip -9n -c | wc -c` for compressed. Toolchain: wasm-tools 1.263.0, Node 22.23.1, wasmtime 50.0.0.

| Artifact | Raw bytes | gzip -9n bytes |
|---|---|---|
| `examples/hello.zhex` (smallest) | 111,650 | 38,216 |
| `examples/score-report.zhex` (mid) | 113,037 | 38,828 |
| `examples/xml-config.zhex` | 113,661 | 38,885 |
| `examples/modules/md-report/main.zhex` (largest) | 116,740 | 40,378 |

The runtime prelude dominates: the spread across these programs is about 5 KB raw, so a compiled module costs roughly 112 KB raw and 38–40 KB compressed regardless of program size — against Track A's full-interpreter module at 7.1 MB raw / 1.9 MB gzipped (Part 1).

## Rules for changing the compiler

- Run `just corpus` as well as `just test`: it classifies every file under `examples/` and compares in-subset output byte for byte.
- The prelude's JSON parser and encoder are linear (tables in [measurements.md](measurements.md)), and new prelude code keeps that shape.
- A long array builds through the doubling reference vector (`$zhex_refvec_push`), never by copying per push. It is internal, not the language's `Buffer`, whose backing `$zhex_buffer` grows through `$zhex_buffer_reserve` under the 64 MiB cap.
- A membership check over many keys goes through a map, never a scan per member.
- Long text is collected as pieces and joined once (`$zjson_sb`, `$zjson_sb_add`, `$zjson_sb_str`), never concatenated per piece.
- The JSON field words have two implementations: `internal/zhexrt/jsonfield.go` (interpreter and native) and `watM3JsonFields` (WebAssembly). Change them together; `internal/wasm/testdata/json-fields.zhex` is the shared differential.
- A compiled `Error` carries what the interpreter's diagnostic does (#378): code, message, details, operation, file, line, column, and cause (`watprelude_err.go`). Every built-in failure is built by a `$zhex_errv` constructor with a `$ec_` code literal; `internal/wasm/errors_test.go` compares each with the interpreter. The call site stamps operation and position (`$zhex_stamp`), and only in a program that reads one, so other programs carry no stamping code. A partial of a built-in reports where it is invoked. A new failure needs its code, its details, and a row in that test. JSON syntax messages, offsets, and paths follow Go 1.27's decoder on every target and Go version: `internal/zhexrt/json_scan.go` scans the text for the interpreter and native programs, the prelude parser words them the same, and that test compares the wording on every Go version.
- Native typed JSON is one write and one read function per record type over `internal/zhexrt/jsontyped.go`, with no reflection, emitted only for programs that use it.
