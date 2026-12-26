---
title: Compiling
description: Turn a checked Zhex program into a native Go binary or a standalone WebAssembly module with zhex compile.
section: Tools
order: 115
---

`zhex compile` turns a Zhex program into a native Go binary or a standalone WebAssembly module. The whole program is checked first, exactly as `zhex run` checks it — names, types, and word connections — and a program that fails the checker produces no artifact.

## Compile a program

```sh
zhex compile examples/hello.zhex
printf 'Ada\n' | examples/hello/hello
```

This makes a native program in the folder `examples/hello/` beside the source. `-o` chooses another output path, and `--target=` chooses what is made. A WebAssembly module always needs its target:

```sh
zhex compile examples/hello.zhex -o hello.wasm --target=wasi
```

Without a target, an output that ends in `.wasm` is refused and nothing is written:

```text
hello.wasm names a WebAssembly module, and zhex compile makes a native program unless a target is given
hint: add --target=browser or --target=wasi, or name a folder without .wasm
```

## Targets

- `--target=native` (the default) produces a native binary through Go. [The native target](#the-native-target) says more.
- `--target=browser` produces a module for a web page or JavaScript host. The module imports a small set of functions — printing, reading input, and file access — that the surrounding JavaScript provides. The repository's test harness [`internal/wasm/testdata/run.mjs`](https://github.com/desireco/zhex/blob/main/internal/wasm/testdata/run.mjs) is a complete, working host in a few hundred lines of JavaScript.
- `--target=wasi` produces a standalone module that runs under a WebAssembly runner such as [wasmtime](https://wasmtime.dev/), with file access limited to the directories you preopen. The [collatz example](../examples/collatz.html) compiles and prints the same steps as the interpreter:

```sh
zhex compile examples/collatz.zhex --target=wasi
wasmtime run --dir .::/ examples/collatz.wasm
```

A program that reads input takes it on standard input, so pipe the name in: `printf 'Ada\n' | wasmtime run --dir .::/ examples/hello.wasm`.

## The native target

Without a target, or with `--target=native`, the checked program becomes a native binary through Go:

```sh
zhex compile examples/collatz.zhex
```

The output is a self-contained program directory — `examples/collatz/` beside the source, holding a readable `main.go`, a `go.mod`, and the `zhexrt` runtime sources — so the generated code can be read and reviewed like any Go program. Compiling into an existing directory replaces the copied runtime inside it, so files from an older release cannot linger in the build. A `main.go`, `go.mod`, `zhexrt`, or file with the program's name that `zhex compile` did not write is never replaced: the compile stops, names the file, and asks for another folder with `-o`. Words become Go functions with concrete signatures, and a failure at runtime renders exactly the diagnostic `zhex run` prints, source line and caret included. The call-depth diagnostic points at the call that made the 257th call; one exception: a word called through a function value points at the place the function value was created.

When the Go toolchain is installed, `zhex compile` builds the binary itself with `go build` (cross-compilation follows `GOOS`/`GOARCH`, and a Windows target's binary ends in `.exe`). Without Go, the sources and `go.mod` are still written and the compile prints the one instruction that finishes the job:

```text
go is not installed; the program source is in examples/collatz — build it with: (cd examples/collatz && go build)
```

Native binaries keep the interpreter's full signed 128-bit integers — there is no 64-bit limit and no fencing of wide values. They also carry the same cooperative cancellation runtime as the interpreter: `zhexrt.Run` installs SIGINT/SIGTERM handling before the entry and stops it before rendering a diagnostic or exiting through `console.exit`/`console.fail`; a first signal marks cancellation pending so an interruptible `read-line` or `duration.sleep` fails with the cataloged `cancelled` error, consuming it resets the flag for the next turn, and a second signal while still pending force-exits with default signal behavior (on Windows only Ctrl-C is delivered, and a second Ctrl-C exits with status 130).

The native compiler covers a different subset than WebAssembly: it has console arguments, `console.write`/`console.err-write`, and exits, the full `terminal.*` vocabulary (raw mode, key reads, TTY detection, and `terminal.size()` through the shared stdlib-only `zhexrt` syscalls), `error.*` inspection, word parameter and record field defaults, typed `json.encode` and `json.decode` (#287 — one write and one read function per record type in the generated `main.go`, with the interpreter's rules and diagnostics), and the full temporal family — all 28 temporal words and six temporal types, including `duration.from-milliseconds` and the interruptible `duration.sleep`, with named-zone data linked only when `timezone.load` or `timezone.system` is called — the `encoding.*`, `hash.*`, and `random.*` words (#336), and the `net.*` HTTP client seam (#331 — `net.fetch` and the metadata/close words over the `NetResponse` and `NetStream` resource types, through the shared stdlib-only `zhexrt` transport with the system TLS roots and the `net-request` code), the #341 server words (`net.listen`, `net.port`, `net.accept`, `net.method`, `net.request-url`, `net.request-headers`, `net.request-stream`, `net.respond`, `net.respond-stream`, `net.write-chunk`, `net.finish-response`, `net.close-request`, `net.close-listener`, over the `NetListener`, `NetRequest`, and `NetResponseWriter` resources), and the process seam — `proc.run` with its interruptible cancellation, `proc.open-url`, and `env.all` (#333) plus the #352 streaming child-process words (`proc.spawn`, `proc.write-line`, `proc.write-bytes`, `proc.close-stdin`, `proc.read-line`, `proc.wait`, `proc.kill` over the `Proc` resource) — and the #335 byte and lossy file reads (`file.read-bytes`, `file.read-lossy`, `file.open-bytes`, and `file.read-chunk`) beside the other file words — while it fences recursive word defaults, generic choices, `xml.decode`, `file.free-space`, `error.set-reporter`, constructor partials, checked indexed writes, and callbacks that can fail — each with the same `not-available-in-build` diagnostic naming the construct.

Measured across the benchmark workloads, native binaries run at a 10.6× geometric-mean speedup over the interpreter, 3.9–70× per workload ([measurements](https://github.com/desireco/zhex/blob/main/docs/measurements.md)).

## The wasm-tools requirement

The WebAssembly targets need the free [wasm-tools](https://github.com/bytecodealliance/wasm-tools) assembler; it is the only extra tool they add, and running a compiled module needs nothing else in a browser. The native target needs no extra tool beyond Go itself. One-line installs:

```sh
cargo install wasm-tools        # rustup/cargo, any platform
pacman -S wasm-tools            # Arch Linux
brew install wasm-tools         # macOS
```

A prebuilt release binary is also available on the [wasm-tools releases page](https://github.com/bytecodealliance/wasm-tools/releases). Without it, `zhex compile` stops with a coded diagnostic instead of a raw error, and no artifact is written:

```text
wasm-tools is not installed; zhex compile needs it to assemble the WebAssembly module (code: missing-tool)
hint: install it — cargo install wasm-tools (rustup), pacman -S wasm-tools (Arch), or brew install wasm-tools (macOS)
```

## What compiles today

Most of the [examples corpus](../examples.html) compiles to WebAssembly: words and recursion, flows, collections, text work, `int.mod-floor` (plain, flow, and partial calls, with the zero modulus reporting `int.mod-floor modulus is zero` on every target), JSON trees, XML decode, the byte-backed `buffer.*` accumulator (all twelve words, including the strict `to-text` Result and the `buffer-utf8` and cap diagnostics, with no new fence), files, errors (`error.new`, `error.wrap`, `error.cause`, and every reader), and reading input; the browser engine is the interpreter itself, so it inherits the same words. Some constructs are not compiled yet — `date.*`, `time.*`, `instant.*`, `timezone.*`, and `zoned.*` (WebAssembly carries `duration.new`, `duration.from-milliseconds`, `duration.to-milliseconds`, `duration.parse`, and `duration.to-string`; the native target carries the full temporal family), console arguments and exits, generic choices, and a few checked collection forms. Word parameter defaults and record field defaults compile on both WebAssembly skins (#534): an omitted default expands inline at its call site, flow step, partial invocation, or constructor, afresh each time, so a default that prints runs when it is used and a default list is new per call; recursive defaults stay fenced (`recursive word defaults`) and a deferred call that relies on an omitted word-parameter default keeps its `not-available-in-build` fence. The #335 byte and lossy reads — `file.read-bytes`, `file.read-lossy`, `file.open-bytes`, and `file.read-chunk` — are fenced on WebAssembly and in the browser engine (there is no wasm host subset for byte reads yet), while the native target carries all four beside the other file words. `file.modified` is fenced on WebAssembly and in the browser engine because its `Instant` result is outside the compiled temporal subset, while the interpreter and native target carry it. List management Phase A's plain/total words and `list.try-map` compile; the checked `try`/`catch` forms of `list.concat`, `list.append-all`, and `list.remove-at` (like `list.append`/`list.insert`) are fenced with `not-available-in-build`. Phase B's `collect` construction block — expression entries, `...` splices, `if`/`elif`/`else`, and collection `for` entries — compiles to both WebAssembly and native with no new fence, and the browser engine inherits the interpreter. Phase C's comprehension syntax `[element for x in xs if p]` lowers to the same `collect` AST, so filtered, multi-clause, spliced, and nested comprehensions compile to both WebAssembly and native targets with no new fence, and the browser engine inherits the interpreter; the checked `list.*` fences above are unchanged, and the `collections` example remains out of the WebAssembly subset with its existing blockers. The `encoding.*`, `hash.*`, and `random.*` words (#336) are fenced in compiled WebAssembly — browser and WASI alike, plain calls and partials — while the native target and the browser engine carry them. Inline named records compile on both native and WebAssembly targets — native emits one deduplicated Go struct per canonical type, WebAssembly emits one deduplicated WasmGC struct and only reachable helpers — with no new fence; a type in an imported file may name another type of its file, including nested records, collections, `Option`, and choice payloads, on both targets; `check.*` keeps its existing fence. `console.write` compiles to both WebAssembly skins through the existing raw stdout helper with no new host import, while `console.err-write` is fenced with `not-available-in-build` (the pinned host contract has no stderr import). Every `terminal.*` word is fenced in compiled WebAssembly, and the browser engine fences them too through its capability boundary; the interpreter and the native target carry the full terminal vocabulary. The permission and locking words `file.set-mode`, `file.write-private`, `file.make-folder-private`, `file.lock`, and `file.unlock` (#340) are fenced in compiled WebAssembly and the browser engine alike — no `fs_chmod`/fs-lock host imports exist in that build — while the interpreter and the native target carry all five, with Windows mapping permission bits onto the read-only attribute only; Every `net.*` word and the `NetResponse`/`NetStream` types are fenced in compiled WebAssembly the same way — there is no networking path in either WebAssembly skin — and the browser engine fences the twenty-four `net.*` words through its capability boundary; the interpreter and the native target carry the full net vocabulary, streaming body reads included. The embedded `std/process` module compiles like any Zhex module — calls through `process.run`/`process.open-url` expand the omitted `ProcessOptions` default and hit the same `proc.run`/`proc.open-url` fences. The embedded `std/acp` module compiles its pure helpers — `client-capabilities`, `text-block`, `text-prompt`, `update-kind`, `new-session-result`, `prompt-result` (whose omitted `usage` default expands at the call), `permission-option`, and the three ACP constants — with no new fence of its own; its client words (`acp.spawn`, `initialize`, `new-session`, `load-session`, `prompt`, `cancel`, `close`) fence with `not-available-in-build` at the `proc.*` seam they sit on, and its server words now pass record and word defaults but fence at `console.err` on their diagnostic path, so no `acp.serve` program compiles to WebAssembly in this build — run ACP programs with `zhex run` or a native binary. The browser engine carries the server over its own stdin/stdout and fences the client at the `proc.*` capability boundary as a catchable error. The embedded `std/mcp` module likewise compiles its pure helpers (the content and elicitation builders); its clients fence at the `proc.*` and `net.*` seams and its servers at the `NetStream` type that `std/http` declares, and the browser engine carries the stdio server. The native runtime is stdlib-only: terminal support uses per-OS termios/select syscalls on Unix (Linux, macOS, the BSDs), Windows console calls translated to the same pinned key strings (implemented and cross-compile-checked, not exercised by the Linux test suite), and stubs on other ports that report `false` or reason `other`.

Errors behave as they do under `zhex run`: a compiled program reads the same code, message, details, operation, file, line, column, and cause, for its own errors and for built-in failures. `std/sse`'s `parse` and `format` compile. `std/jsonrpc` encoders and `jsonrpc.parse` compile, including its use of `map.keys` and `list.contains`. `std/oauth` pure helpers currently stop at `encoding.base64url-encode`; host-facing refresh reaches the `NetStream` type from `std/http`.

WebAssembly programs use 64-bit integers by design — WebAssembly has no wider integer type. A literal beyond the signed 64-bit range refuses with the `not-available-in-build` diagnostic below, and computed arithmetic past the bound reports `integer overflow`, while `zhex run` and the native target compute the same program at the interpreter's full 128-bit width.

A program that uses one stops with the `not-available-in-build` diagnostic naming the construct:

```text
fence.zhex:1:9: timezone.load is not available in this build
    let t = timezone.load("UTC") try
            ^
hint: this construct is not compiled by zhex compile yet; run it with zhex run instead
```

Run such a program with `zhex run`, or rewrite it with constructs the build supports. The code is listed in the [error catalog](../errors.html#not-available-in-build).

A runtime failure inside a compiled WebAssembly program reports as one plain line — `runtime error: division or remainder by zero`, for example — with no file, line, caret, or learn link, because the artifact does not carry the source position. `zhex run` and the native target show the full diagnostic with its position. `read-line` and `for line in console.lines()` both read standard input in browser and WASI builds. WebAssembly targets have no OS signal API: browser and WASI builds install no cancellation handler, `read-line` stays blocking there, and `duration.sleep`, the process seam (`proc.run`, `proc.open-url`, `env.all`), and the streaming child-process words (`proc.spawn`, `proc.write-line`, `proc.write-bytes`, `proc.close-stdin`, `proc.read-line`, `proc.wait`, `proc.kill`, and the `Proc` type) are fenced with `not-available-in-build` (the browser engine fences them too) — the browser playground's Stop ends the Worker, and under WASI the host terminates the process on Ctrl-C.

Compiled programs are held to the interpreter: the repository's test suite compiles the examples corpus for WebAssembly and for the native target, and requires the same output, byte for byte, and the same exit status as `zhex run`.

## Where to go next

- [Getting started](getting-started.html) builds the interpreter and runs a first program.
- [Diagnostics and tracing](diagnostics.html) explains checker errors, JSON reports, and `--trace`.
