---
title: Diagnostics and tracing
description: Read checker and runtime diagnostics, request JSON reports, and trace interpreter steps.
section: Tools
order: 120
---

The checker validates names, types, and word connections across the whole program before execution. A static error means no prompt is written and no input is consumed. Runtime errors happen during execution and may follow earlier output.

## Read a diagnostic

Text diagnostics start with `file:line:column: message`. The source line follows, with a caret under the failing expression. When the checker knows a concrete fix, it adds a `hint:` line. Diagnostics for built-in catalog codes end with a `learn:` line pointing at that code's section on the [errors page](../errors.html).

```text
bad.zhex:1:1: print does not support type Result<String, Error>
    print(read-line("Name: "))
          ^^^^^^^^^^^^^^^^^^^
hint: this value is a Result; add postfix try to unwrap it, as in text.to-int("N: ") try
learn: https://desireco.github.io/zhex/errors.html#print-type
```

Type errors may say where a value came from. This can point to the operation that produced an unexpected result. Hints describe a specific action only when the checker knows a fix.

The [error catalog](../errors.html) lists stable built-in diagnostic codes and their meanings. Codes supplied by `error.new` and `error.wrap` are application data and do not each have a catalog entry. On a language error, `zhex run file.zhex --report=json` emits a JSON object with `code`, `severity`, `file`, `line`, `column`, `message`, and `hint`. Checker diagnostics with an expression span can also include `span_start_column` and `span_end_column`; runtime diagnostics do not include these fields. Built-in catalog codes also carry `url`, that code's errors-page address. A failure inside a standard module also carries `caller_file`, `caller_line`, and `caller_column`, described [below](#errors-from-standard-modules). A successful run emits no report unless it has warnings; those print as lines with `"severity": "warning"` before it runs.

A file the command itself cannot read is reported the same way. `zhex run missing.zhex --report=json` prints one line and exits 1:

```text
{"code":"source-unreadable","severity":"error","file":"missing.zhex","line":0,"column":0,"message":"open missing.zhex: no such file or directory","hint":"check the path and the working directory","url":"https://desireco.github.io/zhex/errors.html#source-unreadable"}
```

Line and column are `0`: nothing was checked. `zhex doctests`, `zhex test`, and `zhex bench` report a program, test, doctest, or input file they cannot read under the same code, and a `--profile=pprof=<path>` output file that cannot be created reports `output-unwritable`. Without `--report=json` these print the operating system's line alone, as before.

The same catalog ships inside the binary: `zhex errors` lists every code with its one-line meaning, `zhex errors <code>` prints the full entry with its learn URL (an unknown code suggests the closest and exits nonzero), and `zhex errors --json` emits the whole catalog as `[{code, text, url}]`. The generated repair workflow is also available as an installable [agent skill](agent-skills.html).

## Names nothing read: warnings

A name nothing reads warns instead of passing in silence — it is often a mistake: a name that was meant and another one used, or something a change left behind.

```text
app.zhex:3:9: warning: count is never read
    let count = list.length(names)
        ^^^^^
hint: remove it, or begin its name with _ to keep it
```

Reported are a `let` or `var`, a parameter, a name in a pattern, a loop or `catch name` binding, a private word, type, or constant, and a module in a `use` whose words, constants, and types no line of its own file reads. A `var` that is written and never read counts as not read, and a word that only its own body calls — alone or with words it only calls with — counts as not used. A doctest that names a word counts as reading it. In `let (cols, rows) = size`, where every field has to stand, write `rows: _rows` for one you do not need.

Not reported: a name that begins with `_` — that is the way to keep one you meant to leave — except at the top of a file, where `_` makes a word, type, or constant private and its use counts; public words, types, and constants, since another file may use them; `test-*` words; and `main`. An imported module's names are reported when the module is checked itself, not when another file uses it, and a standard module is never reported.

A warning is not an error: the program runs, and the exit status does not change. Where it shows:

