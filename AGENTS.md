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
- `cmd/zhex` — the CLI: `run`, `compile`, `test`, `doctests`, `fmt`, `doc`, `errors`, `bench`, `repl`, `lsp`.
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

Blocks use four spaces. Tabs outside strings and comments are rejected. `#` starts a comment; `##` above a `word` or `const` is its doc.

### Names, values and types

A hyphen is part of a name, so write `a - b` with spaces. Types take angle brackets. `let` is immutable, `var` is not; `count += 1` and `count -= 1` update a `var` or a place in a list.
There are no implicit conversions, except that `+` and `print` accept an `Int` beside or as a `String`. `print` stays strict; to look at any other value, write `print(value.show(x))`.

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

`Int` is signed 128-bit; overflow and division by zero are errors. `Bool` never converts. Records and choices are nominal; inline records are structural.
Negative indexes count from the end. User words are not generic.
A `const` can hold a list or map. Every use gives a copy, so it never changes; `list.append(days, x)` on the constant itself is refused, so write `let mine = days` first.
Arguments without a name come first; named arguments follow in any order, for words, built-ins, and record constructors alike.
A defaulted parameter may be skipped by naming a later one, every parameter can be named, and the same rules cover flows and partials. A word held in a name takes no names, the bare form takes none, and `zhex fmt` keeps names as written.
`record.with(field: value, ...)` gives a new record with those fields changed; the old one stays as it is. `==` and `!=` compare records, choices, lists, arrays, sets, maps, `Option`, and `Json` structurally, as `check.equal` does; two different types are refused, and so is any type with a part that cannot be compared (a word, file, process, lock, net handle, `Buffer`, or `Error`).
An empty list or map and a bare `Option.None` need a type from context. See [values](site/src/content/docs/values.md) and [records](site/src/content/docs/records.md).
A `"""` text block writes several lines into one `String`: nothing inside is escaped, and the spaces before the closing marks come off every line. `""">` joins paragraph lines with spaces; empty lines remain. `$"Hello {name}, {n + 1} left"` puts `String` and `Int` values in, a `$"""` block too; `{{` is a brace. See [syntax](site/src/content/docs/syntax.md).

### Words and results

The last line is the word's value; `return` leaves early. A word that returns nothing says `-> Unit` when its last `if` or `match` arms differ.
An ordinary line whose value nothing uses must be a call or a `Unit` value; a computed value nobody uses fails `unused-value` (`this value is not used`), hinting `return …` in a word that answers that type and `let` elsewhere. Calls stay allowed, also with `try` or `catch` behind them; a word's last line, a binding right side, a `collect` block, a doctest, and a REPL entry are read and stay allowed. `if`/`match` arms, `for`/`while` bodies, and a `catch` handler that gives no value look at their last line arm by arm.
Every fallible call returns `Result<T, Error>` and must be handled where it is bound with `try` or `catch`. A binding cannot hold a Result. `catch` also gives an `Option` its fallback: `ages["Bob"] catch 0`.
`try` passes the failure to the caller, so the word becomes fallible and its callers handle it too. Parameters are never `Result`.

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

Conditions must be `Bool`. A value-producing `if` or `match` needs arms of one type; `match` covers every alternative or ends with `case _`. Cases take literals (texts, whole numbers, `true`/`false`) and payload-free alternatives, several per case with a comma; patterns that bind a name, and `case _`, stand alone. `String` and `Int` matches need a final `case _`; `true` and `false` cover `Bool`. A payload pattern may hold a literal or a variant with patterns per field; the checker names a missing form and refuses an unreachable case.
`if load(p) is Option.Some(v) and v > 1` tests one form; its names hold after `and` and in the body. `match` is for all forms.
Write another `if` branch as `elif`. When `and` or `or` continues a condition on the next line, put the whole condition in parentheses.
`if condition then value else value` is an expression and stands wherever one may: an argument, an element, a field, a default, a `$` text, a binding, a last line. `else` is required, both values have one type, and only the chosen one is worked out. Beside an operator or inside another one it needs parentheses: `1 + (if a then b else c)`. Only the block form ends a value in `try` or leaves the word (`return`, `fail`); `then` is a keyword that may still name a record field.
`for line in console.lines()` reads all input; `read-line(prompt)` asks for one value and fails at end of input. `range(start, end, step)` (the step optional, the end exclusive) stands in loop headers and in `collect`/comprehension clauses; `file.stream` exists only in loop headers. A zero step fails `range-step`.
`flow` and `|>` pass the value as the first argument. `with` gives every step the same seed. There is no currying; `_` makes a partial, as in `add(_, 1)`. `_.name` is a function that reads a field, as in `list.sort-by(people, _.age)`; it stands alone, so `_.age + 1` needs a word.
A name alone is the word itself: `let f = double`, `list.map(names, text.upper)`, `run-twice(hello)`, `[double]`. With arguments or `()` it is called: `double(4)`, `double 4`, `hello()`; only a flow step calls by name alone. A line that is only a name is an error. Call a word out of a value in place: `op.run(2)`, `pick()(2)`, also after an index. Constructors go the same ways (`Point(_, 0)`, `Shape.Square`), and a `const` can hold a word whose types are written.
Writing a list by index while a loop is reading it is an error.
`collect` is only a whole right-hand side, a word's last line or a REPL entry. A comprehension `[x for x in xs if p]` may appear anywhere.
`while` and `for` are statements; `break` and `continue` work only inside them.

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

`use name` loads the sibling `name.zhex`; `use std/name` loads an embedded module. Both bind `name`, so one file cannot use both.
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

File every new ticket into the board's **Inbox**. From there the owner moves it: to **Ready** when it may be built, to Backlog or Future when it has to wait. **Ready means go, and no agent moves a card there.** Take work from Ready, or what the owner asks for in words. Work on tracked tickets (issues on the project board) in this order:

1. **Analyze first.** Read the ticket and study the relevant code or docs. If it is unclear or incomplete, update its title and description so it states the goal, scope and acceptance criteria accurately.
2. **Claim before working.** Post your plan as a comment, then move the card to In Progress. A ticket must be In Progress while anyone works on it, so nobody else starts the same work. If nobody has claimed it, claim it before you start. Keep little work open: finish and merge what is In Progress before starting the next ticket. Prefer a few tickets done well over many started.
3. **Follow the plan** until every part is done; keep scope to what the ticket describes.
4. **Return unfinished tickets.** If you cannot finish, stop, comment with what is done and what remains, and move the card to Backlog. Never leave a ticket In Progress unattended.
5. **Verify and record.** Make it work (tests, build, deploy checks), then update everything that records truth: website docs, repository docs, AGENTS.md, ROADMAP.md and the board. A new word, signature change, rename or removal follows the [vocabulary checklist](docs/vocabulary-checklist.md), tests first.
6. **Close last, after the merge.** A ticket stays open and In Progress until its work is merged into `main`. A green branch, a passing review or a local commit is not enough. Let the pull request close it (`Closes #NNN`), or close it by hand once the commit is on `main`. Then move the card to Done with a short ship note naming the pull request or commit. If the work is finished but not merged, say so in a comment with the branch name, and push the branch so it is not only on one machine.

**Done is the owner's review queue.** It holds cards the owner has not reviewed yet. After their review a card moves to **Archive**, where finished work is kept for the record.
A card also moves to Archive once its issue has been closed for more than a week, counted from the close date. Whenever you touch the board, leave only the last week's cards in Done (owner's rule).

## Verifying work

- `just test` must pass for any change. It covers the interpreter, the wasm and native differential gates, examples, AoC and the website build. It needs `wasm-tools`.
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
