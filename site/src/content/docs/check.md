---
title: Assertions (check)
description: Built-in structural assertions and descriptive diagnostics for tests.
section: Standard library
order: 105
---

The `check` namespace provides built-in assertions for tests and verification scripts. Every `check.*` word returns `Unit`, cannot be caught with `catch`, cannot be partially applied, and raises a source-located runtime diagnostic on failure.

`check` is a reserved module name (`use check` fails `use-reserved`).

## Operations

- `check.equal(actual, expected, label = "") -> Unit` — checks that `actual` and `expected` have the same static type and are structurally equal at runtime. Fails with `check-equal`.
- `check.not-equal(actual, unexpected, label = "") -> Unit` — checks that `actual` and `unexpected` have the same static type and differ structurally at runtime. Fails with `check-not-equal`.
- `check.true(condition, label = "") -> Unit` — requires a `Bool` condition and fails with `check-true` when it is `false`.
- `check.false(condition, label = "") -> Unit` — requires a `Bool` condition and fails with `check-false` when it is `true`.
- `check.fail(message) -> Unit` — always fails with `check-fail` and the given message.

```zhex
check.equal(1 + 1, 2)
check.equal([10, 20, 30], [10, 20, 30], "parsed ids")
check.not-equal("a", "b")
check.true(1 < 2)
check.false(1 > 2)
```

## Structural comparison rules

`check.equal` and `check.not-equal` compare values structurally across:

- Scalars: `Int`, `Bool`, `String`.
- Ordered sequences: `List<T>`, `Array<T>` (shape and elements), and `Stack<T>`.
- Unordered collections: `Map<K, V>` (key-value mapping, ignoring insertion order) and `Set<T>` (membership, ignoring insertion order).
- Algebraic and structured data: `Option<T>`, `Json`, nominal records (field by field), and nominal choices (variant and payload).
- Temporal value types: `Date`, `Time`, `Duration`, `Instant`, `TimeZone`, and `ZonedDateTime`.

Type inference is bidirectional between `actual` and `expected`, so empty collection literals and `Option.None` work without helper annotations:

```zhex
let empty: List<Int> = []
check.equal(empty, [])
check.equal([], empty)
```

Non-comparable types (`Unit`, functions, `File`, `Buffer`, `Error`, and `Result` values, or collections/records containing them) are rejected at check time.

## Diagnostics and builds

When a `check.equal` assertion fails on a collection, record, or choice, the diagnostic pinpoints the first differing index, key, field, or variant (or a length/shape mismatch) and truncates large values cleanly. All `check.*` failures carry cataloged error codes (`check-equal`, `check-not-equal`, `check-true`, `check-false`, `check-fail`) and work with `--report=json`.

`check.*` runs in the interpreter and browser playground engine; `zhex compile` (`--target=browser|wasi|native`) fences it with `not-available-in-build`.