| Where | How |
| --- | --- |
| `zhex check <path>...` | The command that checks without running: errors as `zhex run` prints them, warnings in the same form with `warning:` before the message, one JSON line per diagnostic under `--report=json`. `-r` includes a folder's subfolders, `--strict` gives status 1 for a warning too. Status is 0 with no error (warnings or not), 1 with an error, 2 for wrong usage. |
| `zhex run --report=json` | One JSON line per warning with `"severity": "warning"`, before the run. A plain `zhex run` stays quiet, so that a script does not write to stderr what its user cannot change. |
| `zhex test` | After the tests and before the summary, without changing the status. |
| The language server | Published diagnostics with severity 2 and the `unnecessary` tag. |

## Common mistakes the checker hints

Each of these has a `hint:` line that names the fix. The first line of each message stays stable for scripts and agents.

| First line | Fix |
| --- | --- |
| `unknown name "a-b"` | A hyphenated name is one name. Write `a - b` with spaces to subtract. |
| `expected =, found "["` after `List`, `Array`, `Map`, `Option`, or `Result` | Types take angle brackets: `List<Int>`. |
| `... does not support type Result<...>` | Handle the Result with postfix `try` or `catch`. |
| `print does not support type Buffer` | Convert first: `buffer.to-text(buffer) try`. To look at any other value, `print(value.show(x))` — `print` itself stays strict. |
| `branch result types must match: X and Y` | Give both arms one type, or put the block on an ordinary line to drop the values. |
| `this value is not used` | Write `return …` in a word that answers that type, bind it with `let`, or remove the line; calls stay allowed for their effects. |

Unknown names that look like a visible name or word also get a did-you-mean suggestion.
A name that people know from another language gets the Zhex word: `map.has` points to `map.contains(map: values, key: key)`, and `int.max` to `math.max(left, right)` with its `use std/math`. A close name in your own program comes first.

## Values in failures and `value.show`

