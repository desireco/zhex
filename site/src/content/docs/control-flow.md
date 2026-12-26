---
title: Control flow
description: Use typed if branches, loops, and scoped defer cleanup in Zhex.
section: Language
order: 40
---

`if` selects a branch, and `for` and `while` repeat a block. Each block has lexical scope. Conditions, branch results, and loop bounds are checked before the program runs.

## Choose with `if`

Conditions must have type `Bool`. Add any number of `elif` branches and an optional `else`:

```zhex
word fizzbuzz(n: Int) -> String
    if n % 15 == 0
        "FizzBuzz"
    elif n % 3 == 0
        "Fizz"
    elif n % 5 == 0
        "Buzz"
    else
        int.to-string(n)
```

A condition ends with its line. A long one goes on in the next line inside parentheses:

```zhex
let ready = true
let checked = true
if (ready
    and checked)
    print("go")
```

An `if` whose value is used must have branches that all return the same type. Its value is used when it is the last line of a word that returns a value, as in `fizzbuzz`, or when it stands after `let`, `var`, or `=`. Without `else`, the missing branch supplies `Unit`, so every present branch must also return `Unit`; an `if` that produces a value needs an `else`.

An `if` on its own line is an ordinary line: its branches' values are not read, so each arm's last line must be a call or a `Unit` value, and `else` is optional. The arms may return different types. A literal, name, field, index, operator, comparison, record, collection, partial, comprehension, or flow ending in one fails `unused-value` (`this value is not used`); a call stays allowed for what it does. Every line of a program's top level and of a loop body is an ordinary line, and the same arm-by-arm rule holds there and in a `catch` handler that gives no value.

```zhex
let xs: List<Int> = []
for n in range(0, 4)
    if n > 1
        list.append(xs, n)
print(xs[0])
print(xs[1])
```

This prints `2` and `3`. `list.append` returns the list it changed, and no other branch has to return the same type.

The last line of a word declared `-> Unit` is an ordinary line too, like the word's other lines, so a computed value such as `1 + 1` there fails `unused-value`; end it in a call or `pass`:

```zhex
word seed(xs: List<Int>) -> Unit
    if list.length(xs) == 0
        list.append(xs, 1)

let xs: List<Int> = []
seed(xs)
print(list.length(xs))
```

This prints `1`. Without `-> Unit` the checker rejects `seed`: the word would have no declared result, so its last line would be the word's result, and that line returns the list on one path and `Unit` on the other. A word that returns nothing declares `-> Unit`.

An `if` whose branches return different types fails with `branch result types must match` wherever its value is used, including an `if` typed at the REPL prompt: the prompt echoes its value. A branch cannot end in a bare `Result` on any line; handle it with `try` or `catch`. Each branch has its own scope.

### One-line `if` values

`if condition then value else value` is an expression, so it may stand wherever an expression may: an argument, a list element, a record field, a parameter or record default, a `$` text, a binding, or a word's last line:

```zhex
let count = 2
let mark = if count == 1 then "ticket" else "tickets"
print($"{count} {if count == 1 then "ticket" else "tickets"}")
```

`else` is required, both values must have one type, and only the chosen one is worked out. It stands on one line, or goes on inside open brackets as every expression does. Beside an operator, or inside another one, it needs parentheses: `1 + (if a then b else c)`. `elif` does not belong to it; the block form has that.

Only the block form ends a value in `try`, or leaves the word with `return` or `fail`. `then` is a keyword; a record field may still have the name, as for other keywords. The block form does not change, and `zhex fmt` turns neither form into the other.

