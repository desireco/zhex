---
title: Records and named types
description: Declare nominal record types with typed fields, defaults, and positional or named construction.
section: Language
order: 25
---

A record gives a named type to a fixed set of typed fields. It is one of Zhex's named-type forms; a record declaration is not another spelling for a type alias.

```zhex
type Customer = record
    name: String
    age: Int

word display-name(customer: Customer) -> String
    customer.name

let ada: Customer = Customer("Ada", 36)
let ada-by-name = Customer(age: 36, name: "Ada")
print(display-name(ada))
print(display-name(ada-by-name))
```

Construct a record positionally in declaration order, with field names in any order, or with positional arguments first and named fields after:

```zhex
type Settings = record
    retries: Int = 3
    verbose: Bool = false

let defaults = Settings()
let verbose = Settings(verbose: true)
print(defaults.retries)
print(verbose.retries)
print(verbose.verbose)
```

This prints `3`, `3`, and `true`. Required fields come first; defaulted fields may be omitted, including one in the middle when a later field is named. Record constructors follow the same named-argument rule as words: positional arguments first in field order, named fields after in any order, each field supplied once, and a missing required field refused with its name. Choice alternatives remain positional. A named record constructor can be a flow seed, as in `flow Settings(verbose: true)`; flow steps receive the current value as their positional first argument, and named arguments after it, as `flow 1` then `Point(y: 2)` for `Point(x: Int, y: Int)`. The checker verifies constructor arguments and field reads. Field paths may be nested, and an indexed read and a field read mix freely in one postfix chain: `space.bytes[i].x` reads the field of an element and means the same as naming the intermediate first. Record fields are immutable after construction. Record types are nominal: two record declarations with the same fields still name distinct types. Type names cannot collide with a word or another type in the same module. You can use a declared record type in binding annotations, word signatures, and other field declarations; `let` and `var` infer the type as before. Recursive record declarations, including cycles through collections, are not supported.

An explicit annotation can be written on a binding as `let name: Type = expression` or `var name: Type = expression`. An annotation checks the value against the declared type; it does not convert the value.

## Field defaults

Give trailing fields a default to omit them from a constructor call:

```zhex
type Settings = record
    retries: Int = 3
    verbose: Bool = false

let defaults = Settings()
let positional = Settings(5)
let named = Settings(verbose: true)
print(defaults.retries)
print(positional.retries)
print(named.retries)
print(named.verbose)
```

Required fields must precede defaulted fields. Positional fields come first and named fields follow in any order; a defaulted field in the middle may be skipped by naming a later field. Each field can be supplied only once. Explicit arguments evaluate once in source order; omitted defaults then evaluate in field declaration order, in the type's defining module, each time a record is constructed. Defaults cannot refer to caller bindings or other fields and cannot propagate a Result. Fresh list or map expressions create independent collections; explicitly supplied collections keep their shared identity.

## Changing a field with `with`

`record.with(field: value, ...)` answers the same record with those fields changed. The record it is called on stays as it is, so a state can move one field at a time:

```zhex
type Land = record
    phase: String
    step: String = ""
    moves: Int = 0

let at = Land(phase: "plan")
let next = at.with(phase: "push")
let later = next.with(step: "check", moves: next.moves + 1)
print(next.phase + "," + next.step + "," + next.moves)
print(later.phase + "," + later.step + "," + later.moves)
```

This prints `push,,0` and `push,check,1`. The receiver may stand wherever a field can be read — a name (`at.with(phase: "push")`), a call (`made().with(phase: "x")`), an indexed element (`items[0].with(cost: 6)`), a field (`state.turn.with(cost: 3)`), or one after the other (`at.with(phase: "push").with(step: "check")`). Inline named records have it too (`point.with(cols: 90)`), as do records of another module. It is an expression like a constructor call and spans lines the same way.

Named fields only, at least one, each once, each with the field's type: an empty list or `Option.None` value takes its type from the field, and `try` and `catch` work in a value as they do in a constructor. The record evaluates first, once; then the values in the order they are written. Fields not named keep their values — defaults are not evaluated again, and a list or map in such a field is the same one as before. Changing a field of a field writes the outer change first: `at.with(turn: at.turn.with(cost: 3))`.

The mistakes get the constructor's codes at the place of the mistake: an unknown field fails `unknown-name` naming the record type with a did-you-mean hint, a wrong value type fails `argument-type` naming the field, a field given twice fails `duplicate-name`, a value without a name or `at.with()` fails `argument-type`/`argument-count`, and `with` on something that is not a record fails `argument-type` naming its type. `with` cannot be partial (`_.with(...)` or `at.with(phase: _)`), is refused as a flow step, and is refused in a `const` like other calls. A record may have a field named `with`; `x.with` without parentheses still reads it.

## Keyword field names

A field may be named by any keyword, so a record can match the data it reads:

```zhex
type Message = record
    type: String
    content: String

let message = Message(type: "text", content: "hi")
print(message.type)
let pair = (type: "text", for: 2)
let (type: kind, for: count) = pair
print(kind)
print(count)
```

This prints `text`, `text`, and `2`. That covers nominal and inline record fields and named constructor arguments, and `json.decode`, `json.encode`, and `xml.decode` use the plain name. Keywords stay reserved for words, parameters, bindings, types, modules, and choice alternatives and their payloads. Destructuring a keyword field needs the renaming form, because the keyword cannot be a binding's name.

## Type aliases

An alias gives an existing type another name without creating a new type or constructor:

```zhex
type Names = List<String>
let names: Names = ["Ada"]
print(list.length(names))
```