A failed `check.equal` or `check.not-equal` shows both values in the form [`value.show`](console.html#show-any-value) gives them — quoted texts, named record fields, choices with their type, maps in insertion order — because both are one implementation. A diagnostic cuts its summaries off at 160 characters with `...`; `value.show` cuts nothing off by length, and ends nesting deeper than eight levels in `…` where the diagnostic form runs out of budget. The kinds with no written form are named in both (`<File>`, `<word>`, `<Buffer, 12 bytes>`), never with a path or handle. To see a value while writing a program, `print(value.show(x))` gives the same form in full.

## Errors from standard modules

An error raised inside a standard module is positioned in the module's own file, such as `std/process.zhex`. The report then also shows the line of your code that called it:

```zhex
use std/process

word open-page(url: String) -> Unit
    process.open-url(url) try

open-page("file:///etc/hosts") try
```

```text
std/process.zhex:52:5: proc.open-url requires an http:// or https:// URL
        proc.open-url(url) try
        ^
called from links.zhex:4:5
        process.open-url(url) try
        ^
learn: https://desireco.github.io/zhex/errors.html#process-open-url
```

The `called from` line is the nearest call that is not in a standard module. Your own modules count as your files, and when modules call each other you still see your line. It is the same however the failure comes back: a runtime diagnostic, a `Result` you handle much later, a function value, or a `defer`. An Error you catch and store keeps it, and so does one built from it with `error.wrap`. With `--report=json` the same three facts are `caller_file`, `caller_line`, and `caller_column`.

Only the report changes. `error.file`, `error.line`, and `error.column` still give the position inside the module, and traces are the same. Programs run by `zhex run`, native binaries, and the playground agree. A compiled WebAssembly program reads the same `error.file`, `error.line`, and `error.column`, but its report of an unhandled failure carries no position.

## Trace a run

Use `--trace` to see interpreter steps as JSON Lines on standard error:

```sh
zhex run examples/composition.zhex --trace
```

The event vocabulary is:

| Event | Data |
| --- | --- |
| `word-call` | Word or built-in name, source file and line, rendered arguments, and monotonic `t` (µs since run start). |
| `binding` | Name, rendered value, source file and line, and `t`. A result binding renders as `ok("value")` or `err("message")`. Dropped under `--trace=words`. |
| `flow-step` | Word name, the value passed to it, source file and line, and `t`. |
| `word-return` | Word or built-in name, returned value, source file and line, and `t`. |

Values use the checked type for rendering: integers as digits, booleans as `true` or `false`, strings verbatim, Unit as an empty string, buffers as `buffer(n bytes)` (the byte-backed accumulator's length, which never needs a UTF-8 decode), files as `file("path")`, net responses as `net-response(<status>)` (the cached status only — never the URL, headers, or body), and net streams as `net-stream(open)` or `net-stream(closed)`. Module word names are qualified. REPL traces use `"file":"repl"`.

Tracing can be combined with `--report=json`: step events go to standard error before the final report. A trace write failure does not fail a run. Without `--trace`, normal program output is unchanged.

For larger runs, use `--trace=words` (drops `binding` events) or `--trace=count` (prints one aggregated `event, n, word` summary at exit, or JSON under `--report=json`). For per-word timing, allocations, `pprof`, heartbeats, benchmarking, and static cost notes, see [profiling and benchmarking](performance.html).

## Inspect a returned error

An error bound by `catch` is an `Error` value for inspection. The built-in accessors are:

| Operation | Result |
| --- | --- |
| `error.code(Error)` | Stable error code as a `String`. |
| `error.message(Error)` | Human-readable message as a `String`. |
| `error.operation(Error)` | Operation that first produced the error. |
| `error.file(Error)` | Origin source filename. |
| `error.line(Error)` / `error.column(Error)` | Origin line and column as `Int`s. |
| `error.detail(Error, key)` | Documented detail value as a `String`, or `""` if absent. |
| `error.cause(Error)` | An `Option<Error>`: `Option.Some` with the wrapped cause, or `Option.None`. |

For example, a handler can branch on the stable code rather than message wording:

```zhex
let value = text.to-int("bad") catch problem
    print(error.code(problem))
    print(error.operation(problem))
    0
print(value)
```

Use `error.detail` for structured fields such as a failed file path and normalized reason (`path`, `reason`), a bad buffer line index (`index`, `line-count`), a bad byte index (`index`, `length`), an array coordinate (`axis`, `index`, `extent`), a wrong array rank (`rank`, `expected_rank`), a bad shape (`axis`, `extent`), an element limit (`limit`), or an out-of-range argument (`index`, `argument-count`). File open reasons are `not-found`, `permission-denied`, or `other`; read reasons are `invalid-utf8`, `closed`, `read-failed`, or `end-of-file`. Missing detail keys return the empty string. `error.new(code, message, details = {})` creates a cause-less application error at that call site, with [your own details](results.html#details). `error.wrap(code, message, cause, details = {})` converts an existing error to the common `Error` family while preserving its origin and cause. `error.cause(problem)` answers an `Option<Error>`: match `Option.Some(cause)` and `Option.None`.

`Error` is the common built-in error type — the one error family — not a user-defined record. `cancelled` is a cataloged runtime error in that family: a SIGINT or SIGTERM interrupted a blocking host word (`error.operation` names the word, `read-line` or `duration.sleep`, and the message names it too as `read-line was cancelled` or `duration.sleep was cancelled`). Handle it with `catch`; an unhandled cancellation prints its diagnostic and exits `1`. See [console input](console.html#interrupt-a-blocked-read) for the multi-turn and force-exit rules.

## Handled and unhandled failures

A buffer that accumulated bytes which are not valid UTF-8 fails the text words with `buffer-utf8` — inside the `Result` for `buffer.to-text` and for a `try` or `catch` on `buffer.line` or `buffer.set-line`, and as a runtime diagnostic for the plain `buffer.line`, `buffer.set-line`, and `buffer.line-count` — while `buffer.to-bytes` and `buffer.to-text-lossy` still succeed (see [buffers](buffers.html)); growing a buffer past 64 MiB fails `bytes-limit` without changing it.

A failure that escapes the program prints its diagnostic and exits nonzero. A failure the program handled in a `catch` body is the application's to log — `console.err` writes one line to standard error without ending the run, and `error.wrap(code, message, problem)` builds a fresh error that preserves the cause when a handled failure needs re-raising with context.
