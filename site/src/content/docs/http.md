---
title: HTTP
description: The fetch-shaped HTTP client and server model — Headers, Request, Response, Body, http.fetch, and whole-body plus streaming server responses — as the embedded std/http module.
section: Standard library
order: 112
---

`std/http` is an embedded pure-Zhex standard module (`use std/http`, #343) providing the fetch-shaped HTTP model over the thin `net.*` host seams (#331, #332, #341). The host owns only TLS/HTTP transport and streaming sockets; every model value and law here is pure Zhex — case-insensitive `Headers`, `Request`/`Response` records with lazy defaults, the `Body` choice, the `http.fetch` client, and whole-body plus flushed-streaming server responses. It adds no host words.

The module is carried by the interpreter, the native target, and the browser engine — where the `net.*` words it builds on fence at the engine's `not-available-in-build` boundary, catchable inside their own Results. Compiled WebAssembly (browser and WASI) fences the module entirely: its `Body.Stream` variant carries a `NetStream` resource, which the compiled subset does not carry, so an importing program fails `zhex compile` with `not-available-in-build` naming `NetStream` (a Headers-only program still fences later at `map.keys`). Run HTTP programs with `zhex run` or the native target.

## Types

```zhex
type Headers = record
    entries: Map<String, List<String>>       # lowercased names, ordered values

type Body = choice
    Empty
    Text(value: String)
    Bytes(value: Bytes)
    Stream(value: NetStream)                 # response/request body handle

type Request = record
    url: String
    method: String = "GET"
    headers: Headers = headers-new()
    body: Body = Body.Empty

type Response = record
    status: Int = 200
    status-text: String = ""
    headers: Headers = headers-new()
    body: Body = Body.Empty
    url: String = ""

type ServerExchange = record
    request: Request
    _raw: NetRequest                         # the handle the respond words send through
```

`Request("https://example.com")` is a GET with no headers and no body; `Response()` is a bare 200; `Response(404)` sets only the status. Defaults evaluate afresh per instance, so two requests never share a `Headers` value, and records are immutable — every header word returns the new `Headers`.

## Words

### Headers — case-insensitive multi-map

| Signature | Behavior |
| --- | --- |
| `http.headers-new() -> Headers` | Fresh empty value. |
| `http.header-set(headers, name, value) -> Headers` | Replaces every value of `name` (case-insensitive) with one trimmed value. |
| `http.header-append(headers, name, value) -> Headers` | Adds one trimmed value, keeping any already stored — the `Set-Cookie` shape. |
| `http.header-get(headers, name) -> Option<String>` | Every value joined with `", "` (the wire shape), or `Option.None`. |
| `http.header-values(headers, name) -> List<String>` | The values in order; a missing name is an empty list. |
| `http.header-has(headers, name) -> Bool` | Whether any value is stored. |
| `http.header-delete(headers, name) -> Headers` | Removes the name and its values; an absent name is a no-op. |
| `http.header-names(headers) -> List<String>` | Every stored name, lowercased, sorted. |

Names lowercased (`text.lower`), values trimmed (`text.trim`). The words are total; malformed names and values are rejected at the host seam when a request or response is sent (`net-request`/`net-respond` `reason=invalid-header`). Incoming `net.headers`/`net.request-headers` snapshots are already lowercase normalized, so response and exchange headers round-trip case-insensitively.

### Body — in-memory and streaming

| Signature | Behavior |
| --- | --- |
| `http.body-empty() -> Body` | The empty body. |
| `http.body-from-text(text: String) -> Body` | UTF-8 text body. |
| `http.body-from-bytes(data: Bytes) -> Body` | Raw bytes body. |
| `http.body-used(body: Body) -> Bool` | In-memory bodies are never used; a Stream reports the host's `net.used`. |
| `http.body-bytes(body, timeout-ms = 300_000, max-bytes = 10_000_000) -> Result<Bytes, Error>` | The whole body: `Empty` is empty `Bytes`, `Text` its UTF-8 encoding, `Bytes` itself, and a Stream accumulates chunks into a `Buffer` — `max-bytes` enforced **before** each append, so an oversized body fails instead of truncating. |
| `http.body-text(body, timeout-ms = 300_000, max-bytes = 10_000_000) -> Result<String, Error>` | The whole body as text, decoded once under the maximal-subpart lossy rule (same as `bytes.to-utf8-lossy`). |
| `http.body-json(body, timeout-ms = 300_000, max-bytes = 10_000_000) -> Result<Json, Error>` | `body-text`, then `json.parse`. |
| `http.body-read-line(body, timeout-ms = 300_000, max-bytes = 1_048_576) -> Result<Option<String>, Error>` | The next chomped line from a Stream — `net.read-line`'s law; `Option.None` at end of file. |
| `http.body-read-chunk(body, timeout-ms = 300_000, max-bytes = 65_536) -> Result<Option<Bytes>, Error>` | The next arrived chunk from a Stream — `net.read-chunk`'s law. Breaking change (#399): the old order was `(body, max-bytes, timeout-ms)`, so an old `http.body-read-chunk(body, 4096, 2000)` is now `(body, 2000, 4096)`. |
| `http.body-close(body: Body) -> Unit` | Closes a Stream's handle early (`defer http.body-close(...)` after a fetch whose body the program never reads); in-memory bodies close as a no-op. |

`max-bytes` on `body-bytes`, `body-text`, and `body-json` caps only a Stream: in-memory bodies are already in memory and are exempt. A negative `max-bytes` fails `http-body` for every body kind before anything is read; zero is valid.

In-memory bodies (`Empty`, `Text`, `Bytes`) are immutable and re-readable — `body-used` is `false` for them and whole reads return the same content every time. Only `Stream` is consume-once: after any whole read, another whole-body word fails `http-body` with the used message; the streaming readers follow the host's sticky-EOF and reader-kind laws (`net-read` errors pass through unchanged, including the mixed-reader kind lock). `body-read-line`/`body-read-chunk` on in-memory bodies fail `http-body` — read them whole.

### Client and server

| Signature | Behavior |
| --- | --- |
| `http.fetch(request: Request, timeout-ms = 300_000) -> Result<Response, Error>` | Sends the request (method, url, headers, `Empty`/`Text`/`Bytes` body) and returns the `Response` as soon as its headers arrive — the body waits in a Stream handle. A `Stream` request body fails `http-body`. |
| `http.is-ok(response: Response) -> Bool` | Status 200..299. Status is data, never an error: a 404 or 500 response is an ordinary `Ok(Response)`. |
| `http.listen(host: String, port: Int) -> Result<NetListener, Error>` | Binds a server listener; port 0 asks the OS for a free one. |
| `http.port(listener: NetListener) -> Int` | The bound port — the truth after port 0. |
| `http.accept(listener, timeout-ms = 0) -> Result<Option<ServerExchange>, Error>` | Waits for one exchange (0 waits forever); `Option.None` on timeout. The exchange carries the modeled `Request`, its body as a Stream. |
| `http.respond(exchange, response: Response) -> Result<Unit, Error>` | Sends one whole response (status line, headers, `Content-Length`, `Empty`/`Text`/`Bytes` body) and closes the exchange. A `Stream` body fails `http-body` — use `respond-stream`. An empty `status-text` sends the standard reason phrase for the status. |
| `http.respond-stream(exchange, status = 200, status-text = "", headers = headers-new()) -> Result<NetResponseWriter, Error>` | Flushes the status line, headers, and chunked framing immediately. |
| `http.write-chunk(writer, data: Bytes) -> Result<Unit, Error>` | One flushed chunk of raw bytes. |
| `http.write-text(writer, text: String) -> Result<Unit, Error>` | One flushed chunk of UTF-8 text. |
| `http.finish-response(writer) -> Result<Unit, Error>` | The terminal zero-length chunk, a flush, and the close — idempotent. |
| `http.close(listener: NetListener) -> Unit` | Closes a listener; pending and later accepts fail inside their Results. |

The name `http.ok` from the settled surface is impossible in the language — `ok` is the built-in `Result` constructor and a host word, so a module cannot declare it — and the 2xx predicate ships as `http.is-ok` with the identical contract.

## Failures

Module-created failures carry the application code `http-body` (no catalog entry) and say which they are in the `reason` detail, read with `error.detail(problem, "reason")`: `used` for a stream already consumed (`... stream body was already used`), `too-large` for an oversized stream body (`... body exceeds max-bytes N`), `invalid-argument` for a negative cap (`... max-bytes must not be negative, got N`), and `unsupported-body` for a streaming read on an in-memory body (`... requires a Stream body ...`) or a Stream body where it cannot be sent (`... not supported ...`). Host errors pass through unchanged: `net-request` (invalid URL, timeout, TLS, DNS, cancellation), `net-read` (timeout, closed, used kind lock, too-large line), `net-respond`, `net-accept`, and `json-syntax`/`json-field` from `body-json`.

## Client and server in one page

```zhex
use std/http

# Client: status is data; the body waits in a Stream handle.
let resp = http.fetch(http.Request("https://example.com/hello")) try
if http.is-ok(resp)
    print(http.body-text(resp.body) try)
http.body-close(resp.body)

# Server: one whole response.
let l = http.listen("127.0.0.1", 0) try
defer http.close(l)
let picked = http.accept(l, 20000) try
match picked
    case Option.Some(exchange)
        let resp = http.Response(200, "OK",
            http.header-set(http.headers-new(), "X-Served-By", "zhex"),
            http.body-from-text("served"), "")
        http.respond(exchange, resp) try
    case Option.None
        console.fail("no exchange")

# Server: flushed streaming (continuing inside the match arm, where
# `exchange` is bound), paired with an idempotent finish. Deferred calls
# cannot yield a Result, so handle inside the defer:
let w = http.respond-stream(exchange) try
defer http.finish-response(w) catch problem
    console.err(error.message(problem))
http.write-text(w, "chunk-one") try
http.write-chunk(w, bytes.from-utf8("chunk-two")) try
http.finish-response(w) try
```

Streaming writes flush per chunk (chunked transfer encoding, `Connection: close`), so SSE and chunked consumers see each chunk as it is written; consumers on the client side read them back with `http.body-read-line` / `http.body-read-chunk`. [`std/sse`](sse.html) (#344) builds on this module, and so do [`std/oauth`](oauth.html) (#339) and [`std/mcp`](mcp.html) (#354).

For a server and a client you can run side by side, see [`examples/sse/`](https://github.com/desireco/zhex/tree/main/examples/sse).

## Tests

Headers vectors, defaults, `is-ok` boundaries, in-memory re-readability, and the in-memory rejection messages live in `internal/lang/std_http_test.go`; the same file pins fetch (2xx/3xx/4xx/5xx, text + >1 MB binary, multi-value headers, lossy text, timeout passthrough, streaming reads, consume-once/over-cap/mixed-reader) and the server wrappers over Go `httptest` and loopback servers, including the incremental chunk gate. The native target runs the same programs byte-for-byte in `internal/native/std_http_test.go` (pure rows plus its own server parity and streaming rows); `TestEngineHTTP` pins the browser engine (pure rows + catchable `net.*` fences); `TestHTTPWasmFence` in `internal/wasm/compile_test.go` pins the compiled-wasm ruling. The module's `##` docs and doctests run with the embedded standard-module suite.
