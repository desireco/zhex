---
title: Lists and arrays
description: Create homogeneous lists and shaped arrays, index them safely, and mutate their shared storage.
section: Language
order: 35
---

Lists and arrays are mutable, homogeneous collections. Their element type is checked and their variables hold shared references: assigning a collection to another name does not copy its storage. `let` prevents rebinding that name, while collection operations can still change the shared collection. List and array size is limited to 1,000,000 elements; maps have no fixed entry-count limit (see [maps](maps.html)). Immutable [Bytes](bytes.html) values mirror list bracket indexing and slicing (`data[i]`, `data[start:end]`) but reject indexed assignment and are not iterable with `for`.

## Lists

A nonempty list literal infers its element type from its elements. Every element must have the same checked type:

```zhex
let names: List<String> = ["Ada", "Grace", "Lin"]
print(list.length(names))
```

An empty list needs an expected element type:

```zhex
let names: List<String> = []
list.append(names, "Ada")
print(list.length(names))
```

`list.new()` creates the same empty list when an expected `List<T>` type is available:

```zhex
let empty: List<String> = list.new()
```

## Construct with `collect`

`collect` is a reserved keyword and statement-boundary block that builds a fresh `List<T>`. It can be the whole right-hand side of a `let`, `var`, or assignment, the final expression of a word, or a REPL entry; it is not a nested expression, call argument, operator operand, or `return` expression, and a `collect` inside an entry is rejected.

Entries are indented one level:

- an expression appends one value;
- `...expr` splices a `List<T>` once in source order (the formatter writes `...expr` with no space after the ellipsis);
- `if`/`elif`/`else` conditionally appends entries — conditions must be `Bool`, and an `if` without `else` contributes nothing when false;
- a `for` entry traverses a `List`, `Array`, or `Map` in its usual order (`for x in xs` or `for i, x in xs`), or a range (`for n in range(start, end)` or `for n in range(start, end, step)`) with a single immutable `Int` binding. `file.stream` and `console.lines` are not collect loop sources and fail with `range-type`.

Entries are expressions, not statements: `let`, `var`, assignments, `while`, `return`, `const`, `use`, `with`, and `flow` are rejected, and so are nested `collect` blocks. A bare `Result` entry is rejected with `unhandled-result` (`a Result cannot be an entry in collect`), while a `try` or `catch` inside an entry that produces a plain value is allowed. `collect` itself is plain: it has no `try`/`catch` form.

```zhex
let numbers = [1, 2, 3, 4]
let evens = collect
    for n in numbers
        if n % 2 == 0
            n * 10
let merged = collect
    0
    ...evens
    if true
        99
    else
        100
let empty: List<Int> = collect
print(list.length(evens))
print(merged[2])
print(list.length(empty))
```

This prints `3`, `40`, and `0`. The result is a fresh outer list with shared elements; sources passed to a splice are unchanged, and appending to the result does not change them.

