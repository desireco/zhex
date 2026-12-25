---
title: Processes
description: Run programs with proc.run, open URLs with proc.open-url, and snapshot the environment with env.all.
section: Standard library
order: 106
---

The reserved `proc` namespace is the host seam for process execution: it does exactly what pure Zhex cannot — spawn a process, kill a process group on timeout or Ctrl-C, capture output through temp files, and open a URL through the platform handler. The ergonomic API is the embedded pure-Zhex [`std/process`](modules.html) module (`use std/process`), which defaults and decodes on top of this seam; most programs should import it instead of calling `proc.*` directly.

## The ergonomic API: `use std/process`

`std/process` binds two records and two words:

| Declaration | Meaning |
| --- | --- |
| `ProcessOptions` | Every field defaulted: `workdir: String = "."`, `timeout-ms: Int = 120_000`, `stdin: String = ""`, `max-bytes: Int = 4_000_000`, `merge-stderr: Bool = false`, `inherit-env: Bool = true`, `env: Map<String, String> = {}` (a fresh map per construction) |
| `ProcessResult` | `exit-code: Int`, `timed-out: Bool`, `stdout: String`, `stderr: String`, `truncated: Bool`, `duration-ms: Int` |
| `process.run(argv: List<String>, options: ProcessOptions = ProcessOptions()) -> Result<ProcessResult, Error>` | Runs one explicit argv and decodes the seam result |
| `process.open-url(url: String) -> Result<Unit, Error>` | Opens an http/https URL through the platform handler |

```zhex
use std/process

let r = process.run(["echo", "hi"]) try
print(r.stdout == "hi\n")

let build = process.run(["bash", "-lc", "make"], process.ProcessOptions(
    timeout-ms: 240_000,
    merge-stderr: true,
)) try
print(build.exit-code)
```

Omitting `options` constructs a fresh `ProcessOptions()` per call; name the fields you want to change. `stdout` and `stderr` are captured separately unless `merge-stderr: true` merges them into `stdout` (`stderr` is `""`). A nonzero `exit-code` is data, not an error; a timeout gives `timed-out: true` with `exit-code -1` and the partial output; `truncated` reports the `max-bytes` capture limit per stream (or the merged stream); `duration-ms` is non-negative. `process.run` passes host errors through unchanged (`process-run` with its `reason` detail, `cancelled` on Ctrl-C), and a malformed successful seam value fails the module's own application error code `process-result`. Build child-environment filters in pure Zhex over `env.all()` and pass `inherit-env: false`.

| Signature | Result and behavior |
| --- | --- |
| `proc.run(argv: List<String>, workdir: String, timeout-ms: Int, stdin: String, max-bytes: Int, merge-stderr: Bool, inherit-env: Bool, env: Map<String, String>) -> Result<Json, Error>` | Runs one explicit argv. `Ok` carries the six-key object below; launch problems are `Err`. |
| `proc.open-url(url: String) -> Result<Unit, Error>` | Opens an `http://`/`https://` URL through the platform handler. |
| `env.all() -> Map<String, String>` | A fresh snapshot of the process environment, sorted by key. Total. |

All eight `proc.run` arguments are explicit — the defaults (`workdir = "."`, `timeout-ms = 120_000`, and the rest) belong to the `std/process` wrapper. There is no shell string: pass `["bash", "-lc", command]` when a shell is wanted, and an empty `argv` or an empty `argv[0]` is an argument error.

## The result object

On success the value is a `Json.Object` with exactly six keys, in this order:

| Key | Kind | Meaning |
| --- | --- | --- |
| `exit-code` | `Json.Number` | The child's status: `0..255` on a normal exit, negative when terminated by a signal, `-1` when the run timed out |
| `timed-out` | `Json.Bool` | `true` when the timeout fired and the process group was killed |
| `stdout` | `Json.Text` | Captured standard output (merged with stderr when `merge-stderr` is true) |
| `stderr` | `Json.Text` | Captured standard error; `""` when `merge-stderr` is true |
| `truncated` | `Json.Bool` | `true` when a captured raw stream exceeded `max-bytes` |
| `duration-ms` | `Json.Number` | Whole milliseconds from just before launch to reap |

