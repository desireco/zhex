---
title: Choices and matching
description: Declare a named set of alternatives and handle each case with an exhaustive match.
section: Language
order: 27
---

A choice type defines a fixed set of named alternatives. Each alternative can carry typed values, and a `match` handles the alternatives that a program expects.

```zhex
type Status = choice
    Pending
    Running
    Failed(message: String)

word describe(status: Status) -> String
    match status
        case Status.Pending
            "pending"
        case Status.Running
            "running"
        case Status.Failed(message)
            "failed: " + message

print(describe(Status.Running))
```

`type Name = choice` is followed by indented alternatives. An alternative without fields is constructed without parentheses, as `Status.Pending`. A payload alternative declares typed fields, then is constructed positionally in declaration order, as `Status.Failed("network unavailable")`. Choice values have the declared nominal type; alternatives from different types are distinct. The checker infers the choice type from a qualified constructor or checks it against an annotation or word signature.

## One-parameter choices

A choice can declare one type parameter and use it in alternative payloads:

```zhex
type Maybe<T> = choice
    None
    Some(value: T)

let answer = Maybe.Some(7)
let empty: Maybe<Int> = Maybe.None

word maybe-value(m: Maybe<Int>) -> Int
    match m
        case Maybe.Some(value)
            value
        case Maybe.None
            0

print(maybe-value(answer))
print(maybe-value(empty))
```

The payload of `Maybe.Some(7)` determines `Maybe<Int>`. A nullary alternative carries no value to infer the parameter from, so `Maybe.None` needs an expected `Maybe<T>` type from an annotation, parameter, return type, or surrounding expression. Type arguments can nest, such as `Maybe<List<Int>>`. The built-in `Option<T>` is reserved for map lookups; choose another name for a user choice. Generic words and generic records are not supported.

## Match every case

Use `match value` with an indented list of `case` arms. A case names an alternative and may bind its payload fields:

```zhex
match Status.Failed("network unavailable")
    case Status.Failed(message)
        print "Could not start: " + message
    case Status.Pending
        print "Waiting to start"
    case Status.Running
        print "Already running"
```

