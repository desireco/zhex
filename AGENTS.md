# Zhex agent guide

Zhex is a Forth-inspired language with named values and checked composition.
A Go interpreter runs a checked syntax tree. `zhex compile` builds the same checked programs to WebAssembly or to a native binary.
Write small words, name important values, and let the checker find mistakes before anything runs.
Logic in the shell is written in Zhex first ([Zhex in the shell](site/src/content/docs/shell.md)).

This file holds rules. Each contract lives on a linked page. Put new detail there, not here.
A test keeps this file under 20,000 bytes and every line at 600 characters or fewer.

## Where the full contracts are

- Language contract: [initial-language.md](docs/initial-language.md). Tests in `internal/lang` are its executable form ([tests.md](docs/tests.md)).
- Whole inventory of words, signatures, defaults and Result types: [llms.txt](site/llms.txt). Search it first.
- Syntax and words: [syntax](site/src/content/docs/syntax.md), [values](site/src/content/docs/values.md), [words and flows](site/src/content/docs/words-and-flows.md), [calls](site/src/content/docs/calls.md), [control flow](site/src/content/docs/control-flow.md), [modules](site/src/content/docs/modules.md).
- Data: [records](site/src/content/docs/records.md), [choices](site/src/content/docs/choices.md), [collections](site/src/content/docs/collections.md), [maps](site/src/content/docs/maps.md), [sets](site/src/content/docs/sets.md), [text](site/src/content/docs/text.md), [bytes](site/src/content/docs/bytes.md), [buffers](site/src/content/docs/buffers.md).
- Errors: [results](site/src/content/docs/results.md), [diagnostics and tracing](site/src/content/docs/diagnostics.md), [check words](site/src/content/docs/check.md).
- Host: [console](site/src/content/docs/console.md), [terminal](site/src/content/docs/terminal.md), [files](site/src/content/docs/files.md), [env](site/src/content/docs/env.md), [process](site/src/content/docs/process.md), [net](site/src/content/docs/net.md), [time](site/src/content/docs/temporal.md), [random](site/src/content/docs/random.md), [hash](site/src/content/docs/hash.md), [encoding](site/src/content/docs/encoding.md).
- Formats and standard modules: [JSON](site/src/content/docs/json.md), [XML](site/src/content/docs/xml.md), [HTTP](site/src/content/docs/http.md), [SSE](site/src/content/docs/sse.md), [JSON-RPC](site/src/content/docs/jsonrpc.md), [OAuth](site/src/content/docs/oauth.md), [ACP](site/src/content/docs/acp.md), [MCP](site/src/content/docs/mcp.md).
- Tools: [REPL](site/src/content/docs/repl.md), [compiling](site/src/content/docs/compiling.md), [performance](site/src/content/docs/performance.md), [Laws](site/src/content/docs/laws.md), [editors](docs/editors.md), [website](docs/website.md), [WebAssembly](docs/wasm-plan.md).
- Contributor detail (layout, toolchain, CI, generated files): [CONTRIBUTING.md](CONTRIBUTING.md).

## Repository map

