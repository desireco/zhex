---
title: Words and flows
description: Define words with typed parameters and inferred or explicit return types, then compose them with flows.
section: Language
order: 30
---

A word is a named operation with typed parameters and a success type. The type checker checks every word body, including words the program never calls.

## Define a word

Write parameter names and types, then an indented body. A return annotation is optional; if omitted, the checker infers the word's success type from its body:

```zhex
word square(n: Int)
    n * n

print(square(7))
```

`square` has inferred success type `Int`; if the body does not determine one concrete type, add a return annotation. For example, a recursive cycle without a concrete type anchor or an empty list result needs an explicit type such as `-> Int` or `-> List<Int>`.

Parameter annotations can also be omitted when the word body or calls in the same program determine one concrete type:

```zhex
word character-count(value)
    text.length(value)

word identity(value)
    value

print(character-count("hello"))
print(identity(7))
```

This prints `5` and `7`. `text.length` constrains `character-count`'s parameter to `String`; the call to `identity(7)` supplies the constraint for `identity`. Explicit and inferred parameter types can be mixed, as in `word count-down(n, prefix: String)`. If a parameter remains unconstrained, add its type annotation; conflicting calls are type errors, and a word parameter cannot have a `Result` type. Bindings, assignments, and loops have type `Unit` (a literal `while true` with no `break` of its own never ends, and as a word's last line counts like `return`; see [control flow](control-flow.html)); an explicit return type must match the final line's type, except in a word declared `-> Unit`, whose last line is an ordinary line like its other lines (see [control flow](control-flow.html)), where a computed value nobody uses fails `unused-value`. An `if`, `match`, or `flow` can produce a value, and a `collect` block or comprehension `[element for ...]` builds a list as a word's final expression. Escaping failures can give a user word an inferred effective `Result` signature; see [results and error handling](results.html).

A contiguous block of `##` comments directly above a `word` or `const` declaration attaches as its doc (see [syntax](syntax.html)); for words, `words` prints it indented four spaces beneath the signature:

```zhex
## Greatest common divisor, by repeated subtraction.
word gcd(a: Int, b: Int) -> Int
    if b == 0
        a
    else
        gcd(b, a % b)
```

```text
gcd(a: Int, b: Int) -> Int
    Greatest common divisor, by repeated subtraction.
```

User words and `const` declarations take docs — a module's words list qualified in `words`, as in `math.gcd(...)`, while records, choices, and built-ins get none. A doc lives on its word: redefining the word replaces the doc, and a doc-less redefinition clears it; a doc change alone never makes a redefinition incompatible. A blank doc line (`##` alone) renders as an empty line.

A doc line of the form `## > expression` is a doctest, and the doc lines after it are its expected output until a blank doc line, the next `## >` line, or the end of the doc ends them: a blank line returns the doc to prose, while prose directly after an example reads as output and mismatches. `zhex doctests <file.zhex>` evaluates each expression in the owning module's scope (bare calls resolve inside the module), renders the value exactly as the REPL echoes a bare expression, and compares it with the expected output; `Unit` has no visible value, and a bare `Result` is rejected, so a fallible example uses `try`:

```zhex
## Greatest common divisor.
## > gcd(12, 18)
## 6
word gcd(a: Int, b: Int) -> Int
    if b == 0
        a
    else
        gcd(b, a % b)
```

A mismatch or an expression that fails to check or evaluate prints a diagnostic pointing at the doc line, and any failure exits nonzero; passing doctests print nothing. `zhex run` never executes docs.

## Generate docs

