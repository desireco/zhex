---
title: Random
description: Cryptographically secure random bytes, uniform integers, and UUID v4 from the operating system's generator.
section: Standard library
order: 76
---

The reserved `random` namespace holds three words over the operating system's cryptographically secure generator (the Go standard library's `crypto/rand`). Every word returns a `Result`: a failure is the cataloged `random-error` code with the word as its operation and a `reason` detail, and never a panic or a value from a weaker source.

## Vocabulary

| Signature | Result and behavior |
| --- | --- |
| `random.secure-bytes(count: Int) -> Result<Bytes, Error>` | Exactly `count` bytes for `0 <= count <= 1_048_576`; `count == 0` returns empty [Bytes](bytes.html) without reading entropy. |
| `random.secure-int(min: Int, max: Int) -> Result<Int, Error>` | A uniform integer in `[min, max]` inclusive, by rejection sampling with no modulo bias over the full signed 128-bit range; `min == max` returns `min` without reading entropy. |
| `random.uuid() -> Result<String, Error>` | An RFC 4122 version 4 UUID as a lowercase hyphenated string: `xxxxxxxx-xxxx-4xxx-[89ab]xxx-xxxxxxxxxxxx`, 36 characters. |

## Tokens, dice, and identifiers

```zhex
let nonce = random.secure-bytes(16) try
print(encoding.base64url-encode(nonce) |> text.length)
print(random.secure-int(1, 6) try)
let id = random.uuid() try
print(text.length(id))
let too-big = random.secure-bytes(1048577) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    print(error.message(problem))
    bytes.empty()
print(too-big)
```

```text
22
4
36
random-error
invalid-argument
random.secure-bytes count must be between 0 and 1048576, found 1048577
bytes(0)
```

(The second line is a die roll and differs per run.) `encoding.base64url-encode(random.secure-bytes(32) try)` is a 43-character OAuth state or PKCE verifier; `random.secure-int(0, 999)` is retry jitter; `random.uuid()` is a request or session identifier.

## Bounds and uniformity

- `random.secure-bytes` caps `n` at 1 MiB so one request cannot pin the entropy source for an unbounded count; a negative count, a count over the cap, or a value outside 64-bit range fails before anything is read.
- `random.secure-int` computes the span `max - min + 1` in unbounded integers, so the full range from the minimum to the maximum `Int` (a span of 2^128) draws uniformly like any other; `min > max` fails.
- A uniform draw is uniform: every value in the range is equally likely, and the implementation rejects samples that would skew toward the low end instead of reducing them modulo the span.

## Failures

| `reason` | Details | Meaning |
| --- | --- | --- |
| `invalid-argument` | `limit` for `secure-bytes` | A count outside `0..1_048_576`, or `min > max`. |
| `entropy` | | The operating system's secure source could not be read. Retry or handle the failure — no value is fabricated from a weaker source. |

## Targets and scope

`random` is a reserved module name: neither a sibling module nor a `use std/<name>` module can take it. The interpreter, the native target, and the browser engine carry all three words (the browser engine reads the Web Crypto API through the same runtime); compiled WebAssembly (browser and WASI) fences them with `not-available-in-build`. The words partially apply like ordinary built-ins (`let die = random.secure-int _, 6`).

Deliberately absent: a general-purpose `random.int`, seeded or deterministic generators for simulation, and sampling from a list. Randomness here is the cryptographic kind only.
