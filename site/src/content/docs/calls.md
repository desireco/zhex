---
title: Calls and defaults
description: Call words with parentheses or simple comma-separated arguments, and understand where the shorthand applies.
section: Language
order: 32
---

Zhex accepts both parenthesized calls and a short form for simple word calls. The parenthesized form remains available everywhere it was before.

```zhex
word greet name: String = "Ada"
    "Hello, " + name

word add(left: Int, right: Int) -> Int
    left + right

word seven
    7

let default-greeting = greet
let named-greeting = greet "Grace"
let parenthesized-sum = add(1, 2)
let bare-sum = add 1, 2
let answer = seven

print default-greeting
print named-greeting
print parenthesized-sum
print bare-sum
print answer
print 1 + 1
print(add(-1, 2))

let values = [8, 5]
print(values[0] - values[1])
```

This prints `Hello, Ada`, `Hello, Grace`, `3`, `3`, `7`, `2`, `1`, and `3`, each on its own line. The complete source is also available as [calls.zhex](../examples/calls.html).

## Word headers and calls

A word header may write parameters without parentheses: `word add left: Int, right: Int`. The existing form `word add(left: Int, right: Int)` remains valid. A zero-parameter word may be written without empty parentheses:

```zhex
word answer
    42

let value = answer
print value
```

At a complete expression boundary, an accessible word name with no following arguments calls the word with zero supplied arguments. A local value with the same name resolves as a value. Thus `let answer = answer` can call the word only when there is no binding named `answer` already in scope.

For one or more arguments, commas mark the argument boundaries: `add 1, 2` is equivalent to `add(1, 2)`. Each comma-separated argument is an ordinary expression. The short form can be a complete statement, a full right-hand side of a binding or assignment, the final expression in a word body, or a flow step. It does not turn whitespace into a general argument separator: `add 1 2` is invalid.

In a flow, the current value is the first argument and the short-form arguments follow it:

```zhex
word add(left: Int, right: Int) -> Int
    left + right

flow 4
    add 2
    print
```

The `add 2` step is equivalent to `add(4, 2)`, so this prints `6`.

## Explicit partial application

Use `_` in an argument position to leave that argument for later. Each hole becomes a required parameter of the resulting function, in left-to-right order. Every other required argument must be supplied now: `add 5` is a missing-argument error, not an automatic partial. A short-form partial names every parameter the same way, one hole or value each: `add _, _` leaves both for later, and `add _` is reported at the partial as `add requires 2 arguments, found 1`. `_` is a slot on its own, not an anonymous function body. Supplied arguments are evaluated once, from left to right, and captured when the partial is created:

```zhex
word add left: Int, right: Int -> Int
    left + right

let plus-five = add _, 5
let five-plus: (Int) -> Int = add 5, _
print plus-five(7)
let result = five-plus 7
print result
```

This prints `12` twice. The first partial leaves the left argument open; the second leaves the right argument open. The optional `(Int) -> Int` annotation describes the one argument still required. A function value can use either call form, and explicit parentheses remain useful in nested expressions.

A partial can also be a flow step, or keep a defaulted parameter deferred until invocation:

```zhex
word add left: Int, right: Int -> Int
    left + right

word append-and-count(item: Int, values: List<Int> = []) -> Int
    list.append(values, item)
    list.length(values)

let plus-five = add _, 5
let add-to-fresh-list = append-and-count _

print add-to-fresh-list(1)
let next-length = add-to-fresh-list 2
print next-length

flow 7
    plus-five
    print
```

This prints `1`, `1`, and `12`. Each invocation gets a new empty list because the default is evaluated when the partial is called. The [partial application example](../examples/partials.html) also shows a captured integer value: rebinding its original `var` does not change the value the partial captured.

## Pass a word on

Where a value is passed on, the bare name of a word stands for the word itself: as an argument, an element of a list or a map, or a field of a record. A word without parameters is passed the same way:

```zhex
word hello()
    print("hello")

word double(n: Int) -> Int
    n * 2

word run-twice(action: () -> Unit)
    action()
    action()

run-twice(hello)
print(text.join(["a", "b"] |> list.map(text.upper), " "))
for step in [double, double(_)]
    print(step(4))
```

This prints `hello` twice, then `A B`, and `8` twice: `double` and `double(_)` are the same word here. A parameter with a default may be left out, as in `greet(_)`, unless the place asks for it. A word that can fail is passed like any other, and fails when it is called.

