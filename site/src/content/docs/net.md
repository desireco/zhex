---
title: Network
description: Send HTTP requests with net.fetch, read the response metadata, and close the body stream; serve HTTP with net.listen, net.accept, whole-Bytes net.respond, and flushed streaming responses.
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

## Serving HTTP

The reserved `net` namespace's server words are the host seam for a minimal HTTP server: bind a socket, accept one request at a time as a distinct `NetRequest` resource, send either a whole `Bytes` response (`net.respond`) or a flushed streaming response (`net.respond-stream` / `net.write-chunk` / `net.finish-response`, powering server-side SSE), and close with `net.close-listener`. Everything is `Connection: close` in v1 — one request per exchange, no keep-alive, no pipelining, no TLS, no HTTP/2, no concurrency.

The words work in the interpreter (`zhex run`) and the native target; compiled WebAssembly and the browser engine fence every `net.*` word with `not-available-in-build` — no server sockets in a browser.

## Listen and accept

`net.listen(host: String, port: Int) -> Result<NetListener, Error>` binds an explicit host (for example `"127.0.0.1"` — there is no implicit `0.0.0.0` default). `port = 0` binds an ephemeral port; `net.port(listener) -> Int` returns the bound port, cached at listen time, so it still works after close:

```zhex
let listener = net.listen("127.0.0.1", 0) try
defer net.close-listener(listener)
print("serving on " + net.port(listener))
```

`net.accept(listener, timeout-ms = 0) -> Result<Option<NetRequest>, Error>` waits for one connection, reads and parses its request head, and returns it. `timeout-ms = 0` (the default) waits forever; a positive timeout returns `Ok(Option.None)` when nothing arrives in time; a negative timeout fails `net-accept` with reason `invalid-argument`. Accept is interruptible: cancellation (#337) fails a blocked wait with the cataloged `cancelled` code, and `net.close-listener` unblocks one with reason `closed`.

The head is fully read before accept returns — the body never buffers; it streams through `net.request-stream`. Request heads are bounded: a request line of at most 16 KiB and a total head of at most 1 MiB; oversized, malformed, or truncated heads fail `net-accept` with reason `other` (`net.accept: request read failed`), closing the failed connection deterministically.

## Read a request

`NetRequest` is a distinct resource from the streaming writer and the listener, so wrong-direction calls fail at check time. Four accessors, all safe to call after close (metadata is cached at accept time):

- `net.method(request) -> String` — the method exactly as received (`GET`, `POST`, `PATCH`, custom tokens; no normalization).
- `net.request-url(request) -> String` — `http://<host><request-uri>`, where `<host>` is the incoming `Host` header when present and non-empty, else the listener's bound `host:port`. The URI is taken verbatim — no decoding, no normalization.
- `net.request-headers(request) -> Map<String, List<String>>` — lowercased keys in sorted order, values in wire order (multi-value headers stay separate list elements). Each call returns a fresh map; mutating it never affects the request.
- `net.request-stream(request) -> NetStream` — the request's one body stream handle (the same handle on every call). Body-read words arrive with the stream story; after close or response completion the handle is in its closed state.

## Respond with whole bytes

`net.respond(request, status, status-text, headers, body: Bytes) -> Result<Unit, Error>` validates everything before writing a single byte — open request, not already responded, status in `100..599`, a valid reason phrase, valid headers — then writes the status line, your headers, `Content-Length`, and `Connection: close`, and closes the exchange. No header is added automatically: you supply `Content-Type` and anything else you want.

Headers are `Map<String, List<String>>` preserving multi-value headers (`Set-Cookie`); empty value lists are skipped. `Content-Length`, `Transfer-Encoding`, and `Connection` are rejected (`invalid-header`) because the host owns response framing. A second response on the same request fails `net-respond` with reason `already-responded` — mixing `net.respond` and `net.respond-stream` fails the same way. A validation failure leaves the request respondable, so a corrected retry succeeds.

```zhex
var headers: Map<String, List<String>> = {}
headers = map.put(headers, "Content-Type", ["text/plain"])
headers = map.put(headers, "Set-Cookie", ["a=1", "b=2"])
net.respond(req, 200, "OK", headers, bytes.from-utf8("hello")) try
```

## Stream flushed chunks (SSE)

`net.respond-stream(request, status, status-text, headers) -> Result<NetResponseWriter, Error>` runs the same validation, writes the head with `Transfer-Encoding: chunked` and `Connection: close`, and **flushes immediately** — the client receives the head before the first chunk. Each `net.write-chunk(writer, data: Bytes) -> Result<Unit, Error>` writes one non-empty chunk and flushes right away (empty `Bytes` is a no-op), which is the whole point: server-side SSE and live event streams must not batch. `net.finish-response(writer) -> Result<Unit, Error>` writes the terminal zero-length chunk, closes the connection, and is idempotent — `defer` pairs cleanly with it:

```zhex
word finishQuietly(w: NetResponseWriter) -> Unit
    net.finish-response(w) catch e
        print("finish failed " + error.code(e))

let w = net.respond-stream(req, 200, "OK", {}) try
defer finishQuietly(w)
net.write-chunk(w, bytes.from-utf8("data: one\n\n")) try
net.write-chunk(w, bytes.from-utf8("data: two\n\n")) try
```

A peer disconnect surfaces on the next write as `net-respond` with reason `write-failed` (later writes report `closed`). Cancellation interrupts a blocked respond or chunk write with the cataloged `cancelled` code. Note the idiom: `net.finish-response` returns a `Result`, and a deferred call must be plain or handled, so the deferrable shape is a small `Unit` word (or `defer net.finish-response(w) catch …` with a `Unit` fallback).

## Close

`net.close-listener(listener) -> Unit` and `net.close-request(request) -> Unit` are idempotent `Unit` words. Closing a listener unblocks a blocked accept; closing a request abandons it without responding (the client sees the connection drop with zero response bytes) and discards any unread body.

## Server errors

All three codes share one `Error` family, and `error.detail(problem, "reason")` tells the cases apart:

| Code | Reasons |
| --- | --- |
| `net-listen` | `invalid-argument` (bad host, port outside `0..65535`), `address-in-use`, `permission-denied`, `other` |
| `net-accept` | `invalid-argument` (negative timeout), `closed` (listener closed), `other` (request read failed), plus `cancelled` |
| `net-respond` | `invalid-argument` (status, status text), `invalid-header`, `already-responded`, `closed`, `write-failed`, `other` |

Messages are built only from safe fields — the host, port, status, and timeout the caller supplied, plus fixed reason text. They never echo header names or values, body bytes, the request URI, or raw error strings.

`error.operation` names the failing word: `net.write-chunk` and `net.finish-response` report their own operations under the shared `net-respond` code.

## Later stories

The pure-Zhex `std/http` server wrappers, `std/sse` event formatting, and the OAuth loopback-callback helper build on this seam; none are shipped yet. A client-side `net.fetch` is a separate story.