Aliases work in annotations and signatures, can refer forward to other types, and follow module privacy rules. Cycles and generic alias declarations are rejected. An alias cannot hide a Result obligation.

Collections can be fields, and a record stores their shared reference. A `let` name cannot be rebound, but a collection referenced by that name can still be changed through its collection operations. See [lists and arrays](collections.html) and [maps](maps.html). Records and supported nested collection values can be encoded as JSON; see [JSON](json.html). Record fields cannot contain `Result` values; a caught error is an ordinary `Error` value and stores in an `Error` field directly.

An underscore-prefixed type is private to its module. An imported module's public word signatures, public constants, public record fields, choice payloads, and inline named record fields cannot expose a private type, including inside `List`, `Array`, `Map`, or `Result` types. Public types are qualified at the import site; types declared in the module use their local name:

`people.zhex`:

```zhex
type Customer = record
    name: String

word make(name: String) -> Customer
    Customer(name)
```

`main.zhex` in the same directory:

```zhex
use people

let ada: people.Customer = people.Customer("Ada")
let grace = people.make("Grace")
print(ada.name)
print(grace.name)
```

Run `zhex run main.zhex` from that directory to print `Ada` and `Grace`.

## Inline named records (labeled tuples)

When a few paired values do not need a named domain type, an inline named record gives every field a name without a top-level declaration:

```zhex
word size() -> (cols: Int, rows: Int)
    (cols: 80, rows: 24)

let window = size()
print(window)
let (cols: w, rows: h) = window
print(w + h)
print(window == (rows: 24, cols: 80))
```

This prints `(cols: 80, rows: 24)`, `104`, and `true`. Type and value syntax require 2 or more `name: Type` / `name: value` fields (trailing commas and multiline forms work inside `()`); zero- or one-field forms fail `inline-record-arity`, and `(x)` remains grouping. Field names follow ordinary Zhex identifier rules and may be keywords (see [keyword field names](#keyword-field-names)).

**Structural identity and canonical order.** Two inline named records are the same type iff they have the same field names and field types. Field order in source is not part of identity: `(rows: Int, cols: Int)` and `(cols: Int, rows: Int)` are identical, including across modules, and `(rows: 24, cols: 80)` has canonical type `(cols: Int, rows: Int)`. All rendering — `words`, `zhex doc`, LSP hover, REPL echo, `print`, and const values — uses canonical lexicographic field-name order. Field expressions evaluate once in source order, then fields are stored canonically. A transparent alias such as `type Size = (cols: Int, rows: Int)` normalizes to the inline type and is not a constructor. A function type taking one inline record may be written `(cols: Int, rows: Int) -> Bool`, which normalizes to `((cols: Int, rows: Int)) -> Bool`; multi-parameter function types use outer parentheses, and `(Int, Int) -> Bool` remains the two-parameter function type.

**Field access and destructuring.** Read fields with ordinary dot access (`window.cols`, `outer.inner.x`); an unknown field fails `unknown-name` with `type (cols: Int, rows: Int) has no field "col"` and a did-you-mean hint. An update is `window.with(cols: 90)`, the record-update rule below. `let (cols, rows) = window` binds immutable names by field name — never positionally — and `let (cols: w, rows: h) = window` renames. Every field must be named exactly once; partial patterns, `_`, nested patterns, `var` patterns, annotations, and destructuring in `for`, `match`, parameters, or `const` are rejected. Missing/unknown fields and a non-inline RHS fail `argument-type`; duplicate fields or bound names fail `duplicate-name`. Inline records flow as one value and are never implicitly splatted.

**Fields and operations.** Inline fields may hold any non-`Result` type — scalars, collections, maps, sets, temporal values, `Json`, nominal records/choices, functions, and nested inline records. A `Result` field fails `unhandled-result` (`a Result cannot be stored in an inline record`). Inline records nest inside `Option`, `Result`, `List`, `Array`, `Map`, nominal records, and choice payloads. `==`/`!=` compare equality-capable inline records recursively — `Int`, `Bool`, `String`, `Bytes`, `Json`, and records, choices, lists, arrays, sets, maps, and `Option`s built from them; a field type that cannot be compared fails `compare-type` with a hint naming the field, and ordering stays `Int`-only. `check.equal`/`check.not-equal` compare them deeply inside all supported containers and report paths like `.cols`. `print` formats them as `(cols: 80, rows: 24)` with strings quoted and booleans lowercase, recursively. `const` folds inline records when every field is deeply immutable. JSON and XML reject inline named records at any nesting depth in v1 — use a nominal record or `Json` tree for serialization. Private nominal types inside public inline fields fail `private-use`. Inline records compile on native and WebAssembly targets with no new fence, and Laws export fences them (`laws: inline named record type ...`).

## Comparing records

Two records of the same type are equal when every field is equal, and `!=` answers the opposite. The comparison looks at the values in the records, not at which binding they came from, and it is the same comparison `check.equal` makes:

```zhex
type Point = record
    x: Int
    y: Int

let here = Point(1, 2)
let same = Point(1, 2)
let there = Point(2, 1)
print(here == same)
print(here != there)
print([here, there] == [Point(1, 2), Point(2, 1)])
```

This prints `true`, `true`, and `true`. A field that cannot be compared — a word, an open file, a process, a lock, a net handle, a `Buffer`, or an `Error` — fails `compare-type` before the program runs, with a hint naming the field and its type. Two different record types cannot be compared even when their fields look alike (`operand-types`), because records are nominal. `print` formatting is still not defined for nominal records; read fields or build a specific string when displaying one.

Related guides: [values and bindings](values.html), [words and flows](words-and-flows.html), and [lists and arrays](collections.html).