A line or a binding of its own still calls: `let answer = seven` keeps the result of `seven`. To keep the word itself, declare its type or write the open arguments:

```zhex
word seven() -> Int
    7

word double(n: Int) -> Int
    n * 2

let later: () -> Int = seven
let twice = double(_)
print(twice(later()))
```

This prints `14`. A declared type does the same for a parameter's default, a record field's default, and the last line or `return` of a word that gives a function. If calling the word gives the declared type already, it is called.

A local name comes first, so inside `word double-all(double: Int)` the name `double` is the number. A built-in such as `list.length` that works on many types takes its type from the place it goes to; where nothing tells it, the checker asks for one. `range`, `file.stream`, `console.lines`, `fail` and the `check` words cannot be passed on.

### Constructors

The constructor of a record or a choice is passed on like a word, whole or with some fields given:

```zhex
type Point = record
    x: Int
    y: Int

type Shape = choice
    Square(side: Int)
    Empty

let points = list.map([1, 2], Point(_, 0))
let shapes = list.map([1, 2], Shape.Square)
let found: (Int) -> Option<Int> = Option.Some
print(points[1].x + list.length(shapes) + (found(5) catch 0))
```

This prints `9`. Record fields may be named, as in `Point(y: _, x: 1)`, and a field that is left out takes its default each time. An alternative without fields, such as `Shape.Empty`, stays a value. `Option.Some` takes its type from the place it goes to.

## Call a word out of a value

A word that a list, a record or a call gives you can be called in place, with parentheses:

```zhex
type Step = record
    name: String
    run: (Int) -> Int

word double(n: Int) -> Int
    n * 2

word add(left: Int, right: Int) -> Int
    left + right

word adder(more: Int) -> (Int) -> Int
    add(more, _)

let steps = [Step("double", double), Step("add ten", adder(10))]
for step in steps
    print(step.name + ": " + step.run(4))
print(steps[0].run(5))
print(adder(1)(2))
```

This prints `double: 8`, `add ten: 14`, `10` and `3`. The value is worked out first, then the arguments. As with a word held in a name, the arguments take no names and there are no defaults. The opening parenthesis stands in the same line; a line that begins with one is a line of its own.

`step.run(4)` calls the field only where `step` is a value. The name of a module or a namespace keeps its meaning, so `text.trim(text)` calls the built-in also beside a parameter called `text`. `record.with(...)` always gives a changed copy; a field that is called `with` is called through a name. A map gives an `Option`, so take the word out first: `let run = table["a"] catch double(_)`.

## Read a field

`_.name` is a function of one record that gives its field. It saves a word of its own where only a field is read:

```zhex
type Owner = record
    name: String

type Ticket = record
    number: Int
    owner: Owner

let tickets = [Ticket(2, Owner("Bo")), Ticket(1, Owner("Ada"))]
let sorted = list.sort-by(tickets, _.number)
print(text.join(list.map(sorted, _.owner.name), ", "))
```

This prints `Ada, Bo`. The type of the record comes from where the function goes; where nothing tells it, annotate the name: `let key: (Ticket) -> Int = _.number`. Nothing goes on from such a function: `_.number + 1` and `_.name == "x"` are refused, and need a word.

## Built-in calls and function types

Built-ins with a fixed signature can also be partially applied. A contextual function annotation can resolve an overloaded operation such as `print`:

```zhex
let show: (Int) -> Unit = print _
show 7
```

This prints `7`. The annotation resolves `print`'s overload here. Whole-program call constraints can also do so without an annotation, as in `let show = print _` followed by `show 7`; if neither annotation nor call sites determine a type, the checker reports ambiguity. A partial of `text.replace` can infer its remaining argument types from the operation and supplied arguments. The [partial application example](../examples/partials.html) also includes `list.append _, 1`.

Collection intrinsics that normally return plain values keep that mode when partially applied. The function created by `list.append _, 1` returns the list it grew when invoked; adding `try` at invocation cannot switch it to a checked `Result`. To make a fallible function, put the intrinsic's checked form inside an ordinary word and partially apply that word:

```zhex
word append-checked(values: List<Int>, item: Int)
    list.append(values, item) try

let append-one = append-checked _, 1
let values: List<Int> = []
append-one(values) try
print(list.length(values))
```

Here the intrinsic's `try` selects its checked form inside `append-checked`, so the partial's invocation returns a `Result` that its caller handles.

