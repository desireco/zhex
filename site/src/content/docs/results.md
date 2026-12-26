---
title: Results and error handling
description: Infer or declare fallible word signatures, propagate or recover Result failures, and inspect structured errors.
section: Language
order: 50
---

Built-in operations that can fail return a `Result` containing either a success value or an error. User word parameter annotations may be omitted when the body and calls in the same program determine one concrete type; `Result` is never a word parameter type. A return annotation may also be omitted when the body determines one concrete success type. When a `try` can let a built-in error escape, the checker infers the word's effective `Result<T, Error>` signature. A pure word keeps its inferred or declared success type. Successful values are wrapped once at the word boundary, so ordinary words do not need `ok(...)` around their final value.

```zhex
word parse-count(raw: String)
    flow raw
        text.trim
        text.to-int try

flow " 12 "
    parse-count try
    print
```

This prints `12`. The body infers the success type `Int`; `text.to-int try` can fail with `Error`, so callers see `parse-count(raw: String) -> Result<Int, Error>` and must use `try` or `catch`. If a body does not determine one concrete success type—for example, an unconstrained recursive cycle or an empty list result—add a return annotation.

The one built-in error type is `Error`. Every failed built-in carries a diagnostic code and the operation that failed (`error.code`, `error.operation`), with the specifics in `error.detail`. User-defined error types are not part of the language. Input and parsing built-ins keep their explicit `Result<T, E>` signatures; selected collection operations offer checked forms.

The built-ins that return results include `read-line`, `text.to-int`, `console.arg`, file operations, the strict `buffer.to-text`, `net.fetch`, and checked list, array, and buffer-line operations. See [console](console.html), [files](files.html), [buffers](buffers.html), [network](net.html), and [lists and arrays](collections.html) for their success types and failure cases.

## Propagate with `try`

Postfix `try` unwraps success. On failure, it returns the error to the caller. The checker determines the escaping error family for a user word and includes it in that word's effective signature. Each caller still marks a fallible call with `try`, whether it uses a direct call or a flow step.

```zhex
word load-count(raw: String) -> Int
    parse-count(raw) try

print(load-count("12") try)
```

