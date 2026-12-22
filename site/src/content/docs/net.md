---
title: Network client
description: Send HTTP requests with net.fetch, read the response metadata, and close the body stream.
section: Standard library
order: 102
---

The reserved `net` namespace is the host seam for HTTP client transport: one word, `net.fetch`, over the existing types `String`, `Int`, `Bytes`, `Map<String, List<String>>`, `Result`, and `Error`, returning a distinct `NetResponse` resource with metadata accessors and a body-only `NetStream` handle. It works in the interpreter (`zhex run`) and the native target; compiled WebAssembly fences every `net.*` word with `not-available-in-build`, and the browser engine fences them the same way.

```zhex
let headers: Map<String, List<String>> = {}
map.put(headers, "Accept", ["application/json"])
let response = net.fetch("GET", "https://example.com/status", headers, bytes.empty()) try
defer net.close-response(response)
print(net.status(response))
print(net.status-text(response))
print(net.url(response))
```

The fetch-shaped model — `Headers`, `Request`, `Response`, `Body`, `http.fetch`, and whole-body reads — belongs to the pure-Zhex `std/http` standard module (#343, not shipped yet), and the body readers on `NetStream` are a later story (#332). `net` is a reserved module name: `use net` and `use std/net` fail `use-reserved`.

## The surface

| Word | Result |
|---|---|
| `net.fetch(method, url, headers, body, timeout-ms = 300_000)` | `Result<NetResponse, Error>` |
| `net.status(response)` | `Int` |
| `net.status-text(response)` | `String` |
| `net.url(response)` | `String` |
| `net.headers(response)` | `Map<String, List<String>>` |
| `net.response-stream(response)` | `NetStream` |
| `net.close-response(response)` | `Unit` |

Every parameter and result type is spelled out in the contract; `headers` is `Map<String, List<String>>`, `body` is `Bytes`, and `timeout-ms` is `Int` with the built-in trailing constant default `300_000` (partials keep it deferred). `net.status`, `net.status-text`, `net.url`, `net.headers`, `net.response-stream`, and `net.close-response` accept only `NetResponse`; passing a `NetStream` is a compile-time `argument-type` error.

## Status is data

Every HTTP status — 2xx, 3xx, 4xx, 5xx — returns `Ok(NetResponse)`. Redirects are never followed: a 3xx comes back with its `Location` header and body intact, and no request is sent to the redirect target. `net.fetch` returns as soon as the response headers arrive; the body is never buffered or read by the host word.

`net.status(response)` is the status code. `net.status-text(response)` is the wire reason phrase from the status line, without the numeric code — `"OK"`, `"Not Found"`, `"I'm a teapot"`, and `""` when the server sent none; it is never synthesized for unknown codes. `net.url(response)` is the effective request URL: absolute, lowercase scheme, fragment stripped, no userinfo. `net.headers(response)` returns a fresh `Map<String, List<String>>` snapshot with lowercased keys in sorted order and values in wire order (multi-value headers stay separate list elements). Go consumes hop-by-hop framing headers such as `Transfer-Encoding`, and trailers are not included. Mutating the returned map never affects the response or a later call.

## Requests

`method` must be a non-empty HTTP token and is sent exactly as supplied — HTTP methods are case-sensitive, so `"post"` stays `"post"`. `url` must be absolute `http://` or `https://` with a host, a decimal port `1..65535` when present, no userinfo, and no control characters; the scheme is lowercased and the fragment stripped. There is no IDNA conversion in v1.

`body` is `Bytes`: empty sends no body, and the 64 MiB `Bytes` cap bounds the request body. There is no automatic `Content-Type`, `Authorization`, cookie jar, retry, or multipart encoding; Go's default `User-Agent` is sent only when the caller omits one.

Request headers are validated before anything is sent. A header name must be an RFC 7230 token and a value must contain no NUL, CR, LF, other control byte except HTAB, or DEL; UTF-8 bytes above `0x7f` pass through as opaque obs-text. Case-variant names (`Accept` and `accept`) combine into one canonical header in insertion order, values keep their order, and an empty value list is a no-op. `Host` sets the request host and takes a single non-empty value; `Content-Length` and `Transfer-Encoding` are rejected because the host owns request framing. The request headers are capped at 1 MiB, and the response headers at 1 MiB through the transport.

## Timeout, TLS, and proxy

`timeout-ms` bounds DNS lookup, connect, TLS handshake, sending, and waiting for the response headers in one deadline, and stops when the headers arrive. Body reads are not covered by `timeout-ms`. Zero, negative, or out-of-range values fail `net-request` with reason `invalid-argument`. The default is five minutes (`300_000` ms).

HTTPS always verifies certificates against the system roots. There is no insecure opt-out in v1 — no word, no environment variable. Proxy environment variables (`HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY`, and their lowercase forms) are honored through Go's `http.ProxyFromEnvironment`.

## Errors

Transport failures return `Err` with the single cataloged code `net-request` (common `Error` family, operation `net.fetch`) and a `reason` detail readable with `error.detail`:

| `reason` | Meaning |
|---|---|
| `invalid-url` | URL parse, scheme, host, port, userinfo, or control-character rejection |
| `invalid-argument` | Invalid HTTP method or invalid `timeout-ms` |
| `invalid-header` | Malformed header name or value, `Host` multiplicity, managed framing header, or the request header limit |
| `dns` | Host name resolution failed |
| `connect` | Connection-level failure before headers arrived |
| `tls` | TLS handshake or certificate verification failed (including an HTTPS-to-plain-HTTP mismatch) |
| `timeout` | `timeout-ms` elapsed before the headers arrived |
| `refused` | The connection was refused |
| `other` | Malformed response or the response header limit |

Messages are built only from safe fields: the method (when it is a valid token), the host, the timeout number, and fixed reason text. They never include the raw URL, query string, fragment, userinfo, request headers, or request or response bodies. Validation runs in a fixed order: method, URL, `timeout-ms`, headers.

```zhex
let problem = net.fetch("GET", "ftp://example.com/x", headers, bytes.empty()) catch error
    print(error.detail(error, "reason"))
    Option.None
```

Cancellation ends an in-flight fetch promptly with the cataloged `cancelled` error (operation `net.fetch`, message `net.fetch was cancelled`): a cancellation already pending is consumed before anything is sent, an in-flight cancellation cancels the request and consumes the pending flag, and a cancellation arriving after the headers were returned stays pending for the next interruptible call.

## Resources and cleanup

`NetResponse` and `NetStream` are distinct resource types, shared by reference under `let`, `var`, and parameters, and allowed in records, choices, `Option`, collections, and `Result`. Both are rejected by `==`/`!=` (`compare-type`), `check.equal`/`check.not-equal` (`argument-type`), `print` (`print-type`), `const` (`const-type`), iteration (`range-type`), and the JSON and XML codecs (`argument-type`); their names are reserved type names (`type Resp = NetResponse` aliases work).

`net.response-stream(response)` returns the response's one body stream handle — the same handle on repeated calls, so read position is shared — and `NetStream` carries no metadata and no readers in this surface. `net.close-response(response)` is idempotent, aborts the underlying response body and its stream, and cancels the fetch context without draining an unread body. The cached metadata stays readable after close:

```zhex
word probe(url: String) -> Int
    let empty: Map<String, List<String>> = {}
    let response = net.fetch("GET", url, empty, bytes.empty()) try
    defer net.close-response(response)
    net.status(response)
```

Traces render the resources as `net-response(<status>)` and `net-stream(open)` or `net-stream(closed)` from cached state only — never the URL, headers, or body.

## Targets

The interpreter and the native target carry all seven words; native programs import only the Go standard library's `net/http` and `crypto/tls`, and the emitted `go.mod` gains no external requires. Compiled WebAssembly (browser and WASI) fences every `net.*` word and the `NetResponse`/`NetStream` types with `not-available-in-build`; the browser engine fences the seven words through its capability boundary. The Laws exporter fences the host surface as unsupported host code.