- `internal/lang` — lexer, parser, checker, evaluator and tests. Embedded standard modules are in `internal/lang/std`.
- `cmd/zhex` — CLI: `run`, `check`, `compile`, `test`, `doctests`, `fmt`, `doc`, `errors`, `bench`, `repl`, `lsp`, `mod`, `get`, `laws`.
- `internal/zhexrt`, `internal/native`, `internal/wasm` — the shared runtime and the compiled targets.
- `examples/` — validated programs. The website runs each registered one at build time.
- `docs/` — contract, guides and plans. `site/` with `tools/site-data` — the website.
- `editors/` — Vim, VS Code, Zed and tree-sitter support.
- `laws/`, `tools/laws/` — the experimental Lean proof package and runner.
- `skills/` — agent skills. `aoc/` — Advent of Code. `performance/` — [cross-language benchmarks](performance/README.md).
- `ROADMAP.md` and the [project board](https://github.com/users/desireco/projects/8) track the same work. Keep them in step.

Proposed signatures in [standard-library-plan.md](docs/standard-library-plan.md) are not implemented.
Review and claim a story from that plan before building it.

## Language rules that are easy to get wrong

Blocks use four spaces. Tabs outside strings and comments are rejected. `#` starts comments; `##` documents a `word` or `const`.

### Names, values and types

Hyphens are part of names (`a - b` needs spaces). Types use angle brackets. `let` is immutable, `var` is mutable; `+=`/`-=` update a `var` or list/array slot.
No implicit conversions, except `+` and `print` accept `Int` beside/as `String`. For anything else, use `print(value.show(x))`.

```zhex
const limit = 0x10
const days = ["mon", "tue"]
let max-count: Int = limit - 1
var names: List<String> = []
list.append(names, "item-" + max-count)
let point = (cols: 80, rows: 24)
let (cols, rows) = point
print(names[-1] + " " + cols * rows + days[0])
```

`Int` is signed 128-bit; overflow and div-by-zero fail. `Bool` never converts. Records and choices are nominal; inline records are structural.
Negative indexes count from the end. User words are not generic.
A `const` list/map yields a copy on each use; mutating the constant directly (`list.append(days, x)`) is refused, so bind `let mine = days` first.
Positional arguments come first, then named arguments in any order (words, built-ins, record constructors, flows, partials). Defaulted parameters may be skipped by naming later ones; word values and bare names take no named arguments; `zhex fmt` preserves names.
`record.with(field: value, ...)` returns an updated copy. `==`/`!=` compare structurally like `check.equal`; uncomparable parts (word, file, process, lock, net handle, `Buffer`, `Error`) are refused.
Empty lists/maps and bare `Option.None` need type context ([values](site/src/content/docs/values.md), [records](site/src/content/docs/records.md)).
`"""` blocks strip closing-mark indentation with no escapes; `""">` joins paragraph lines with spaces; `$"Hello {name}, {n + 1} left"` and `$"""` interpolate `String`/`Int` (`{{` is a literal brace; [syntax](site/src/content/docs/syntax.md)).

### Words and results

The last line is the word's value; `return` leaves early. Void words need `-> Unit` when trailing `if`/`match` arms differ.
Unused computed values fail `unused-value` (hinting `return …` or `let`); calls (including with `try`/`catch`) and `Unit` values are allowed. Arms, loops, and value-free `catch` handlers check their last line arm by arm.
Fallible calls return `Result<T, Error>` and must be handled immediately with `try` or `catch`; bindings cannot hold a `Result`, and parameters are never `Result`. `catch` also gives `Option` a fallback (`ages["Bob"] catch 0`). `try` propagates failure, making the enclosing word fallible.

```zhex
word parse(text: String) -> Int
    text.to-int(text) try

word parse-or-zero(text: String) -> Int
    if text == ""
        return 0
    parse(text) catch 0

word explain(text: String) -> Unit
    let value = text.to-int(text) catch problem
        console.err(error.code(problem))
        0
    print(value)

explain("7")
print(parse-or-zero("x") + parse("41") try)
```

`error.cause` returns an `Option<Error>`. `pass` is a do-nothing statement, never a value.
Entry files with no top-level statements run `word main()`. A file that is imported may hold only words, types and constants.
See [results](site/src/content/docs/results.md).

### Branches, loops and flows

Conditions must be `Bool`. Value-producing `if`/`match` arms share one type; `match` must be exhaustive or end with `case _`. Cases allow comma-separated literals/payload-free variants; binding patterns and `case _` stand alone. `String`/`Int` matches need `case _`; `true`/`false` cover `Bool`. Payload patterns accept nested literals/variants; unreachable cases are refused.
`if load(p) is Option.Some(v) and v > 1` binds `v` after `and` and in the body; use `match` for all forms.
Use `elif` for extra `if` branches. Wrap multiline `and`/`or` conditions in parentheses.
`if cond then a else b` is an expression (lazy, single type, `else` required); parenthesize beside/inside operators (`1 + (if a then b else c)`). Only block `if` ends in `try` or uses `return`/`fail`; `then` may still name a field.
`for line in console.lines()` reads stdin; `read-line(prompt)` reads one line (fails at EOF). `range(start, end, step)` (step optional, end exclusive, zero fails `range-step`) works in loops and `collect`/comprehensions; `file.stream` works only in loop headers.
`flow` and `|>` pass the first argument; `with` repeats one seed. No currying: `_` makes partials (`add(_, 1)`), and `_.name` is a standalone field reader (`list.sort-by(people, _.age)`).
A bare word name is a value (`let f = double`, `list.map(names, text.upper)`, `[double]`), except as a flow step (which calls it). Call with args or `()` (`double(4)`, `double 4`, `hello()`, `op.run(2)`, `pick()(2)`). A bare name alone on a line is an error. Constructors work the same (`Point(_, 0)`, `Shape.Square`), and `const` accepts typed word values.
Mutating a list while iterating it fails. `collect` is only a whole RHS, word tail, or REPL entry; comprehensions `[x for x in xs if p]` work anywhere. `while`/`for` are statements; `break`/`continue` work only inside them.

```zhex
type Shape = choice
    Square(side: Int)
    Empty

word area(shape: Shape) -> Int
    match shape
        case Shape.Square(side)
            side * side
        case Shape.Empty
            0

let areas = [area(Shape.Square(n)) for n in [1, 2, 3] if n > 1]
let shown = areas |> list.map(int.to-string) |> list.length
for n in range(0, shown)
    print(areas[n])

let evens = collect
    for n in areas
        if n % 2 == 0
            n
    ...[100]
print(list.length(evens))
```

See [control flow](site/src/content/docs/control-flow.md), [collections](site/src/content/docs/collections.md) and [words and flows](site/src/content/docs/words-and-flows.md).

### Collections and resources

Mutating words change the collection and return it: `list.append`, `map.put`, `buffer.append`. `let` binds a name to the same object, not a copy.
`defer` schedules one call for when the enclosing word exits, not the loop or block. The call may not produce a `Result`, so handle failures with `catch` inside it.

```zhex
word upper-through-scratch(lines: List<String>, scratch: String) -> String
    let out = buffer.new()
    for line in lines
        buffer.add-line(out, line)
    let lock = file.lock(scratch + ".lock") try
    defer file.unlock(lock)
    file.write(buffer.to-text(out) try, scratch) try
    defer file.delete(scratch) catch problem
        console.err(error.message(problem))
    text.upper(file.read(scratch) try)

print("checked, not run")
```

### Modules, JSON and HTTP

`use name` loads the sibling `name.zhex`; `use ui/screen` loads a subfolder module (`as alias` renames it); `use std/name` loads an embedded module; `zhex mod init` and `zhex get` pin pure-Zhex GitHub/git packages in `zhex.mod` (default `needs nothing`; allow with `use pkg needs ...`). Both `use std/name` and `use name` bind `name`, so one file cannot use both.
A leading underscore makes a word, type or constant private. Built-in namespaces (`list`, `net`) are reserved module names.
`needs file, clock` at a file's top limits what it reaches outside; `needs nothing` keeps it pure.
Imported names are qualified: `http.Request`, `http.fetch`.

`std/http` treats every status as data, so check `http.is-ok(response)`. Close a response body with `defer`.
`http.body-json` gives a `Json` tree. `json.text`, `json.int`, `json.bool`, `json.list` and `json.object` read one required field and return Results; `json.field` returns an `Option` for an optional one.
`json.decode(text, defaults)` fills a record from JSON text; `json.encode(value)` returns the text. Both return Results.
Fail a word yourself with `fail(code, message)`, the short form of `return err(error.new(code, message))`. Its callers use `try` or `catch` as for a built-in.
`console.arg(0)` is the first program argument; `console.options(console.args(), Options())` reads `--name value` into a record. `console.fail(message)` prints to stderr and exits 1; `console.exit(status)` picks the status.

```zhex
use std/http

type Item = record
    title: String
    count: Int

word fetch-items(url: String) -> List<Item>
    let response = http.fetch(http.Request(url)) try
    defer http.body-close(response.body)
    if not http.is-ok(response)
        fail("bad-status", "server answered " + response.status)
    let doc = http.body-json(response.body) try
    let items: List<Item> = []
    for entry in json.list(doc, "items") try
        let count = match json.field(entry, "count")
            case Option.Some(_)
                json.int(entry, "count") try
            case Option.None
                0
        list.append(items, Item(json.text(entry, "title") try, count))
    items

word main()
    let url = console.arg(0) catch
        console.fail("usage: items <url>")
    let items = fetch-items(url) catch problem
        console.fail(error.message(problem))
    for item in items
        print(item.title + ": " + item.count)
```

`net.*`, `proc.*`, `terminal.*` and many `file.*` words are refused by WebAssembly builds with `not-available-in-build`.
See [modules](site/src/content/docs/modules.md), [HTTP](site/src/content/docs/http.md) and [compiling](site/src/content/docs/compiling.md).

### Tests

`zhex test` runs `word test-*()` words in `*.test.zhex` files and the `## >` doctests in other files. `check.equal` compares deeply.

```zhex
## Add one.
## > next(1)
## 2
word next(n: Int) -> Int
    n + 1

word test-next()
    check.equal(next(2), 3)
```

## Reading checker errors

The checker validates the whole program first, so nothing runs partially. A diagnostic is `file:line:column: message`, the source with a caret, then `hint:` and `learn:` lines.
Do what the hint says. `zhex run <file> --report=json` gives the same as JSON; `zhex errors <code>` explains a code; `--trace` shows what a run did.
Codes passed to `error.new` belong to the application and are not in the catalog.
Hints state the problem literally and name an action: no metaphors, and no wording that implies a keyword that does not exist.
See the [diagnostics plan](docs/diagnostics-plan.md).

## Ticket workflow

File new tickets in **Inbox**. The owner moves them to **Ready** (go — no agent moves a card there), Backlog, or Future. Work Ready or owner-requested items in order:

1. **Analyze first.** Read the ticket and code/docs; clarify title/description/acceptance criteria if needed.
2. **Claim before working.** Comment your plan and move to In Progress. Finish and merge before starting another.
3. **Follow the plan** and stay in scope.
4. **Return unfinished tickets.** Comment progress/remaining work and move to Backlog — never leave In Progress unattended.
5. **Verify and record.** Verify tests/build, then update site/repo docs, AGENTS.md, ROADMAP.md, and the board. Vocabulary changes follow the [vocabulary checklist](docs/vocabulary-checklist.md), tests first.
6. **Close last, after merge.** Close only once on `main` (`Closes #NNN` or by hand) and move to Done with a ship note naming the commit/PR. If unmerged, push the branch and comment its name.
7. **Clean up.** After close + merge to `main`, delete the worktree and branch (including on GitHub).

**Done is the owner's review queue**; reviewed cards move to **Archive**.
Whenever touching the board, archive any card whose issue closed over a week ago (owner's rule).

## Verifying work

- `just test` must pass before every push, as GitHub does not run the tests for `main`: the interpreter, the wasm and native gates, examples, AoC and the website build. It needs `wasm-tools`.
- `go vet ./...` must be clean.
- Tests are the language definition. Change behavior test-first.
- Quick check of a program: `go run ./cmd/zhex run <file>`. A clean run means names and types resolved. To check without running, `go run ./cmd/zhex check <file or folder> [-r]`; it also reports unread-name warnings, as `zhex run --report=json`, `zhex test`, and the language server do — a plain `zhex run` stays quiet.
- Laws exporter, model or proof checks: also `just laws` (version pinned in `laws/lean-toolchain`). `just laws-targets` compares backends and needs Node and `wasm-tools`.
- WebAssembly compiler changes: also `just corpus`.
- Generated files are never edited by hand. `skills/diagnostics/SKILL.md` and the error-codes fence in `site/llms.txt` come from `internal/lang/catalog.md`; run `go generate ./internal/lang`.
- A change that adds a UI element updates the design system in `site/design/` in the same change.
- User-facing pages show `zhex run examples/<file>.zhex`, not `go run`.
- Keep the `Done`, `Next` and `Future` shape of `ROADMAP.md`; the site build validates it.
- Toolchain floor, CI, publishing and compiler code rules: [CONTRIBUTING.md](CONTRIBUTING.md).

## Commits, releases and main

- Commits are focused and conventional (`feat:`, `fix:`, `docs:`, `chore:`), made on `main`.
- No version numbers, tags or CHANGELOG before the standard library's 0.1 release ([versioning](docs/versioning.md)).
- Publishing editor packages is a manual workflow that only the owner dispatches ([editors](docs/editors.md)).
- A push to `main` publishes the website. `just publish` runs vet and the tests on a clean tree, then pushes.
- While `main` is red, a `ci-red` issue stays open. Fix forward or re-run. Do not close that issue by hand.
