---
title: Values and operators
description: Reference Zhex value types, bindings, module constants, lexical scope, operators, and checked integer arithmetic.
section: Language
order: 20
---

Every expression has a checked type. Local binding types are inferred from their initial value unless an explicit `let name: Type = value` or `var name: Type = value` annotation is supplied. Word parameter and return annotations are optional when the body and same-program calls determine one concrete type; add annotations when inference is ambiguous. Zhex has no implicit conversions. One exception exists — the string-context Int exception: `+` concatenates when exactly one operand is `Int` and the other is `String` (the Int renders as `int.to-string` does, chains associate left to right, and two `Int` operands still add numerically), and `print` accepts an `Int` directly. `Bool` and every other type stay strict in these positions, and no other position converts.

## Types

| Type | Values and use |
| --- | --- |
| `Int` | Signed 128-bit integers. Integer literals carry an optional base prefix — `0x` hex, `0o` octal, `0b` binary — and `_` separators between digits (`0xFF`, `0o600`, `0b1010_0101`, `10_000_000`); both fold to the same `Int` as the decimal spelling. |
| `Bool` | `true` or `false`. |
| `String` | Valid UTF-8 text. |
| `Bytes` | Immutable byte sequence — the binary twin of `String`, one byte per byte, 64 MiB cap, no literal syntax. Supports `==`/`!=`, `check.equal`, `const`, indexing/slicing, and `print` as `bytes(length)`. See [Bytes](bytes.html). |
| `Unit` | The result of statements such as assignment, loops, and `print`. |
| Temporal values | `Date`, `Time`, `Duration`, `Instant`, `TimeZone`, and `ZonedDateTime` represent distinct calendar and elapsed-time concepts. See [dates and time zones](temporal.html). |
| `Buffer` | A mutable byte-backed accumulator for text and binary data, with line views over its bytes. See [buffers](buffers.html). |
| `File` | An open file handle. See [files](files.html). |
| `NetResponse` | One completed HTTP response: cached status and headers plus its body stream handle. See [network](net.html). |
| `NetStream` | The body-only stream handle of a response. See [network](net.html). |
| Result values | Input and parsing operations return `Result<T, E>`; selected collection operations also offer checked forms. User word success types may be inferred from the body or declared with a return annotation; an escaping `try` makes the checker infer the effective Result signature. Explicit `Result<T, E>` signatures remain supported, but Results cannot be word parameters, ordinary values, or discarded; handle them immediately with `try` or `catch`. User-defined error types are not supported. See [results](results.html). |
| Records | Nominal named types with typed, immutable fields. Two records of the same type compare with `==`/`!=` when every field can; they cannot be printed directly. See [records](records.html). |
| Inline named records | Structural product values with 2+ explicitly named fields, such as `(cols: Int, rows: Int)`. Identity is structural regardless of field order (canonical lexicographic order); fields are read by name or destructured with `let (cols, rows) = ...`; equality-capable when every field is, printable recursively, and const when every field can be. See [records](records.html#inline-named-records-labeled-tuples). |
| Choices | Nominal named types with a fixed set of alternatives and optional typed payloads; a choice can declare one type parameter. Use exhaustive `match` to select a case; choices compare with `==`/`!=` when every payload can, and cannot be printed directly. See [choices and matching](choices.html). |
| `List<T>` / `Array<T>` | Homogeneous, shared mutable collections; lists build from literals, `collect` blocks, and comprehension expressions. Lists and arrays compare with `==`/`!=` by length or shape and equal elements in order when the elements can; they cannot be printed directly. See [lists and arrays](collections.html). |
| `Map<K, V>` | Shared mutable key/value collection with insertion-ordered iteration. Keys are `String`, `Int`, or `Bool`; lookup returns built-in `Option<V>`. Maps compare with `==`/`!=` by the same keys and values whatever their order when the values can; they cannot be printed directly. See [maps](maps.html). |

`Buffer`, `File`, `Lock`, `NetResponse`, `NetStream`, `NetListener`, `NetRequest`, and `NetResponseWriter` are resource values. They are not copied when a name is bound, cannot be compared with `==` or `!=`, and are not accepted by `print`.

The [JSON codec](json.html) supports typed records, lists, string-keyed maps, and `Option` values in addition to `Int`, `Bool`, and `String`.

## Bindings and scope

`let` creates an immutable binding. `var` creates a binding that can later be assigned a value of the same type:

```zhex
let greeting = "Hello"
var count = 0
count += 1
print(greeting + " " + int.to-string(count))
```

`count += 1` and `count -= 1` change what a name holds, without writing the name twice. `+=` also joins texts, and both work for a place in a list or an array:

```zhex
var total = 10
total += 5
total -= 3 - 1
var line = "total"
line += ": " + total
let counts = [0, 0]
counts[1] += 1
print(line)
print(counts[1])
```

This prints `total: 13` and `1`. The right side is one value: `total -= 3 - 1` takes away `2`. It may use `try`, a fallback after `catch`, `if ... then ... else ...` or a one-line flow; a value that needs a block gets a name first. The place is worked out once, so its brackets hold no call. A place in a map may have no value yet, so write the fallback: `ages[name] = (ages[name] catch 0) + 1`. There is no `*=` or `++`, and an update is a line of its own, never a value.

Bindings live in lexical block scope. A nested block may shadow an outer name; two bindings with the same name in one scope are an error. Word parameters are immutable. `let` can also destructure an inline named record by field name: `let (cols, rows) = size` or with renames `let (cols: w, rows: h) = size`; every field must be named exactly once, the RHS evaluates once, and the bindings are immutable. Destructuring is `let`-only and flat — no partial patterns, `_`, nested patterns, annotations, or `var` patterns. A word does not capture top-level local bindings; pass values through parameters instead.

An `if`, `match`, or `flow` block may supply the entire right-hand side of a `let`, `var`, or assignment — to a name or an indexed place, `xs[0] = ...`; a `collect` block is the same whole-right-hand-side form (also a word tail and REPL entry) and builds a fresh `List<T>` from its entries. A comprehension `[element for x in xs if p]` is an ordinary expression rather than a block, so it can appear wherever a list literal can — including binding and assignment right-hand sides, call arguments, and nested expressions — and lowers to the same `collect` semantics. See [words and flows](words-and-flows.html), [lists and arrays](collections.html#construct-with-collect), and [comprehensions](collections.html#comprehensions).

## Module constants

`const name = expr` or `const name: Type = expr` declares a top-level compile-time constant visible to every word in the file:

```zhex
## Maximum retry attempts for a request.
const max-retries = 3
const banner: String = "Retries: " + max-retries
```

`const` is allowed only at file top level; placing it inside a word or block is a `const-location` error. Assigning to a constant is an `immutable-name` error, and word parameters, `let`/`var` bindings, loop bindings, `match` arm bindings, and `catch` bindings cannot shadow a module constant (`duplicate-name`).

A constant holds `Int`, `Bool`, `String`, `Bytes`, a word, and lists, maps, records and choices of those. `Array` and `Set`, which have no literal, resources (`Buffer`, `File`, `NetResponse`, `NetStream`), `Unit`, `Result`, and `Error` are rejected (`const-type`).

A list or map in a constant is a fixed table. Every use of it gives a copy of its own, so the constant never changes:

```zhex
const days = ["mon", "tue", "wed"]
const ages = {"Ada": 36, "Bob": 41}
const none: List<Int> = []

for day in days
    print(day)
print(ages["Ada"] catch 0)

let mine = days
list.append(mine, "thu")
print(list.length(mine) + " " + list.length(days))
```

The last line prints `4 3`. Changing the constant itself, as in `list.append(days, "thu")` or `days[0] = "x"`, is an `immutable-name` error: name a copy with `let` first. An empty list or map needs the constant's type. Code that only reads, such as an index, a loop or `list.contains`, makes no copy. A word of your own that receives the constant and changes it changes its copy.

A constant can also hold a word: a partial with constant arguments, or a word by its name alone, as in `const twice = double`, when the types at the word are written. Records and choices with such a field can be constants too, so a module can offer a set of words:

```zhex
type Step = record
    name: String
    run: (Int) -> Int

const add-ten = add(_, 10)
const twice: (Int) -> Int = double
const steps = (first: Step("ten more", add-ten), last: Step("twice", double))

word add(left: Int, right: Int) -> Int
    left + right

word double(n: Int) -> Int
    n * 2

print(add-ten(1) + twice(3))
print(steps.last.name + " " + steps.last.run(4))
```

This prints `17` and `twice 8`. The word does not run when the constant is made. Constants are worked out before types are inferred, so the types of the word have to be written: in its header, or as the constant's type, as in `const f: (Int) -> Int = guess(_)`. A constant never calls a word, so `const f = double` and `const n = double(2)` are refused.

Constant initializers are checked and folded at compile time from pure constant expressions: literals, unary and binary operators (including string-context `Int` `+`), grouping parentheses, references to other constants (local or imported `mod.name`) and record field reads on them, value-only record or choice constructors with constant field defaults, and the narrow `Bytes` constructor allowlist `bytes.empty()` and `bytes.from-utf8(<const String>)` (arbitrary non-UTF-8 byte constants wait for a byte literal — `bytes.from-list` and the `encoding.*` decoders return a `Result` and are not const expressions). Word calls, other built-in calls, collection literals, `if`, `match`, `flow`, `with`, `try`, `catch`, and runtime bindings are rejected (`const-expr`). Cyclic references between constants fail `const-cycle`, and division or remainder by zero and integer overflow fail at check time. See [modules](modules.html) for cross-module constants and privacy.

## Operators

`+` adds two integers or concatenates two strings; when exactly one operand is `Int` and the other is `String` — the string-context Int exception — the result is `String` and the `Int` renders as `int.to-string` does, with chains associating left to right (`1 + 2` still adds numerically). `-`, `*`, `/`, and `%` operate on integers. Ordering operators require integers. Equality compares matching `Int`, `Bool`, `String`, or `Bytes` values, or inline named records and [`Option` values](choices.html) built recursively from them; a part that cannot be compared fails `compare-type` with a hint naming it. `check.equal` compares inline records deeply inside containers and reports `.field` diff paths. `and`, `or`, and `not` operate on booleans.

```zhex
let total = 7 + 5
let is-even = total % 2 == 0
if is-even and total > 0
    print("positive even total")
```

The full precedence table is on the [syntax page](syntax.html#expression-shape). Binary operators associate left; `and` and `or` short-circuit.

## Checked arithmetic

Integers are signed 128-bit values (from −170141183460469231731687303715884105728 to 170141183460469231731687303715884105727). Overflow, division by zero, and remainder by zero are runtime errors with source locations. Division truncates toward zero. Remainder has the dividend's sign. The minimum integer divided by `-1` overflows; its remainder modulo `-1` is zero. `int.mod-floor(value, modulus)` is the floored modulo for wrap-around positions: a nonzero result has the modulus's sign (`int.mod-floor(-7, 3)` is `2`, `int.mod-floor(7, -3)` is `-2`), and a zero modulus fails `division-zero` with `int.mod-floor modulus is zero`. It compiles on the native, browser, and WASI targets as well as the interpreter.

There are no bitwise operators; bit work uses words. `int.and`, `int.or`, and `int.xor` are two's-complement operations over the full width of `Int` (128 bits in the interpreter and native binaries, 64 bits in compiled WebAssembly and the browser engine). `int.shift-left(value, count)` is a times 2 to the n and overflows like other arithmetic. `int.shift-right(value, count)` keeps the sign: it rounds toward negative infinity and never overflows, so a count past the width gives `0`, or `-1` for a negative value. A negative count fails `int-shift-count`; a count of 64 or more fails `int-shift-width` where `Int` is 64 bits. All five return a plain `Int`, so `catch` is rejected, as on division. There is no `int.not`: write `-a - 1`.

Two words count an integer's bits: `int.popcount(value)` returns the number of set bits and `int.count-trailing-zeros(value)` the number of zero bits below the lowest set one, both in the interpreter's 128-bit two's complement (`int.popcount(-1)` is `128`; `int.count-trailing-zeros(0)` is `128`). Both return plain `Int` results; see the [performance guide](performance.html) for the bitset patterns they serve.

Use `int.to-string` to format an integer for a string. There is no automatic conversion between numbers and text.

For word signatures and how values move between operations, see [words and flows](words-and-flows.html). For branch and loop scope, see [control flow](control-flow.html).
