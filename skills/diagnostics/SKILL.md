---
name: zhex-diagnostics
description: Repair guide for Zhex diagnostic codes — use when a zhex report or diagnostic names a code; one anchored section per code with its meaning, fix, and learn URL, generated from the catalog inside the tool.
---

<!-- GENERATED from internal/lang/catalog.md — edit the catalog, then run `go generate ./internal/lang`; never edit this file by hand. -->

# Zhex diagnostics repair guide

## Workflow

- Zhex checks the whole program before anything runs. Run `zhex run <file> --report=json` and read each entry `{code, severity, file, line, column, message, hint}` (plus additive `span_start_column`/`span_end_column` on checker diagnostics and `url` on catalog codes); a clean run means names, types, and word connections resolved.
- Apply the message and its `hint:` line — the hint names the action — and use the code's section below for the meaning and the fix. Rerun until the report is clean.
- Offline, `zhex errors <code>` prints the code's full catalog entry with its learn URL; `zhex errors` lists every code, `zhex errors --json` emits the catalog as JSON, and an unknown code suggests the closest.
- To watch what a program did instead of its failures, add `--trace`: JSONL step events stream to stderr before any diagnostic, and the flags combine (events, then the report).

## addition-type

`+` adds two `Int`s, concatenates two `String`s, or concatenates a `String` and an `Int` — the string-context Int exception.

Fix: Lists are joined with `list.concat([a, b])`; other equal operand types, such as two `Bool`s, cannot use `+` — convert explicitly. When the checker can trace the value to the word that produced it, the message says where it comes from.

Learn: https://desireco.github.io/zhex/errors.html#addition-type

## argument-count

A word call passed the wrong number of arguments.

Fix: The message states how many the word takes; for `list.concat`, the hint notes that it takes one list of lists (`list.concat([a, b])`).

Learn: https://desireco.github.io/zhex/errors.html#argument-count

## argument-missing

`console.arg` received an index outside the program's command-line arguments.

Fix: The message names the index and how many arguments were given; the failure lives inside the `Result` and surfaces through `try`. Check the index against `console.args-count()`.

Learn: https://desireco.github.io/zhex/errors.html#argument-missing

## argument-type

An argument's type does not match the parameter, an inline named record literal or destructuring pattern has a missing or unknown field, or a codec does not support the value type.

Fix: There are no implicit conversions; convert at the call site. For `xs + [x]` the hint points to `list.concat([a, b])`, and for `list.concat(a)` on a flat list it points to passing one list of lists. When the checker can trace the value to the word that produced it, the message says where it comes from.

Learn: https://desireco.github.io/zhex/errors.html#argument-type

## arithmetic-type

`- * / %` need `Int` operands.

Fix: When the checker can trace the value to the word that produced it, the message says where it comes from.

Learn: https://desireco.github.io/zhex/errors.html#arithmetic-type

## array-range

An array coordinate is outside `-extent .. extent - 1` for its axis.

Fix: Negative coordinates count from the end (`-1` is the last index on that axis).

Learn: https://desireco.github.io/zhex/errors.html#array-range

## array-rank

An array shape or index has the wrong rank.

Learn: https://desireco.github.io/zhex/errors.html#array-rank

## array-shape

An array extent is negative.

Learn: https://desireco.github.io/zhex/errors.html#array-shape

## assignment-type

A binding annotation must match its value's type.

Fix: The new value's type differs from the variable's type. There are no implicit conversions; convert explicitly (for example `int.to-string`). When the checker can trace the value to the word that produced it, the message says where it comes from.

Learn: https://desireco.github.io/zhex/errors.html#assignment-type

## bool-operand

`and`/`or` need `Bool` on both sides.

Fix: Comparisons produce `Bool`; integers do not. When the checker can trace the value to the word that produced it, the message says where it comes from.

Learn: https://desireco.github.io/zhex/errors.html#bool-operand

## branch-type

The branches of an `if` or the cases of a `match` end in different types where the value is read.

Fix: Give both arms the same type, or put the block on an ordinary line to drop what the arms produce.

Learn: https://desireco.github.io/zhex/errors.html#branch-type

## buffer-range

`buffer.line` or `buffer.set-line` received an index outside the buffer's `\n`-delimited lines.

Fix: A trailing newline keeps an empty last line and there is no negative-index rule; the bytes are validated as UTF-8 first, so invalid bytes fail `buffer-utf8` instead. The failure lives inside the `Result` and surfaces through `try`; check the index against `buffer.line-count` first.

Learn: https://desireco.github.io/zhex/errors.html#buffer-range

## buffer-utf8

A `Buffer` holds bytes that are not valid UTF-8, so `buffer.to-text`, `buffer.line`, `buffer.set-line`, or `buffer.line-count` cannot read it as text.

Fix: This follows `buffer.append-bytes` with non-UTF-8 data: `buffer.line-count` raises it at runtime, so do a plain `buffer.line` or `buffer.set-line`, and `buffer.to-text` and a `try` or `catch` on the line words fail inside a `Result`. Decode with `buffer.to-text-lossy` for the pinned maximal-subpart replacement, keep the data as `Bytes` through `buffer.to-bytes`, or fix the bytes before using the line views.

Learn: https://desireco.github.io/zhex/errors.html#buffer-utf8

## bytes-limit

A `Bytes` allocation or a `Buffer` growth would exceed the 64 MiB limit.

Fix: `bytes.from-utf8` and `bytes.concat` (plain or checked) check the size before allocating, a `const` bytes constructor folds the same cap at check time, and `buffer.append`, `buffer.append-bytes`, `buffer.add-line`, and `buffer.set-line` check the resulting byte length before growing a buffer (message `buffer exceeds 64 MiB limit`; the buffer stays unchanged, and a `try` or `catch` on `buffer.set-line` selects the checked `Result`). Work in chunks or use a smaller input.

Learn: https://desireco.github.io/zhex/errors.html#bytes-limit

## bytes-range

A byte value or byte index is out of range: `bytes.from-list` received an element outside 0 through 255 (the message names the first offending value before anything is allocated), or `bytes.at` / bracket indexing received an index outside `-length .. length - 1` (negative indexes count from the end, and the details carry `index` and `length`).

Fix: Validate the byte or check `bytes.length` first.

Learn: https://desireco.github.io/zhex/errors.html#bytes-range

## bytes-utf8

`bytes.to-utf8` received bytes that are not valid UTF-8.

Fix: Use `bytes.to-utf8-lossy` for the pinned maximal-subpart replacement decoding, or encode valid UTF-8 with `bytes.from-utf8`.

Learn: https://desireco.github.io/zhex/errors.html#bytes-utf8

## cancelled

A blocking host operation was interrupted by SIGINT or SIGTERM.

Fix: The `operation` names the interrupted word and the message repeats it (`read-line was cancelled`, `proc.wait was cancelled`, and so on): `read-line`, `console.read-all`, a `console.lines` loop, `terminal.read-key`, `duration.sleep`, a blocking `file.lock`, `proc.run`, `proc.spawn`, `proc.write-line`, `proc.write-bytes`, `proc.read-line`, `proc.wait`, `net.fetch`, `net.read-line`, `net.read-chunk`, `net.accept`, `net.respond`, `net.respond-stream`, and `net.write-chunk`. It is an ordinary catchable `Result` error in the common `Error` family: handle it with `catch`, clean up, and continue; the next blocking call can be cancelled again because consuming the error resets the pending flag. A cancellation already pending when one of these words is called fails it at once (a blocking `file.lock` notices it only while it waits) — even for a zero or negative `duration.sleep`, before `proc.run` or `proc.spawn` launches a child, and before `proc.write-line` or `proc.write-bytes` writes a byte (those two writes are never interrupted midway). A `console.lines()` loop is the exception to handling it: a cancelled loop stops the program after its defers run. An unhandled cancellation prints this diagnostic and exits nonzero. A second signal while a cancellation is still pending (for example in a pure-Zhex loop that never reaches a blocking word) terminates immediately with default signal behavior. A cancelled `proc.run` kills the whole process group before returning the error, and so does a `proc.wait` cancelled mid-wait — unless the child already exited, in which case its status wins — while a cancellation already pending when `proc.wait` is called fails without waiting or killing, leaving cleanup to the caller's `defer proc.kill`. A cancelled `proc.read-line` never kills the child or touches the pipes: the stream stays open, a partial line is kept for the retry, and a line already buffered wins over the signal. Compiled browser and WASI builds have no OS signal handling and never raise this error (every word in that list except `read-line`, `console.read-all`, and the `console.lines` loop is fenced there). Local `file.*` reads and writes and `proc.open-url` are not interruptible in v1.