A nonzero exit is data, not an error: check `exit-code` instead of catching. Launch failures — bad arguments, a missing or unusable working directory (`proc.run` never creates it), an executable that cannot start, or a capture problem — fail `process-run` with a `reason` detail read with `error.detail`: `invalid-argument`, `workdir`, `launch`, `capture`, or `other`.

```zhex
let run = proc.run(["git", "status", "--porcelain"], ".", 5000, "", 100000, false, true, env.all()) try
match run
    case Json.Object(fields)
        match fields["exit-code"]
            case Option.Some(Json.Number(code))
                print("exit: " + code)
            case _
                print("no exit code")
    case _
        print("unexpected shape")
```

## Capture, stdin, and the environment

With `merge-stderr` false the two streams are captured separately — each bounded by `max-bytes` raw bytes, `truncated` true when either exceeded the limit. With `merge-stderr` true both write one capture reported in `stdout` with `stderr: ""`, the shape a merged log needs. Exactly `max-bytes` bytes is not truncated; `max-bytes: 0` captures nothing and reports `truncated` exactly when some output existed. Capture goes through temp files rather than pipes, so a detached grandchild holding the descriptors cannot make the wait block, and the files are removed after reading. `max-bytes` counts raw bytes and decoding is lossy under the pinned maximal-subpart rule (`FF FE` becomes two U+FFFD), so a decoded string can be longer than `max-bytes` characters.

An empty `stdin` closes the child's input; non-empty text is piped and closed concurrently, so a large input cannot deadlock and a child that exits without reading returns promptly. `inherit-env: true` builds the child environment from the parent plus the `env` entries — an existing key keeps its position with the new value, a new key appends in map order; `inherit-env: false` uses only `env`. Filtering the environment is pure Zhex over a snapshot:

```zhex
let filtered: Map<String, String> = {}
for key, value in env.all()
    if key == "PATH" or key == "HOME"
        map.put(filtered, key, value)
let run = proc.run(["printenv", "PATH"], ".", 5000, "", 10000, false, false, filtered) try
```

`env.all()` returns a fresh `Map<String, String>` each call, inserted in ascending key order so `map.keys` is deterministic: set-but-empty names are present (`"KEY="`), unset names absent, and mutating the returned map never changes the process environment or a later snapshot. A key loaded by `env.load` after one snapshot appears in the next. See [environment configuration](env.html) for the other two `env` words.

## Timeout, cancellation, and grandchildren

A timeout kills the whole process group — Unix `setsid` plus `Kill(-pid, SIGKILL)`, Windows job objects with a `taskkill /T /F` fallback — and returns `Ok` with `timed-out: true`, `exit-code: -1`, and the output captured so far. Ctrl-C under `zhex run` does the same and returns the catchable `cancelled` error (operation `proc.run`, message `proc.run was cancelled`); a signal already pending before the call fails it at once without launching anything, and catching it resets the pending flag so a later run can be cancelled again. A normal exit neither waits for nor kills grandchildren, so a job that backgrounds a child and exits survives the call.

## Opening URLs

`proc.open-url` accepts only `http://` and `https://` URLs (ASCII case-insensitive) with a non-empty host. Control characters anywhere, `file://`, `ftp://`, `javascript:`, `data:`, flag-like arguments such as `-flag`, bare paths, `http:foo`, and `http:///path` all fail `process-open-url` with reason `invalid-argument` — the message never echoes control characters. The URL then goes verbatim to the platform handler (`xdg-open` on Linux and the other Unixes, `open` on macOS, `rundll32 url.dll,FileProtocolHandler` on Windows); a missing, unstartable, or failing opener is reason `launch`, so the caller can print the URL for manual opening. Some handlers run the browser in the foreground, so one still running after two seconds counts as opened; the call does not wait for the browser to close.

## Streaming child processes

`proc.spawn(argv: List<String>, workdir: String, inherit-env: Bool, env: Map<String, String>, stderr-mode: String) -> Result<Proc, Error>` starts a long-lived child in its own process group with open `stdin` and `stdout` pipes — the seam every newline-delimited JSON protocol (ACP, Pi RPC, Claude `stream-json`, Codex app-server, MCP stdio) builds on. All five arguments are explicit: there is no shell string and no options record — pass `["bash", "-lc", command]` yourself when a shell is wanted.

```zhex
let child = proc.spawn(["agent", "--mode", "rpc"], ".", true, {}, "discard") try
proc.write-line(child, json.encode(request) try) try
let reply = proc.read-line(child) try
proc.close-stdin(child)
let code = proc.wait(child) try
proc.kill(child)
```