Inside a `collect` block, an `if`/`elif`/`else` entry conditionally appends entries to the fresh list instead of producing a value: conditions must be `Bool`, and an `if` without `else` contributes nothing when false. A list comprehension uses `if` as a filter clause instead — `[x for x in xs if x > 0]` keeps only combinations whose `Bool` filter holds, and multiple filters evaluate in source order. See [lists and arrays](collections.html#construct-with-collect) and [comprehensions](collections.html#comprehensions).

When the same question is asked of one value — a choice, a `String`, an `Int`, or a `Bool` — `match` states each case once and checks coverage. See [choices and matching](choices.html) and [patterns inside patterns](choices.html#patterns-inside-patterns).

## Repeat a range

`range(start, end)` iterates upward from `start` and stops before `end`. Both bounds are evaluated once. If `start >= end`, the loop body does not run. The iteration name is an immutable `Int`, local to the loop.

A third number is the step: `range(start, end, step)` adds `step` after each pass, and the end is never part of the range — `range(0, 5, 2)` is 0, 2, 4 and `range(3, 0, -1)` is 3, 2, 1:

```zhex
for i in range(10, 0, -1)
    print(i)
```

A step that leads away from the end gives nothing — `range(0, 5, -1)`, `range(5, 0, 1)`, and the default `range(3, 0)` all run zero times. All three numbers are evaluated once, before the first pass. The step must not be 0: a literal 0 fails `range-step` before the program runs, and any other 0 fails `range-step` when the loop is reached. Stepping past the edge of `Int` ends the loop there instead of overflowing.

`range` also stands in a `collect` `for` entry and in a comprehension clause, wherever a list may stand there and also as a later clause — `[n * n for n in range(0, 10)]` — with the same semantics and the 1,000,000-element limit. It is never a value: `let r = range(0, 3)` fails `range-context`, and the hint shows the comprehension form.

```zhex
var total = 0
for n in range(1, 5)
    total = total + n
print(total)
```

This prints `10`. The loop itself has type `Unit`; it does not produce a collection or a final value.

## Stream lines

The other built-in loop forms are `for line in file.stream(path)`, `for line in console.lines()`, and collection iteration. The file form reads one UTF-8 line at a time and binds each chomped line as an immutable `String`:

```zhex
for line in file.stream("examples/text-stats-sample.txt")
    print(text.upper(line))
```

Run that program from the repository root so the sample path resolves.

The loop closes the file when it finishes, including when the body fails. An empty file runs no iterations. A final line without a newline still runs. `file.stream` is not a `collect` entry source or a comprehension clause source. See [files](files.html) for line ending and failure details.

`for line in console.lines()` does the same over standard input, one line per pass until the end of input:

```zhex
for line in console.lines()
    print(text.upper(line))
```

See [console](console.html#read-every-line) for how it shares input with `read-line` and how it fails.

Lists and arrays can also be traversed with `for value in collection`; the same bindings and traversal guards apply to `for` entries inside a `collect` block and to `for` clauses in a comprehension. See [collection iteration](iteration.html) for index and coordinate bindings, traversal order, and mutation rules, and [lists and arrays](collections.html#construct-with-collect) for `collect` and [comprehensions](collections.html#comprehensions).

## Exit early with break and continue

`break` exits the innermost enclosing `while` or `for` loop; `continue` skips the rest of the current pass and moves to the next one. Both are reserved keywords written as their own line:

```zhex
var n = 0
while true
    n = n + 1
    if n == 3
        break
print(int.to-string(n)) # 3
```

`continue` inside a `for` over a list or map keeps the traversal guard held for the next element, and `break` releases it (or closes the `file.stream`) before the line after the loop. Neither may appear outside a loop — the top level or a word body fails `loop-control` — and they carry no value, so `let x = break` is a syntax error. `collect` entries and comprehension clauses take expressions, so a `break` or `continue` there is rejected earlier as a syntax error (`expected-expression`).

## Leave a word early with return

The last line of a word is its result. That is the normal style, and a final `if`/`else` needs no `return`. Use `return` to leave early. Before, a search carried a flag to the last line:

```zhex
word first-negative(values: List<Int>) -> Int
    var found = 0
    for value in values
        if found == 0 and value < 0
            found = value
    found
```

After, the word leaves as soon as it knows the answer:

```zhex
word first-negative(values: List<Int>) -> Int
    for value in values
        if value < 0
            return value
    0
```

`return value` takes a value of the word's success type, and a bare `return` leaves a word whose result is `Unit`. It works inside `if`, `match`, loops, and `catch` handlers, and deferred calls still run. It is rejected at the top level, inside `collect`, and inside a `defer`. A word with no declared result takes its type from its last line and its returns together.

A `while true` loop with no `break` of its own never ends, so as a last line it counts like `return`: a word, an `if` or `match` arm that gives a value, or a `catch` handler that gives a value may end with it and needs nothing after it. A word with no declared result takes its type from the `return`s inside the loop; when none gives a value, the word is `Unit`, as for a server's loop. Only the literal `true` counts; any other condition is an ordinary `Unit` loop. A `break` that belongs to the loop lets it end, so the line after is needed as usual; a `break` inside a nested loop belongs to that loop and does not count. A line after such a loop is checked exactly as a line after `return` is checked.

## Do nothing with pass

`pass` is a statement that does nothing. Use it where a block has to be there but has nothing to do:

```zhex
word report(score: Option<Int>) -> Unit
    match score
        case Option.Some(value)
            print(value)
        case Option.None
            pass
```

`pass` is never a value: a branch that must produce one cannot end in it.

## Clean up with defer

`defer <call>` schedules one cleanup call to run when the enclosing word exits. Arguments are captured when the `defer` executes — omitted word-parameter defaults in a direct deferred word call evaluate there too, not at word exit, while ordinary calls keep lazy defaults — and the call runs last-registered-first — on the normal tail, on an explicit `return`, when a `try` failure propagates out of the word, and when `console.exit` or `console.fail` terminates:

```zhex
word work(path: String) -> Result<Int, Error>
    let f = file.open(path) try
    defer file.close(f)
    let n = text.to-int(file.read(f) try) try
    return ok(n)
```

`file.close(f)` runs however `work` exits, so a caller that catches its failure reads a closed file, not a leaked handle. `console.exit` and `console.fail` run active defers first and keep their exit status.

Every executed `defer` pushes onto the current word's stack, so a `defer` in a loop runs once per iteration at word exit, in reverse order:

```zhex
word sweep() -> Unit
    for i in range(0, 3)
        defer print(int.to-string(i))
    print("after")
```

This prints `after`, then `2`, `1`, `0`. `defer` is word-scoped, not loop-scoped: `break` and `continue` leave the word's defers pending until the word exits. For per-iteration cleanup — closing each file as the loop moves on — extract a helper word that holds the `defer`.

A deferred call must be plain or handled. `defer file.read(path)` yields a `Result` with nowhere to go, so the checker rejects it with `defer-result`; handle the failure with `catch` inside the defer, or call a helper word that returns `Unit`:

```zhex
defer file.write(log-line, "app.log") catch e
    console.err("log write failed")
```

The handler may bind the error and read enclosing bindings; their values are captured when the `defer` executes, not when the handler runs. A plain non-`Unit` result is dropped. `return`, `break`, `continue`, nested `defer`, and `try` inside a defer are rejected at check time, and `defer` takes exactly one call — no block form, no partial, no constructor, and never a binding's right-hand side.

At the top level, `defer` runs at script exit, before an unhandled failure is reported; in the REPL it runs at the end of its entry and never leaks into the next entry. `zhex compile` supports `defer` on both targets — WebAssembly keeps a per-invocation defer stack. WebAssembly fences deferred calls that rely on omitted word-parameter defaults, and deferred built-ins outside the deferable subset (`file.close`, `file.write`, and the thunkable builtins — the text, `bytes.*`, and `buffer.*` words), reporting `not-available-in-build` naming the construct. One WebAssembly limitation applies: a wasm trap cannot unwind, so a runtime trap anywhere in a word with active defers — in the word body or inside a deferred call — aborts without running them; an unhandled top-level `Result` still drains top-level defers before its trap. The Laws exporter fences `defer` as outside its subset.

See the [cleanup example](../examples/cleanup.html), which releases a lock and closes a job file with `defer`, and leaves or skips loop passes with `break` and `continue`.

## Repeat while a condition holds

`while condition` repeats an indented body for as long as its condition holds. The condition must have type `Bool` and is evaluated before each pass, so a false condition runs no passes. A `var` updated in the body drives termination:

```zhex
var n = 1
while n <= 4
    print(n)
    n = n + 1
```

This prints `1` through `4`. The loop is a statement of type `Unit`; it cannot be the right-hand side of a binding or assignment. Use `break` to leave the loop early or `continue` to skip to the next pass. A `while true` loop with no `break` of its own never ends, and as a word's last line it counts like `return`, so nothing after it is needed. A `while` may run forever by design: there is no iteration limit, and the word-call depth limit does not apply to iterations. While a program runs under `zhex run` or the REPL, a first SIGINT or SIGTERM marks cooperative cancellation pending and a second signal while it is still pending force-exits with default signal behavior; a pure `while` loop never reaches a blocking host word, so it stops on the second signal, while an interruptible `read-line` raises the catchable `cancelled` error instead.

Loops and branches can contain calls and flows. See [words and flows](words-and-flows.html) and [values](values.html) for the related type and scope rules.