Learn: https://desireco.github.io/zhex/errors.html#cancelled

## check-clock

`check.clock(instant)` sets the time for one test, so it stands only in a `*.test.zhex` file.

Fix: A program or a module can never give a wrong time to the code that uses it. Set the clock in a `word test-...()` of a test file and run the file with `zhex test`.

Learn: https://desireco.github.io/zhex/errors.html#check-clock

## check-equal

`check.equal(actual, expected, label = "")` failed because `actual` and `expected` differ structurally.

Fix: Inspect the reported difference (value, index, key, field, or variant) and fix the code under test or the expected value.

Learn: https://desireco.github.io/zhex/errors.html#check-equal

## check-fail

`check.fail(message)` triggered an explicit assertion failure.

Fix: Inspect the failing branch and message.

Learn: https://desireco.github.io/zhex/errors.html#check-fail

## check-false

`check.false(value, label = "")` failed because the condition evaluated to `true`.

Fix: Inspect the expression and fix the code under test or the expectation.

Learn: https://desireco.github.io/zhex/errors.html#check-false

## check-files

`check.files()` and `check.fail-next-write(reason = "other")` provide an isolated in-memory filesystem for one test, so they stand only in a `*.test.zhex` file.

Fix: While in-memory files are active, external process calls (`proc.run`, `proc.spawn`, `proc.open-url`) are also refused with `check-files` because child processes cannot see in-memory test files.

Learn: https://desireco.github.io/zhex/errors.html#check-files

## check-not-equal

`check.not-equal(actual, expected, label = "")` failed because both values are structurally equal.

Fix: Fix the code under test or the expectation.

Learn: https://desireco.github.io/zhex/errors.html#check-not-equal

## check-true

`check.true(value, label = "")` failed because the condition evaluated to `false`.

Fix: Inspect the expression and fix the code under test or the expectation.

Learn: https://desireco.github.io/zhex/errors.html#check-true

## collection-iterating

An active iteration prevents mutation of the traversed collection.

Fix: Mutate a different collection or wait until traversal finishes.

Learn: https://desireco.github.io/zhex/errors.html#collection-iterating

## collection-limit

A list, array, or `bytes.to-list` result would exceed the runtime limit of 1,000,000 elements.

Fix: Reduce its size.

Learn: https://desireco.github.io/zhex/errors.html#collection-limit

## compare-type

Equality comparison needs matching `Int`, `Bool`, `String`, `Bytes`, or `Json` values, or matching records, choices, lists, arrays, sets, maps, and `Option`s built from them.

Fix: Two different types cannot be compared, and neither can a type with a part that is a word, file, process, lock, net handle, `Buffer`, `Error`, `Result`, or `Unit`; the hint names that part. If one side is a `Result`, add postfix `try` to unwrap it. For `Option.None == Option.None`, neither side gives the type: annotate one, as in `let empty: Option<Int> = Option.None`. When the checker can trace the value to the word that produced it, the message says where it comes from.

Learn: https://desireco.github.io/zhex/errors.html#compare-type

## condition-type

An `if` condition must be `Bool`.

Fix: Comparisons return `Bool`; integers and strings do not. When the checker can trace the value to the word that produced it, the message says where it comes from.

Learn: https://desireco.github.io/zhex/errors.html#condition-type

## console-exit-status

`console.exit` requires a status from 0 through 255.

Fix: Choose a portable exit status in that range.

Learn: https://desireco.github.io/zhex/errors.html#console-exit-status

## console-input

Reading from the input stream failed.

Fix: For `read-line`, end of input fails with `reason` `end-of-file` (Ctrl-D or piped EOF; an empty line is a success, not this error) and a genuine read failure carries `read-failed`; for `console.read-all`, end of input is success (empty input is `""`) and only a read failure raises this code with `reason` `read-failed`. Read the detail with `error.detail` to tell them apart. The failure propagates through `try` and exits the program; check that input is available. A `console.lines()` loop treats the end of input as its normal end; for it only a failed read raises this code, with operation `console.lines`, and `catch` cannot handle it.

Learn: https://desireco.github.io/zhex/errors.html#console-input

## console-output

Writing to the output stream failed — `print` and `console.write` both.

Fix: Check that the output is writable (closed pipes fail this way).

Learn: https://desireco.github.io/zhex/errors.html#console-output

## console-utf8

The input read from standard input is not valid UTF-8: a line from `read-line`, or all remaining input from `console.read-all`.

Fix: Zhex reads UTF-8 text; supply the input as UTF-8. From a `console.lines()` loop the failure stops the program, and `catch` cannot handle it.

Learn: https://desireco.github.io/zhex/errors.html#console-utf8

## const-cycle

A `const` declaration depends on itself, directly or through other constants.

Fix: Break the cycle so every constant evaluates from already-defined values.

Learn: https://desireco.github.io/zhex/errors.html#const-cycle

## const-expr

A `const` initializer must be a compile-time pure expression: literals, operators, grouping parentheses, other constants (and record field reads on them), list and map literals of those, value-only record or choice constructors, words that are kept and not called (`add(_, 1)`, or the name alone, `double`), and the narrow `Bytes` constructor allowlist `bytes.empty()` and `bytes.from-utf8(<const String>)` (arbitrary non-UTF-8 byte constants wait for a byte literal — `bytes.from-list` and the `encoding.*` decoders return a `Result` and are not const expressions).

Fix: Move other calls, comprehensions, control flow, or runtime bindings into a `word` or `let`.

Learn: https://desireco.github.io/zhex/errors.html#const-expr

## const-location

`const` declarations are only allowed at the top level of a file or module, alongside `word`, `type`, and `use`.

Fix: Move the declaration to the top level, or use `let` for a local binding inside a word or block.

Learn: https://desireco.github.io/zhex/errors.html#const-location

## const-type

A `const` holds `Int`, `Bool`, `String`, `Bytes`, a word such as `add(_, 1)`, and lists, maps, inline named records, and nominal `record` or `choice` values of those.

Fix: `Array` and `Set`, which have no literal, resources (`Buffer`, `File`), `Unit`, `Result`, and `Error` cannot be module constants; a fixed set of texts or numbers can be a list, asked with `list.contains`. Every use of a constant list or map gives a copy, so the constant itself never changes. A constant is worked out before types are inferred, so the types of a word it holds have to be written: at the word, or as the constant's type, as in `const f: (Int) -> Int = guess(_)`.

Learn: https://desireco.github.io/zhex/errors.html#const-type

## date-parse

A date string is invalid.

Fix: Use a Gregorian date in `YYYY-MM-DD` form.

Learn: https://desireco.github.io/zhex/errors.html#date-parse

## defer-location

`defer` takes one call, not a bare expression, partial application, constructor, or nested `defer`, and `return`, `break`, and `continue` cannot appear inside a deferred call's `catch` handler.

Fix: Write the cleanup as one call such as `defer file.close(f)`; move other work into a helper word, and let the deferred call finish normally.

Learn: https://desireco.github.io/zhex/errors.html#defer-location

## defer-result

A deferred call yields a `Result` or uses `try`, so an unhandled failure would escape at word exit.

Fix: Handle the failure with `catch` inside the defer (`defer risky() catch e ...`), or call a helper word that returns `Unit`.

Learn: https://desireco.github.io/zhex/errors.html#defer-result

## depth-limit

Word recursion passed the runtime depth limit of 256.

Fix: Rewrite the recursion as a loop with `var` and `for`; loops have no depth limit.

Learn: https://desireco.github.io/zhex/errors.html#depth-limit

## division-zero

Division or remainder by zero.

