---
title: Bytes
description: Immutable binary values with the bytes.* vocabulary, UTF-8 strict and maximal-subpart lossy decoding, and a 64 MiB cap.
section: Standard library
order: 75
---

`Bytes` is Zhex's immutable binary value type — the binary twin of `String`. It stores one byte per byte and is backed by `[]byte` in the interpreter and native runtime and a packed `i8` array in WebAssembly. There is no literal syntax in v1: values come from the `bytes.*` constructors and conversions below.

`Bytes` is deeply immutable. It supports `==` and `!=` (byte-for-byte), `check.equal` and `check.not-equal` (with byte-offset and byte-length diffs), and `const`. It is safe in records, choices, `List<Bytes>`, `Map<String, Bytes>`, `Option<Bytes>`, and function parameters, returns, and partials. `Bytes` is **not** ordered (`< <= > >=` stay `Int`-only), **not** a `Map` key or `Set` element, and **not** iterable with `for`: convert small data with `bytes.to-list` (subject to the one-million-element cap) or loop large data with `bytes.length` plus `bytes.at`/indexing. `json.encode`, `json.decode`, and `xml.decode` reject `Bytes` at check time (`argument-type`); encode explicitly first with the [encoding](encoding.html) words (`encoding.base64-encode`, `encoding.hex-encode`), which also carry [hashing](hash.html) digests and [random](random.html) tokens into text.

`print` accepts `Bytes` and renders the bounded summary `bytes(<length>)` — `bytes(5)`, `bytes(0)` — in every target, the REPL echo, trace output, and `formatValue`.

## Vocabulary

| Signature | Result and behavior |
| --- | --- |
| `bytes.empty() -> Bytes` | The empty `Bytes` value. |
| `bytes.from-list(values: List<Int>) -> Result<Bytes, Error>` | Validates every element is 0 through 255 before allocating; the first offender fails `bytes-range` naming the value (`bytes.from-list byte <value> is outside 0..255`). Empty list → empty `Bytes`. |
| `bytes.to-list(bytes: Bytes) -> List<Int>` | One `Int` per byte in order; fails `collection-limit` past 1,000,000 bytes. Plain `List<Int>` (no `try`/`catch` form). |
| `bytes.length(bytes: Bytes) -> Int` | Number of bytes. |
| `bytes.at(bytes: Bytes, index: Int) -> Int` | One byte 0..255 with the list negative-index law (`-length .. length - 1`, `-1` is last). A plain call raises runtime `bytes-range` (`byte index is out of range`, details `index`/`length`); `try`/`catch` selects the checked `Result<Int, Error>` form. |
| `bytes.slice(bytes: Bytes, start: Int, end: Int) -> Bytes` | Total clamped half-open slice with negative bounds; never fails, `try`/`catch` rejected. |
| `bytes.concat(chunks: List<Bytes>) -> Bytes` | Joins chunks in order in one allocation after pre-checking the 64 MiB cap; empty list → empty `Bytes`. A plain call raises runtime `bytes-limit` on overflow; `try`/`catch` selects the checked `Result<Bytes, Error>` form. |
| `bytes.from-utf8(text: String) -> Bytes` | Encodes a `String` (always valid UTF-8) to `Bytes`; total, with runtime `bytes-limit` over the cap. |
| `bytes.to-utf8(bytes: Bytes) -> Result<String, Error>` | Strict RFC 3629 decoding; invalid input fails `bytes-utf8` with `bytes.to-utf8 input is not valid UTF-8`. |
| `bytes.to-utf8-lossy(bytes: Bytes) -> String` | Total; valid UTF-8 decodes identically to `bytes.to-utf8`, invalid sequences follow the pinned maximal-subpart replacement rule below. |

See the [bytes example](../examples/bytes.html), which builds the start of a PNG image and reads its size back.

## Indexing and slicing

Bracket access mirrors lists because the parser already has both forms:

```zhex
let data = bytes.from-list([10, 20, 30, 40]) try
print(data[0])
print(data[-1])
print(data[9] catch -1)
print(data[1:3])
print(data[:2])
print(data[2:])
print(data[:])
```

