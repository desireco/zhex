---
title: Assertions (check)
description: Built-in structural assertions and descriptive diagnostics for tests.
section: Standard library
order: 105
---

The `check` namespace provides built-in assertions for tests and verification scripts. Every `check.*` word returns `Unit`, cannot be caught with `catch`, and cannot be partially applied. An assertion that fails raises a source-located runtime diagnostic. `check.clock` asserts nothing: it sets the time for a test.

`check` is a reserved module name (`use check` fails `use-reserved`).

## Operations

- `check.equal(actual, expected, label = "") -> Unit` — checks that `actual` and `expected` have the same static type and are structurally equal at runtime. Fails with `check-equal`.
- `check.not-equal(actual, expected, label = "") -> Unit` — checks that `actual` and `expected` have the same static type and differ structurally at runtime. Fails with `check-not-equal`.
- `check.true(value, label = "") -> Unit` — requires a `Bool` value and fails with `check-true` when it is `false`.
- `check.false(value, label = "") -> Unit` — requires a `Bool` value and fails with `check-false` when it is `true`.
- `check.fail(message) -> Unit` — always fails with `check-fail` and the given message.
- `check.clock(instant) -> Unit` — sets the clock of this test; see [A clock for a test](#a-clock-for-a-test).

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
- Ordered sequences: `List<T>`, `Array<T>` (shape and elements).
- Unordered collections: `Map<K, V>` (key-value mapping, ignoring insertion order) and `Set<T>` (membership, ignoring insertion order).
- Algebraic and structured data: `Option<T>`, `Json`, nominal records (field by field), and nominal choices (variant and payload).
- Temporal value types: `Date`, `Time`, `Duration`, `Instant`, `TimeZone`, and `ZonedDateTime`.

Type inference is bidirectional between `actual` and `expected`, so empty collection literals and `Option.None` work without helper annotations:

```zhex
let empty: List<Int> = []
check.equal(empty, [])
check.equal([], empty)
```

Non-comparable types (`Unit`, functions, `File`, `Buffer`, `NetResponse`, `NetStream`, `Error`, and `Result` values, or collections/records containing them) are rejected at check time.

## Running unit tests with `zhex test`

Unit tests live in `*.test.zhex` files. Inside a `*.test.zhex` file, `zhex test` discovers every zero-argument `word test-*()` returning `Unit` (including fallible `Result<Unit, Family>` words using `try`) and runs each test independently:

```zhex
use math

word test-gcd()
    check.equal(math.gcd(12, 18), 6)

word test-abs()
    check.equal(math.abs(-5), 5)
```

- Non-`test-` words (including `_helper` words) in a `*.test.zhex` file act as local test helpers and fixtures.
- A `word test-*` with parameters, a non-`Unit` return type, or top-level statements mixed alongside `word test-*()` is rejected with a clear hint.
- Existing script-style `*.test.zhex` files (top-level statements and no `word test-*()` words) keep running as standalone scripts.
- Each test runs with isolated runtime state and captured `print` output (suppressed on pass, shown on failure). An internal panic in one test fails that test, and the remaining tests still run.
- Use `-k <pattern>` to filter tests by name (exiting nonzero if nothing matches) and `--trace` to stream JSONL trace events for a test (`zhex test file.test.zhex -k test-gcd --trace`).
- Watch mode: `zhex test -w` (or `zhex test . -w`, `--watch`) watches and re-runs tests in the current folder only; add `-r` / `--recursive` (`zhex test . -w -r`) to include subfolders. Watching a single `*.test.zhex` file also watches sibling `.zhex` modules in its directory. Ctrl-C stops a watch run between files; a test word that never ends (an in-process `while` loop) stops on the second Ctrl-C.
- A script-style test that hangs is ended after ten minutes and reported as a failure of that file.
- Running a `*.test.zhex` file with `zhex run` exits nonzero and reminds you to run it with `zhex test <file>`.
- Interactive terminals show live per-file/per-test progress with durations, color, symbols (`✓`/`✗`), and a bottom failure recap; piped runs and `NO_COLOR` emit plain ASCII `PASS`/`FAIL` lines, and `--report=json` keeps stdout empty with JSON diagnostic envelopes on stderr.

## A clock for a test

`check.clock(instant)` stops the clock at an instant, from that line to the end of the test. The code under test does not change and does not know:

```zhex
word test-a-reminder-waits-ten-minutes()
    check.clock(instant.parse("2026-01-02T10:00:00Z") try)
    let start = instant.now()
    duration.sleep(duration.parse("10m") try) try
    check.equal(instant.to-string(instant.now()), "2026-01-02T10:10:00Z")
    check.equal(duration.to-string(duration.between(start, instant.now())), "10m0s")
```

- `instant.now` and `date.today` give the time that was set, in every module the test calls.
- `duration.sleep` moves the clock on by its duration and returns at once, so a test of an hour's wait takes no time. Zero and negative durations leave it where it is.
- A second `check.clock` sets the clock again, also to an earlier time.
- Each test has its own. The next test starts with the real clock.
- It stands only in `*.test.zhex` files. Anywhere else the checker refuses it with `check-clock`, so no program or module can give a wrong time to the code that uses it.
- `date.today(zone)` still depends on the zone. Name one with `timezone.load` when the day matters; `timezone.system` is the zone of the computer that runs the test.
- Waits for something outside the program stay real: `proc.wait`, `net.accept`, `file.lock`, `terminal.read-key`, and the time limit of a request. So do the times a disk gives its files (`file.modified`).

## Diagnostics and builds

When a `check.equal` assertion fails on a collection, record, or choice, the diagnostic pinpoints the first differing index, key, field, or variant (or a length/shape mismatch) and truncates large values cleanly. The values it shows are in [`value.show`](console.html#show-any-value)'s form — the same rendering, from one implementation — cut off at 160 characters here and shown in full by `value.show`. All `check.*` failures carry cataloged error codes (`check-equal`, `check-not-equal`, `check-true`, `check-false`, `check-fail`) and work with `--report=json`.

`check.*` runs in the interpreter and browser playground engine; `zhex compile` (`--target=native|browser|wasi`) fences it with `not-available-in-build`. For proving properties over every input in a domain (beyond example-based unit tests), see [Zhex Laws](laws.html).