Fix: Guard the divisor with a condition first.

Learn: https://desireco.github.io/zhex/errors.html#division-zero

## doctest-check

A `## >` example's expression failed to check or evaluate by itself.

Fix: Fix the expression so it checks and evaluates — a naked fallible call needs `try`, and a Result cannot be echoed bare.

Learn: https://desireco.github.io/zhex/errors.html#doctest-check

## doctest-mismatch

A `## >` example in a word's doc produced a different value than the expected output lines after it (they run until a blank doc line or the next `## >` line).

Fix: Update the expected output, or fix the word. Checked by `zhex doctests <file>`; `zhex run` never executes docs.

Learn: https://desireco.github.io/zhex/errors.html#doctest-mismatch

## duplicate-name

This name is already defined in the same scope, or a field name appears more than once in an inline named record type, literal, or destructuring pattern.

Fix: Choose a fresh name; shadowing is not allowed. The name of a module brought in by `use` counts as defined too: a constant cannot reuse it, because qualified lookups like `mod.word` would resolve the constant instead. Importing the same module name from both the embedded standard library and a sibling file — `use std/foo` and `use foo` in either order — is also a duplicate name; import it once.

Learn: https://desireco.github.io/zhex/errors.html#duplicate-name

## duplicate-word

A word with this name already exists, or it collides with a host word.

Fix: Rename one of them.

Learn: https://desireco.github.io/zhex/errors.html#duplicate-word

## duration-parse

A duration string is invalid or outside the supported nanosecond range.

Learn: https://desireco.github.io/zhex/errors.html#duration-parse

## empty-block

A block header is followed by nothing.

Fix: Every block needs at least one statement.

Learn: https://desireco.github.io/zhex/errors.html#empty-block

## encoding-decode

`encoding.base64-decode`, `encoding.base64url-decode`, `encoding.hex-decode`, `encoding.url-decode`, or `encoding.form-decode` received malformed input.

Fix: The failure lives inside the `Result`, the operation names the word, and `error.detail(error, "reason")` tells the cases apart: `invalid-character` (whitespace or a character outside the alphabet, with an `offset` detail), `bad-padding` (a length or padding shape the alphabet cannot have, or non-canonical trailing bits), `odd-length` (hex text of odd length, with a `length` detail), `invalid-escape` (a `%` not followed by two hex digits, with an `offset` detail), `invalid-utf8` (percent-decoded bytes that are not valid UTF-8), `too-large` (the decoded `Bytes` would exceed the 64 MiB cap, checked before allocation; the `limit` detail carries it), or `other` (a decode failure outside the classified cases). Fix the input, or handle the failure with `catch`.

Learn: https://desireco.github.io/zhex/errors.html#encoding-decode

## env-parse

A line of the file given to `env.load` is not a KEY=VALUE assignment: the `=` is missing, the key is empty, or the key contains spaces.

Fix: The message names the line number and the offending text. Lines before the malformed one are already applied and stay applied — env.load never overrides, so rerunning after fixing the file keeps the earlier values.

Learn: https://desireco.github.io/zhex/errors.html#env-parse

## env-read

`env.load` could not read the file: it is missing, or the process may not read it.

Fix: The message names the path and the operating system's reason; the failure lives inside the `Result` and surfaces through `try`.

Learn: https://desireco.github.io/zhex/errors.html#env-read

## expected-expression

A token cannot start an expression where one is required.

Learn: https://desireco.github.io/zhex/errors.html#expected-expression

## expected-indent

A construct needs an indented block on the following lines.

Fix: Indent the body four spaces. Open `()`, `[]`, and `{}` delimiters can continue expressions across lines, but do not replace a required block body.

Learn: https://desireco.github.io/zhex/errors.html#expected-indent

## expected-name

A keyword appears where a name is required, or a declared name contains a dot.

Fix: `word`, `let`, `var`, `if`, `then`, and the other keywords are reserved — the hint says it is a keyword and to take another name. A dot qualifies a word or constant of a used module, so a `use` names the module alone, and a file's `const` and `word` declarations take one name without dots — other files call them qualified. Only the REPL accepts a word declared under a qualified name, because a session replaces an adopted word under the name it was adopted by.

Learn: https://desireco.github.io/zhex/errors.html#expected-name

## expected-token

The parser expected a specific token and found something else.

Fix: The message names both; fix the line to match the expected grammar. When a `[` follows `List`, `Array`, `Map`, `Option`, or `Result` in a type annotation or result signature, the hint names the angle-bracket spelling: write `Result<Int, Error>`, not `Result[Int, Error]`. When `catch` or `try` appears inside `[…]`, bind the value on a line before or use `map.get(m, key, fallback)`.

Learn: https://desireco.github.io/zhex/errors.html#expected-token

## file-delete

`file.delete` or `file.delete-tree` could not delete the path.

Fix: `file.delete` removes a file or an empty folder only, so it fails on a missing path and on a folder that holds entries; `file.delete-tree` removes a folder with everything in it. Both refuse the top of the file system as `permission-denied`, and the operating system can refuse either. `file.delete-tree` also refuses a path whose last part is `.` or `..` before anything is removed, trailing slashes included, with one message on every target: name the folder itself. `error.detail(error, "reason")` is `not-found`, `permission-denied`, or `other`.

Learn: https://desireco.github.io/zhex/errors.html#file-delete

## file-exists

`file.exists` could not answer for the path: the message names the path and the operating system's reason, and the failure carries the not-found/permission-denied/other taxonomy in its details.

Fix: A missing path is not this failure — it is the answer `false`; apply `try` or `catch` to inspect the checked form's failures.

Learn: https://desireco.github.io/zhex/errors.html#file-exists

## file-free-space

`file.free-space` could not report the bytes available on the volume containing the path: the path does not exist, or the platform cannot answer for it.

Fix: The message names the path and the reason; the failure lives inside the `Result` and surfaces through `try`.

Learn: https://desireco.github.io/zhex/errors.html#file-free-space

## file-list

`file.list` could not list the folder: the folder is missing, or the process may not read it, or the path is a file.

Fix: The message names the folder and the operating system's reason; the failure lives inside the `Result` and surfaces through `try`.

Learn: https://desireco.github.io/zhex/errors.html#file-list

## file-lock

`file.lock` could not take the advisory lock: the lock file could not be opened or created (missing parent, permission — reasons `not-found`/`permission-denied`/`other`), the path is a symbolic link (`reason` `other` — lock files are never followed through symlinks), or another holder already owns the lock and `wait` is false (`reason` `busy`).

Fix: Locks are advisory and per open file description: locking the same path twice from the same process contends exactly like two processes. The failure lives inside the `Result` and surfaces through `try`.

Learn: https://desireco.github.io/zhex/errors.html#file-lock

## file-make-folder

`file.make-folder` or `file.make-temp-folder` could not create the folder.

Fix: For `file.make-folder`: a parent is missing (pass `parents: true` to create ancestors), or the target already exists (the default one-level form refuses it; `parents: true` tolerates an existing folder), or the process may not write the parent. For `file.make-temp-folder`: the prefix contains a path separator or NUL (`reason` `invalid-argument`, rejected before anything is created), or the system temporary folder could not be used (`reason` `not-found`/`permission-denied`/`other`). The message names the path or prefix and the operating system's reason; the failure lives inside the `Result` and surfaces through `try`. For a race-free `0o700` folder, use `file.make-folder-private`; for a private temporary folder, use `file.make-temp-folder`.

Learn: https://desireco.github.io/zhex/errors.html#file-make-folder

## file-mode

`file.set-mode` or `file.make-folder-private` could not apply the permission bits.

Fix: For `file.set-mode`: the mode is outside `0 .. 0o777` (`reason` `invalid-argument`, rejected before the operating system is asked — setuid/setgid/sticky are out of scope), or the chmod failed (`reason` `not-found`/`permission-denied`/`other`). For `file.make-folder-private`: a parent is missing while `parents` is false (`not-found`), the leaf already exists and is not a folder, or already exists while `parents` is false (`other`), or the process may not create or tighten the folder (`permission-denied`). The message names the path and the reason; the failure lives inside the `Result` and surfaces through `try`.

