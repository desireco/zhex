---
title: Processes
description: Run programs with proc.run, open URLs with proc.open-url, and snapshot the environment with env.all.
section: Standard library
order: 106
---

The reserved `proc` namespace is the host seam for process execution: it does exactly what pure Zhex cannot — spawn a process, kill a process group on timeout or Ctrl-C, capture output through temp files, and open a URL through the platform handler. The ergonomic `ProcessOptions`/`ProcessResult` API that defaults the eight arguments and decodes the result is planned as the embedded `std/process` standard module and is not available yet.

| Signature | Result and behavior |
| --- | --- |
| `proc.run(argv: List<String>, workdir: String, timeout-ms: Int, stdin: String, max-bytes: Int, merge-stderr: Bool, inherit-env: Bool, env: Map<String, String>) -> Result<Json, Error>` | Runs one explicit argv. `Ok` carries the six-key object below; launch problems are `Err`. |
| `proc.open-url(url: String) -> Result<Unit, Error>` | Opens an `http://`/`https://` URL through the platform handler. |
| `env.all() -> Map<String, String>` | A fresh snapshot of the process environment, sorted by key. Total. |

All eight `proc.run` arguments are explicit — the defaults (`workdir = "."`, `timeout-ms = 120_000`, and the rest) belong to the planned `std/process` wrapper. There is no shell string: pass `["bash", "-lc", command]` when a shell is wanted, and an empty `argv` or an empty `argv[0]` is an argument error.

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

`proc.open-url` accepts only `http://` and `https://` URLs (ASCII case-insensitive) with a non-empty host. Control characters anywhere, `file://`, `ftp://`, `javascript:`, `data:`, flag-like arguments such as `-flag`, bare paths, `http:foo`, and `http:///path` all fail `process-open-url` with reason `invalid-argument` — the message never echoes control characters. The URL then goes verbatim to the platform handler (`xdg-open` on Linux and the other Unixes, `open` on macOS, `rundll32 url.dll,FileProtocolHandler` on Windows); a missing, unstartable, or failing opener is reason `launch`, so the caller can print the URL for manual opening.

## Targets

The interpreter and the native target carry all three words through one shared runtime. Compiled WebAssembly (browser and WASI) and the browser engine fence `proc.run`, `proc.open-url`, and `env.all` with `not-available-in-build` — in the engine the two Result words fail catchably inside their own Results while `env.all`, a total word, is a hard diagnostic. See [compiling](compiling.html).
