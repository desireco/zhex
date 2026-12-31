# Zhex

[![Documentation and GitHub Pages](https://github.com/desireco/zhex/actions/workflows/pages.yml/badge.svg)](https://github.com/desireco/zhex/actions/workflows/pages.yml) [![Platform smoke](https://github.com/desireco/zhex/actions/workflows/platforms.yml/badge.svg)](https://github.com/desireco/zhex/actions/workflows/platforms.yml) [![Editor syntax support](https://github.com/desireco/zhex/actions/workflows/editors.yml/badge.svg)](https://github.com/desireco/zhex/actions/workflows/editors.yml) [![Main health](https://github.com/desireco/zhex/actions/workflows/main-health.yml/badge.svg)](https://github.com/desireco/zhex/actions/workflows/main-health.yml)

**Small words. Big ideas.**

Zhex is an experimental **Forth-inspired language for builders**: you build the vocabulary you program with, and compose small operations into larger programs. It keeps the idea of passing values through a sequence of words, while adding named inputs, local values, familiar expressions, and clear control flow.

The first interpreter is written in Go. It runs real `.zhex` files with console input and output. The language is still taking shape; syntax and APIs may change. No version numbers exist yet — versioning starts with the standard library's 0.1 release ([versioning policy](docs/versioning.md)).

[Website and examples](https://desireco.github.io/zhex/) · [Manifesto](docs/manifesto.md) · [Getting started](docs/getting-started.md) · [Language reference](docs/initial-language.md) · [Roadmap](ROADMAP.md) · [Project board](https://github.com/users/desireco/projects/8)

## What it looks like

```text
word square(n: Int) -> Int
    let result = n * n
    result

let line = read-line("Number: ") try
let number = text.to-int(line) try

flow number
    square
    print
```

Enter `7` and it prints `49`. A word is a function. A `flow` passes each result to the next word. The checker infers local types and verifies that the operations fit together before the program runs.

## Try it

Install Git and Go 1.26 or newer — [getting started](docs/getting-started.md) lists the per-OS install commands — then clone the repository and build the interpreter once.

Linux and macOS:

```sh
git clone https://github.com/desireco/zhex.git
cd zhex
go build -o bin/zhex ./cmd/zhex
export PATH="$PWD/bin:$PATH"
```

Windows (PowerShell):

```powershell
git clone https://github.com/desireco/zhex.git
cd zhex
go build -o bin\zhex.exe .\cmd\zhex
$env:Path = "$PWD\bin;$env:Path"
```

The `PATH` change applies to the current terminal only. To make the command permanent, run `just install` — it builds the interpreter and copies it to `~/.local/bin` (created if missing; pass another folder as an argument), which must be on your `PATH`; [getting started](docs/getting-started.md) covers the details, including Windows and common problems.

Run the greeting program; it asks for your name and prints a greeting:

```sh
zhex run examples/hello.zhex
```

The first build downloads the few small Go modules the interpreter uses; later builds work offline.

For more examples:

```sh
zhex run examples/fizzbuzz.zhex
zhex run examples/fibonacci.zhex
zhex run examples/factorial.zhex
zhex run examples/palindrome.zhex
zhex run examples/gcd.zhex
zhex run examples/times-table.zhex
zhex run examples/life.zhex
zhex run examples/edit-distance.zhex
zhex run examples/text-stats.zhex examples/text-stats-sample.txt
zhex run examples/file-work.zhex .
zhex run examples/env-config.zhex .
```

[Start with the short guide](docs/getting-started.md) for input, output, and the main language constructs.

[Editor support](docs/editors.md) provides syntax highlighting for Vim/Neovim, VS Code, and Zed.

## Compile to WebAssembly or native Go

`zhex compile file.zhex [-o out] [--target=native|browser|wasi]` turns a program into a native binary or a standalone WebAssembly module. The whole program is checked first, exactly as `zhex run` checks it — a program that fails the checker produces no artifact.

Without a target the program is native: a self-contained folder — readable `main.go`, `go.mod`, and the `zhexrt` runtime sources — built with the Go toolchain, keeping the interpreter's full 128-bit integers:

```sh
zhex compile examples/collatz.zhex
printf '27\n' | examples/collatz/collatz
```

`--target=browser` builds a module for a web page or JavaScript host; `--target=wasi` builds one that runs under a WebAssembly runner such as wasmtime:

```sh
zhex compile examples/collatz.zhex --target=wasi
wasmtime run --dir .::/ examples/collatz.wasm
```

The WebAssembly targets need the free [wasm-tools](https://github.com/bytecodealliance/wasm-tools) assembler — `cargo install wasm-tools`, `pacman -S wasm-tools`, or `brew install wasm-tools` — and running the module in a browser needs nothing else. Compiled modules cost roughly 38–40 KB gzipped regardless of program size.

The [compiling guide](https://desireco.github.io/zhex/docs/compiling.html) covers targets, diagnostics, and which constructs compile today; [docs/wasm-plan.md](docs/wasm-plan.md) records the WebAssembly compiler's design.

## Learn through examples

The [examples page](https://desireco.github.io/zhex/examples.html) lists every program in five sections — language, collections and data, files and environment, modules and documents, and algorithms — and gives each program its own page with its complete source and output. It also links the [demos](https://desireco.github.io/zhex/demos.html), three Game of Life runs replayed in the browser. The tables below list the same programs by source file.

### Language, data, files, and module programs

| Example | What it demonstrates |
| --- | --- |
| [Greeting](examples/hello.zhex) | Read a line, build a string, and print it. |
| [Composition](examples/composition.zhex) | Typed words, inferred locals, and flows that print `32` three times — two blocks, one whose last step line pipes steps with `|>`, and the one-line `|>` form. |
| [With blocks](examples/with-blocks.zhex) | Fix one seed value and apply many operations to it — every step receives the seed. |
| [Calls](examples/calls.zhex) | Define a word and call it with either parentheses or the simple comma-separated form. |
| [Word defaults](examples/word-defaults.zhex) | Infer a parameter type from its default, evaluate defaults lazily, and create fresh mutable defaults per call. |
| [Partial calls](examples/partials.zhex) | Use explicit holes with words and built-ins, capture values, and handle a fallible partial when it is invoked. |
| [Records](examples/records.zhex) | A nominal named type, positional constructor, and immutable fields, plus an inline named record with field reads, destructuring, and equality. |
| [Choices](examples/choices.zhex) | Declare concrete and one-parameter alternatives and handle them with a match. |
| [Lists and arrays](examples/collections.zhex) | Shared storage, checked reads, concise indexed writes, `collect` list construction (expression, `...` splice, conditional, and collection-`for` entries, plus an annotated empty block), comprehensions (`[expr for x in xs if p]` with multiple clauses and a `...` splice element), dual-binding iteration, filtering and the list-management words (`list.concat`, `list.append-all`, `list.reverse`, `list.remove-at`, `list.unique`, `list.try-map`, `list.map-indexed`, `list.zip-with`, `list.sort-with`), row-major arrays, and overlap-preserving resize. |
| [Maps](examples/maps.zhex) | Inferred key/value types, `Option` lookup, insertion order, updates, and map operations in flows. |
| [Dates and time zones](examples/temporal.zhex) | Compare a calendar day and 24 elapsed hours across a daylight-saving transition. |
| [JSON configuration](examples/json-config.zhex) | Decode a typed record with defaults for missing fields, then encode it as compact JSON. |
| [JSON trees](examples/json-tree.zhex) | Parse a heterogeneous payload into a `Json` tree, walk it with a recursive word, and encode it back byte-for-byte. |
| [XML configuration](examples/xml-config.zhex) | Decode an embedded XML document with attribute fields, a list of endpoint records, and an optional owner. |
| [Text stats](examples/text-stats.zhex) | Program arguments, whole-file counts, and streamed uppercased lines. |
| [Line filter](examples/line-filter.zhex) | Split embedded records, select by literal prefix and suffix, and join a report. |
| [Score report](examples/score-report.zhex) | Trim and score embedded records with `list.map`, `list.filter`, `list.fold`, `list.find`, `list.any`, and `list.all`. |
| [Sorting](examples/sorting.zhex) | Rank records with `list.sort-by` and a named key word, and sort plain text with `list.sort`. |
| [File write](examples/file-write.zhex) | Attempt a checked report write and handle the failed `Result` with `catch`. |
| [Lexical paths](examples/paths.zhex) | Compose and decompose paths with `file.join`, `base`, `extension`, and `directory-of`. |
| [File work folder](examples/file-work.zhex) | Create a work folder, write reports into it, inspect them, and remove the whole tree. |
| [Env configuration](examples/env-config.zhex) | Write a `.env` fixture, load it with `env.load`, and read each setting back as an `Option` match. |
| [Error recovery](examples/recovery.zhex) | Catch invalid numeric text, show a short explanation, and continue with a fallback value. |
| [Web address from a title](examples/slug.zhex) | Join small words into one with a one-line `\|>` flow, over every line of input. |
| [Exit status](examples/exit-status.zhex) | Validate a requested status and end deliberately with `console.exit`. |
| [Filter tool](examples/filter.zhex) | The first end-to-end application: `zhex run examples/filter.zhex <pattern> <file>` prints the lines containing a literal, case-sensitive pattern; wrong arguments fail with a usage line and a missing file reports its natural `Error`. Not a registered website example — it needs arguments to run. |
| [Todo app](examples/todo/todo.zhex) | Multi-file CLI app (`commands`, `days`, `tasks`, and `todo.test.zhex`) using `fail`, records, and file persistence. |
| [Math modules](examples/modules/main.zhex) | A two-file program: `use math` imports a sibling library and keeps one helper underscore-private. |
| [HTML page](examples/modules/html-page/main.zhex) | A two-file program over the `html` composition module: text escapes by default, markup nests through `element` with one deliberate `html.raw`, and a `javascript:` link target is rejected. |
| [Markdown report](examples/modules/md-report/main.zhex) | A two-file program: `use md` renders records and lists into a Markdown report through a pure-Zhex module. |
| [Markdown module tests](examples/modules/md-report/md.test.zhex) | Parse Markdown into the flat block list, edit sections and blocks, and pin the round-trip and HTML export laws through `md.parse`, the section and block words, `md.render`, and `md.to-html`. |
| [Module tests](examples/modules/math.test.zhex) | A three-file program: the sibling `test` module's `check(condition, label)` fails the run with its label when a condition is false — the `*.test.zhex` shape the `zhex test` runner discovers. |
| [EPUB book](examples/modules/epub-book/main.zhex) | A three-file program: the `epub` module assembles a two-chapter EPUB 3 archive as `Bytes` — mimetype first — over the pure-Zhex `zip` writer, in memory for deterministic output. |
| [EPUB module tests](examples/modules/epub-book/epub.test.zhex) | Pin the `bytes.from-utf8` vectors, the container/OPF/nav XML parts, mimetype-first ordering, and the whole-book bytes. |
| [ZIP module tests](examples/modules/epub-book/zip.test.zhex) | Pin the known CRC32 vectors over `Bytes`, a byte-pinned single-entry archive, and the empty edges of the stored-ZIP writer. |
| [PDF document](examples/modules/pdf-doc/main.zhex) | A two-file program: the `pdf` module hand-emits a three-chapter book with wrapped paragraphs, 24pt chapter titles, and page breaks, writes it, prints its structural facts, and removes it. |
| [PDF module tests](examples/modules/pdf-doc/pdf.test.zhex) | Pin the PDF objects, xref offsets, WinAnsi-escaped text, and whole-document bytes. |
| [Text diff](examples/modules/text-diff/main.zhex) | A two-file program: the `diff` module computes the Myers line diff between two texts, prints it review-style, and applies it back — `apply(diff(a, b) try, a) == b`. |
| [Diff module tests](examples/modules/text-diff/diff.test.zhex) | Pin the diff and patch law over kept, deleted, and inserted lines and the CRLF normalization rule. |
| [Writer showcase](examples/modules/writer/main.zhex) | The whole text model in one program: load a draft through the md module, outline it, run sentence and word passes, edit by section and block, and publish markdown and an `md.to-html` fragment. |
| [Writer module tests](examples/modules/writer/writer.test.zhex) | Pin the showcase's outline, passes, edits, and published forms. |
| [Site generator](examples/modules/site-gen/main.zhex) | Multi-file static site generator combining `md`, `html`, and `site` modules (with `site.test.zhex`). |

### Algorithms

| Example | What it demonstrates |
| --- | --- |
| [FizzBuzz](examples/fizzbuzz.zhex) | Decisions, remainders, and a bounded loop. |
| [Fibonacci](examples/fibonacci.zhex) | Explicitly mutable locals and iterative calculation. |
| [Factorial](examples/factorial.zhex) | Accumulation and integer boundaries. |
| [Palindrome](examples/palindrome.zhex) | Text input, comparison, and Unicode code-point reversal. |
| [GCD](examples/gcd.zhex) | Euclid's algorithm by recursion, seeded into a flow. |
| [Times table](examples/times-table.zhex) | A bounded loop building strings from integers. |
| [Game of Life](examples/life.zhex) | Carry a finite grid through generations in a flow; out-of-board neighbors are dead. |
| [Edit distance](examples/edit-distance.zhex) | Use a two-dimensional dynamic-programming table to compare strings by Unicode code point. |
| [Collatz steps](examples/collatz.zhex) | Count each number's steps to reach 1 with a `while` loop that ends by its condition. |

The [example guide](docs/syntax-examples.md) records expected output and edge cases. The [language contract](docs/initial-language.md) defines the current rules.

## What works today

`read-line(prompt)` asks for one line; `for line in console.lines()` processes every line of standard input.

- **Core language:** typed word definitions, named arguments and defaults, inferred or annotated locals, immutable `let` and mutable `var` bindings (`+=`/`-=`), nominal records, structural inline named records with field reads and `let` destructuring, one-parameter choices with exhaustive matching (including multi-pattern `case` and nested patterns), shared mutable lists with `collect` blocks and comprehensions, arrays, maps, sets, 128-bit integers, booleans, strings (including `"""` / `""">` blocks and `$"{...}"` interpolation), immutable `Bytes`, `if`/`elif`/`else` (block and `if … then … else`), bounded `for` (with stepped `range`), `while` with `break`/`continue`, `return`, `pass`, `fail`, `defer` cleanup, and checked `flow`/`|>`/`with` pipelines.
- **Built-in host library:** console reads/writes and program arguments (`console.options`/`console.usage`), printing, integer formatting, 29 text words, ten `bytes.*` words, `encoding.*`, `hash.*`, and `random.*` over `Bytes` (base64/base64url, hex, URL and form percent-encoding, SHA-256 and HMAC-SHA256, OS-secure random bytes/ints, UUID v4), byte-backed `buffer.*` accumulators, the HTTP client seam (`net.fetch` with `NetResponse`/`NetStream`, status-as-data, system-root TLS, streaming `net.read-line`/`net.read-chunk`), the HTTP server seam (`net.listen`/`net.accept`, whole-`Bytes` `net.respond`, flushed streaming), streamed file reads and permissions/locks, typed JSON decoding/encoding with `json.text`-style field words and keyword-named record fields, `xml.decode`, `terminal.*`, `proc.run`/`proc.spawn`, and temporal values (dates, durations, instants, named zones, and interruptible `duration.sleep`).
- **Modules and packages:** sibling files (`use math`), subfolder paths (`use ui/screen`), aliases (`as alias`), capability limits (`needs file, console`), underscore-private declarations, and pure-Zhex GitHub/git packages managed via `zhex mod init`, `zhex get`, and `zhex.mod` (defaulting to `needs nothing`).
- **Embedded standard modules (`use std/<name>`):**
  - `std/math` — `math.min`, `math.max`, and `math.clamp`.
  - `std/jsonrpc` (#353) — typed JSON-RPC 2.0 envelopes with strict single-message parsing and compact single-line encoding; carried by the interpreter, native target, browser engine, and compiled WebAssembly (including `jsonrpc.parse` over `map.keys` and `list.contains`).
  - `std/http` (#343) — fetch-shaped HTTP client and server model (`http.fetch`, case-insensitive `Headers`, defaulted `Request`/`Response`, `Body` choice, whole-body and streamed server responses over `net.*`); carried by the interpreter, native target, and browser engine.
  - `std/sse` (#344) — WHATWG Server-Sent Events over `std/http` (`sse.next`, `sse.parse`, `sse.format`, `sse.start`, `sse.write`, `sse.write-comment`).
  - `std/oauth` (#339) — OAuth 2.0 Authorization Code sign-in with PKCE, token refresh, and JWT claim checks (no signature verification) over `std/http` and `std/process`, on the interpreter and native target.
  - `std/process` (#345) — ergonomic process API (`process.run`, `process.open-url`, `ProcessOptions`/`ProcessResult`).
  - `std/acp` (#355) — Agent Client Protocol client and server over `proc.spawn` and `std/jsonrpc` (`acp.spawn`/`initialize`/`prompt`, `acp.serve`; interpreter and native end to end, browser engine server only, WebAssembly compiles pure helpers).
  - `std/mcp` (#354) — Model Context Protocol `2026-07-28` client and server over stdio and Streamable HTTP (`mcp.connect-stdio`/`connect-http`/`call-tool`, `mcp.serve-stdio`/`serve-http`).
- **CLI subcommands:**
  - `zhex run <file.zhex|->` — check and run a program (`--report=json`, `--trace`, `--profile`, `--heartbeat`, `--cost`, `--needs`).
  - `zhex check <path>...` — check without running (`-r`, `--strict`, `--report=json`, `--needs`).
  - `zhex compile <file.zhex>` — compile to native Go (default), `--target=browser`, or `--target=wasi`.
  - `zhex test [path]` / `zhex doctests <file.zhex>` — run `*.test.zhex` suites and `## >` doctests (`-k`, `--gaps`, `-w`, `-r`, `--trace`).
  - `zhex fmt [-w] [--check] [path...]` — canonical source formatter.
  - `zhex doc <file.zhex|std/<name>>` — render Markdown/JSON API docs with capability info.
  - `zhex errors [code] [--json]` — inspect the diagnostic code catalog.
  - `zhex bench <file.zhex>` — scaling benchmark runner (`--stdin`, `-n`, `--report=json`).
  - `zhex repl [--trace]` — interactive session keeping words, values, types, and modules.
  - `zhex lsp` — Language Server Protocol server over stdio.
  - `zhex mod init <module-path>` / `zhex get [<source>[@<version>] [as <name>]]` — manage `zhex.mod` pure-Zhex packages.
  - `zhex laws` — experimental Lean 4 proof checker for pure Zhex words.

The whole file is checked before execution, including unused word bodies. Static errors do not prompt or consume input. Runtime errors report a source location; integer overflow, division by zero, invalid input, and end-of-input are handled explicitly.

## Where we are heading

We want a readable, modular language for command-line tools, games, web applications and servers, HTML/text processing, and database software. High performance is a goal to establish through implementation and measurement.

The current interpreter defines and tests behavior; the compilers reuse those checked programs. Generic records and words, and broader resource scopes, are future work. Zhex is inspired by Forth; it does not aim for Forth compatibility. Mirth, Factor, and 8th also inform the [design research](docs/forth-implementation-research.md). Further [language presentation research](docs/language-presentation-research.md) explores how to explain the language through readable examples.

## Tests are part of the language

Tests describe source programs, supplied input, expected output, and expected errors. They validate the examples as well as scope, evaluation order, type checking, arithmetic boundaries, Unicode, and input/output failures.

```sh
go test ./...
go test -race ./...
go vet ./...
```

See the [test catalog](docs/tests.md) to find the executable specification for each feature.

## Development commands

Zhex Laws proof checking requires Lean 4.36.0, pinned in [`laws/lean-toolchain`](laws/lean-toolchain). With [Elan](https://github.com/leanprover/elan) installed, run `elan toolchain install leanprover/lean4:v4.36.0`, then `just laws` to check the examples. Run `go run ./tools/laws -project laws/examples/laws.json` to try the project manifest workflow used in CI. With Node and `wasm-tools`, `just laws-targets` also checks sampled native and Browser WebAssembly behavior. Regular Zhex development works without Lean. See the [Laws guide](site/src/content/docs/laws.md) for setup and usage.

With [just](https://just.systems/man/en/) installed, run `just` to list the project's commands:

```sh
just test
just check
just build
just install
just run fibonacci
just site
```

`just run` starts the greeting example and keeps console input available. Install site dependencies with `npm ci --prefix site` (Node 22.23.4 or newer (or Node 24)). `just site` builds the website and serves it at [127.0.0.1:8000/zhex/](http://127.0.0.1:8000/zhex/). Pass a different port with `just site 8080`, or build without serving with `just build-site`. `just test-race` runs the race checks. The underlying Go commands remain available directly.

## Project documents

- [Manifesto](docs/manifesto.md): the intentions behind the language
- [Getting started](docs/getting-started.md)
- [Agent guide](AGENTS.md): writing correct Zhex and verifying changes with the test suite
- [Language goals](docs/language-goals.md) and [first milestone](docs/first-milestone.md)
- [Review of the language, December 2026](docs/language-review.md): what is good, and 21 suggestions
- [Versioning policy](docs/versioning.md): no version numbers until the standard library's 0.1 release; 0.x semver, tags, and a hand-written CHANGELOG from there
- [Earlier design notes](docs/design-notes.md) and [reference material](docs/reference/)

## License

MIT — see [LICENSE](LICENSE). Copyright © 2026 Dakic OnLine LLC (Zeljko Dakic).