Learn: https://desireco.github.io/zhex/errors.html#file-mode

## file-modified

`file.modified` could not get the modification time of the path: it is missing, or the process may not stat it.

Fix: The message names the path and the operating system's reason; the failure lives inside the `Result` and surfaces through `try`.

Learn: https://desireco.github.io/zhex/errors.html#file-modified

## file-move

`file.move` could not rename the source to the target: the source is missing, the target exists (pass `overwrite: true` to replace an existing file), the target is a folder (never replaced in either mode), the two paths are on different devices (no copy fallback), or the process may not rename.

Fix: The check-then-act window between the target check and the rename is inherent: a target that appears in between is left to the rename itself. The message names both paths and the reason; the failure lives inside the `Result` and surfaces through `try`.

Learn: https://desireco.github.io/zhex/errors.html#file-move

## file-open

`file.open`, `file.open-bytes`, `file.read`, `file.read-bytes`, `file.read-lossy`, or a `file.stream` loop could not open the path.

Fix: The message names the path and the operating system's reason, and the `reason` detail (read it with `error.detail`) is `not-found`, `permission-denied`, or `other`; check the path and its permissions. The failure lives inside the `Result` and surfaces through `try` or `catch`.

Learn: https://desireco.github.io/zhex/errors.html#file-open

## file-read

A read from a file failed — a closed file, the wrong read word for the handle's mode, a `max-bytes` outside its range, a `file.read-bytes` file over its bound, or an operating-system read failure — and the `reason` detail names which: `closed`, `wrong-mode`, `invalid-argument`, `too-large`, or `read-failed`.

Fix: Read the detail with `error.detail`. End of file is not a failure: `file.read-line` and `file.read-chunk` answer it with `Option.None`. `closed`: the file was already closed with `file.close`. `wrong-mode`: `file.read-chunk` needs a byte-mode file from `file.open-bytes` and `file.read-line` needs a line-mode file from `file.open`; `closed` wins when both apply. `invalid-argument`: `max-bytes` is valid from 0 to 67108864 for `file.read-bytes` and from 1 to 16777216 for `file.read-chunk`, checked before the path or the handle is touched. `too-large`: `file.read-bytes` found more than `max-bytes` bytes and returned nothing partial — raise the bound, or read the file in chunks with `file.open-bytes` and `file.read-chunk`. `read-failed`: the operating system's read failed after the open, as for a directory, which opens but does not read. Every case lives inside the `Result` and surfaces through `try` or `catch`.

Learn: https://desireco.github.io/zhex/errors.html#file-read

## file-size

`file.size` could not get the size of the path: it is missing, or the process may not stat it.

Fix: The message names the path and the operating system's reason; the failure lives inside the `Result` and surfaces through `try`.

Learn: https://desireco.github.io/zhex/errors.html#file-size

## file-sync

`file.sync` could not flush the path to durable storage: the path is missing, the process may not open it, or the underlying sync failed.

Fix: On Unix the file or directory is opened and synced; on Windows a regular file syncs and a directory sync is a documented no-op (returning `Ok(Unit)`), so the same durable commit sequence works on every platform. The message names the path and the operating system's reason; the failure lives inside the `Result` and surfaces through `try`.

Learn: https://desireco.github.io/zhex/errors.html#file-sync

## file-utf8

A file's content, or a line of it, is not valid UTF-8.

Fix: Only the strict text reads raise it — `file.read`, `file.read-line`, and `file.stream`. Re-save the file as UTF-8, or choose the byte side: `file.read-lossy(path)` replaces each invalid sequence with U+FFFD under the pinned maximal-subpart rule and never fails on encoding, and `file.read-bytes(path)` returns the raw `Bytes` without validation.

Learn: https://desireco.github.io/zhex/errors.html#file-utf8

## file-write

`file.write`, `file.write-bytes`, or `file.write-private` could not open, write, or close the path; the message names the path, the failing phase, and the operating system's reason.

Fix: The failure lives inside the `Result` and surfaces through `try`; a failed write may leave a partial or truncated file, and a missing parent directory is never created. `file.write-bytes` writes an immutable `Bytes` value directly, so it has no per-call byte-range check. `file.write-private` creates at `0o600` and chmods `0o600`, so the file never exists with group or other bits regardless of umask.

Learn: https://desireco.github.io/zhex/errors.html#file-write

## flow-location

A `|>` one-line flow appeared unparenthesized where a separator cannot stand — inside an operator expression, a list or map literal, an index, a condition, or a loop or `flow` header.

Fix: Parenthesize the flow like `(x |> step)`, or move it to its own line, a binding or assignment right-hand side, after `return`, or a parenthesized call argument; inside a `flow` or `with` block, `|>` separates a step line's steps.

Learn: https://desireco.github.io/zhex/errors.html#flow-location

## flow-step

A `flow` block needs at least one step word.

Fix: Write one step per line — or several separated by `|>`; the first receives the seed value.

Learn: https://desireco.github.io/zhex/errors.html#flow-step

## if-location

A one-line `if` value appeared where it cannot stand unparenthesized: beside an operator, or nested inside another one.

Fix: Parenthesize the if value, as in `1 + (if a then b else c)` or `if a then (if b then c else d) else e`, or write the block form. A one-line if value also cannot end in `try`, and `fail` cannot leave the word from one — the block form does both.

Learn: https://desireco.github.io/zhex/errors.html#if-location

## immutable-name

A name defined with `let` cannot be reassigned.

Fix: Declare it with `var` to allow updates. A constant cannot be reassigned either, and the list or map it holds cannot be changed: name a copy first, as in `let mine = days`, and change that.

Learn: https://desireco.github.io/zhex/errors.html#immutable-name

## indentation

A line's indent is not a multiple of four spaces, or it opens more than one level at once.

Fix: Each block indents exactly four spaces from its parent.

Learn: https://desireco.github.io/zhex/errors.html#indentation

## inline-record-arity

An inline named record type, literal, or destructuring pattern needs at least two fields.

Fix: Write grouping `(x)` for values, or add a second named field such as `(cols: Int, rows: Int)`.

Learn: https://desireco.github.io/zhex/errors.html#inline-record-arity

## instant-parse

An instant string is invalid.

Fix: Include a date, time, and explicit RFC 3339 offset.

Learn: https://desireco.github.io/zhex/errors.html#instant-parse

## int-shift-count

A shift word's count is negative.

Fix: Shift counts are zero or more; compute the count from nonnegative values or guard it with a condition first.

Learn: https://desireco.github.io/zhex/errors.html#int-shift-count

## int-shift-width

A shift count of 64 or more in a build whose Int is 64 bits wide: compiled WebAssembly and the browser engine.

Fix: Keep the count below 64 there, or use the interpreter or a native build, whose Int carries the full 128-bit width.

Learn: https://desireco.github.io/zhex/errors.html#int-shift-width

## integer-literal

An integer literal is malformed: invalid digits for its base, a base prefix with no digits, or a digit separator that is not between two digits.

Fix: Write hex as `0xFF`, octal as `0o600`, binary as `0b1010_0101`, and keep separators between digits, as in `1_000_000`.

Learn: https://desireco.github.io/zhex/errors.html#integer-literal

## integer-literal-range

An integer literal is outside the signed 128-bit range.

Fix: Keep literals within ±170141183460469231731687303715884105727; compute larger values at runtime.

Learn: https://desireco.github.io/zhex/errors.html#integer-literal-range

## integer-overflow

An arithmetic result does not fit in a signed 128-bit integer.

Fix: Overflow is an error in Zhex, not a wraparound; keep intermediate values in range.

Learn: https://desireco.github.io/zhex/errors.html#integer-overflow

## json-depth

JSON nesting exceeds the supported depth of 256.

Fix: Reduce the nesting.

Learn: https://desireco.github.io/zhex/errors.html#json-depth

## json-field

A JSON object has an unknown, duplicate, or missing required field.

Fix: Inspect the path and reason. The field words (`json.text`, `json.int`, `json.bool`, `json.list`, `json.object`) raise it with the details `field` and `reason`: `missing` when the object has no such member, `wrong-type` when the member is of another kind or the value read is not an object. Handle it with `catch`, or read the member with `json.field`, which returns an `Option`.

