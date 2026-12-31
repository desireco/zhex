---
title: Modules
description: Split programs across sibling files and embedded standard modules with use, qualified calls, and underscore-private words.
section: Language
order: 60
---

`use name` loads `name.zhex` beside the file that contains the directive. Each imported file resolves its own imports beside itself. A module contains `word`, `type`, and `const` declarations; top-level statements belong in the entry file. One file can serve both roles: put the run logic in a zero-argument `word main`, and `zhex run` / `zhex compile` invoke it as the entry point whenever the file's own top level has no statements — module `const` declarations are allowed alongside `word main()` without disabling automatic `main` entry, and an importing file still gets only the declarations.

`main.zhex` fragment:

```zhex
use math

print(math.gcd(48, 18))
```

The imported `math.zhex` can define `gcd` like this:

```zhex
word gcd(a: Int, b: Int) -> Int
    if b == 0
        a
    else
        gcd(b, a % b)
```

The complete two-file program lives in the repository. Its entry file imports the sibling `math.zhex`; run it from the repository root with:

```sh
zhex run examples/modules/main.zhex
```

## Say what a file may reach

One line at the top of a file limits what its code may reach outside the program:

```zhex
needs file, console

for path in file.list(".") try
    print(path)
```

The names are the services `file`, `net`, `proc`, `env`, `console`, `terminal`, `clock` and `random`; the [words page](words-and-flows.html#what-a-word-needs-from-outside) lists the words of each. `needs nothing` says that a file only works on the values it is given.

Somebody who reviews a change, or a program an agent wrote, reads one line. When a later change adds a network call, the check fails before anything runs:

```text
notes.zhex:7:5: store.load needs net (store.load → http.fetch → net.fetch), and this file says needs file, console
        store.load("today") try
        ^^^^^^^^^^
hint: take this out of the file, or write needs file, net, console at its top
```

- The line is optional. A file without it has no limit.
- It stands before the first word, type, constant and statement, with the `use` lines above or below it. A file has one, and the REPL takes none.
- It covers the words of the file, its constants, its default values and its top level. What a used module needs counts when this file calls it.
- A module's own line holds for that module, whoever uses it.
- A service that nothing in the file needs is a warning, like a name that nothing reads.
- `needs` is not reserved. Anywhere else it is a name like any other.

For a script that you did not write, set the limit from outside. Nothing runs when the script needs more:

```sh
zhex run --needs=file,console script.zhex
```

`--needs=nothing` allows no service, and `zhex check` takes the same flag.

The line keeps code honest and easy to review. It is no sandbox: a file that may need `proc` can start any program, and that program can do anything. Confine code that you do not trust.

## Subfolder modules and packages

`use` also accepts slash paths for modules organized into subfolders, optional `as <alias>` renames when two modules share a last segment, and optional `needs` limits for external packages:

```zhex
use ui/screen
use db/table as db-table
use md needs nothing
use weather needs net
```

- **Subfolder resolution**: `use ui/screen` checks `ui/screen.zhex` beside the importing file, then at the project's `zhex.mod` root (and `src/ui/screen.zhex` when a project uses `src/`), binding the last segment `screen` (or the `as` alias). Inside `ui/screen.zhex`, a sibling `use paint` resolves `ui/paint.zhex` first.
- **GitHub packages (`zhex.mod`, `zhex get`)**: initialize a manifest with `zhex mod init github.com/you/app`, and install pure-Zhex packages from GitHub (or local git repos) with `zhex get github.com/user/pkg[@v0.1.0] [as name]`. Versions use git tags or `v0.0.0-YYYYMMDD-<shortsha>` pseudo-versions; every package is verified to contain only pure Zhex and data files (no native binaries or foreign scripts), hashed with SHA-256 into `zhex.mod`, and cached in `$ZHEX_MOD_CACHE` (default `~/.zhex/mod/`). Run `zhex get` with no arguments to download and verify every pinned dependency.
- **Packages get `needs nothing` by default**: an external package (and anything it brings in) cannot reach `file`, `net`, `proc`, `env`, `console`, `terminal`, `clock`, or `random` until the importing file allows it explicitly (`use weather needs net`). If a newer package version starts needing another service, `zhex check` fails before anything runs and names the exact call chain. Allowing `proc` lets a package start external programs with your rights; `zhex get` and checker hints warn explicitly when a package needs `proc`.

## Standard library modules

`use std/<name>` imports an embedded pure-Zhex standard module and binds it under `<name>`, so `use std/math` makes `math.min`, `math.max`, and `math.clamp` available. The modules ship inside the binary: the interpreter, native and WebAssembly compilers, browser engine, REPL, `zhex test`, `zhex doctests`, `zhex doc`, `zhex fmt`, and `zhex lsp` all resolve them without copying files. A standard module name is one segment (`use std/http`; `use std/http/server` and `use std/http.extra` fail `expected-name`), and `use std` without a slash is still a sibling module named `std`.

```zhex
use std/math

print(math.clamp(12, 0, 10))
```

Resolution and precedence:

- Plain `use math` loads only the sibling `math.zhex`; it never falls back to the embedded standard library.
- Importing both `use std/math` and `use math` in one file — either order — fails `duplicate-name`, because both bind the name `math`. The REPL applies the same rule across entries; repeating the same import origin is a no-op.
- Standard modules follow the ordinary module rules: declarations only, transitive `use std/<name>` imports, private `_` names, cycles, and module errors pointing at `std/<name>.zhex`.
- A missing standard module fails `use-missing` with `standard module "std/..." is not a shipped standard module`; the hint suggests the closest shipped name, or lists the shipped modules when nothing is close. A standard module named after a reserved host namespace (`std/text`, `std/list`, and the rest of the reserved list) fails `use-reserved`.

The shipped seed `std/math` provides total integer helpers: `math.min(left: Int, right: Int) -> Int`, `math.max(left: Int, right: Int) -> Int`, and `math.clamp(value: Int, low: Int, high: Int) -> Int` (`max(low, min(value, high))`), documented with `##` comments and doctests. The second shipped module, `std/jsonrpc`, provides typed JSON-RPC 2.0 envelopes (`Id`, `RpcError`, `Request`, `Notification`, `Response`, `Message`), strict single-message parsing, compact single-line encoding, the five standard error-code constants, and id matching — no transport I/O; callers frame the strings themselves. It is carried by the interpreter, the native target, and the browser engine; compiled WebAssembly compiles `map.keys` and `list.contains`, so `jsonrpc.parse` compiles too. See the [JSON-RPC reference](jsonrpc.html) for the full contract. Its source lives in the repository at `internal/lang/std/math.zhex`. The `std/oauth` module signs a command-line program in with OAuth 2.0 and PKCE; see the [OAuth reference](oauth.html). The `std/http` module provides the fetch-shaped HTTP client and server model over the `net.*` seams: case-insensitive `Headers`, `Request`/`Response` records with lazy defaults, the `Body` choice (in-memory bodies re-readable, `Stream` consume-once with `max-bytes` enforced before append), `http.fetch`, `http.is-ok`, and the whole-body plus flushed-streaming server words. It is carried by the interpreter, the native target, and the browser engine (where the `net.*` words fence at the engine boundary); compiled WebAssembly supports pure Headers operations, while programs that reach `Body.Stream` fence at its unsupported `NetStream` resource. See the [HTTP reference](http.html) for the full contract.

`std/sse` reads and writes [Server-Sent Events](sse.html) over `std/http`: `sse.next` and `sse.parse` to read, `sse.format`, `sse.start`, `sse.write`, and `sse.write-comment` to serve.

`std/process` wraps the [host process seam](process.html) ergonomically: two records and two words.

```zhex
use std/process

let r = process.run(["git", "status", "--porcelain"]) try
print(r.exit-code)

let build = process.run(["bash", "-lc", "make"], process.ProcessOptions(
    workdir: "src",
    timeout-ms: 240_000,
    merge-stderr: true,
)) try
```

- `process.ProcessOptions` — every field defaulted: `workdir: String = "."`, `timeout-ms: Int = 120_000`, `stdin: String = ""`, `max-bytes: Int = 4_000_000`, `merge-stderr: Bool = false`, `inherit-env: Bool = true`, and `env: Map<String, String> = {}` (a fresh map per construction). Omitting the `options` argument of `process.run` constructs a fresh record each call.
- `process.ProcessResult` — `exit-code: Int`, `timed-out: Bool`, `stdout: String`, `stderr: String`, `truncated: Bool`, `duration-ms: Int`. A nonzero exit code is data, not an error; a timeout reports `timed-out: true` with `exit-code -1` and partial output.
- `process.run(argv: List<String>, options: ProcessOptions = ProcessOptions()) -> Result<ProcessResult, Error>` — invokes `proc.run` and decodes the result. Host errors (`process-run`, `cancelled`) pass through unchanged; a malformed seam result fails the module's application error code `process-result`.
- `process.open-url(url: String) -> Result<Unit, Error>` — wraps `proc.open-url` (http/https only; validation errors pass through).

Build child-environment filters in pure Zhex over `env.all()` and pass `inherit-env: false`. The module is carried by the interpreter and native target; compiled WebAssembly fences the `proc.*` calls with `not-available-in-build`, and the browser engine propagates the same catchable boundary errors.

`std/mcp` speaks the Model Context Protocol, revision `2026-07-28` — the [MCP reference](mcp.html) has the full contract: a client and a stateless server over stdio and Streamable HTTP, with tool failures as data and protocol failures as `mcp-*` errors.

`std/acp` speaks the Agent Client Protocol — the [ACP reference](acp.html) has the full contract: an ACP client that drives an agent subprocess over `proc.spawn`, and an ACP server that exposes a Zhex agent over the process's own stdio. The wire is strict single-message NDJSON — one JSON-RPC 2.0 message per LF-delimited line over `std/jsonrpc` — with independent client and agent id spaces.

```zhex
use std/acp

word _on-update(update: acp.SessionUpdate)
    print("update " + acp.update-kind(update))

word _on-permission(request: acp.PermissionRequest) -> acp.PermissionOutcome
    acp.PermissionOutcome.Selected("allow-once")

word _on-reverse(request: acp.ReverseRequest) -> acp.Reply
    acp.Reply.Ok(Json.Object({}))

let client = acp.spawn(["opencode", "acp"]) try
defer acp.close(client)
let info = acp.initialize(client, acp.client-capabilities(true, true)) try
let session-id = acp.new-session(client, "/work") try
let onupd = _on-update _
let permit = _on-permission _
let reject = _on-reverse _
let result = acp.prompt(client, session-id, acp.text-prompt("refactor the parser"),
    onupd, permit, reject) try
print(result.stop-reason)
```

- Client: `acp.spawn`, `acp.initialize`, `acp.new-session`, `acp.load-session`, `acp.prompt` (the bidirectional turn loop: streaming `session/update` notifications go to `on-update`, `session/request_permission` goes to `on-permission`, advertised `fs/*` and `terminal/*` reverse requests go to `on-reverse`, unadvertised ones are refused `-32601` before the hook), `acp.request` (any other method between turns, returning its `result`; owned methods are refused naming the word to use), `acp.cancel`, and `acp.close` — plain `Unit`, so `defer acp.close(client)` composes. A #337 Ctrl-C during a turn (or `acp.cancel` from a callback) writes `session/cancel` once and drains to the agent's stop reason, for at most 30 seconds. `acp.client-capabilities`, `acp.text-block`, and `acp.text-prompt` build the capability and prompt objects; `acp.reject-reverse` and `acp.ignore-update` are the fallback hooks.
- Server: `acp.serve(agent)` dispatches `initialize`, `session/new`, `session/load` (gated on the advertised `loadSession`), and `session/prompt`; handlers return `acp.Reply.Ok`/`Failure`, stream updates with `acp.emit-update`, ask approval with `acp.request-permission`, and read/write files with `acp.request-read-file`/`acp.request-write-file` (failing `acp-unadvertised` before any write when the client did not advertise). A completed turn whose cancel flag was set is rewritten to stop reason `"cancelled"`.
- Errors are application codes only (`acp-uninitialized`, `acp-invalid-state`, `acp-protocol-version`, `acp-protocol-error`, `acp-agent-exit`, `acp-error`, `acp-unadvertised`); the ACP wire constants `auth-required` (−32000), `resource-not-found` (−32002), and `request-cancelled` (−32800) sit beside JSON-RPC's five.

The server is single-threaded, so a `session/cancel` is observed at the next blocking read. The interpreter and the native target carry the module end to end; the browser engine carries the server and fences the client at the `proc.*` boundary; compiled WebAssembly compiles the pure helpers, and client words fence at the `proc.*` seam while server words stop at `console.err`.

The language server hovers and completes standard modules like siblings: `math.` completes public members (never `_`-private ones), `use std/` completes shipped module names, and go-to-definition materializes the embedded `std/<name>.zhex` source into a cache directory (falling back to a temp directory) and returns a `file://` URI so editors can open it directly.

## Call imported words

Use the module name to call an imported word: `math.gcd(a, b)`. A qualified word can also be a flow step; the current flow value is its first argument and call syntax can supply additional ones. Inside its own file, a module's words call each other by their bare names. Imported words do not see the importing file's words.

A module's own imports stay private to that module. To use one of those words directly, import that module by name in the entry file too. Separate modules can define words with the same name without colliding.

Imported record and choice types are qualified with their module name, just like words. For example, after `use model`, annotate a value as `model.Customer` and construct it with `model.Customer("Ada", 36)`; a generic choice can be annotated as `model.Maybe<Int>`, constructed as `model.Maybe.Some(7)`, and matched with `case model.Maybe.Some(value)`. The module's words use the local type name in their own signatures. Types beginning with `_` are module-private. Public word signatures, public constants, record fields, and choice payloads cannot expose a private type, including through `List`, `Array`, `Map`, or `Result`.

## Share module constants

A module may declare top-level `const` values alongside words and types; because `const` is a declaration rather than a top-level statement, it never triggers `module-body`. Public constants are read from importing files as `mod.name`, and record constants support field chains such as `mod.name.field`. Inside its own file, a module's words read its constants by their bare names.

A `##` comment block directly above a `const` declaration documents it, just like a `word` doc comment. Constants share the module namespace with words and types, and are allowed alongside `word main()` (without disabling automatic `main` entry) and in `*.test.zhex` files alongside `word test-*()`. See [values and operators](values.html#module-constants) for allowed types and compile-time expression rules.

## Keep a word private

A word, type, or constant whose name begins with `_` is private to its module. It can be used by other declarations in that same file, but not from the importer. The checker reports an attempt to reach it from outside as a `private-use` error.

`math.zhex` fragment:

```zhex
word gcd(a: Int, b: Int) -> Int
    if b == 0
        a
    else
        gcd(b, a % b)

word _normalize(n: Int) -> Int
    if n < 0
        0 - n
    else
        n
```

The leading underscore is the visibility rule; there is no separate export declaration.

## Declare words under one name

A file — the entry file or a module — declares each word under one name; the dot belongs to the call. A word declared as `word math.triple(n: Int) -> Int` is rejected:

```text
main.zhex:3:6: word name "math.triple" cannot contain dots
    word math.triple(n: Int) -> Int
         ^
hint: a dot qualifies a word or constant of a used module; declare the word under one name, and other files call it qualified
learn: https://desireco.github.io/zhex/errors.html#expected-name
```

Otherwise the entry file would mint a name inside the module's namespace that the module never declared — including a private-looking one such as `math._helper`, callable from outside although the module's real `_helper` is private. A word spelled exactly like a public word or constant of a used module keeps the collision's diagnostic, `duplicate-word`. Constants follow the same rule: `const a.b = 1` cannot contain dots.

The REPL is the one exception. It accepts a word declared under a qualified name, because a session replaces an adopted word under the name it was adopted by: `word math.halve` entered before or after `use math` replaces the other and prints `redefined math.halve`.

## Resolution and errors

`use` is allowed only at file top level. Repeating the same import is a no-op. A missing sibling file reports the searched path; a missing standard module fails `use-missing` with the shipped-module hint, and importing both `use std/<name>` and `use <name>` fails `duplicate-name`. Import cycles are errors, and the module names `text`, `int`, `buffer`, `bytes`, `encoding`, `hash`, `random`, `net`, `file`, `console`, `error`, `list`, `array`, `map`, `set`, `json`, `xml`, `date`, `time`, `duration`, `instant`, `timezone`, `zoned`, `env`, `check`, `terminal`, and `proc` are reserved for built-in operations (`process` stays an ordinary name; the shipped `std/process` standard module binds under it). The built-in `Option` type and its constructors are reserved names, but `Option` is not a reserved module name. Likewise `value` is not a reserved module name: `value.show` is a built-in word (see [Console](console.html#show-any-value)), but a module named `value` and a variable named `value` stay ordinary beside it, as `list` does as a variable name. An imported file with top-level statements is rejected (`module-body`); only `use`, `word`, `type`, and `const` declarations belong in a module.

All imported modules and the entry file are checked before execution. Module errors point to the module's own source. The two-file [modules example](../examples/modules/main.html) shows a complete program, and the two-file [Markdown report example](../examples/modules/md-report/main.html) shows a larger one: the pure-Zhex `md` sibling module renders fragments the entry file composes into a report, and the [HTML page example](../examples/modules/html-page/main.html) extends the pattern: it composes the `html` module, whose text values escape by default (`&`, `<`, `>`, `'`, `"`), whose `html.raw` is the documented bypass of every escaping property, and whose `html.link` allows only relative, `http`, `https`, and `mailto` targets. The [module tests example](../examples/modules/math.test.html) checks a module's words from a `*.test.zhex` file: the one-word `test` sibling module ships `test.check(condition, label)`, and `zhex test` runs `word test-*()` words isolated in-process (falling back to running top-level-only `*.test.zhex` files as their own process).

In the REPL, `use math` resolves `math.zhex` from the working directory and `use std/math` resolves the embedded standard module; both adopt its qualified words and public constants for the session, and top-level `const` declarations entered in the REPL also persist across entries. See [REPL](repl.html).
