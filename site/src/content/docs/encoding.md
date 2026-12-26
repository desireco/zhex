---
title: Encoding
description: Base64, base64url, hex, and the RFC 3986 versus form percent-encoding contracts over Bytes and String, with strict decoders.
section: Standard library
order: 72
---

The reserved `encoding` namespace holds ten deterministic codec words over [Bytes](bytes.html) and `String`. Encoders are total; decoders return a `Result` whose failure carries the cataloged `encoding-decode` code, the word as its operation, and a `reason` detail. UTF-8 itself stays on `bytes.from-utf8` and `bytes.to-utf8` — these words move between `Bytes` and the text formats programs exchange.

## Vocabulary

| Signature | Result and behavior |
| --- | --- |
| `encoding.base64-encode(bytes: Bytes) -> String` | RFC 4648 §4 standard alphabet (`A-Z a-z 0-9 + /`), padded with `=` to a multiple of four; empty `Bytes` → `""`. |
| `encoding.base64-decode(text: String) -> Result<Bytes, Error>` | Strict: padding required, no whitespace, no character outside the alphabet, no non-canonical trailing bits. |
| `encoding.base64url-encode(bytes: Bytes) -> String` | RFC 4648 §5 URL alphabet (`A-Z a-z 0-9 - _`), unpadded — the OAuth and JWT shape; empty `Bytes` → `""`. |
| `encoding.base64url-decode(text: String) -> Result<Bytes, Error>` | Accepts unpadded (`Zg`, `Zm8`, `Zm9v`) and correctly padded (`Zg==`, `Zm8=`) input; rejects whitespace, `+`, `/`, and any other character outside the alphabet. |
| `encoding.hex-encode(bytes: Bytes) -> String` | Lowercase `0-9a-f`, two characters per byte. |
| `encoding.hex-decode(text: String) -> Result<Bytes, Error>` | Either case; a non-hex character fails before an odd length does. |
| `encoding.url-encode(text: String) -> String` | RFC 3986 percent-encoding of the UTF-8 bytes: `A-Z a-z 0-9 - . _ ~` stay literal, everything else becomes `%XX` with uppercase hex — space is `%20` and `+` becomes `%2B`. |
| `encoding.url-decode(text: String) -> Result<String, Error>` | Percent-decodes `%XX` (hex in either case); `+` stays a literal `+`. |
| `encoding.form-encode(text: String) -> String` | `application/x-www-form-urlencoded` over the WHATWG serializer set: `A-Z a-z 0-9 * - . _` stay literal, space becomes `+`, everything else becomes `%XX` — so `~` is `%7E` and `+` is `%2B`. |
| `encoding.form-decode(text: String) -> Result<String, Error>` | Turns every `+` into a space before percent-decoding. |

## Base64 and base64url

```zhex
let raw = bytes.from-list([0, 255, 65, 128]) try
print(encoding.base64-encode(raw))
print(encoding.base64url-encode(raw))
let back = encoding.base64-decode("AP9BgA==") try
print(back == raw)
let decoded = encoding.base64-decode("Zg") catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    bytes.empty()
print(decoded)
```

```text
AP9BgA==
AP9BgA
true
encoding-decode
bad-padding
bytes(0)
```