Learn: https://desireco.github.io/zhex/errors.html#json-field

## json-range

A JSON integer or collection exceeds the supported range.

Fix: Correct the value, or reduce the size of the list or object.

Learn: https://desireco.github.io/zhex/errors.html#json-range

## json-syntax

JSON text is invalid or contains more than one value.

Fix: Correct the input syntax.

Learn: https://desireco.github.io/zhex/errors.html#json-syntax

## json-type

A JSON value does not match the expected Zhex type.

Fix: Inspect the path and correct the value.

Learn: https://desireco.github.io/zhex/errors.html#json-type

## list-range

The list index is outside `-length .. length - 1`, an insert index is outside `0 .. length`, or the list is empty where `list.first` or `list.last` needs an element.

Fix: Negative indexes count from the end (`-1` is the last element); check `list.length` first or handle the failure with `catch`.

Learn: https://desireco.github.io/zhex/errors.html#list-range

## loop-control

`break` or `continue` appeared outside a `while` or `for` loop — at the top level or in a word body outside a loop.

Fix: Put it directly in a loop body; it targets the innermost enclosing loop. `collect` entries and comprehension clauses take expressions, so `break` or `continue` there is rejected earlier as `expected-expression`.

Learn: https://desireco.github.io/zhex/errors.html#loop-control

## main-parameters

A file whose top level has no statements names `word main` as its entry point, and `zhex run` and `zhex compile` call it with no arguments.

Fix: Remove the parameter list from `word main`, or rename the word. Beside top-level statements, in an imported file, and in the REPL, `main` is an ordinary word name.

Learn: https://desireco.github.io/zhex/errors.html#main-parameters

## module-body

An imported file contains top-level statements.

Fix: Imported files declare words only; move the statements into the file you run — a zero-argument `word main` there is invoked as the entry point.

Learn: https://desireco.github.io/zhex/errors.html#module-body

## needs-limit

Code in this file reaches a service outside the program that the file's `needs` line does not name, or that `--needs=` does not allow for this run.

Fix: The message shows the way from the place in the file to the built-in word: `store.load → http.fetch → net.fetch`. Take the call out of the file if it does not belong there, or write the line that the hint shows. The line makes a file honest and easy to review; it is no sandbox, and a file that may need `proc` can start any program.

Learn: https://desireco.github.io/zhex/errors.html#needs-limit

## needs-location

A `needs` line stands at the top of a file, before its first word, type, constant or statement, with the `use` lines above or below it.

Fix: Move the line there. The REPL takes no such line, because it belongs to a file.

Learn: https://desireco.github.io/zhex/errors.html#needs-location

## needs-service

A `needs` line takes the services `file`, `net`, `proc`, `env`, `console`, `terminal`, `clock` and `random`, each once and with commas between them, or `nothing` alone.

Fix: Write all services of a file in one line.

Learn: https://desireco.github.io/zhex/errors.html#needs-service

## nesting-limit

Expressions or blocks nest past the parser's limit.

Fix: Split the expression into named parts with `let`.

Learn: https://desireco.github.io/zhex/errors.html#nesting-limit

## net-accept