`zhex doc <file.zhex>` renders a file's public words and `const` declarations as Markdown on standard output, like `zhex fmt`'s default. `zhex doc std/<name>` (for example `zhex doc std/http`) renders a shipped standard module the same way, from inside the binary. Each heading carries the qualified signature with effective parameter, return, and `Result` types as `words` reports them (`math.gcd(a: Int, b: Int) -> Int`, default parameters shown as `= ...`, constants as `const math.min-input: Int = 1`), each followed by [what it needs from outside](#what-a-word-needs-from-outside) and its `##` doc. Doctest examples render inside the owning word's section as fenced `text` transcripts (`> expression` and expected output), with the fence growing past any backticks in the expected output. Private `_` declarations are omitted. An undocumented public word or constant is a report line on standard error (`file.zhex: word name has no doc`), not a failure — the command still exits 0; unreadable files and compile errors exit nonzero.

## What a word needs from outside

Words such as `file.read` and `net.fetch` work in every file without a `use`. To see what a word reaches outside the program, ask `zhex doc`, hover in your editor, or type `words` in the REPL. They show a line such as `needs file, clock` under the signature. A word without that line works only on the values it is given.

```sh
zhex doc std/http
```

You write nothing for it. Zhex works the line out from the word's body and default values, and from every word and constant it names, in other modules too:

- A word that is passed on counts where it is named: `list.try-map(paths, file.read)` needs `file`.
- A call through a parameter adds nothing, because only the caller knows which word it gives.
- A default value counts where a call leaves it out, for the parameters of a word and the fields of a record. `note("tea", at)` does not need `clock` when `at` stands in for the default `instant.now()`.

`zhex doc` also shows the needs of the whole file under its title, private words and top-level lines included. Programs read `zhex doc <file> --report=json`: `module`, `file`, `needs`, and `entries` with `kind`, `name`, `signature`, `needs`, `doc` and `line`.

These are the services and their words. All other built-in words only work on their values, also `file.join`, `net.status` and `instant.parse`.

| Service | Words |
| --- | --- |
| `file` | `env.load`, `file.close`, `file.delete-tree`, `file.delete`, `file.exists`, `file.free-space`, `file.list`, `file.lock`, `file.make-folder-private`, `file.make-folder`, `file.make-temp-folder`, `file.modified`, `file.move`, `file.open-bytes`, `file.open`, `file.read-bytes`, `file.read-chunk`, `file.read-line`, `file.read-lossy`, `file.read`, `file.set-mode`, `file.size`, `file.stream`, `file.sync`, `file.unlock`, `file.write-bytes`, `file.write-private`, `file.write` |
| `net` | `net.accept`, `net.close-listener`, `net.close-request`, `net.close-response`, `net.close`, `net.fetch`, `net.finish-response`, `net.listen`, `net.read-chunk`, `net.read-line`, `net.respond-stream`, `net.respond`, `net.write-chunk` |
| `proc` | `proc.close-stdin`, `proc.ended`, `proc.kill`, `proc.open-url`, `proc.read-line`, `proc.run`, `proc.spawn`, `proc.wait`, `proc.write-bytes`, `proc.write-line` |
| `env` | `env.all`, `env.get`, `env.load` |
| `console` | `console.arg`, `console.args-count`, `console.args`, `console.err-write`, `console.err`, `console.exit`, `console.fail`, `console.lines`, `console.read-all`, `console.write`, `print`, `read-line` |
| `terminal` | `terminal.enter-raw`, `terminal.leave-raw`, `terminal.read-key`, `terminal.size`, `terminal.stderr-is-tty`, `terminal.stdin-is-tty`, `terminal.stdout-is-tty` |
| `clock` | `date.today`, `duration.sleep`, `instant.now`, `timezone.system` |
| `random` | `random.secure-bytes`, `random.secure-int`, `random.uuid` |

## Run tests

A `*.test.zhex` file is a plain program named after what it tests: it finishes, it passed; `console.fail`, a crash, or an unhandled failure fails it. The one-word `test` module ships the assertion — place `test.zhex` beside the module under test, the same sibling rule `use math` follows, and call `check` with the whole expectation stated as fact in the label:

```zhex
use math
use test

test.check(math.gcd(12, 18) == 6, "gcd(12, 18) should be 6")
```

`zhex test` — or `zhex test <path>` to narrow to a file or folder — discovers every `*.test.zhex` file (running zero-arg `word test-*()` words isolated in-process, or running top-level-only test files as their own process) and every other `.zhex` file's doctests, skipping `.git`, `node_modules`, `_site`, `editors`, and `tools`. Each file gets one PASS or FAIL line with the captured failure line, then a summary such as `7 files: 6 passed, 1 failed`; any failure exits nonzero, and `--report=json` reports each failure in the diagnostic envelope. `zhex test --gaps` lists the public words referenced by no doctest and no test file.

`if`, `match`, and `flow` blocks can also supply the entire right-hand side of a `let`, `var`, or assignment — to a name or an indexed place, `xs[0] = ...`. Their final value becomes the binding or assignment value; a `collect` block uses the same whole-right-hand-side position (and is also a word tail or REPL entry) to build a fresh list from its entries, as described under [lists and arrays](collections.html#construct-with-collect):

```zhex
let normalized = flow "  ADA  "
    text.trim
    text.lower

var selection = if true
    "first"
else
    "second"

selection = match Option.Some("updated")
    case Option.Some(value)
        value
    case Option.None
        "missing"

print(normalized)
print(selection)
```

This prints `ada` and `updated`. These are whole right-hand-side blocks; they do not become general nested expressions or arguments to calls. `collect` follows the same rule: it cannot be nested in a call or another expression, and a `collect` inside a collect entry is rejected. A comprehension `[element for x in xs if p]` is an ordinary expression instead — it can be a binding right-hand side, call argument, word tail, operator operand, or nested inside another comprehension or list literal — and lowers to the same `collect` semantics; see [comprehensions](collections.html#comprehensions).

Definitions are top-level. Words may call later definitions in the same file, and a word may call itself recursively. Recursive execution has a depth limit of 256. Words do not capture top-level local values, so values a word needs must be passed as parameters.

## Give a result

The last line of a word is its result, and that is the normal way to give one. `return value` leaves early, and a bare `return` leaves a word that returns nothing. A literal `while true` with no `break` of its own never ends, so as a last line it counts like `return` too; see [control flow](control-flow.html).

A line whose value nothing uses must be a call or a `Unit` value. A literal, name, field, index, operator, comparison, record, list or map, partial, comprehension, or flow whose last step is one of these fails `unused-value` (`this value is not used`), with the caret under the whole expression. The hint is `write \`return …\` to answer here, or remove the line` in a word that answers that type, and `bind it with \`let\`, or remove the line` elsewhere. Calls stay allowed whatever they return, including with `try` or `catch` behind them. A word's last line, the right side of a `let`, a `collect` block, a doctest, and a REPL entry are read and stay allowed.

## Call a word

Use parentheses for a direct call. Arguments are evaluated left to right and checked against the parameter types:

```zhex
word greet(name: String) -> String
    "Hello, " + name + "!"

print(greet("Ada"))
```

Simple calls may also use a comma-separated short form, such as `greet "Ada"`; this is useful for a complete statement, binding right-hand side, final word value, or flow step. Keep parentheses for nested calls and ambiguous arguments. See [calls and defaults](calls.html) for the exact boundaries and runnable examples.

## Default parameters

Parameters with defaults must come after required parameters. Calls may omit defaulted parameters, including one in the middle when a later parameter is named:

```zhex
word default-name()
    print("default ran")
    "Ada"

word greet(prefix: String, name = default-name())
    prefix + " " + name

print(greet("Hello", "Grace"))
print(greet("Hello"))
```

This prints `Hello Grace`, then `default ran`, then `Hello Ada`. The default expression runs only when its argument is omitted. Supplied arguments evaluate once from left to right in source order first; omitted defaults then evaluate in parameter order. A default can infer its parameter's type, as `name` does here. You can also annotate it explicitly (`name: String = default-name()`). Every parameter can also be named, with or without a default: positional arguments first, named ones after in any order, a middle default skipped by naming a later parameter, and the same rules for words, modules, built-ins, records, flows, and partials. A word held in a name takes no names, and the bare form takes none; see [calls and defaults](calls.html#named-arguments).

Defaults are evaluated in the word's declaring module. They cannot read parameters, globals, or caller bindings, and they cannot let a `Result` failure escape; a default may call a helper that handles its own failure. Each invocation evaluates omitted defaults afresh, so mutable defaults are not shared between calls:

```zhex
word append-one(values: List<Int> = [])
    list.append(values, 1)
    list.length(values)

print(append-one())
print(append-one())
```

This prints `1` twice because each call gets a new empty list. The [word defaults example](../examples/word-defaults.html) also shows lazy evaluation and inferred parameter types.

## Compose a flow

A `flow` evaluates its seed expression, then passes the current value to each step on the next indented lines. A bare word step uses that value as its only argument. Each step's input type must match the preceding value; the flow result is the final step's result. A fallible step must be marked `try`, just like a direct call. After a step's bare literal argument, as in `json.object "message" try`, the `try` is the step's own.

```zhex
word square(n: Int) -> Int
    n * n

word double(n: Int) -> Int
    n + n

flow 4
    square
    double
    print
```

This prints `32`. A flow can start from any expression, including a call with multiple arguments:

```zhex
word gcd(a: Int, b: Int) -> Int
    if b == 0
        a
    else
        gcd(b, a % b)

flow gcd(48, 18)
    print
```

The seed call is evaluated first and its result goes to `print`. A unary flow step names a word; a call-shaped step supplies additional arguments after the current value, which is passed as the first argument:

```zhex
word add(a: Int, b: Int) -> Int
    a + b

flow 4
    add(3)
    print
```

This prints `7`. The current value supplies `a`, and `3` supplies `b`. Explicit arguments evaluate once from left to right after the flow value. Use the call form when the next operation needs more than the current value.

Collection operations can use the same form. For example, a map can be piped through `map.put("Nancy", 23)`; the map is the implicit first argument, and the key and value are the explicit arguments. See [maps](maps.html) for a complete example.

When each step transforms the previous value once, connect the steps directly:

```zhex
flow "  Ada  "
    text.trim
    text.upper
    print
```

This prints `ADA`. Using `square` from above, a flow may also start with a fallible expression:

```zhex
flow text.to-int("7") try
    square
    print
```

This prints `49`. Give a value a name when you reuse it or when the name clarifies the state; flows make a one-pass transformation visible from seed to output.

A flow whose whole chain fits in one line may also be written with `|>` between the seed and its steps:

```zhex
let n = [4] |> list.append 4 |> list.length

print(n)
```

This prints `2`. The pipe means exactly the block form with the same seed and steps — the value on the left of each `|>` becomes that step's first argument, and each step's result feeds the next step. Using `square` and `double` from above, `4 |> square |> double |> print` prints `32`, the same value the block form prints.

A step after `|>` has the block's step grammar: a name, arguments in parentheses or bare, and an optional trailing `try`, so a fallible step keeps its own mark as in the block. `|>` is a separator, not an operator, so it has no precedence rule. Outside blocks, the one-line form stands on its own line, as the right side of a binding or assignment, after `return` (`return x |> double |> ok`), as a parenthesized call argument (`print(x |> double)` or `add(a |> double, b |> inc)`), or inside grouping parentheses (`(x |> double) + 1`, `if (xs |> list.length) > 0`). Unparenthesized pipes inside operators, conditions, list or map literals, indexes, or `flow` and loop headers fail `flow-location` (parenthesize the flow like `(x |> step)`), multi-line `flow` blocks stay statement-level only, and a `|>` with no step after it fails `flow-step`. A `with` line directly under a one-line pipe does not fuse. Inside a block, a pipe may also stand on a step line, covered after the rule of thumb below.

The block form is the clearer one and the one to teach first; `|>` is the quick spelling for a person writing a short chain. The rule of thumb: one line when the whole chain fits, block otherwise.

Inside a `flow` block, `|>` on a step line separates steps. A step line may hold several steps separated by `|>` and may start with `|>`; every segment is an ordinary step of the flow, exactly as if it stood on its own line — the first segment receives the current value like any step, each following segment receives the previous segment's result, and nothing is nested.

```zhex
flow 4
    square
    double |> print     # the same as `double` and `print` on two lines
```

This prints `32`, the same value the three-step block prints. `square` yields `16`, then `double` receives `16` and yields `32`, and `print` receives `32` — the pipe joins steps on one line, and each segment behaves exactly as it would on its own line.

## Fix a seed with a with block

A `with` block is a second continuation of `flow` for the other shape: one value, many operations, no threading. Put `with <namespace>` directly under the seed line, then the steps:

```zhex
let name = "zhex"

let shout = flow name
with text
    upper
    length
    slice 1, 3
print(shout)
```

This prints `he`. Every step receives the **original seed** as its first argument — `upper` and `length` each see `"zhex"`, never the previous step's result — and the last step's value is the block's value. A bare step name resolves through the namespace first: `upper` under `with text` is `text.upper`. If the qualified name does not exist, the step resolves as an ordinary word with the seed, so `print` under `with text` prints the seed itself. The namespace can be built-in (`list`, `map`, `text`, ...) or a module you `use` whose words take the receiver first; a step that resolves nowhere fails `with-step`, naming both tries.

Steps take the same shapes as flow steps — extra arguments after the seed, postfix `try` on fallible steps — and a `Result` seed must be handled before the block, as for `flow`. A step line may also use the pipe, as in a `flow` block: `|>` separates steps, and every segment is an ordinary step of the block that receives the fixed seed like every step there, exactly as if it stood on its own line — so under `with list` a bare `length` after `|>` is `list.length`, and the last segment of the block's last step supplies its value.

The `flow` keyword may be dropped when the seed line sits directly above `with`, at the same indentation, with no blank line between:

```zhex
let values = [1, 2]

let kept = values
with list
    append(3)
    length
print(kept)
```

This prints `3`: `append(3)` grows the shared seed list, and `length` measures that same list — the block's value is the last step's. A naked expression anywhere else is an ordinary line, where a call or `Unit` value drops its result and any other computed value fails `unused-value`; a `with` with no expression line above it fails `with-location` at the `with` line. In the REPL, expression entries submit immediately, so write the explicit `flow` form there.

An ordinary result type such as `Int` names a word's success value. If a `try` inside the word can fail, the checker infers the escaping error family and exposes an effective `Result` signature. Mark the call with `try` at each caller:

```zhex
word parse(raw: String)
    flow raw
        text.trim
        text.to-int try

flow "42"
    parse try
    print
```

The body infers success type `Int`; because parsing can fail, `parse` is displayed to callers as `Result<Int, Error>`. The flow trims the input, parses it, then prints the successful integer. A bare `parse` step is rejected because it would discard a possible failure. See [results and error handling](results.html) for inferred return types and effects, explicit `Result` signatures, propagation, and recovery.

See [modules](modules.html) for qualified word calls and [control flow](control-flow.html) for using flows inside loops.


## Inline named record signatures and destructuring

Words may declare and infer inline named record parameters and results — `word divmod(a: Int, b: Int) -> (quotient: Int, remainder: Int)` or an omitted annotation whose body returns `(quotient: a / b, remainder: a % b)`. `words`, `zhex doc`, and LSP hover render the full canonical signature, e.g. `divmod(a: Int, b: Int) -> (quotient: Int, remainder: Int)` (fields sorted lexicographically, so source order is normalized). Partial application and function types work with inline records, such as `let f: ((cols: Int, rows: Int)) -> Int = area(_)`. A word body or block can destructure a returned inline record with `let (cols, rows) = divmod(7, 2)` or rename fields `let (quotient: q, remainder: r) = ...`; bindings are immutable and match by field name, not position. Unknown fields get did-you-mean hints from the record's field names.
