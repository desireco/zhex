---
title: Buffers
description: Accumulate text and binary bytes with one mutable Buffer value.
section: Standard library
order: 80
---

A `Buffer` is one mutable accumulator for both text and binary data: a growable byte sequence behind a name. Use it when a program builds text piece by piece (lines or raw chunks) or assembles bytes such as a file body or an archive. `String` is the immutable text value and [Bytes](bytes.html) the immutable byte value; a `Buffer` is where either one grows.

```zhex
let lines = buffer.new()
buffer.add-line(lines, "first")
buffer.add-line(lines, "second")
buffer.set-line(lines, 1, "updated") try
print(buffer.to-text(lines) try)
```

This prints:

```text
first
updated
```

## Operations

| Signature | Result and behavior |
| --- | --- |
| `buffer.new() -> Buffer` | Create an empty buffer. |
| `buffer.add-line(Buffer, String) -> Buffer` | Append one line under the `\n`-join contract and return the same buffer. |
| `buffer.append(Buffer, String) -> Buffer` | Append the UTF-8 bytes of the text with no separator; `append(b, "")` does nothing. |
| `buffer.append-bytes(Buffer, Bytes) -> Buffer` | Append raw bytes; the empty `Bytes` does nothing. |
| `buffer.clear(Buffer) -> Buffer` | Reset to zero bytes in constant time and return the same buffer. |
| `buffer.byte-length(Buffer) -> Int` | Return the number of bytes. |
| `buffer.to-bytes(Buffer) -> Bytes` | Return a fresh immutable `Bytes` snapshot (a copy). |
| `buffer.to-text(Buffer) -> Result<String, Error>` | Decode strict UTF-8; the failure lives inside the `Result`. |
| `buffer.to-text-lossy(Buffer) -> String` | Decode with the pinned maximal-subpart replacement rule; never fails. |
| `buffer.line-count(Buffer) -> Int` | Return the number of `\n`-delimited lines. |
| `buffer.line(Buffer, Int) -> Result<String, Error>` | On success, return the line at a zero-based index. |
| `buffer.set-line(Buffer, Int, String) -> Result<Buffer, Error>` | On success, replace the line at a zero-based index and return the buffer. |

Mutation words return their receiver, so chained calls and `flow` steps thread one buffer through successive mutations:

```zhex
let report = flow buffer.new()
with buffer
    append("status: ")
    append("ok")
    add-line("")
    append-bytes(bytes.from-utf8("done"))
print(buffer.byte-length(report))
print(buffer.to-text(report) try)
```

This prints `15` and `status: ok\ndone`: the empty `add-line` added the newline after `ok`, and the appended bytes followed it.

## Text accumulation

`buffer.append` adds text exactly as given, so `buffer.to-text` returns what was appended: `to-text(append(new(), text))` is `ok(text)` for every string, including ones with embedded or trailing newlines. One hundred thousand single-line appends stay linear — the buffer grows by doubling, never by copying per append.

`buffer.add-line` keeps the line-join contract: lines are separated by `\n` with no trailing newline, so `add-line("a")` then `add-line("b")` reads `a\nb`. Two details follow from the byte-backed storage:

- `buffer.add-line(b, "")` on an empty buffer makes one empty line (`line-count` is `1`, `to-text` is `ok("")`), and a later `add-line` joins after it.
- `add-line` after `buffer.append(b, "a\n")` appends `\n` and then the line, because the buffer already holds content: the result reads `a\n\nb` (three lines).

## Line views

The line words read the bytes as UTF-8 lines: `buffer.line-count` counts `\n`-delimited segments, keeping a trailing empty line — `append(b, "a\n")` has two lines, `"a"` and `""`, unlike `text.line-count`, which drops it. `buffer.line` returns one segment and `buffer.set-line` replaces one segment's bytes, preserving the surrounding newlines; a replacement that itself contains `\n` becomes several lines in later views, and setting the only line to `""` keeps one empty line.

`buffer.line` and `buffer.set-line` fail when the index is negative or is at least the line count. Add `try` to either call to propagate that failure, or use `catch` to supply a fallback. A user word that lets the failure escape through `try` receives an inferred Result signature; explicit `Result<T, Error>` signatures remain supported. See [results and error handling](results.html).

## Binary accumulation and extraction

`buffer.append-bytes` stores any byte, so a buffer can hold data that is not text. Extraction comes in three forms:

- `buffer.to-bytes(b)` always succeeds and returns an immutable copy: later changes to the buffer never touch the returned `Bytes`.
- `buffer.to-text(b)` validates UTF-8 strictly and fails with `buffer-utf8` inside the `Result` when the bytes are not text; handle it with `try` or `catch`.
- `buffer.to-text-lossy(b)` never fails: each invalid byte sequence becomes one U+FFFD under the same pinned rule as `bytes.to-utf8-lossy` (see [Bytes](bytes.html)).

```zhex
let body = buffer.new()
buffer.append-bytes(body, bytes.from-list([0, 255, 65, 128, 10]) try)
print(buffer.byte-length(body))          # 5
print(buffer.to-bytes(body))            # bytes(5)
print(buffer.to-text-lossy(body))        # "\u0000\uFFFDA\uFFFD\n"
print(buffer.to-text(body) catch "binary data")
```

The line views read text only: on a buffer that is not valid UTF-8, `buffer.line` and `buffer.set-line` fail with `buffer-utf8` inside their Results and `buffer.line-count` raises the runtime `buffer-utf8` diagnostic.

## Resource rules

Names refer to the same buffer value; binding it with `let` does not make a copy. A second name observes changes made through the first. Buffers cannot be compared with `==` or `!=`, and `print` does not accept a `Buffer`; convert it with `buffer.to-text(b) try` (or `buffer.to-text-lossy(b)` for bytes) first. A buffer is not a `const` and `check.equal` does not compare it — compare `buffer.to-bytes` snapshots instead.

Every growing operation (`append`, `append-bytes`, `add-line`, `set-line`) checks the resulting byte length against the 64 MiB safety cap before allocating and fails with `bytes-limit` (`buffer exceeds 64 MiB limit`) without changing the buffer; `set-line` reports it inside its `Result`. `to-bytes` and `to-text-lossy` are never capped on their output.

For whole-file input as text, see [file operations](files.html). For line and word counts over a string, see [text operations](text.html).

To stream a large binary file in bounded memory, open it in byte mode with `file.open-bytes` and append each `file.read-chunk` result into a buffer with `buffer.append-bytes`, snapshotting once with `buffer.to-bytes`; see [chunked byte reads](files.html#chunked-byte-reads).