`net.accept` could not produce a request: the timeout is negative (`reason` `invalid-argument`), the listener is closed (`reason` `closed` — close-listener is idempotent and unblocks a blocked accept), the request head failed to read or parse — oversized, malformed, or closed before complete (`reason` `other`, message `net.accept: request read failed`), or the wait was cancelled (#337, code `cancelled`).

Fix: A timeout of `0` (the default) waits forever; a positive timeout returns `Ok(Option.None)` when no connection arrives within it.

Learn: https://desireco.github.io/zhex/errors.html#net-accept

## net-listen

`net.listen` could not bind the server socket: the host or port is invalid (`reason` `invalid-argument` — an empty host, a host with a scheme, path, whitespace, control bytes, or an unbracketed colon, or a port outside `0..65535`; port `0` binds an ephemeral port), the address is already bound (`reason` `address-in-use`), the process may not bind it (`reason` `permission-denied`), or the bind failed otherwise (`reason` `other`).

Fix: The message names only the host and port the caller supplied; the failure lives inside the `Result` and surfaces through `try`.

Learn: https://desireco.github.io/zhex/errors.html#net-listen

## net-read

A streaming body read over a `NetStream` failed: `net.read-line` or `net.read-chunk`.

Fix: The `operation` names the reader and the `reason` detail names which case, read it with `error.detail`: `invalid-argument` (`max-bytes` must be positive for `net.read-line` and within `1..16777216` for `net.read-chunk`, and `timeout-ms` must be a positive number of milliseconds within the supported range), `timeout` (the stall watchdog elapsed with no bytes — the idle clock resets on every byte — leaving the stream open with the buffered partial bytes intact for a retry), `too-large` (`net.read-line`'s line exceeded `max-bytes`; the failure is sticky for the stream, whose line channel cannot recover — close it), `used` (the stream was already read as lines or as chunks; the reader kind locks on the first read attempt, and switching fails), `closed` (the stream was closed by `net.close` or `net.close-response`, aborting any pending read), or `other` (the body's transport failed mid-stream; the failure is sticky). Messages name the operation, the rejected argument number, and fixed reason text — never a URL, header, or body byte. `Option.None` is end of file and it is sticky. Cancellation ends a blocked read with the `cancelled` error instead (operation `net.read-line` or `net.read-chunk`), leaving the stream open.

Learn: https://desireco.github.io/zhex/errors.html#net-read

## net-request

An HTTP client operation failed: `net.fetch`.

Fix: The `operation` is `net.fetch` and the `reason` detail names which case, read it with `error.detail`: `invalid-url` (the URL must be absolute `http://` or `https://` with a host, a decimal port `1..65535` when present, no userinfo, and no control characters), `invalid-argument` (the method must be a non-empty HTTP token and `timeout-ms` a positive number of milliseconds within the supported range), `invalid-header` (a header name or value is malformed, `Host` has more than one value, a host-owned `Content-Length` or `Transfer-Encoding` header was supplied, or the request headers exceed the 1 MiB limit), `dns` (host name resolution failed), `connect` (the connection failed before response headers arrived), `tls` (the TLS handshake or certificate verification failed), `timeout` (`timeout-ms` elapsed before the response headers arrived), `refused` (the connection was refused), or `other` (a malformed response or the response header limit). Messages name the method and host only — never the raw URL, query string, userinfo, headers, or body. HTTPS always verifies certificates against the system roots; there is no insecure mode. A cancellation ends an in-flight fetch with the `cancelled` error instead. Every HTTP status is data: 2xx, 3xx (redirects are never followed), 4xx, and 5xx all return `Ok(NetResponse)`.

Learn: https://desireco.github.io/zhex/errors.html#net-request

## net-respond

`net.respond`, `net.respond-stream`, `net.write-chunk`, or `net.finish-response` could not complete the response: the status is outside `100..599` or the status text is invalid (`reason` `invalid-argument`), a header name or value is invalid or `Content-Length`/`Transfer-Encoding`/`Connection` was supplied — the host owns response framing (`reason` `invalid-header`), the request was already answered (`reason` `already-responded` — mixing `net.respond` and `net.respond-stream` on one request fails the same way), the request or writer is closed (`reason` `closed`), a write failed because the peer disconnected (`reason` `write-failed`), or something unclassified happened (`reason` `other`).

Fix: Validation happens before any byte is written, so a rejected response sends nothing; `error.operation` names the failing word. Streaming chunks flush immediately (`Transfer-Encoding: chunked`), every response is `Connection: close`, and the failure lives inside the `Result`.

Learn: https://desireco.github.io/zhex/errors.html#net-respond

## not-available-in-build

The build that ran the program does not provide this construct.

Fix: `zhex compile` fences constructs its emitter does not support yet, `duration.sleep` among them (compiled WebAssembly has no timer or cancellation), and compiled WebAssembly (browser and WASI) does not carry the `encoding.*`, `hash.*`, and `random.*` words, nor the process and environment snapshot words `proc.run`, `proc.open-url`, `proc.spawn`, `proc.write-line`, `proc.write-bytes`, `proc.close-stdin`, `proc.read-line`, `proc.wait`, `proc.kill`, and `env.all`, nor the `net.*` HTTP client words and the `NetResponse`/`NetStream` resource types (there is no networking path in either WebAssembly skin); the browser engine build has no filesystem, console arguments, terminal access, process launching, full environment snapshot, networking, or blocking timer (`file.*` filesystem words, `file.stream`, `console.arg`, `env.load`, `env.all`, `proc.run`, `proc.open-url`, `proc.spawn`, `proc.write-line`, `proc.write-bytes`, `proc.close-stdin`, `proc.read-line`, `proc.wait`, `proc.kill`, `duration.sleep`, the `terminal.*` words, and the `net.*` words). Run the program with `zhex run`, or rewrite it with constructs the build supports.

Learn: https://desireco.github.io/zhex/errors.html#not-available-in-build

## operand-types

A binary operator got two different operand types.

Fix: If one side is a `Result`, add postfix `try` to unwrap it. To compare an `Option<T>` with a plain value, wrap the value: `x == Option.Some(value)`. When the checker can trace the value to the word that produced it, the message says where it comes from.

Learn: https://desireco.github.io/zhex/errors.html#operand-types

## option-invalid

`console.options` could not read the program's arguments into the options record.

Fix: The message names the option. The `option` detail holds the option as it was given, and `reason` is `unknown` (no field has that name; a close name is suggested), `missing-value` (the option stands last, or an argument that begins with `--` follows it; write `--name=value` for such a value), `wrong-value` (an `Int` field needs a whole number, and a `Bool` field takes only `true` or `false` after `=`) or `repeated` (only a `List<String>` option may be given more than once). The failure lives inside the `Result`: print `error.message` and `console.usage`, and end the program.

Learn: https://desireco.github.io/zhex/errors.html#option-invalid

## ordering-type

Ordering comparison (`< <= > >=`) needs `Int` operands.

Fix: When the checker can trace the value to the word that produced it, the message says where it comes from.

Learn: https://desireco.github.io/zhex/errors.html#ordering-type

## output-unwritable

The `--profile=pprof=<path>` output file could not be created because its folder is missing or not writable.

Fix: Create the folder, or pass a path inside an existing one. This code belongs to the command line, not to a program: `--report=json` reports it, and the text report keeps the operating system's line.

Learn: https://desireco.github.io/zhex/errors.html#output-unwritable

## print-type

`print` accepts one `Int`, `String`, `Bool`, `Bytes`, or `Set` value, or an inline named record whose fields are all printable.

Fix: If it received a `Result`, add postfix `try` to unwrap it; convert other values to text first, such as `buffer.to-text(b) try` for a buffer (strict UTF-8) or `buffer.to-text-lossy(b)` for bytes. To look at a value of any other type, show it with `value.show`, as in `print(value.show(xs))` for a list. When the checker can trace the value to the word that produced it, the message says where it comes from.

Learn: https://desireco.github.io/zhex/errors.html#print-type

## private-use

A word, record, or inline named record field type beginning with an underscore is private to its module.

Fix: Public declarations cannot expose a private record type, including inside inline named record fields. Make the declaration private or use a public type.

Learn: https://desireco.github.io/zhex/errors.html#private-use

## process-io

A `proc.spawn` child's stream or wait failed: `proc.write-line`, `proc.write-bytes`, `proc.read-line`, or `proc.wait`.

Fix: The `reason` detail names which case, read it with `error.detail`: `invalid-argument` (a non-positive `max-bytes`, or a negative or out-of-range `timeout-ms`), `timeout` (`proc.read-line` received no line within the idle timeout — the stream stays open with any partial line preserved for retry; `proc.wait` hit its bound and killed the process group), `too-large` (`proc.read-line` saw a line longer than `max-bytes`; the oversized line is discarded and the next read resynchronizes), `closed` (the child's stdin was closed by `proc.close-stdin` or released by `proc.kill`), `write-failed` (the operating system refused the write, usually because the child exited without reading), `read-failed` (an unexpected stdout read failure), or `other` (a wait failure reading the exit status). A nonzero exit status is data, not this error: `proc.wait` returns it as `Ok`. Handle the Result with `try` or `catch`.

Learn: https://desireco.github.io/zhex/errors.html#process-io

## process-open-url

`proc.open-url` rejected the URL or could not launch the platform opener.

Fix: The `reason` detail names which case, read it with `error.detail`: `invalid-argument` (the URL contains a control character, or is not an `http://` or `https://` URL with a non-empty host — `file://`, flag-like arguments, and bare paths are all rejected), `launch` (the platform opener could not be started or exited nonzero), or `other` (the platform has no opener). The message never echoes control characters back. When the opener is unavailable, print the URL for manual opening; handle the Result with `try` or `catch`.

Learn: https://desireco.github.io/zhex/errors.html#process-open-url

## process-run

`proc.run` could not validate its arguments, use the working directory, launch the executable, or capture output.

Fix: The `reason` detail names which case, read it with `error.detail`: `invalid-argument` (an empty `argv` or empty `argv[0]`, a NUL byte in an argv element, a non-positive or out-of-range `timeout-ms`, a negative `max-bytes`, or an invalid `env` key or value), `workdir` (the working directory is missing or not a folder — `proc.run` never creates it), `launch` (the executable could not be started), `capture` (a capture file could not be created or read), or `other` (an unexpected wait or setup failure). A nonzero exit is data, not this error: `proc.run` returns `Ok` with `exit-code` set, so check `exit-code` instead of catching. Fix the arguments or the path, or handle the Result with `try` or `catch`.

Learn: https://desireco.github.io/zhex/errors.html#process-run

## process-spawn

`proc.spawn` could not validate its arguments, use the working directory, or launch the executable.

Fix: The `reason` detail names which case, read it with `error.detail`: `invalid-argument` (an empty `argv`, an empty `argv[0]`, a NUL byte in an argv element, an invalid `env` key or value, or a `stderr-mode` that is not `inherit`, `discard`, or `file:<path>`), `workdir` (the working directory is missing or not a folder — `proc.spawn` never creates it), `launch` (the executable could not be started), or `other` (a pipe or stderr-log setup failure; the message names the log path when one could not be opened). Fix the arguments or the path, or handle the Result with `try` or `catch`.

Learn: https://desireco.github.io/zhex/errors.html#process-spawn

## random-error

`random.secure-bytes`, `random.secure-int`, or `random.uuid` failed inside the `Result`; the operation names the word and `error.detail(error, "reason")` carries the case.

Fix: `invalid-argument`: `random.secure-bytes(count)` with `count` below 0 or above 1,048,576 (the `limit` detail carries the bound), or `random.secure-int(min, max)` with `min` greater than `max`. `entropy`: the operating system's secure random source could not be read — retry or handle the failure; a random value is never fabricated from a weaker source.

Learn: https://desireco.github.io/zhex/errors.html#random-error

## range-context

`range`, `file.stream`, and `console.lines` exist only in a `for` header — a loop, a `collect` entry, or a comprehension clause: `for n in range(start, end)`, `for line in file.stream(path)`, and `for line in console.lines()`.

Fix: They cannot be called elsewhere, and `range` is never a value.

Learn: https://desireco.github.io/zhex/errors.html#range-context

## range-step

The step of `range(start, end, step)` must not be 0.

Fix: A literal 0 fails before the program runs; any other zero fails when the loop is reached.

Learn: https://desireco.github.io/zhex/errors.html#range-step

## range-type

The bounds and step of `range(start, end[, step])` must all be `Int`; the path of `file.stream(path)` must be `String`.

Learn: https://desireco.github.io/zhex/errors.html#range-type

## replace-empty

`text.replace`, `text.replace-once`, or `text.between` was called with an empty text to look for: `old` for the replace words, or `from` or `to` for `text.between`.

Fix: Every position matches an empty string, so there is no sane result; this is a bug signal, not a recoverable case. Pass nonempty search text.

Learn: https://desireco.github.io/zhex/errors.html#replace-empty

## source-unreadable

A file named on the command line could not be read: it is missing, it is a folder where a file is expected, or the process may not read it.

Fix: Check the path and the working directory, or the file's permissions. The file is the program given to `zhex run`, `zhex doctests`, or `zhex bench`, a folder, test file, or doctest file given to or found by `zhex test`, or a benchmark's `--stdin` input; `file` is the path and the message carries the operating system's reason. This code belongs to the command line, not to a program: `--report=json` reports it, and the text report keeps the operating system's line.

Learn: https://desireco.github.io/zhex/errors.html#source-unreadable

## source-utf8

The file is not valid UTF-8.

Fix: Re-save it as UTF-8; Zhex source has no other encoding.

Learn: https://desireco.github.io/zhex/errors.html#source-utf8

## string-escape

A string contains an escape Zhex does not support, or invalid UTF-8.

Fix: Strings are double-quoted and use Go-style escapes like `\n` and `\"`.

Learn: https://desireco.github.io/zhex/errors.html#string-escape

## tab-character

A tab appeared outside a string.

Fix: Indentation is four spaces per level; replace tabs with spaces.

Learn: https://desireco.github.io/zhex/errors.html#tab-character

## temporal-invalid

Numeric date or time components are outside their valid range.

Learn: https://desireco.github.io/zhex/errors.html#temporal-invalid

## temporal-range

Temporal arithmetic or construction produced a value outside the supported range.

Fix: `duration.new` and `duration.from-milliseconds` received a count a signed 64-bit nanosecond `Duration` cannot hold (`duration.from-milliseconds` accepts `-9223372036854` through `9223372036854`), or `date.add-days`, `duration.between`, `instant.add-duration`, and the zoned arithmetic left the supported range. The `operation` names the word. Keep counts within the range; the failure is a hard runtime diagnostic, not a `Result`.

Learn: https://desireco.github.io/zhex/errors.html#temporal-range

## terminal-raw

A terminal operation failed: `terminal.enter-raw`, `terminal.leave-raw`, or `terminal.read-key`.

Fix: The `reason` detail names which case, read it with `error.detail`: `not-a-tty` (standard input is not a terminal), `not-raw` (`terminal.read-key` requires raw mode; call `terminal.enter-raw` first), `invalid-argument` (a negative `read-key` timeout), `ioctl-failed` (the terminal syscall failed; the message carries the operating system's reason), or `other` (the platform has no terminal support). Check `terminal.stdin-is-tty()` before entering raw mode, pair `terminal.enter-raw() try` with `defer terminal.leave-raw()` (cooked mode is also restored automatically at program exit), and keep the timeout non-negative.

Learn: https://desireco.github.io/zhex/errors.html#terminal-raw

## terminal-size

`terminal.size` could not read the terminal's dimensions.

Fix: The `reason` detail names which case, read it with `error.detail`: `not-a-tty` (none of standard output, standard error, and standard input is a terminal — size tries them in that order), `ioctl-failed` (the window-size query failed; the message carries the operating system's reason), or `other` (the platform has no terminal support). Check `terminal.stdout-is-tty()` (or the stderr/stdin words) before querying, or handle the Result and fall back to default dimensions.

Learn: https://desireco.github.io/zhex/errors.html#terminal-size

## test-failed

A `.test.zhex` file run by `zhex test` exited nonzero without a diagnostic of its own — a failed `test.check` label, a deliberate exit, or a crash.

Fix: Run `zhex run <file>` to see the failing check in place.

Learn: https://desireco.github.io/zhex/errors.html#test-failed

## text-block

A `"""` text block must open alone at the end of its line — nothing but spaces or a comment may follow the opening marks — and every line of the block needs at least the indentation of the closing `"""`: a line with fewer spaces, and not empty, is refused at that line.

Fix: Write `"abc"` for a one-line string, or indent the block's lines to the closing marks.

Learn: https://desireco.github.io/zhex/errors.html#text-block

## text-code-point

`text.from-code-points` received a code point that is not valid Unicode: negative, above U+10FFFF, or a surrogate half (U+D800..U+DFFF).

Fix: Strings are UTF-8 text, so those values have no encoding; this is a bug signal, not a recoverable case. Check the numbers before building the list.

Learn: https://desireco.github.io/zhex/errors.html#text-code-point

## text-once

`text.replace-once` found no occurrence of `old`, or more than one.

Fix: It replaces exactly one place, so it needs `old` to occur once; the message says how many times it occurred and the `count` detail holds the number. The failure lives inside the `Result` and surfaces through `try` or `catch`. Check with `text.contains` or use `text.replace` to change every occurrence.

Learn: https://desireco.github.io/zhex/errors.html#text-once

## text-pad-fill

`text.pad-left` or `text.pad-right` received a fill that is not exactly one code point.

Fix: Padding reaches an exact width only by repeating a single character, and an empty or multi-code-point fill cannot land on an arbitrary width. Pass a one-code-point fill, or omit it to pad with spaces.

Learn: https://desireco.github.io/zhex/errors.html#text-pad-fill

## text-pad-width

`text.pad-left` or `text.pad-right` received a negative width.

Fix: The width is the target length, so a negative value has no meaning; this is a bug signal, not a recoverable case. Pass a width of zero or more — padding never truncates, so a width at or below the text's length returns the text unchanged.

Learn: https://desireco.github.io/zhex/errors.html#text-pad-width

## text-range

`text.insert` received an insert index outside `0 .. length`, counted in code points: the length appends, and negative indexes do not count from the end, as with `list.insert`.

Fix: Check `text.length` first. `text.slice` and `text.remove` clamp their bounds and never raise it.

Learn: https://desireco.github.io/zhex/errors.html#text-range

## text-repeat-count

`text.repeat` received a negative count.

Fix: A negative count has no meaning — zero already produces the empty string; this is a bug signal, not a recoverable case. Pass a count of zero or more.

Learn: https://desireco.github.io/zhex/errors.html#text-repeat-count

## text-to-int

The text given to `text.to-int` is not a signed 128-bit decimal integer.

Fix: It accepts only digits, with an optional sign; surrounding whitespace is ignored.

Learn: https://desireco.github.io/zhex/errors.html#text-to-int

## text-value

A text with values, `$"..."` or a `$"""` block, has a place the compiler cannot fill.

Fix: A value between `{` and `}` is an expression of type `String` or `Int` that closes on its own line; a comment or a text block cannot stand in it, and a `case` cannot be such a text. Write `{{` and `}}` for the braces themselves, and make a `String` of any other type first: `$"ready: {if-ready(flag)}"` with a word that answers a `String`.

Learn: https://desireco.github.io/zhex/errors.html#text-value

## time-parse

A time string is invalid.

Fix: Use `HH:MM:SS`, optionally followed by fractional seconds.

Learn: https://desireco.github.io/zhex/errors.html#time-parse

## timezone-load

A named time zone is invalid or unavailable.

Fix: Use UTC or an IANA time zone name. `timezone.system` also fails with this code when `TZ` names a zone `timezone.load` rejects or when no zone is found in `TZ`, `/etc/localtime`, or `/etc/timezone`; the message names where it looked and says to name one with `timezone.load`.

Learn: https://desireco.github.io/zhex/errors.html#timezone-load

## try-input

Postfix `try` needs a `Result` to unwrap, and `catch` a `Result` or an `Option`.

Fix: Results come from fallible words and operations. `None` has no error, so `try` cannot pass it on and `catch` cannot name it: give a fallback, `env.get("HOME") catch "/tmp"`, or read the `Option` with `match`. Inside a word, propagation requires a declared Result with the same error type.

Learn: https://desireco.github.io/zhex/errors.html#try-input

## unary-type

The unary operator (`-`, `not`) received the wrong type.

Fix: `-` needs `Int`; `not` needs `Bool`. When the checker can trace the value to the word that produced it, the message says where it comes from.

Learn: https://desireco.github.io/zhex/errors.html#unary-type

## unclosed-delimiter

An opening parenthesis, bracket, or brace has no matching closing delimiter.

Learn: https://desireco.github.io/zhex/errors.html#unclosed-delimiter

## unexpected-character

A character cannot start any token.

Fix: Check for stray punctuation or a non-ASCII symbol; names are ASCII letters, digits, underscores, and hyphenated segments.

Learn: https://desireco.github.io/zhex/errors.html#unexpected-character

## unhandled-result

Handle or propagate each Result with `catch` or `try`.

Fix: A binding cannot hold a Result: add `try` or `catch` to the right side of `let` or `var`. A `Result` cannot be stored in a record, collection, choice payload, or inline named record field.

Learn: https://desireco.github.io/zhex/errors.html#unhandled-result

## unknown-name

No binding, word, or record field has this name.

Fix: The hint suggests the closest known one; if the name contains a hyphen, that hyphen is part of the name — subtraction is written `a - b` with spaces.

Learn: https://desireco.github.io/zhex/errors.html#unknown-name

## unknown-type

A written type is not valid: an unknown name, a recursive or generic definition where that is not supported, or a `Set` without exactly one element type of `Int`, `String`, or `Bool`.

Fix: Check the spelling against the built-in types and your records, choices, and aliases, and use `List<T>` when the elements cannot be Set elements.

Learn: https://desireco.github.io/zhex/errors.html#unknown-type

## unknown-word

No word with this name exists.

Fix: The hint suggests the closest known word (or notes that `range` stands in `for` and in `[… for …]`); check the spelling or define it.

Learn: https://desireco.github.io/zhex/errors.html#unknown-word

## unneeded-service

A service in the file's `needs` line that nothing in the file needs.

Fix: Take it out, so that the line says what the file really reaches; the hint shows the whole line. It is a warning, not an error, and shows where `unread-name` does: in the language server, `zhex run --report=json`, `zhex test`, and `zhex check`, which takes `--strict` to make it fail.

Learn: https://desireco.github.io/zhex/errors.html#unneeded-service

## unread-name

A name nothing reads: a `let` or `var`, a parameter, a name in a pattern, a loop or `catch name` binding, a private word, type, or constant, or a module in a `use`.

Fix: It is often a mistake — a name that was meant and another one used, or something a change left behind. A `var` that is written and never read counts as not read, and a word that only its own body calls (alone or with words it only calls with) counts as not used. It is a warning, not an error: the program runs, and the exit status does not change. `zhex run` stays quiet; the warning shows in the language server, in `zhex run --report=json`, in `zhex test`, and in `zhex check`, which checks files and folders without running them and takes `--strict` to make a warning fail. Names that begin with `_` are never reported — a leading underscore marks the name as deliberately unread — except at the top of a file, where `_` makes a word, type, or constant private: there the use counts. Public words, types, and constants are never reported, since another file may use them, and neither are `test-*` words or `main`.

Learn: https://desireco.github.io/zhex/errors.html#unread-name

## unsupported-code

An internal invariant failed: the checker approved something the evaluator cannot run.

Fix: This is a bug in Zhex, not in your program — please report the program that triggered it.

Learn: https://desireco.github.io/zhex/errors.html#unsupported-code

## unterminated-string

A string literal has no closing quote before the end of the line.

Fix: Close it on the same line; strings do not continue across newlines.

Learn: https://desireco.github.io/zhex/errors.html#unterminated-string

## unterminated-text-block

A `"""` text block has no closing line — a line holding nothing but spaces before `"""`.

Fix: Close the block with such a line; the spaces in front of its closing marks are stripped from the front of every line of the block.

Learn: https://desireco.github.io/zhex/errors.html#unterminated-text-block

## unused-value

A line computes a value that nothing uses.

Fix: Calls stay allowed for their effects, including with `try` or `catch` and as the last step of a flow; a literal, name, field, index, operator, comparison, record, list, map, partial, or comprehension on an ordinary line is refused. In a word that answers that type, write `return …` to answer here, or remove the line; elsewhere, bind it with `let`, or remove the line. The last line of a value word, the right side of a binding, a `collect` block, a doctest, and a REPL entry are read and stay allowed. A line that only names a word, such as `hello`, does not call it: write `hello()`.

Learn: https://desireco.github.io/zhex/errors.html#unused-value

## use-cycle

Modules import each other in a circle; the message spells the files in the cycle.

Fix: A circle has no first file to check, so one `use` in the cycle must be removed.

Learn: https://desireco.github.io/zhex/errors.html#use-cycle

## use-location

A `use` appears inside a word body or another block.

Fix: `use` is a top-level statement; move it to the top level of the file.

Learn: https://desireco.github.io/zhex/errors.html#use-location

## use-missing

A `use` names a module that could not be loaded.

Fix: For a sibling import, the message names the module and the searched path — the `<name>.zhex` next to the importing file. Create that file or fix the module name in the `use`. For `use std/<name>`, the message states that the name is not a shipped standard module, and the hint suggests the closest shipped module or lists the shipped modules. A standard module imports only via `use std/<name>`; a plain `use` inside a standard module fails `use-missing` without consulting the caller's resolver.

Learn: https://desireco.github.io/zhex/errors.html#use-missing

## use-reserved

A module is named a built-in host namespace: `text`, `int`, `buffer`, `bytes`, `encoding`, `hash`, `random`, `net`, `file`, `console`, `error`, `list`, `array`, `map`, `set`, `json`, `xml`, `date`, `time`, `duration`, `instant`, `timezone`, `zoned`, `env`, `check`, `terminal`, or `proc`.

Fix: Those prefixes belong to the built-in operations, so neither a sibling module nor a `use std/<name>` module can take one. Rename the module.

Learn: https://desireco.github.io/zhex/errors.html#use-reserved

## with-location

A `with` line did not directly follow the expression line it continues.

Fix: Put `with` on the next line below the seed expression, at the same indentation, with no blank line between. In the REPL, write the explicit `flow` form — `flow` on the seed line with `with` directly below it — because the REPL submits a bare seed line as its own entry.

Learn: https://desireco.github.io/zhex/errors.html#with-location

## with-seed

A `with` block's seed produces Unit, so no step can receive it.

Fix: Give `with` a value-producing expression line.

Learn: https://desireco.github.io/zhex/errors.html#with-seed

## with-step

A `with` step name resolved neither through the block's namespace nor as a word in scope.

Fix: Spell the step as a qualified name, or define the word it names.

Learn: https://desireco.github.io/zhex/errors.html#with-step

## word-result

The word's final statement produces a different type than its declared result.

Fix: Make the last statement's type match the signature, or fix the signature. A `return` fails the same way when its value is not the word's result type, when it carries a value out of a word that returns nothing, when it is bare in a word that returns a value, or when it stands at the top level. In a word with no declared result, the message names the two places that disagree. A word with no declared result whose last line is an `if` or `match` with arms of different types fails the same way: if the word returns nothing, declare `-> Unit`; otherwise give both arms the same type. When return inference finds two types that do not fit — a last line against a declared result, two returns, two arms, list elements, a caller's reading of an inferred word — the message names both types and both lines, with the caret under the second value. When one type is the Result of the other, the hint names `try` or `catch`.

Learn: https://desireco.github.io/zhex/errors.html#word-result

## xml-depth

XML nesting exceeds the supported depth of 256.

Fix: Reduce the nesting.

Learn: https://desireco.github.io/zhex/errors.html#xml-depth

## xml-field

An XML element or attribute name is unknown, duplicated, missing, collides with its counterpart, or is namespace-qualified.

Fix: Inspect the path and reason.

Learn: https://desireco.github.io/zhex/errors.html#xml-field

## xml-range

An XML integer or document exceeds the supported range.

Fix: Correct the value or reduce the element count.

Learn: https://desireco.github.io/zhex/errors.html#xml-range

## xml-syntax

XML text is invalid, carries a DTD or entity declaration, uses an undefined entity, or has more than one root element.

Fix: Correct the input syntax.

Learn: https://desireco.github.io/zhex/errors.html#xml-syntax

## xml-type

An XML element or attribute does not match the expected Zhex type, or mixes text with child elements.

Fix: Inspect the path and correct the value.

Learn: https://desireco.github.io/zhex/errors.html#xml-type