The RFC 4648 §10 test vectors hold for both alphabets: `""`, `f`, `fo`, `foo`, `foob`, `fooba`, and `foobar` encode to `""`, `Zg==`, `Zm8=`, `Zm9v`, `Zm9vYg==`, `Zm9vYmE=`, `Zm9vYmFy` (standard) and the same strings without `=` (base64url), and the bytes `FB FF FE` encode to `+//+` and `-__-`. Decoding is strict in both alphabets: standard base64 needs its padding, base64url takes it or leaves it, and neither accepts whitespace (Go's own decoder ignores `\r\n`; Zhex does not), a character from the other alphabet, or trailing bits that do not encode canonically (`Zh==` decodes `f` with a nonzero remainder and fails).

## Hex

`encoding.hex-encode` always writes lowercase; `encoding.hex-decode` reads either case (`000FA5FF`, `000fa5ff`, and `000Fa5Ff` decode to the same four bytes). A character outside `0-9a-fA-F` — a `0x` prefix, a space, a newline — fails `invalid-character` at its offset before an odd length is reported, because the stray character is the more actionable finding.

## URL versus form encoding

Two symmetric contracts exist because the web uses two different ones. Pick by where the text is going:

| Input | `encoding.url-encode` | `encoding.form-encode` |
| --- | --- | --- |
| `a b` | `a%20b` | `a+b` |
| `a+b` | `a%2Bb` | `a%2Bb` |
| `a*b` | `a%2Ab` | `a*b` |
| `~!` | `~%21` | `%7E%21` |
| `a b/c?d=e&f` | `a%20b%2Fc%3Fd%3De%26f` | `a+b%2Fc%3Fd%3De%26f` |

- `url-encode` / `url-decode` follow RFC 3986: the unreserved set `A-Z a-z 0-9 - . _ ~` stays literal, a space is `%20`, and `+` is a literal plus sign (encoded as `%2B`). Use it for path segments and query components you assemble yourself.
- `form-encode` / `form-decode` follow `application/x-www-form-urlencoded` as browsers serialize forms: `A-Z a-z 0-9 * - . _` stay literal, a space is `+`, and decoding turns every `+` into a space **before** percent-decoding, so `a%2Bb+c` decodes to `a+b c`. Use it for form bodies and query strings a conventional server will parse.

Both encoders write uppercase `%XX`; both decoders accept either case. Decoding a text with nothing to decode returns it unchanged.

```zhex
let query = encoding.url-encode("a b/c?d=e&f")
print(query)
print(encoding.url-decode(query) try)
print(encoding.form-encode("a b+c"))
print(encoding.form-decode("a+b%2Bc") try)
let bad = encoding.url-decode("100%") catch problem
    print(error.detail(problem, "reason"))
    print(error.detail(problem, "offset"))
    ""
print(bad)
```

```text
a%20b%2Fc%3Fd%3De%26f
a b/c?d=e&f
a+b%2Bc
a b+c
invalid-escape
3
```

See the [bytes example](../examples/bytes.html), which builds binary data from hex literals, hashes it, and round-trips it through base64.

## Decoder failures

Every decoder failure is `encoding-decode`, `error.operation` names the word, and `error.detail(problem, "reason")` classifies it:

| `reason` | Details | Meaning |
| --- | --- | --- |
| `invalid-character` | `offset` | Whitespace or a character outside the alphabet, at that byte offset. |
| `bad-padding` | | A length or padding shape the alphabet cannot have, or non-canonical trailing bits. |
| `odd-length` | `length` | Hex text with an odd number of characters. |
| `invalid-escape` | `offset` | A `%` not followed by two hex digits, at that byte offset. |
| `invalid-utf8` | | Percent-decoded bytes that are not valid UTF-8 (`%FF`, `%C3%28`, a lone `%80`). |
| `too-large` | `limit` | The decoded `Bytes` would exceed the 64 MiB cap; checked before anything is allocated. |
| `other` | | A decode failure outside the classified cases. |

Handle the failure with `catch` or propagate it with `try` like any other `Result`. The decoders are linear and allocate once: encoders size their output before writing, decoders validate in one pass, and a 2,000,000-byte value round-trips through base64, base64url, and hex unchanged.

## Cap, targets, and composition

The three `Bytes` decoders honor the [Bytes](bytes.html) cap: a decoded value over 64 MiB fails `too-large` before allocation, exactly as `bytes.concat` does. The words partially apply like ordinary built-ins (`let hex = encoding.hex-encode _`), work as flow steps, and compose with the [hash](hash.html) words — `hash.sha256(data) |> encoding.hex-encode` — and with [random](random.html) — `encoding.base64url-encode(random.secure-bytes(32) try)` is a 43-character token.

`encoding` is a reserved module name: neither a sibling module nor a `use std/<name>` module can take it. The interpreter, the native target, and the browser engine carry all ten words; compiled WebAssembly (browser and WASI) fences them with `not-available-in-build`. `const` initializers still accept only `bytes.empty()` and `bytes.from-utf8(...)` — the decoders return a `Result` and are not constant expressions.