`stderr-mode` routes the child's stderr at spawn time — `"inherit"` forwards it to the parent's stderr, `"discard"` throws it away, and `"file:<path>"` appends to a log opened relative to the parent's working directory. Stderr is never a pipe the program would have to drain, so a child that logs megabytes cannot deadlock an unread buffer. Spawn failures carry `process-spawn` with a `reason` detail: `invalid-argument` (bad argv, env, or mode), `workdir` (missing or not a folder — never created), `launch`, or `other`.

`Proc` is a resource type like `File` and `Lock`: two names observe one child, `print` rejects it (traces render `proc(<pid>)`), and `defer proc.kill(child)` is the cleanup idiom. `proc.write-line(proc, line)` writes the UTF-8 line plus exactly one `\n` as one direct OS write; `proc.write-bytes(proc, data)` writes raw `Bytes` the same way; `proc.close-stdin(proc)` signals end of input so a protocol child can exit cleanly (idempotent). Writes after close or kill fail `process-io` with `reason` `closed`; an OS write failure (the child exited without reading) is `reason` `write-failed` and never closes anything on its own.

`proc.read-line(proc, timeout-ms = 300_000, max-bytes = 1_048_576)` returns the next line as `Result<Option<String>, Error>`. Framing is strict: lines split only on byte `\n` (one preceding `\r` stripped), so the Unicode separators `U+2028` and `U+2029` stay inside a line, which JSONL payloads require. Each completed line decodes lossily — invalid bytes become U+FFFD; `json.parse` remains the strict validator for protocol payloads. `Option.None` is the sticky end of file. `timeout-ms > 0` is an idle watchdog — any arriving byte restarts it — and a timeout fails with `reason` `timeout` while leaving the stream open and any partial line buffered for the retry that completes it; `0` waits forever. `max-bytes` counts raw bytes before the terminator (exactly the limit is accepted); a longer line fails with `reason` `too-large` and the reader discards its remainder in constant memory, so the next read resynchronizes to the following line.

Cancellation composes with the protocol, not against it: Ctrl-C wakes a blocked `proc.read-line` with `cancelled` and never kills the child or touches the pipes — catch it, send your shutdown or abort message over stdin, drain the reply, then close and wait. `proc.wait(proc, timeout-ms = 0)` returns the exit status as `Ok` data (`0..255`, `-1` when the child ended by a signal), sticky across repeated calls; a background wait reaps every child as soon as it exits, so no zombies accumulate while the program runs. A `timeout-ms > 0` bound kills the whole process group on expiry and fails with `reason` `timeout`; a mid-wait Ctrl-C kills the group too and returns `cancelled`, while a cancellation already pending before the call is consumed without waiting or killing. `proc.ended(proc) -> Option<Int>` reports that exit status as `Option.Some` once the child has ended and `Option.None` while it runs; it never waits and never stops the child. After `Option.Some`, `proc.wait` gives the same status at once, and after `proc.kill` it gives what `proc.wait` gives. `proc.kill(proc)` terminates the child's whole descendant tree and releases the pipes, idempotently — after it, reads answer `Option.None`, writes fail `closed`, and `proc.wait` reports the recorded status.

One documented caveat: Zhex drives one child at a time, so a write larger than the OS pipe buffer to a child that replies without draining can deadlock both sides — keep protocol messages small or have the child drain before replying.

See the [run-command example](../examples/run-command.html), which tells apart success, a nonzero exit code, a timeout, and a program that could not run, and the [mini-agent example](../examples/mini-agent.html), which runs a tool for a scripted model.

## Targets

The interpreter and the native target carry the whole `proc` vocabulary and `std/process` through one shared runtime. Compiled WebAssembly (browser and WASI) and the browser engine fence `proc.run`, `proc.open-url`, `env.all`, and every streaming word (including `proc.ended`) with `not-available-in-build` — the module itself compiles, so calls through `process.run`/`process.open-url` fence at the `proc.*` words (a defaulted `process.run` first hits the existing default-expansion fence) — and in the engine the Result words fail catchably inside their own Results while the total `env.all` and the `proc.close-stdin`/`proc.kill` pair are hard diagnostics. See [compiling](compiling.html).