The cases must cover every alternative exactly once unless the final arm is `case _`, which handles all remaining alternatives. Use `_` inside a payload pattern to ignore that field, as in `case Status.Failed(_)`, or give a payload field a pattern of its own, as in `case Option.Some(Shape.Square(side))` (see [patterns inside patterns](#patterns-inside-patterns)). A wildcard is allowed at most once and must be last. Missing cases, repeated alternatives, a default after every alternative is already covered, and cases after a wildcard are checker errors. When coverage is incomplete the checker names one form no case matches, as in `no case matches Option.Some(Shape.Circle)`.

Using the `Status` declaration above, a short match can handle one named alternative and use `_` for the rest:

```zhex
word short-label(status: Status) -> String
    match status
        case Status.Failed(_)
            "failed"
        case _
            "not failed"

print(short-label(Status.Failed("network unavailable")))
```

`match` can stand on its own line, be the final statement of a word, or be the entire right-hand expression of a `let` or `var` binding. It evaluates the matched value once. Payload names are immutable bindings scoped to their case body. A `match` on its own line does not read its arms' values, so each arm's last line must be a call or a `Unit` value (`unused-value` refuses a computed value) and the arms may end with different types. A `match` whose value is used — as a word's result or as a binding's value — must have arms that all end with the same type; a case body can end in a `flow`. A branch that does not return can participate in a value-producing match; for example, `console.exit(1)` or `console.fail(message)` can end one branch while the other branches return a value. See [console](console.html) for those operations.

```zhex
let xs = [1]
match Option.Some(3)
    case Option.Some(n)
        list.append(xs, n)
    case Option.None
        print("nothing to add")
print(list.length(xs))
```

When a missing value only needs a fallback, `catch` is shorter than a `match`: `Option.Some(3) catch 0` (see [results](results.html#recover-with-catch)).

This prints `2`. The `match` stands on its own line, so nothing reads what its arms return: one ends with the call `list.append` and the other with `print`.

Choice payload fields cannot contain `Result` values, including through a type argument such as `Maybe<Result<Int, Error>>`. As with record fields, a caught error is an ordinary `Error` value and stores as a payload directly. There are no guards, ranges, or patterns for lists and records in this slice. Choices compare with `==` and `!=` (see [comparing choices](#comparing-choices)), but cannot be printed directly; match them and print the selected payload values.

## Match on numbers and truth values

A match on `Int` compares whole numbers in every spelling — decimal, `0x`/`0o`/`0b` with `_` separators, negative ones too — and needs a final `case _` because no finite set of cases covers every number. A match on `Bool` needs `true` and `false`, which together cover everything, or a final `case _`. Numbers and truth values can share a case with a comma, and they never bind payloads:

```zhex
word describe(status: Int) -> String
    match status
        case 200, 204
            "fine"
        case 404
            "not there"
        case _
            "something else"

word label(flag: Bool) -> String
    match flag
        case true
            "on"
        case false
            "off"

print(describe(204))
print(label(true))
```

This prints `fine` and `on`. A repeated number or truth value is an error, as is a case that is not a whole number or `true`/`false` on that subject.

## Patterns inside patterns

A payload pattern may itself be a literal or a variant with patterns for its fields, one level per alternative. A name inside binds that value, `_` ignores it, and the same subject evaluates once:

```zhex
type Shape = choice
    Empty
    Circle
    Square(side: Int)

word area(found: Option<Shape>) -> Int
    match found
        case Option.Some(Shape.Square(side))
            side * side
        case Option.Some(_)
            0
        case Option.None
            -1

print(area(Option.Some(Shape.Square(3))))
```

This prints `9`. A text or a number can stand inside too: `case Option.Some("y")` matches an `Option<String>` holding `"y"`, and several payload patterns without names may share a case, as in `case Option.Some(true), Option.Some(false)`. A pattern that binds a name still stands alone in its case. The checker knows whether the arms cover everything and names one form that is missing — `no case matches Option.Some(Shape.Circle)` — and refuses a case an earlier one already covers, because it can never be reached.

## Comparing choices

Two choices are equal when they are of the same type and alternative and every payload value is equal; a nullary alternative equals itself and differs from every other alternative. The comparison is structural — the values inside, not which binding they came from — and it is the same comparison `check.equal` makes:

```zhex
type Status = choice
    Waiting
    Done(note: String)

let a = Status.Done("shipped")
print(a == Status.Done("shipped"))
print(a == Status.Done("queued"))
print(Status.Waiting == Status.Waiting)
print(Status.Waiting != Status.Done("shipped"))
```

This prints `true`, `false`, `true`, and `true`. Two different choice types cannot be compared even when their alternatives look alike (`operand-types`), because choices are nominal. A payload that cannot be compared — a word, an open file, a process, a lock, a net handle, a `Buffer`, or an `Error` — fails `compare-type` before the program runs, with a hint naming the field and its type. Lists, arrays, sets, maps, records, `Option`, and `Json` in payloads compare the same way.

## Match on text

A `String` match compares each quoted case with the subject exactly. Several string literals can share a case, separated by commas. Include a final `case _` because a finite set of literals cannot cover every string. The subject is evaluated once, the first matching arm runs, and the default handles every other value. Numbers and truth values match too — see [match on numbers and truth values](#match-on-numbers-and-truth-values).

```zhex
word describe(name: String) -> String
    match name
        case "Ada", "A. Lovelace"
            "found"
        case "Bob"
            "bob"
        case _
            "other"

print(describe("Ada"))
print(describe("Bob"))
print(describe(""))
```

This prints `found`, `bob`, and `other`. Cases are string literals only; spaces and Unicode are preserved, and escapes are decoded before exact comparison. `case ""` matches empty text. Text cases bind no payload, and repeated literals are errors. `case _` may be the only arm and must be last. Used matches follow the same arm result rules as choice matches; a match on its own line follows the ordinary statement-arm rules.

## Ask for one form with is

`value is pattern` is `true` when the pattern fits. In the condition of an `if`, `elif` or `while`, the names in the pattern can be used after `and` and in the body:

```zhex
type Saved = record
    name: String
    folder: String

word load(name: String) -> Option<Saved>
    if name == "ada"
        return Option.Some(Saved(name, "/home/ada"))
    Option.None

if load("ada") is Option.Some(saved) and saved.folder != ""
    print(saved.folder)
if load("bob") is Option.None
    print("no bob")

let known = load("ada") is Option.Some(_)
print(known)
```

This prints `/home/ada`, `no bob`, and `true`. The pattern is one that can stand after `case`, so it works for every choice, for texts, numbers and truth values. The names do not exist in `else`, after `or`, or under `not`; write `_` there. A filter gives its names too: `[found.name for name in names if load(name) is Option.Some(found)]`.

`match` tells you when a form is missing, and `is` does not. Use `match` to handle every form, and `is` when only one matters. To leave a word when an `Option` is empty, use `catch` with a `return` in its block. `is` is no reserved word, so a value or a field can still have that name.

## Comparing options

`==` and `!=` work on `Option<T>` when they work on `T`: `Option.None` equals `Option.None` and differs from every `Option.Some`, and two `Option.Some`s compare their values. Options inside inline records, records inside options, and nested options compare the same way. Use it when the only question is whether an option holds a known value; use `is` or `match` when you need the payload.

```zhex
let ages = {"Ada": 36}
print(ages["Ada"] == Option.Some(36))
print(Option.None != ages["Morgan"])
```

This prints `true` and `false`. Either side gives `Option.None` its type. `Option.None == Option.None` has no type to take and is an error, as is comparing an `Option<Int>` with an `Option<String>`. A plain value is not an option: write `env.get("OS") == Option.Some("Windows_NT")`, not `== "Windows_NT"`. A payload that cannot be compared, such as a `Buffer`, fails `compare-type`; lists, maps, records, choices, and `Json` compare inside an `Option` just as they do on their own.

Imported choices use the module-qualified type and alternative names, for example `model.Status.Pending` and `model.Status.Failed("offline")`. All alternatives share their parent type's module visibility. A module's public signatures cannot expose a private choice type.

Related guides: [records and named types](records.html), [values and bindings](values.html), and [results and error handling](results.html).
