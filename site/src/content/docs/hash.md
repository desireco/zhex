---
title: Hashing
description: SHA-256 and HMAC-SHA256 over Bytes as raw 32-byte digests, pinned against FIPS 180-4 and RFC 4231.
section: Standard library
order: 74
---

The reserved `hash` namespace holds two total words over [Bytes](bytes.html). Both return the raw 32-byte digest as `Bytes` — hex or base64url text is an explicit composition with the [encoding](encoding.html) words, so a program pays for the text form only when it needs one.

## Vocabulary

| Signature | Result and behavior |
| --- | --- |
| `hash.sha256(bytes: Bytes) -> Bytes` | The FIPS 180-4 SHA-256 digest: 32 bytes, never fails. |
| `hash.hmac-sha256(key: Bytes, bytes: Bytes) -> Bytes` | RFC 2104 HMAC over SHA-256 with the key first and the data second: 32 bytes, never fails. A key longer than the 64-byte block is hashed first, as RFC 2104 specifies; an empty key or empty data is valid. |

## Digests as text

```zhex
let payload = bytes.from-utf8("hello")
let digest = hash.sha256(payload)
print(bytes.length(digest))
print(encoding.hex-encode(digest))
let key = bytes.from-utf8("secret")
print(encoding.hex-encode(hash.hmac-sha256(key, payload)))
print(encoding.base64url-encode(digest))
word hex-digest(text: String) -> String
    flow bytes.from-utf8(text)
        hash.sha256
        encoding.hex-encode
print(hex-digest("hello"))
```

```text
32
2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824
88aab3ede8d3adf94d26ab90d3bafd4a2083070c3bcce9c014ee04a443847c0b
LPJNul-wow4m6DsqxbninhsWHlwfp0JecwQzYpOLmCQ
2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824
```

`hash.sha256(data) |> encoding.hex-encode` is the lowercase hex form and `hash.sha256(data) |> encoding.base64url-encode` is the 43-character unpadded token JWTs and OAuth use (for example the PKCE `S256` challenge of a verifier). Digests compare with `==` like any `Bytes`.

## Vectors

The words are pinned against the published test vectors in every target that carries them:

| Input | SHA-256 |
| --- | --- |
| empty | `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855` |
| `abc` | `ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad` |
| the 56-byte two-block message `abcdbcde…nopq` | `248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1` |
| one million `a` characters | `cdc76e5c9914fb9281a1c7e284d73e67f1809a48a497200e046d39ccc7112cd0` |

RFC 4231's HMAC-SHA-256 cases 1–7 hold too — `Jefe` over `what do ya want for nothing?` gives `5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843`, including the 131-byte key cases that exercise the hash-the-key-first rule.

## Targets and scope

`hash` is a reserved module name: neither a sibling module nor a `use std/<name>` module can take it. The interpreter, the native target, and the browser engine carry both words (the Go standard library's `crypto/sha256` and `crypto/hmac` behind the shared `zhexrt` runtime); compiled WebAssembly (browser and WASI) fences them with `not-available-in-build`. Both words partially apply like ordinary built-ins (`let digest = hash.sha256 _`, `let mac = hash.hmac-sha256 key, _`).

Deliberately absent: other digests, encryption, asymmetric signing, password hashing, and a constant-time comparison word. `==` on `Bytes` is an ordinary comparison, so a server that verifies MACs against attacker-supplied values should compare in the host layer until a constant-time word ships.