Using `parse-count` from the example above, `load-count` also has effective signature `Result<Int, Error>`. At the program boundary, a top-level `try` keeps the existing behavior: an unhandled error prints the source-located diagnostic and the run exits nonzero. When that diagnostic is located inside a standard module, it also names the line of your code that called it; see [errors from standard modules](diagnostics.html#errors-from-standard-modules).

Forward calls, recursion, and imported words contribute their escaping effects to the effective signature. If uncaught `try` expressions can propagate more than one error family from a word, the checker rejects it; handle a failure with `catch` or convert it explicitly with `error.wrap` to the common `Error` family. Error families never widen implicitly. Runtime faults such as division by zero are not inferred as Result effects.

Partial functions carry a monomorphic arrow type. When their target is fallible, its `Result` appears in the function's return type and the error occurs only when the function is invoked; each caller then uses `try` or `catch`. A `try` on an explicitly supplied capture argument happens while creating the partial. The partial value itself is not a `Result`, so do not place `try` on its creation.

```zhex
word read-or-default(raw: String) -> Int
    text.to-int(raw) catch
        3

flow read-or-default("bad")
    print
```

A word that lets both `read-line` and `text.to-int` fail through `try` is rejected because they can propagate `Error` and `Error`. In `read-or-default`, the `catch` handles the parse failure, so the word remains a plain `Int` operation. If a handler itself contains an escaping `try`, that error family can still be inferred.

An explicit `Result<T, E>` result type remains available when code needs to construct a result directly. `ok(value)` and `err(error)` construct that explicit result; the success is not wrapped a second time:

```zhex
word parse-explicit(raw: String) -> Result<Int, Error>
    ok(text.to-int(raw) try)
```

This form remains compatible with inferred effects. It also allows a word to make its Result construction visible at the declaration and return points. `ok(...)` expects the plain success value, so a call that itself returns a `Result` needs `try` inside `ok`: `ok(made(x))` fails `argument-type` naming the call that can fail, with the hint `write ok(made(x) try)`. This holds whether the called word's `Result` type is written or inferred.

## Success without a value

A word whose result is `Result<Unit, Error>` succeeds with `ok()`:

```zhex
word require-name(name: String) -> Result<Unit, Error>
    if name == ""
        fail("name-missing", "a name is required")
    ok()
```

In a word that infers its `Result` from a `try` and returns nothing, a bare `return` leaves early and succeeds.

## Fail a word yourself

`fail(code, message)` is exactly `return err(error.new(code, message))`: it leaves the enclosing word with that error — the same code, message, and `error.new` operation, placed at the `fail` call — and `defer` still runs. It can end an `if` or `match` arm and a `catch` handler that gives a value, and a word using it, declared or inferred, is fallible, so its callers handle it with `try` or `catch`. At the top level it stops the program as that unhandled error. Inside `collect` and inside a `defer` it is refused, as `return` is.

`err` and `error.new` stay for errors made here and passed on elsewhere, and `error.wrap` stays for adding context to a caught error. `console.fail(message)` is different again: it ends the whole program with a message and no code, with no word boundary to catch at (see [console](console.html)).

## Recover with `catch`

Write `catch` after a Result-producing expression as a statement, optionally naming the error. Its indented body runs only on failure and must produce the success type `T`:

```zhex
let count = text.to-int("bad") catch problem
    print(error.code(problem))
    print("Using the default count.")
    3
print(count)
```

On success, the handler does not run and the expression produces the parsed integer. On failure, `problem` is available only in the handler and the last statement supplies the replacement integer. An `if` that ends the handler supplies that replacement, so its branches must end with the same type; only an `if` on its own line may end its branches with different types (see [control flow](control-flow.html)). `catch` handles returned Result failures; it does not catch runtime faults such as integer overflow or division by zero, including a runtime fault while evaluating the protected expression.

`catch` works after an `Option` too: it gives the value of `Option.Some`, and the fallback for `Option.None`. There is no error to name there. The fallback is worked out only when it is needed, and may leave with `return`, `break` or `continue`:

```zhex
let ages = {"Ada": 36}
print(ages["Bob"] catch 0)
let home = env.get("ZHEX_NO_SUCH_NAME") catch
    print("no home is set")
    "/tmp"
print(home)
```

`try` takes only a Result: `None` has no error to pass on. When a call gives a `Result<Option<T>, Error>`, the first `try` or `catch` handles the failure and the next `catch` the missing value.

A short fallback can stay on the same line. Everything after `catch` on that line is one fallback expression:

```zhex
let count = text.to-int("bad") catch 3
```

A name directly before the newline still names the error for an indented handler, so `catch problem` followed by an indented block keeps its meaning.

`true` and `false` are never names, so `catch false` is a fallback, not an error binding. The one-line fallback binds wherever an expression can: on `let`, assignment, and indexed-assignment right-hand sides (`items[0] = text.to-int("bad") catch 0`), as a standalone statement, and inside call arguments. Within an argument, everything up to the argument's boundary — the next comma, the closing parenthesis, or the statement's newline — forms the fallback:

```zhex
var count = 0
count = text.to-int("bad") catch 0
let xs: List<Int> = [1]
let ys = list.append(xs, text.to-int("bad") catch 0)
print(count)
print(ys[1])
```

This prints `0` twice: the assignment recovers with `0`, and the `catch` guards the second argument of the append. Guards bind where written: a `catch` on an argument guards that argument; guard a whole bare call by parenthesizing it and postfixing the guard. The indented-block handler and its lone-name error binding are statement forms — on a `let`, a name, or an indexed place alike, as in `items[0] = text.to-int("bad") catch problem` followed by an indented handler — and a `catch` on a flow-step argument guards that argument while whole steps keep `try`.

Inside a word, a final `catch` expression can supply the word's success value directly:

```zhex
word retry-count(raw: String) -> Int
    text.to-int(raw) catch
        3

flow retry-count("bad")
    print
```

The word stays a plain `Int` operation because it handles the parse failure locally. The `flow` sends the fallback value straight to `print`.

If a handler needs to preserve the failure instead of returning a fallback, a fallible word can leave the handler early with `return err(error)`. `return` leaves the whole word, so the handler needs no replacement value; `return value` works there too:

```zhex
word read-settings(path: String) -> String
    file.read(path) catch problem
        return err(error.wrap("settings-read", "could not read settings", problem))
```

`error.wrap` creates a common `Error` and keeps the original error as its cause and source location. For a cause-less domain error, use `error.new(code, message)`; both words also take [details](#details). The checker infers this word's effective signature as `Result<String, Error>`; `return err(...)` exits with an explicit error while an ordinary successful `String` is wrapped once at the word boundary.

## Details

`error.new(code, message, details)` and `error.wrap(code, message, cause, details)` take an optional `Map<String, String>` of named facts, so a caller reads them instead of matching the message text:

```zhex
let problem = error.new("stock-short", "not enough stock", {"item": "tea", "left": "2"})
print(error.detail(problem, "item"))
print(error.detail(problem, "left"))
```

The map is copied when the Error is created, so changing it afterwards does not change the Error. `error.detail` returns `""` for a name the Error does not have. A wrapped error has its own details, and the error `error.cause` returns keeps its own. No report prints details: not the diagnostic text, `--report=json`, or `--trace`, whose `error.new` and `error.wrap` events leave the argument out.

## Results must be handled immediately

A Result cannot be silently discarded. A bare fallible call is a checker error, even if its value is not used. A binding cannot hold one either, so handle it where you bind it:

```zhex
let count = text.to-int("12") try
print(count)
```

`let count = text.to-int("12")` is rejected with `binding count cannot hold a Result`, and so is the `var` form. Put `try` or `catch` on the right side. A REPL entry follows the same rule.

A caught error is an ordinary `Error` value: pass it to user-defined words, return it as the payload of `Result<T, Error>`, store it in `Error` fields and collections, and use it as a choice payload. `error.wrap(code, message, cause)` still converts one error into a fresh one while preserving the cause — context, never a requirement. Built-in `error.*` accessors and `error.wrap` accept the caught error directly. Error bindings are immutable.

The [error guide](diagnostics.html) documents error inspection and causes.

## Built-ins that return results

These built-in operations return a `Result` directly:

| Operation | Result type | Example failure |
| --- | --- | --- |
| `read-line(prompt)` | `Result<String, Error>` | End of input (reason detail `end-of-file`), invalid UTF-8, or input error (`read-failed`). |
| `text.to-int(text)` | `Result<Int, Error>` | Input is not a signed 128-bit decimal integer. |
| `console.arg(index)` | `Result<String, Error>` | Argument index is outside the supplied arguments. |
| `net.fetch(method, url, headers, body, timeout-ms = 300_000)` | `Result<NetResponse, Error>` | Transport or validation failure under the `net-request` code (reasons `invalid-url`, `invalid-argument`, `invalid-header`, `dns`, `connect`, `tls`, `timeout`, `refused`, `other`) or the `cancelled` error; every HTTP status is `Ok(NetResponse)`. See [network](net.html). |
| `file.read(path)` | `Result<String, Error>` | File cannot be opened or is invalid UTF-8. |
| `file.read-bytes(path, max-bytes = 67_108_864)` | `Result<Bytes, Error>` | File cannot be opened, a `max-bytes` outside `0..67_108_864` or a file over the bound (`file-read` reasons `invalid-argument`/`too-large`), or the read fails (`read-failed`); never invalid UTF-8. |
| `file.read-lossy(path)` | `Result<String, Error>` | File cannot be opened or the read fails; never invalid UTF-8 — invalid sequences become U+FFFD. |
| `file.open(path)` | `Result<File, Error>` | File cannot be opened. |
| `file.open-bytes(path)` | `Result<File, Error>` | File cannot be opened. |
| `file.read-line(file)` | `Result<Option<String>, Error>` | Closed file, wrong mode (a byte-mode handle), invalid UTF-8, or read failure; end of file is `Option.None`, not a failure. |
| `file.read-chunk(file, max-bytes = 65_536)` | `Result<Option<Bytes>, Error>` | A `max-bytes` outside `1..16_777_216` (`file-read` `invalid-argument`), a closed file, a wrong-mode (line-mode) handle, or a read failure; end of file is `Option.None`, not a failure. |
| `file.write(contents, path, append = false)` | `Result<Unit, Error>` | The path cannot be opened for writing, the write fails, or closing fails; a partial or truncated file may remain. |
| `file.set-mode(path, mode)` | `Result<Unit, Error>` | Mode outside `0..0o777` (`file-mode` `invalid-argument`, rejected before the syscall), or the chmod fails (`not-found`, `permission-denied`, or `other`). |
| `file.write-private(contents, path)` | `Result<Unit, Error>` | The path cannot be opened for writing (`file-write`, phase `open`), the write fails, or closing fails; the file is created at `0o600` and chmodded `0o600`. |
| `file.make-folder-private(path, parents = false)` | `Result<Unit, Error>` | Missing parent with `parents = false` (`file-mode` `not-found`), the leaf exists and is not a folder or already exists without `parents = true` (`file-mode` `other`), or the process may not create the folder. |
| `file.lock(path, shared = false, wait = false)` | `Result<Lock, Error>` | Another holder owns the lock and `wait = false` (`file-lock` `busy`), the path is a symbolic link (`file-lock` `other`), or the lock file cannot be opened or created; a blocking wait interrupted by SIGINT/SIGTERM fails with `cancelled`. |
| `net.listen(host, port)` | `Result<NetListener, Error>` | Invalid host or port outside `0..65535` (`net-listen` `invalid-argument`), the address is already bound (`address-in-use`), permission denied, or the bind failed otherwise (`other`). |
| `net.accept(listener, timeout-ms = 0)` | `Result<Option<NetRequest>, Error>` | Negative timeout (`net-accept` `invalid-argument`), closed listener (`closed`), a failed or oversized request head (`other`), or cancellation (`cancelled`). A positive timeout that elapses is `Ok(Option.None)`. |
| `net.respond(request, status, status-text, headers, body)` | `Result<Unit, Error>` | Status outside `100..599` or invalid status text (`net-respond` `invalid-argument`), invalid or framing header (`invalid-header`), already responded (`already-responded`), closed request (`closed`), failed write (`write-failed`), or cancellation (`cancelled`). |
| `net.respond-stream(request, status, status-text, headers)` | `Result<NetResponseWriter, Error>` | The same `net-respond` reasons as `net.respond`, minus the body argument. |
| `net.write-chunk(writer, data)` | `Result<Unit, Error>` | Finished writer (`net-respond` `closed`), peer disconnect (`write-failed`), or cancellation (`cancelled`). |
| `net.finish-response(writer)` | `Result<Unit, Error>` | Terminal-flush write failure (`net-respond` `write-failed`); a finished writer is a no-op success. |
| `buffer.to-text(buffer)` | `Result<String, Error>` | The buffer holds bytes that are not valid UTF-8 (`buffer-utf8`); use `buffer.to-text-lossy` for the replacement decoding. |

`buffer.line-count` stays a plain `Int`: over bytes that are not valid UTF-8 it raises the runtime `buffer-utf8` diagnostic instead of returning a `Result`, and `buffer.to-bytes` and `buffer.to-text-lossy` never fail. The growing words (`buffer.append`, `buffer.append-bytes`, `buffer.add-line`) fail with the runtime `bytes-limit` diagnostic past the cap and leave the buffer unchanged.
| `buffer.line(buffer, index)` | `Result<String, Error>` | Index is outside the buffer's `\n`-delimited lines (`buffer-range`), or the buffer holds bytes that are not valid UTF-8 (`buffer-utf8`). |
| `buffer.set-line(buffer, index, text)` | `Result<Buffer, Error>` | Index is outside the buffer's lines (`buffer-range`), the bytes are not valid UTF-8 (`buffer-utf8`), or the replacement would pass the 64 MiB cap (`bytes-limit`); success returns the buffer. |
| `list.try-map(list, transform)` | `Result<List<U>, Error>` | The `(T) -> Result<U, Error>` transform failed; that callback's own error is preserved unchanged, later callbacks are not called, and no partial list is exposed. |

List and array operations normally return ordinary values and report invalid operations as runtime diagnostics. Put `try` or `catch` directly on the operation to opt into the checked `Result` shown below; `try` unwraps success to the operation's ordinary result type:

| Guarded operation | Result type when guarded | Example failure |
| --- | --- | --- |
| `list.append(list, value)` | `Result<List<T>, Error>` | The collection is being iterated (`collection-iterating`) or the size limit is exceeded (`collection-limit`); success returns the list. |
| `list.concat(lists)` | `Result<List<T>, Error>` | The summed source lengths exceed the size limit (`collection-limit`) before any result list is allocated; success returns the fresh flattened list. |
| `list.append-all(list, more)` | `Result<List<T>, Error>` | The receiver is being iterated (`collection-iterating`) or the combined size exceeds the limit (`collection-limit`) before any change; success returns the receiver. |
| `list.remove-at(list, index)` | `Result<List<T>, Error>` | The receiver is being iterated (`collection-iterating`) or `index` is outside `-length .. length - 1` (`list-range`, with `index` and `length` details); failure leaves the list unchanged and success returns the receiver. |
| `list.insert(list, index, value)` | `Result<List<T>, Error>` | The collection is being iterated (`collection-iterating`), the size limit is exceeded (`collection-limit`), or the insertion point is outside `0 .. length` (`list-range`); success returns the list. |
| `list.first(list)` / `list.last(list)` | `Result<T, Error>` | The list is empty (`list-range`, with `index` and `length` details); success returns the end element. |
| `list[index]` | `Result<T, Error>` | Index is outside the list (`list-range`). |
| `(list[index] = value)` | `Result<Unit, Error>` | Invalid index or an active traversal prevents mutation. |
| `array.new(dimensions, fill)` | `Result<Array<T>, Error>` | Invalid rank/shape, or the element limit is exceeded. |
| `array.resize(array, dimensions, fill)` | `Result<Array<T>, Error>` | Invalid shape, limit exceeded, or an active traversal prevents mutation; success returns the array. |
| `array[i, j, ...]` | `Result<T, Error>` | Coordinates are outside the array (`array-range`). |
| `(array[i, j, ...] = value)` | `Result<Unit, Error>` | Invalid coordinates or an active traversal prevents mutation. |

See the [diagnostic guide](diagnostics.html) for structured error fields, and the [error catalog](../errors.html) for stable diagnostic codes.