- `data[i]` is a plain `Int` with the negative-index law; `data[i] try` / `catch` selects `Result<Int, Error>`.
- `data[start:end]` accepts optional bounds (`[:end]`, `[start:]`, `[:]`), clamps both bounds into range with negative bounds counting from the end, and returns a `Bytes` value. Slices share the immutable backing in the interpreter and native targets and copy in WebAssembly.
- Indexed assignment `data[i] = value` is rejected at check time: `Bytes is immutable and cannot be assigned by index`, with the hint to build a new `Bytes` with `bytes.concat` or `bytes.slice`.

## Constants

`Bytes` is a deeply immutable const type, so records and choices containing `Bytes` are const types too. Because there is no byte literal and const initializers reject arbitrary built-in calls, const evaluation allows a narrow allowlist of total pure `Bytes` constructors:

- `bytes.empty()`;
- `bytes.from-utf8(<const String expression>)`.

Arbitrary non-UTF-8 byte constants are not expressible in v1 (a byte literal is the later upgrade path). `bytes.from-list` and the `encoding.*` decoders return a `Result` and are not const expressions. The 64 MiB cap is enforced at check time for folded constants.

```zhex
const EMPTY: Bytes = bytes.empty()
const CAFE = bytes.from-utf8("café")
```

## Cap

`Bytes` is **not** subject to the 1,000,000-element `List` cap: 4 MB images and 10 MB HTTP bodies fit comfortably. Every allocation is bounded by the 64 MiB safety cap (67,108,864 bytes), checked before allocation by `bytes.from-utf8`, `bytes.concat` (plain and checked), `bytes.from-list` (defensively), and const folding. Overflow fails `bytes-limit` with `bytes exceeds 64 MiB limit`.

## UTF-8 lossy decoding

`bytes.to-utf8-lossy` uses the Unicode maximal-subpart replacement rule (WHATWG / Python `errors="replace"`), shared with the native runtime and WebAssembly prelude for later byte-consuming words:

- Decode each sequence; on failure emit one U+FFFD for the maximal valid subpart and reprocess the offending byte.
- ASCII `00..7F` passes.
- Two-byte leads `C2..DF` take one continuation `80..BF`; `C0` and `C1` are invalid leads.
- Three-byte: `E0` first continuation `A0..BF`; `E1..EC` `80..BF`; `ED` first continuation `80..9F` (no surrogates); `EE..EF` `80..BF`; second continuation `80..BF`.
- Four-byte: `F0` first continuation `90..BF`; `F1..F3` `80..BF`; `F4` first continuation `80..8F`; remaining two `80..BF`; `F5..FF` are invalid leads.
- Lone continuations `80..BF` produce one U+FFFD each.
- On failure at continuation k, emit one U+FFFD for the lead plus the valid continuations already consumed, advance that many bytes, and reprocess the failing byte; a truncated sequence at end emits one U+FFFD for its valid prefix.

Pinned vectors, identical in every target:

| Input bytes | Lossy output |
| --- | --- |
| `FF FE` | two U+FFFD |
| `61 C3` | `a` plus one U+FFFD |
| `E2 82` | one U+FFFD |
| `C0 AF` | two U+FFFD |
| `E0 80 AF` | three U+FFFD |
| `F0 80 80 80` | four U+FFFD |
| `ED A0 80` | three U+FFFD |
| `F4 90 80 80` | four U+FFFD |
| `80` / `BF` | one U+FFFD |
| `F0 9F 92` | one U+FFFD |
| valid `café`, `€`, `𝄞` | unchanged; strict and lossy agree |

## Files and buffers

`file.write-bytes(bytes: Bytes, path, append = false) -> Result<Unit, Error>` writes a `Bytes` value directly — data first, as `file.write` does (path first before #399, a breaking change) — and `append` means the same too: omitted or `false` creates or truncates, `true` adds to the end. It shares `file.write`'s parent-directory, mode, symlink, and phase rules. The 64 MiB cap limits one value, not a file: [copy a larger file in pieces](files.html#copying-in-pieces). `Bytes` is immutable; the mutable byte-backed `Buffer` for incremental building ships in [buffers](buffers.html) and reuses the same 64 MiB cap and UTF-8 helpers: `buffer.append-bytes` accumulates `Bytes` values, `buffer.to-bytes` snapshots a buffer as a `Bytes` value, and `buffer.to-text` / `buffer.to-text-lossy` are the strict and lossy counterparts of `bytes.to-utf8` / `bytes.to-utf8-lossy`. See [files](files.html).
