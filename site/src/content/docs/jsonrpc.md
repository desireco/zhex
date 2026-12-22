---
title: JSON-RPC
description: Typed JSON-RPC 2.0 envelopes, strict single-message parsing, and compact single-line encoding with the embedded std/jsonrpc module.
section: Standard library
order: 111
---

`std/jsonrpc` is an embedded pure-Zhex standard module (`use std/jsonrpc`, #353) providing strongly-typed JSON-RPC 2.0 message envelopes, strict single-message parsing over the `Json` tree, and compact single-line encoding. It adds no host words and no transport I/O: callers frame the strings themselves over `proc.spawn` stdio (NDJSON), `std/http` POST bodies, or SSE event payloads. Every encoded message is one line of JSON with no trailing newline and no embedded unescaped newline.

The module is carried by the interpreter, the native target, and the browser engine. Compiled WebAssembly (browser and WASI) fences it at the pre-existing `error.new` fence — the module builds application-coded `Error` values with `error.new`, which compiled wasm does not compile yet, so a program whose code reaches `jsonrpc.parse` fails `zhex compile` with `not-available-in-build` naming `error.new`; run it with `zhex run` instead (the same fence that keeps the pure-Zhex `html`, `pdf-doc`, and `text-diff` modules out of the compiled wasm subset).

## Types

```zhex
type Id = choice
    Int(value: Int)
    Text(value: String)

type RpcError = record
    code: Int
    message: String
    data: Option<Json> = Option.None

type Request = record
    id: Id
    method: String
    params: Option<Json> = Option.None

type Notification = record
    method: String
    params: Option<Json> = Option.None

type Response = record
    id: Option<Id>                           # Option.None represents JSON null
    result: Option<Json> = Option.None
    error: Option<RpcError> = Option.None

type Message = choice
    Request(value: Request)
    Notification(value: Notification)
    Response(value: Response)
```

A parsed `Response` always has exactly one of `result`/`error` as `Option.Some`; `Response(id: Option.None, ...)` occurs only with `error: Option.Some(...)` (parse and invalid-request error responses). A parsed `Request` id is never null, and a parsed `Notification` carries no id member at all.

## Error-code constants

```zhex
const jsonrpc.parse-error = -32700
const jsonrpc.invalid-request = -32600
const jsonrpc.method-not-found = -32601
const jsonrpc.invalid-params = -32602
const jsonrpc.internal-error = -32603
```

## Words

| Signature | Behavior |
| --- | --- |
| `jsonrpc.encode-request(req: Request) -> Result<String, Error>` | One compact object `{"jsonrpc":"2.0","method":...,"params":...,"id":...}`; `params` omitted when `Option.None`. |
| `jsonrpc.encode-notification(note: Notification) -> Result<String, Error>` | One compact object; no `id` member is ever emitted, `params` omitted when `Option.None`. |
| `jsonrpc.encode-result(id: Id, result: Json) -> String` (effective `Result<String, Error>`) | `{"jsonrpc":"2.0","result":...,"id":...}`; the `result` member is always present, including `Json.Null`. |
| `jsonrpc.encode-error(id: Option<Id>, err: RpcError) -> Result<String, Error>` | `{"jsonrpc":"2.0","error":{"code":...,"message":...,"data":...},"id":...}`; `data` omitted when `Option.None` (present `Some(Json.Null)` emits `"data":null`), and `Option.None` id encodes as `"id":null`. |
| `jsonrpc.parse(raw: String) -> Result<Message, Error>` | Strictly validates one JSON-RPC 2.0 message and returns the classified `Message`. |
| `jsonrpc.id-equal(a: Id, b: Id) -> Bool` | Same kind and value (`Id.Int(1)` != `Id.Text("1")`) so clients and agents keep independent id spaces. |

Field order is pinned exactly as shown (canonical compact output, no whitespace). `Id.Int(n)` encodes as an integer-form JSON number, `Id.Text(s)` as a JSON string. A hand-built invalid `Json.Number` literal (for example `Json.Number("1.2.3")`) fails the encoders with the passthrough `json-type` error — nothing silently corrupts the wire.

## Strict parsing

`parse` calls `json.parse` first, so malformed JSON, duplicate keys, and depth/size limits surface unchanged as the `json-*` errors (`json-syntax`, `json-field`, `json-depth`, `json-range`), preserving their details. Every envelope violation is the module code `jsonrpc-invalid-request` (an application code — it has no catalog entry or learn URL) with a message naming the violation:

- **Batch arrays are rejected** — `[...]` (empty or populated) fails with `JSON-RPC batch arrays are not supported; send one message per line`, ACP/MCP-style single-message strictness.
- **`"jsonrpc"` must be exactly the string `"2.0"`** — absent, `"1.0"`, the number `2.0`, `null`, or a boolean all fail.
- **Requests** require a string or integer-form `id` — `method` paired with `id: null` fails (`request id must be a string or integer, not null`), as do `id: 1.5`, `id: 1.0`, `id: 1e3`, and non-scalar ids. `id: -0` normalizes to `Id.Int(0)`. Integer ids fit the full signed 128-bit range on the interpreter and native target (compiled-wasm 64-bit widths do not apply — see the fence above). `params`, when present, must be a JSON object or array.
- **Notifications** are method messages with no `id` member at all.
- **Responses** require `id` (string, integer-form number, or `null`) and exactly one of `result`/`error` — both present (including one `null`) and neither present fail; `id: null` with `result` fails (`successful response id must not be null`), while `id: null` with `error` is the parse/invalid-request error shape. The `error` object must have `code` (integer) and `message` (string), optional `data` of any JSON value, and no unknown members.
- **Unknown members are rejected** at both levels (`unknown member "extra"`, `error has unknown member "x"`), and cross-shape members fail too (`result`/`error` on a method message, `method`/`params` on a response). This strictness keeps `_meta` inside `params` where MCP v2 puts it and catches malformed envelopes instead of dropping data.

## Mapping failures to responses

| Failure | Error code | JSON-RPC response |
| --- | --- | --- |
| Malformed JSON, duplicate key, limits from `json.parse` | `json-syntax`, `json-field`, `json-depth`, `json-range` (passthrough) | `encode-error(Option.None, RpcError(jsonrpc.parse-error, ...))` |
| Envelope/validation failure | `jsonrpc-invalid-request` | `encode-error(Option.None, RpcError(jsonrpc.invalid-request, ...))` |
| Unknown method / bad params / handler failure | consumer-owned | `encode-error(Option.Some(req.id), RpcError(jsonrpc.method-not-found / jsonrpc.invalid-params / jsonrpc.internal-error, ...))` |

`parse` failures lose the request id (the error carries only the violation message); a server that wants to echo a detectable id may re-parse the raw JSON separately. Handler-side errors use the constants with the real request id.

## Framing recipes (caller side)

- **stdio NDJSON** (#352 `proc.spawn`): `proc.write-line(child, jsonrpc.encode-request(req) try)` appends the newline; server side, `read-line("")` strips it and hands the line to `jsonrpc.parse`. Encoded messages never contain a raw newline, so one message is exactly one line.
- **HTTP** (#343/#354): POST the encoded string as the body (one object, no trailing newline); pass `http.body-text` to `jsonrpc.parse`.
- **SSE** (#344): pass each event's `data` string to `jsonrpc.parse`.

## Tests

Interpreter vectors, rejections, round-trips, and the 128-bit id boundaries live in `internal/lang/std_jsonrpc_test.go`; the native target runs the same programs byte-for-byte in `internal/native/jsonrpc_test.go`; `TestEngineJSONRPC` pins the browser engine; and `TestJSONRPCWasmFence` in `internal/wasm/compile_test.go` pins the compiled-wasm fence (the program typechecks, then fails `not-available-in-build` naming `error.new`). The module's `##` docs and doctests run with the embedded standard-module suite.
