---
title: Standard library direction
description: What ships today, how operations are named, and what is still proposed.
section: Standard library
order: 69
---

Zhex ships a compact host library covering:

- text, `Bytes`, encodings, hashing, and secure randomness;
- typed collections (`List`, `Array`, `Map`, `Set`) and byte-backed `Buffer` accumulators;
- JSON and XML codecs, files, and environment lookups;
- console I/O, terminal control, `value.show`, assertions (`check.*`), and errors;
- temporal values (including `duration.from-milliseconds` and interruptible `duration.sleep`);
- the HTTP client and server seams (`net.fetch`, `net.listen`/`net.accept`, `net.respond`, and flushed streaming);
- the process seam (`proc.run`, `proc.open-url`, `env.all()`, and the #352 streaming `proc.spawn` words over `Proc`).

The <a href="https://github.com/desireco/zhex/blob/main/docs/standard-library-plan.md" target="_blank" rel="noopener">complete current inventory and research</a> lists all 272 registered host names and their test/reference evidence. Constructors, operators, bracket access, `collect` construction blocks, comprehension syntax, and REPL commands are separate facilities and do not add host names.

A dot identifies an operation's owner or domain: `text.trim`, `list.length`, `file.read`. Compound names use hyphens. Flows pass their value as the first argument. Conversions are explicit, as in `int.to-string`.

Text positions count Unicode code points. Collections have shared identity, build lists with `collect` blocks or comprehension syntax, and guard active traversal against mutation. Ordinary computations return ordinary values; external input and parsing failures use explicit Results. See the [text](text.html), [Bytes](bytes.html), [encoding](encoding.html), [hashing](hash.html), [random](random.html), [collections](collections.html), [sets](sets.html), [files](files.html), [network](net.html), [console](console.html), [terminal](terminal.html), [assertions](check.html), [results](results.html), [temporal](temporal.html), [environment](env.html), and [processes](process.html) references for implemented behavior.

## Shipped from the research

The research compares Go, Ruby, Python, Gleam, Elm, and Haskell. Its recommendation is to validate a few additions through a line-filter/report program, then grow reusable collection composition:

1. Literal text split/join and prefix/suffix checks (#57), then writing a report to a file (#58).
2. Collection map/filter/fold using existing function values, with explicit callback order and aliasing rules (#60).
3. Short-circuit search (#61) and stable copied sorting (#62); fallible traversal later shipped as `list.try-map` in Phase A (#327).
4. Paths, environment configuration, and other host capabilities only when a concrete program needs them.

Each of these additions — and subsequent host-seam stories — has shipped:

- **Text (#57, #196, #218, #508):** literal operations (`text.split`, `text.join`, `text.starts-with`, `text.ends-with`), editing words (`text.repeat`, `text.pad-left`, `text.pad-right`, `text.wrap`, `text.insert`, `text.remove`) with space-fill defaults and `text-pad-width`/`text-pad-fill`/`text-repeat-count` codes, `text.sentences` with its join round trip, and `text.between`/`text.replace-once` (with `text-once`) in the [text reference](text.html).
- **Collections (#60, #61, #62, #70, #247, #327, #508):** callback words (`list.map`, `list.filter`, `list.fold`, `list.find`, `list.any`, `list.all`), stable ascending sorts (`list.sort`, `list.sort-by`), `array.select` (`list.select` retired in #318 in favor of `list.filter`), `list.slice` (`xs[start:end]`), Phase A management words (`list.concat`, `list.append-all`, `list.reverse`, `list.remove-at`, `list.unique`, `list.try-map`, `list.map-indexed`, `list.zip-with`, `list.sort-with`), and `map.get` in the [collections](collections.html) and [maps](maps.html) references.
- **Bytes and buffers (#350, #342):** immutable `Bytes` and ten `bytes.*` words (64 MiB cap, pinned maximal-subpart lossy UTF-8 rule; `file.write-bytes` migrated to `Bytes`) in [Bytes](bytes.html), plus the byte-backed `Buffer` accumulator (`buffer.append`, `buffer.append-bytes`, `buffer.clear`, `buffer.byte-length`, `buffer.to-bytes`, `buffer.to-text-lossy`, strict `buffer.to-text` with `buffer-utf8`) in [buffers](buffers.html).
- **Encoding, hash, and random (#336):** fifteen words over `Bytes` and `String` — base64/base64url, hex, RFC 3986 vs form percent-encoding, SHA-256 and HMAC-SHA256, OS-secure bytes, uniform integers, and UUID v4 — with `encoding-decode` and `random-error`, carried by interpreter, native, and browser engine and fenced in compiled WebAssembly ([encoding](encoding.html), [hashing](hash.html), [random](random.html)).
- **Files and environment (#58, #64, #73, #74, #75, #211, #290, #335, #489, #509):** `file.write` (`append = false`), inspect words (`file.list`, `file.exists`, `file.size`, `file.free-space`), lexical path helpers (`file.join`, `file.base`, `file.extension`, `file.directory-of`), destructive words (`file.make-folder`, `file.delete`, `file.delete-tree`, `file.move`), `file.write-bytes(data, path)` (data-first since #399, `append` since #400), durable `file.sync` (`file-sync`), byte/lossy reads (`file.read-bytes`, `file.read-lossy`, `file.open-bytes`, `file.read-chunk`; `hostWords` 215 → 222), `file.modified` (`file-modified`), `file.make-temp-folder`, and `env.get`/`env.load` (`env-read`/`env-parse`) in [files](files.html) and [environment](env.html).
- **JSON and XML (#76, #79, #508):** `json.parse(text)` returning `Result<Json, Error>`, `json.encode`, `json.at`, and schema-directed `xml.decode(text, defaults)` with `xml-*` codes in [JSON](json.html) and [XML](xml.html).
- **Console, terminal, and shell (#338, #509):** `console.write`/`console.err-write`, `console.read-all`, `zhex run -`, and the seven `terminal.*` words (`stdin-is-tty`, `stdout-is-tty`, `stderr-is-tty`, `enter-raw`, `leave-raw`, `read-key`, `size` returning `(cols: Int, rows: Int)`) in [console](console.html), [terminal](terminal.html), and [shell](shell.html).
- **Processes (#333, #345, #352, #509):** `proc.run`, `proc.open-url`, `env.all()`, and the `Proc` streaming words (`proc.spawn` with `stderr-mode`, `proc.write-line`, `proc.write-bytes`, `proc.close-stdin`, `proc.read-line`, `proc.wait`, `proc.kill`, `proc.ended`; `hostWords` 235 → 242, later 259 → 262 with #509) with `process-run`, `process-open-url`, `process-spawn`, and `process-io`, carried by interpreter and native and fenced in compiled WebAssembly and the browser engine ([processes](process.html)).
- **Network seams (#331, #332):** `net.fetch` with `NetResponse`/`NetStream`, status-as-data, system-root TLS, proxy env support, `timeout-ms`, and `net-request`; plus streaming `net.read-line`, `net.read-chunk`, `net.used`, and `net.close` with sticky EOF, stall watchdog, and `net-read`, carried by interpreter and native and fenced in compiled WebAssembly and the browser engine ([network](net.html)).

The <a href="https://github.com/desireco/zhex/blob/main/docs/standard-library-plan.md" target="_blank" rel="noopener">research and draft stories</a> record proposed signatures, dependencies, error policies, tests, and deferred capabilities. The owner approved filing <a href="https://github.com/desireco/zhex/issues/30" target="_blank" rel="noopener">stories #57–64</a> for one-by-one review; #57, #58, #60, #61, #62, #64's environment half, #70, #73, #74, #75, #76, and #79 shipped in the approved order.

## Embedded modules

The module system loads sibling files, and embedded pure-Zhex standard modules import with `use std/<name>` under the same rules as siblings. They add no host words (`hostWords` stays at 272):

- **`std/math`:** total integer helpers `math.min`, `math.max`, and `math.clamp`.
- **`std/jsonrpc` (#353):** typed JSON-RPC 2.0 envelopes with strict single-message parsing and compact single-line encoding — carried by the interpreter, native target, browser engine, and compiled WebAssembly (including `jsonrpc.parse` over `map.keys` and `list.contains`). See the [JSON-RPC reference](jsonrpc.html).
- **`std/process` (#345):** ergonomic `ProcessOptions`/`ProcessResult` wrapper around `proc.run` and `proc.open-url`.
- **`std/oauth` (#339):** OAuth 2.0 Authorization Code sign-in with PKCE for command-line programs. See the [OAuth reference](oauth.html).
- **`std/http` (#343):** fetch-shaped HTTP client and server model over the `net.*` seams (`Headers`, `Request`/`Response` with lazy defaults, `Body`, `http.fetch`, `http.is-ok`, and whole-body plus streamed server words) — carried by interpreter, native, and browser engine (`net.*` fences at the engine boundary) and fenced out of compiled WebAssembly at `Body.Stream`'s `NetStream` resource. See the [HTTP reference](http.html).
- **`std/sse` (#344):** [WHATWG Server-Sent Events](sse.html) over `std/http` (`sse.next`, `sse.parse`, `sse.format`, `sse.start`, `sse.write`, `sse.write-comment`), with `parse` and `format` also compiling to WebAssembly.
- **`std/acp` (#355):** [Agent Client Protocol](acp.html) client and server over `proc.spawn` and `std/jsonrpc` — interpreter and native carry it end to end, the browser engine carries the server and fences the client at `proc.*`, and compiled WebAssembly compiles the pure helpers while fencing the client at `proc.*` and the server at `console.err`.
- **`std/mcp` (#354):** [Model Context Protocol](mcp.html) `2026-07-28` client and server over stdio and Streamable HTTP, carried by the interpreter and native target.

This plan does not add generic user words or implicit conversions. Pure-Zhex GitHub/git packages are managed separately with `zhex mod init`, `zhex get`, and `zhex.mod` (see [Modules](modules.html#subfolder-modules-and-packages)). Track discussion in <a href="https://github.com/desireco/zhex/issues/30" target="_blank" rel="noopener">issue #30</a>.

## Still proposed

Regex is still proposed: it waits until literal operations fail a real parsing task, per the <a href="https://github.com/desireco/zhex/blob/main/docs/standard-library-plan.md" target="_blank" rel="noopener">standard library plan</a>.