An empty block needs an expected `List<T>` type; without one it fails `argument-type` with `collect requires an expected List type`. Otherwise the first contributing entry fixes `T`, and later entries, splices, and branches must match (`argument-type`). Before an append or splice would exceed the 1,000,000-element limit, the block fails `collection-limit` with `collect exceeds element limit`, discards the hidden builder, and keeps earlier effects. `for` entries reuse collection-loop traversal guards: mutating an actively traversed source through any alias fails `collection-iterating` before the change, and guards release on every exit. In the REPL and playground, a blank line submits an empty `collect` header so it compiles as the empty block. The block is not a checked operation, so `collect try` is rejected (`try requires a Result, found List<...>`). Comprehension syntax is a general expression that lowers to the same `collect` semantics — see [Comprehensions](#comprehensions).

## Comprehensions

List comprehension syntax `[element for x in xs if p]` is a general expression in list-literal position that builds a fresh `List<T>` and lowers to the same semantics as a `collect` block. The element is an expression or a `...expr` splice; one or more `for` clauses follow, each with optional `if` filters. Clauses may interleave and nest left to right, so inner sources, filters, and the element see every enclosing binding:

```zhex
let numbers = [1, 2, 3, 4]
let evens = [n * 10 for n in numbers if n % 2 == 0]
let pairs = [int.to-string(n) + ":" + s for n in [1, 2] for s in ["a", "b"]]
let flat = [...row for row in [[1, 2], [3]]]
print(list.length(evens))
print(evens[0])
print(pairs[3])
print(list.length(flat))
```

This prints `2`, `20`, `2:b`, and `3`. Sources and bindings match `collect` `for` entries: `List`, `Array`, or `Map` in its usual order with single or dual bindings, or a `range(start, end[, step])` with a single `Int` binding — `[n * n for n in range(0, 10, 2)]` is 0, 4, 16, 36, 64, and a range may be the second or a later clause; `file.stream` is rejected with `range-type`, and a zero step fails `range-step`. Filters must be `Bool` (`condition-type`), and multiple filters after a `for` evaluate in source order, stopping the current combination at the first false. Nested comprehensions are allowed wherever an element or source expression can stand, such as `[[x * 2 for x in row] for row in rows]`. An empty `[]` remains the list literal and still needs an expected `List<T>`; `[...xs]` without a `for` clause remains a syntax error (`expected an expression, found "..."`). A bare `Result` element or splice fails `unhandled-result` with `a Result cannot be an entry in collect`, while a `try` or `catch` inside a source, filter, or element is allowed and propagates effects. The comprehension is a plain `List<T>`, not a `Result`, so `try` or `catch` directly on it fails `try-input`.

Because a comprehension is an ordinary expression, it can appear wherever a list literal can: binding and assignment right-hand sides, word tails, `return` expressions, call arguments, operators, indexes, flow seeds and step arguments, `collect` entries, and nested inside another comprehension or list literal. The result is a fresh outer list with shared elements and unchanged sources. Before an append or splice would exceed the 1,000,000-element limit, it fails `collection-limit` with `collect exceeds element limit`, discards the hidden builder, and keeps earlier effects. `for` clauses reuse collection-loop traversal guards: mutating an actively traversed source through any alias fails `collection-iterating` before the change, and guards release on every exit, including `try` propagation. Clause nesting past the 256 syntax nesting limit fails `nesting-limit`.

Comprehension syntax adds no keywords (`for` and `if` are already reserved and `...` is already the splice token), no host words, and no build fences; its one new diagnostic is `range-step` for a zero range step. All forms compile to WebAssembly and native targets, and the browser engine inherits the interpreter; Laws rejects a comprehension as it rejects any `collect`. The formatter preserves comprehension form with canonical spacing and multiline layout, LSP hover, go-to-definition, and completions include same-line and multiline comprehension bindings, and the REPL keeps an open `[` incomplete while a complete comprehension runs and echoes its list value.

## List operations

Plain operations return ordinary values and raise runtime diagnostics when validation fails. Mutation words return their receiver, so a `flow` can thread one collection through successive mutations. Apply `try` or `catch` directly to a supported operation to handle its own failure as a Result. Lists are grow-only except `list.remove-at`, which removes one element by index (the owner-approved Phase A exception to the #236 ruling). `list.select` is retired (#318): it fails as an unknown word with a did-you-mean hint naming `list.filter`; `array.select` stays unchanged. The list API is:

| Operation | Result | Behavior |
| --- | --- | --- |
| `list.new()` | `List<T>` | Create an empty list when an expected `List<T>` type is available. |
| `list.append(list, value)` | `List<T>` | Append a value of the list's element type and return the same list; fails with `collection-limit` if the size limit would be exceeded. |
| `list.concat(list)` | `List<T>` | Flatten a `List<List<T>>` one level in source order into a fresh outer list with shared elements and unchanged sources; an empty outer list needs an expected `List<List<T>>` type, and the summed source length is checked against the 1,000,000-element limit before allocating. Plain call returns the list; `try`/`catch` selects `Result<List<T>, Error>` (`collection-limit`). |
| `list.append-all(list, more)` | `List<T>` | Append `more` in order onto `list` and return the same list; `more` is unchanged, self-aliases are snapshotted (so `list.append-all(list, list)` doubles the list), and prechecks are the receiver's traversal guard then `collection-limit` before any change. Plain call returns the list; `try`/`catch` selects `Result<List<T>, Error>`. |
| `list.insert(list, index, value)` | `List<T>` | Insert `value` at the zero-based insertion point `index`, shifting the rest right, and return the same list; `index` runs `0` through the length inclusive — equal to the length appends — and anything else fails `list-range`. |
| `list.remove-at(list, index)` | `List<T>` | Remove the element at `index` and return the same list, shifting later elements left; negative indexes count from the end with valid range `-length .. length - 1` (empty lists fail every index), and prechecks are the traversal guard then `list-range` (`index`, `length`) leaving the list unchanged on failure. Plain call returns the list; `try`/`catch` selects `Result<List<T>, Error>`. |
| `list.reverse(list)` | `List<T>` | Return a total fresh outer copy in reverse order with shared elements and an unchanged source (empty and single-element lists get a fresh list); never fails, `try`/`catch` rejected, safe during active traversal. |
| `list.unique(list)` | `List<T>` | Total first-occurrence dedupe for `List<Int>`/`List<String>` (exact code-point string equality), returning a fresh outer list with shared elements and an unchanged source; other element types fail at check time with `list.unique requires a List<Int> or List<String>, found ...` and a `list.any`/set hint; linear O(n²) scan. |
| `list.length(list)` | `Int` | Return the number of elements. |
| `list.is-empty(list)` | `Bool` | Return whether the list has no elements. |
| `list.slice(list, start[, end])` | `List<T>` | Return a fresh shallow copy of the half-open range `[start, end)` (defaulting `end` to the list length), with negative bounds counting from the end and clamping silently to `[0, length]`. |
| `list.map(list, transform)` | `List<U>` | Call `transform` (`(T) -> U`) once per element, left to right; fresh outer list, shared elements, source unchanged. |
| `list.map-indexed(list, transform)` | `List<U>` | Call `transform(index, item)` (`(Int, T) -> U`) once per element left to right with a zero-based `Int` index; fresh outer list, shared elements, source unchanged, traversal guard held. |
| `list.filter(list, predicate)` | `List<T>` | Keep the elements whose `(T) -> Bool` predicate holds; same freshness rules as `list.map`. |
| `list.fold(list, start, step)` | `A` | Combine elements left to right with `step` (`(A, T) -> A`), starting from `start`; return the final accumulator. |
| `list.find(list, predicate)` | `Option<T>` | Return `Option.Some` for the first matching element and `Option.None` when nothing matches, including an empty list. |
| `list.any(list, predicate)` | `Bool` | Stop at the first element whose predicate holds and return `true`; an empty list is `false`. |
| `list.all(list, predicate)` | `Bool` | Stop at the first element whose predicate fails and return `false`; an empty list is `true`. |
| `list.try-map(list, transform)` | `Result<List<U>, Error>` | Call `transform` (`(T) -> Result<U, Error>`) once per element left to right, stopping at the first failure and returning that callback's own `Error` unchanged without calling later callbacks; no partial list is exposed, earlier effects remain, an empty list gives `ok([])` without calling, success returns a fresh outer list with shared elements and an unchanged source, and the source guard is held on every path. This is the sole Result-returning callback exception and is a direct `Result` word, not a checked collection operation. |
| `list.zip-with(list, more, combine)` | `List<C>` | Pair elements by position up to the shorter length (`min(len(list), len(more))`), calling `combine(list[i], more[i])` (`(A, B) -> C`); empty when either list is empty without calling `combine`; both sources' traversal guards are held, and the result is a fresh outer list with shared elements and unchanged sources. |
| `list.contains(list, value)` | `Bool` | Membership for `List<Int>` and `List<String>`: a linear scan that stops at the first equal element; an empty list is `false`. It compiles to WASI and browser WebAssembly, and a partial such as `list.contains(list: wanted, _)` can be passed to `list.filter`. |
| `list.sort(list)` | `List<T>` | Return a stable ascending copy of a `List<Int>` or `List<String>`; `String` order is Unicode code-point order. |
| `list.sort-by(list, key)` | `List<T>` | Return a stable ascending copy ordered by `key` (`(T) -> Int` or `(T) -> String`), evaluated once per element in source order; same freshness rules as `list.map`. |
| `list.sort-with(list, compare)` | `List<T>` | Return a stable ascending copy ordered by `compare` (`(T, T) -> Int`: negative puts the first argument before the second, positive after, zero equal); equal-comparing elements keep source order, empty/single-element lists return a fresh copy without calling `compare`, the source guard is held while comparisons run, and an inconsistent comparator raises no error with order unspecified beyond termination and a permutation of the input. |

None of the new list words takes a trailing default; any parameter may still be named. Wrong types fail at check time before effects: `list.concat requires a List of Lists`, `list.append-all requires two Lists with the same element type`, `list.reverse requires a List`, `list.remove-at requires a List and an Int index`, and `list.unique requires a List<Int> or List<String>, found ...`.

Read and write a list element with one zero-based signed `Int` index; negative indexes count from the end (`-1` is the last element, `-length` is the first, valid range `-length .. length - 1`). A plain read returns the element and raises a `list-range` runtime diagnostic when the index is outside `-length .. length - 1` (including `-1` on an empty list). Write `items[i] try` or `items[i] catch` to handle that read as a Result. The error exposes `index` (the original supplied index) and `length` details. A plain indexed assignment returns `Unit`; an invalid index produces a runtime diagnostic, and an indexed assignment is a statement, never an expression. An assignment to a place takes the same right side as an assignment to a name: `catch` on one line or with an indented handler, `if`, `match`, a `flow` block, a one-line `|>` flow, and `collect` all stand after the `=`. The list and the index are worked out before the value, and a right side that fails or leaves the word with `try` or `return` stores nothing:

```zhex
let items: List<Int> = [10, 20]
let second = items[1]
items[0] = second
items[1] = text.to-int("bad") catch 0
```

Slice a list over a half-open range `[start, end)` with `xs[start:end]` (omitting `start`, `end`, or both as `xs[:end]`, `xs[start:]`, or `xs[:]`) or with `list.slice(xs, start[, end])` when composing in flows or partials. Negative bounds count from the end (`-k` resolves to `length - k`), and both resolved bounds clamp silently to `[0, length]`; when `start >= end`, the result is a fresh empty `List<T>`. Slicing is total — it returns a plain `List<T>` with no `try`/`catch` form — and builds a fresh shallow copy whose outer storage is independent of the source list, so slicing is safe during active iteration. Slicing applies to `List<T>` only (slice assignment is rejected at check time, and `text.slice` is unchanged):

```zhex
let nums: List<Int> = [10, 20, 30, 40, 50]
let middle = nums[1:4]       # [20, 30, 40]
let head = nums[:3]          # [10, 20, 30]
let tail = nums[-2:]         # [40, 50]
let copy = nums[:]           # [10, 20, 30, 40, 50]
let last-three = nums |> list.slice -3
```

The list callback words take ordinary function values — the name of a word such as `text.trim` or `passing`, a partial that fixes some arguments such as `text.contains(_, "a")`, or a name that holds a word; there is no lambda syntax. `_.age` reads a field, as in `list.sort-by(people, _.age)`. Callbacks run once per element, left to right, and may print or mutate unrelated values. A callback whose type returns a `Result` is rejected at check time, as is a `list.fold` accumulator, with `a Result cannot be returned from a callback` (`unhandled-result`) — `list.try-map`'s transform is the sole exception. While callbacks run, the source list holds its traversal guard: mutating it, including through aliases, raises the `collection-iterating` runtime diagnostic before the change. `list.any` and `list.all` stop calling the predicate once the answer is determined, so effects from later elements' callbacks do not happen; `array.select` visits every row — it never short-circuits.

`list.map-indexed(list, transform)` calls `transform(index, item)` once per element left to right with a zero-based `Int` index under the same guard and freshness rules. `list.zip-with(list, more, combine)` pairs elements by position up to the shorter length, passes `(list[i], more[i])` to `combine`, returns an empty list when either side is empty without calling `combine`, holds both sources' traversal guards while `combine` runs, and returns a fresh outer list with shared elements and unchanged sources.

`list.try-map(list, transform)` is the one documented exception to the no-Result-callback rule: its transform has type `(T) -> Result<U, Error>` (the single error family) and the word returns `Result<List<U>, Error>` directly. It calls `transform` left to right under the source's traversal guard, stops at the first failure without calling later callbacks, and returns that callback's own `Error` unchanged — code, operation, file, line, column, details, and cause chain — with no partial list exposed and earlier callback effects remaining. An empty list gives `ok([])` without calling `transform`; success gives a fresh outer list with shared elements and an unchanged source. A transform that does not return `Result<U, Error>` fails at check time before effects. `list.try-map` is not a checked collection operation (there is no plain form to select), so `try` and `catch` handle its Result like any fallible word; partial application works, with the callback partial's type `(T) -> Result<U, Error>`.

`list.sort-with(list, compare)` returns a stable ascending copy ordered by a `(T, T) -> Int` comparator: a negative result puts the first argument before the second, a positive result after, and zero keeps them equal. Equal-comparing elements keep source order; the result is a fresh outer list with shared elements and an unchanged source; the source guard is held while comparisons run; and an empty or single-element list returns a fresh copy without calling `compare`. An inconsistent comparator raises no error; ordering beyond termination and a permutation of the input is unspecified, though the stable sort still keeps equal-comparing elements in source order. Wrong types fail at check time before any comparison: `list.sort-with requires a comparator from (T, T), found ...` and `list.sort-with comparator must return Int, found ...`.

Callback words are total with respect to list limits: no read-only transform checks the 1,000,000-element cap because the source is already bounded and the output length is at most the source length (or the shorter input for `list.zip-with`), and `list.try-map`'s `Result` carries only the callback's error. Compiled WebAssembly builds carry every plain/total form and `list.try-map`, while the checked `try`/`catch` forms of `list.concat`, `list.append-all`, and `list.remove-at` (like `list.append`/`list.insert`) keep the existing `not-available-in-build` fence; the interpreter, browser engine, and native target carry every form.

`list.sort` and `list.sort-by` return stable ascending copies: a fresh outer list with shared elements, an unchanged source, and equal keys keeping source order. `list.sort` accepts `List<Int>` or `List<String>` values; `list.sort-by` orders any list by a key that is a callback under the same contract, evaluated exactly once per element in source order before any comparison while the traversal guard is held, and returning `Int` or `String`. `String` order is Unicode code-point order, without locale collation or normalization. Wrong types fail at check time before any key runs: `list.sort requires a List<Int> or List<String>, found ...`, `list.sort-by requires a key function, found ...`, and `list.sort-by key must return Int or String, found ...`.

`list.contains(list, value)` answers membership under the same constrained overloads as `list.sort`: it accepts `List<Int>` with an `Int` item or `List<String>` with a `String` item — string equality is exact, with no trimming — and every other element type fails at check time with `list.contains requires a List<Int> or List<String>, found ...` and a hint to test other element types with `list.any` and a predicate. The scan holds the source list's traversal guard and stops at the first matching element; an empty list is `false`. It compiles to WASI and browser WebAssembly, and a partial such as `list.contains(list: wanted, _)` can be passed to `list.filter`.

```zhex
word passing score: Int -> Bool
    score > 10

let scores: List<Int> = [3, 12, 7]
print(list.length(list.filter(scores, passing)))
match list.find(scores, passing)
    case Option.Some(first)
        print("first passing: " + int.to-string(first))
    case Option.None
        print("nobody passing")
```

## Arrays

An array has a fixed rank and a shape: one nonnegative extent per dimension. `array.new` creates a filled array from a list of extents and a value whose type determines the element type:

```zhex
let shape: List<Int> = [2, 3]
let grid: Array<Int> = array.new(shape, 0)
print(array.rank(grid))
print(array.length(grid))
```

Rank is the number of dimensions; length is the total number of elements. Arrays have rank 1 through 32, so a one-extent shape makes a one-dimensional array indexed with a single index. Each extent must be nonnegative; a zero extent makes an empty array. The product of the extents is checked against the 1,000,000-element limit. `array.shape` returns the extents as a fresh list.

| Operation | Result | Behavior |
| --- | --- | --- |
| `array.new(shape, fill)` | `Array<T>` | Allocate a shaped array filled with `fill`; fails with `array-rank`, `array-shape`, or `collection-limit` for invalid dimensions or size. |
| `array.resize(array, shape, fill)` | `Array<T>` | Change the extents while keeping the rank and return the same array; failed resizes leave the original array unchanged. |
| `array.shape(array)` | `List<Int>` | Return the current extents in a fresh list. |
| `array.rank(array)` | `Int` | Return the number of dimensions. |
| `array.length(array)` | `Int` | Return the total element count. |
| `array.select(array, predicate)` | `Array<T>` | Keep the rows of a rank-2 array whose `(List<T>) -> Bool` predicate holds: one row per call, left to right, each row a fresh `List<T>`; kept rows are unmodified and the rectangle (row width) is preserved in a fresh outer array. A rank other than 2 raises the `array-rank` runtime diagnostic. |

Array reads and writes use zero-based bracket indexing with per-axis negative coordinates counting from the end (`grid[-1, -1]` is the bottom-right cell, valid range `-extent .. extent - 1` on each axis). Use exactly one index for each axis. Plain reads return the element and raise a runtime diagnostic on invalid rank or coordinates. Apply `try` or `catch` directly to a read to handle its failure as a Result. A plain indexed assignment returns `Unit`; an invalid rank or coordinate produces a runtime diagnostic, and an indexed assignment is a statement, never an expression. An indexed assignment takes the same right side as an assignment to a name — `catch`, `if`, `match`, a `flow` block, a one-line `|>` flow, and `collect` — with the array and the coordinates worked out before the value, and nothing stored when the right side fails or leaves the word:

```zhex
let grid: Array<Int> = array.new([2, 3], 0)
let first = grid[0, 0]
grid[0, 1] = first + 1
grid[0, 0] = text.to-int("bad") catch 0
```

An index is checked against every dimension and fails with `array-range` when it is outside the shape; details include `axis`, `index`, and `extent`. List indexing uses `list-range` with `index` and `length` details. `list.insert(list, index, value)` takes an insertion point rather than an element position — `0` through the length inclusive, so `list.insert(items, list.length(items), value)` appends and inserting into an empty list takes `0` — and follows `list.append`'s rules exactly: it returns the same list, mutates in place (so an actively iterated list fails `collection-iterating` before any change), enforces the element limit, and offers the checked `Result<List<T>, Error>` form through `try` or `catch`. Receivers, indices, and assigned values evaluate once, left to right. Failed writes leave the collection unchanged. Array traversal order is row-major: the last coordinate changes fastest. `array.resize` preserves values at overlapping coordinates; removed values are discarded. Newly introduced cells receive the supplied fill value. When the fill value is itself a mutable collection, each new cell refers to that same collection; resize does not make deep copies.

`array.resize` cannot change the rank. Invalid rank fails with `array-rank` (`rank`, `expected_rank`); rank errors while creating an array may also include `min_rank` and `max_rank`. Negative extents or other invalid dimensions fail with `array-shape` (`axis`, `extent`); an element count over the limit fails with `collection-limit` (`limit`). A checked shape/limit failure leaves existing collections unchanged. Process-level out-of-memory termination is not recoverable. Array dimensions are explicit `List<Int>` values; nested lists are not converted to arrays.

Plain reads, append, insert, array creation and resize return ordinary values and raise runtime diagnostics for their own validation failures. Directly applying `try` or `catch` selects the checked `Result<..., Error>` form for these operations; guards cover that operation only, not failures in its receiver or arguments. A stored `let value = items[i]` is an element, so apply a guard directly to the read when recovery is needed. Collections cannot contain a `Result` value, so a fallible operation cannot hide an unhandled result obligation in an element. A caught error is an ordinary `Error` value: store it in an `Error` collection element or pass it to a user word taking `Error` directly. Lists and arrays compare with `==` and `!=` when their elements can: lists need the same length and equal elements in order, arrays the same shape and equal elements, and nested collections, records, choices, `Option`, and `Json` compare the same way. It is the same structural comparison `check.equal` makes, over the contents rather than the object identity, and an element that cannot be compared fails `compare-type` before the program runs with a hint naming the element and its type. Collections still cannot be printed directly; inspect elements or construct text explicitly.

`array.select(array, predicate)` follows the same callback contract: the predicate is an explicit partial or word name receiving each row as a fresh `List<T>`, called once per row left to right while the source array holds its traversal guard; kept rows come back unmodified in a fresh outer array that preserves the row width, elements are shared with the source, and an empty source or no matching rows gives a zero-row array. Only rank 2 can be represented as a row list, so any other rank fails at runtime with `array.select requires a rank-2 array, found rank N` (`array-rank`).

Lists and arrays are shared mutable storage. See [collection iteration](iteration.html) for traversal order, positions, and mutation restrictions while iterating, and the [sets](sets.html) guide for the other collection.