Loop-only `range`, `file.stream`, and `console.lines`, special reporter registration `error.set-reporter`, and the non-returning `console.exit` and `console.fail` are not partial targets either; call them directly where they are valid.

Function types are monomorphic arrows with a fixed argument tuple, such as `(Int) -> Unit`, `(String, Int) -> String`, or an inline named record parameter/result such as `((cols: Int, rows: Int)) -> Int` (written `(cols: Int, rows: Int) -> Int` in source for one parameter, normalized to the double-parenthesized form). They can annotate bindings and parameters, and can be passed to words, returned from words, used in flows, or stored in lists, records, and choices. A function's result type may be a `Result` to describe a failure that will occur when it is invoked; a `Result` cannot be an argument or a captured value. Function values cannot be printed, compared directly, or encoded as JSON. Caught errors are ordinary `Error` values: capture them directly for a function that accepts `Error`.

## Handling a fallible call

A `try` or `catch` binds where written: postfix on a call, it guards that call; written on an argument inside a bare call, it guards that argument. Guard a whole bare call by parenthesizing it and postfixing the guard:

```zhex
word add(left: Int, right: Int) -> Int
    left + right

let parsed = text.to-int("4") try
let total = add(1, text.to-int("2") try)
let fallback = text.to-int("bad") catch problem
    3

print(parsed)
print(total)
print(fallback)
```

This prints `4`, `3`, and `3`. In the first binding, `try` guards the whole `text.to-int` call. In the second, it guards only that argument. A `catch` block can also supply a fallback for a parenthesized call.

A partial of a fallible word does not run that word when the partial is created. Its function result type carries the `Result`, so handle the failure at invocation:

```zhex
word parse(raw: String)
    text.to-int(raw) try

let parse-later = parse _
let value = parse-later("8") try
let fallback = parse-later "bad" catch problem
    print(error.code(problem))
    3

print value
print fallback
```

This prints `8`, `text-to-int`, and `3`. `try` on an explicitly supplied capture argument belongs to partial creation; the partial's own `try` is invalid because it is not a `Result` until invocation.

## Keep parentheses for nesting and ambiguity

Arguments retain normal operator precedence. For example, `print 1 + 1` calls `print` with the result of `1 + 1`. When a call is nested in another expression, keep the nested call parenthesized, as in `print(add(1, 2))`. Whitespace alone does not tell the parser which nested call owns the arguments.

Parentheses also make ambiguous first arguments clear. Write `display(-1)` for a negative argument, or `first([7, 8])` for a list literal argument. Existing indexing remains indexing: `values [0]` still means the first element of `values`, not a call passing `[0]`.

## Named arguments

Every word parameter can be named, with or without a default, in a parenthesized call. Positional arguments come first, in order; named arguments follow in any order:

```zhex
word greet(name: String, greeting: String = "Hello", mark: String = "!") -> String
    $"{greeting} {name}{mark}"

print(greet("Ada", mark: "?"))
print(greet(mark: "!", name: "Ada"))
print(greet(greeting: "Hi", name: "Ada"))
```

This prints `Hello Ada?`, `Hello Ada!`, and `Hi Ada!`. `greet(mark: "?", "Ada")` is refused because a positional argument follows a named one. A defaulted parameter left out in the middle gets its default: `greet("Ada", mark: "?")` uses `"Hello"` for `greeting`. A parameter without a default must be supplied; a missing one is refused with its name. A parameter supplied twice, by position and by name or by name twice, is refused at the second place, and an unknown name is refused with the closest parameter name as a hint.

Supplied arguments are worked out in the order written, then omitted defaults in parameter order. The same rule applies to words of modules, built-ins (`file.make-folder(path, parents: true)`, `file.write(contents, path, append: true)`), and record constructors (`Point(1, y: 2)`). In a flow the passed value is the first positional argument, so `flow "Ada"` then `greet(mark: "?")` calls `greet("Ada", mark: "?")`. Partials accept names too: `greet(_, mark: "?")` and `greet("Ada", mark: _)`; the default stays deferred until invocation.

A word held in a name has a function type without parameter names, so calling it takes positional arguments only; the message says so. The bare form without parentheses takes no names, and `zhex fmt` neither adds nor removes them. Record constructors, choice alternatives, and `with` differ only where stated on the [records page](records.html): constructors follow the same rule, choice alternatives stay positional, and `with` takes named fields only.

A word default can supply omitted defaulted parameters; see [words and flows](words-and-flows.html#default-parameters) for evaluation order and scope.
