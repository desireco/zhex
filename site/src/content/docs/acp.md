---
title: Agent Client Protocol
description: The embedded std/acp module — an ACP client driving an agent subprocess over proc.spawn, and an ACP server exposing a Zhex agent over its own stdio.
section: Standard library
order: 112
---

`std/acp` is an embedded pure-Zhex standard module (`use std/acp`, #355) providing both halves of the [Agent Client Protocol](https://agentclientprotocol.com) — the "LSP for AI coding agents" — over #352's `proc.spawn` and #353's `std/jsonrpc`. One half is an **ACP client** that drives an external coding agent (`opencode acp`, `codex-acp`, `claude-code-acp`, `pi-acp`, or another Zhex ACP server) as a managed subprocess; the other is an **ACP server** that exposes a Zhex-written agent over the process's own stdio to Zed, Neovim, JetBrains, or another Zhex wrapper. It adds no host words, no host types, and no diagnostic catalog codes — the module's errors are application codes raised with `error.new`.

The wire framing is strict single-message NDJSON: one JSON-RPC 2.0 message per LF-delimited line, no batch arrays, request ids that are strings or integers (never null), and independent client and agent id spaces — both may use id 1 at once, and messages are routed strictly by kind (request, notification, response) and matched with `jsonrpc.id-equal`, never by id value alone. Outbound messages are written with flushed `console.write` on the server and `proc.write-line` on the client; a chatty agent's stderr is routed at spawn time (`stderr-mode` is `"discard"`, `"inherit"`, or `"file:<path>"`), never a pipe, so it cannot deadlock the protocol.

## Client

```zhex
use std/acp

word _on-update(update: acp.SessionUpdate)
    print("update " + acp.update-kind(update))

word _on-permission(request: acp.PermissionRequest) -> acp.PermissionOutcome
    acp.PermissionOutcome.Selected("allow-once")

let client = acp.spawn(["opencode", "acp"]) try
defer acp.close(client)
let info = acp.initialize(client, acp.client-capabilities(true, true)) try
print(info.agent-name)
let session-id = acp.new-session(client, "/work") try
let onupd = _on-update _
let permit = _on-permission _
let reject = acp.reject-reverse _
let result = acp.prompt(client, session-id, acp.text-prompt("refactor the parser"),
    onupd, permit, reject) try
print(result.stop-reason)
```

- `acp.spawn(argv: List<String>, workdir: String = ".", stderr-mode: String = "discard", timeout-ms: Int = 0, max-bytes: Int = 67_108_864) -> Result<Client, Error>` — spawns the agent subprocess (environment inherited; spawn failures surface `proc.spawn`'s `process-spawn` error unchanged) and returns a client bound to it. `timeout-ms` is the idle timeout of every read from the agent (any output restarts it; `0` waits forever, and the `initialize`/`session/new` handshake then allows 300 seconds). `max-bytes` is the longest line accepted from the agent.
- `acp.initialize(client, client-capabilities: Json) -> Result<AgentInfo, Error>` — the handshake. `acp.client-capabilities(read-text = false, write-text = false, terminal = false)` builds the `clientCapabilities` object, advertising only the enabled keys; The client does not gate `session/load` itself: check `loadSession` in the result's `agent-capabilities` before calling `acp.load-session`. A second `initialize` fails `acp-invalid-state`; an agent answering a protocol version other than 1 fails `acp-protocol-version`.
- `acp.new-session(client, cwd: String, mcp-servers: List<Json> = []) -> Result<String, Error>` — `session/new`; the result must carry a string `sessionId`, and its `configOptions` are kept for the session.
- `acp.load-session(client, session-id, cwd, mcp-servers, on-update, on-reverse) -> Result<Unit, Error>` — `session/load`, delivering replayed `session/update` notifications and servicing reverse requests through the same loop as a prompt. Its `configOptions` replace the kept options. It is cancelled and drained exactly as a prompt is.
- `acp.config-options(client, session-id) -> List<ConfigOption>` — the session configuration options the agent last offered, in the agent's order: each `ConfigOption` has `id`, `name`, `category` (`""` when absent), `current-value`, and `values`, a `List<ConfigValue>` of `value`/`name` pairs with select groups flattened. Options the client cannot read (such as an unknown `type` or a malformed entry) are left out without failing the session; an agent that offers none gives an empty list. A `config_option_update` notification during a turn replaces the kept list too.
- `acp.set-config-option(client, session-id, option-id, value: String) -> Result<Unit, Error>` — sends `session/set_config_option` for a select option **between turns**, and keeps the complete option list the agent answers with (choosing a model can change the allowed thought levels). Fails `acp-invalid-option` **before anything is sent** when the option or value was not offered; an error from the agent is `acp-error` as everywhere.
- `acp.request(client, method: String, params: Json) -> Result<Json, Error>` — sends **any request the module has no word for** (a `quota/status` a runner needs, `session/list`, a method a future adapter adds) between turns and returns the answer's `result`; an answer without one is `Json.Null`. `params` must be a JSON object (`Json.Object({})` for none) — anything else fails `acp-protocol-error` before a byte is written, as do the methods the module owns (`initialize`, `session/new`, `session/load`, `session/prompt`, `session/set_config_option`, `session/cancel`), refused `acp-invalid-state` with a message naming the word to use, since a raw request would miss the state the client keeps. Before `initialize` it fails `acp-uninitialized`; during a turn — called from a `prompt` or `load-session` callback — it fails `acp-invalid-state` before it writes anything. While it waits, notifications are ignored and requests from the agent are answered `-32601`, under the client's `timeout-ms` as everywhere; an agent error comes back as `acp-error` with its numeric code in the `rpc-code` detail, so a program can tell an agent that does not know the method (`-32601`) from one that failed. There is no word for quotas: a runner reads the answer of `quota/status` itself.
- `acp.prompt(client, session-id, content: List<Json>, on-update, on-permission, on-reverse) -> Result<PromptResult, Error>` — sends `session/prompt` and drives the **bidirectional turn loop**: streaming `session/update` notifications go to `on-update` (read the discriminator with `acp.update-kind`), `session/request_permission` goes to `on-permission` (its `PermissionOutcome.Selected(option-id)`/`Cancelled` encodes the ACP `outcome` object), and advertised `fs/read_text_file`, `fs/write_text_file`, and `terminal/*` reverse requests go to `on-reverse` — unadvertised ones are refused with JSON-RPC `-32601` **before** the hook runs. The returned `PromptResult` carries `stop-reason`, the optional `usage` object, and the raw result.
- `acp.cancel(client, session-id)` — writes the `session/cancel` notification. The primary cancel path is a #337 Ctrl-C during a turn: the client's blocked `proc.read-line` wakes as `cancelled`, writes `session/cancel` once, and keeps draining until the agent ends the turn, so the child is never killed by the cancellation.
- `acp.close(client, timeout-ms = 5000) -> Unit` — closes stdin, waits up to `timeout-ms`, then kills the whole process group. Plain `Unit` and idempotent, so `defer acp.close(client)` composes on every exit path.

Callbacks are plain function values passed as required trailing arguments (no capturing closures — keep state in the caller's own words and records); `acp.reject-reverse` and `acp.ignore-update` are the module's fallback hooks for "refuse everything" and "ignore updates". `acp.text-block(text)` and `acp.text-prompt(text)` build one text content block and a one-block prompt list.

### Cancellation and failures

A turn (`prompt` or `load-session`) is cancelled by a #337 signal, which sends `session/cancel` itself, or by calling `acp.cancel` from one of the turn's callbacks. After that the client answers every `session/request_permission` with the cancelled outcome without calling `on-permission` (including a request whose callback did the cancelling), and drains until the agent ends the turn. The drain gives up with the `cancelled` error after 30 seconds, or at once on a second signal; close the client then, since the agent may still be running the turn.

`acp.request` is for between turns only: while a `prompt` or `load-session` turn is in flight it fails `acp-invalid-state` before writing anything, because it would read lines that belong to the turn; the client forgets the turn on every exit from it, a failure included, so a call right after a failed turn works again.

A turn that fails on the idle timeout or an oversized line (`process-io`), or on a malformed message, sends `session/cancel` before returning that error. An agent that is gone fails `acp-agent-exit`, whether that shows on a read or on a write. `acp.close` waits `timeout-ms` (default 5000) for the child to exit and then kills its process group; `0` or less kills at once.

An `acp-error` carries the agent's numeric error code in its `rpc-code` detail, so a caller matches one with `error.detail(problem, "rpc-code") == "-32000"`. A hook result that JSON cannot hold is answered `-32603` and noted on `console.err`.

## Server

```zhex
use std/acp

word _on-prompt(turn: acp.Turn, params: Json) -> acp.Reply
    let sent = acp.emit-update(turn, _chunk("working...")) catch problem
        _nothing()
    let options = [acp.permission-option("allow-once", "Allow once", "allow_once")]
    let outcome = acp.request-permission(turn, _tool-call(), options) catch problem
        acp.PermissionOutcome.Cancelled
    acp.Reply.Ok(acp.prompt-result("end_turn", Option.None))

var caps-fields: Map<String, Json> = {}
let on-new = _on-new-session(_, _)
let on-prompt = _on-prompt(_, _)
let on-load = _unimplemented-load(_, _)
let agent = acp.Agent("zhex-agent", "0.1.0", Json.Object(caps-fields), on-new, on-prompt, on-load)
acp.serve(agent) try
```

- `acp.serve(agent: Agent) -> Result<Unit, Error>` — reads LF-framed lines from `read-line("")` and dispatches until end of input (a clean `Ok`), a #337 cancellation (also a clean `Ok`), or a fatal read error. Requests before a completed `initialize` are refused `-32600`; unknown methods are refused `-32601`; malformed params are refused `-32602`; a line that is not JSON is answered `-32700`, and JSON that is not a valid message `-32600` with the request's id when it has one; `initialize` without `clientCapabilities` means none; `session/load` is refused `-32601` unless the agent's capabilities advertise `loadSession: true`. Stray responses and malformed `session/cancel` notifications are noted to `console.err` and ignored.
- Handlers (`on-new-session`, `on-prompt`, `on-load-session`, and the optional `on-set-config-option`) take the connection state (`acp.Conn`) or a session-scoped `acp.Turn` plus the raw params and return an `acp.Reply` — `Ok(value)` becomes the JSON-RPC result, `Failure(code, message)` the error response. A result that JSON cannot hold is answered `-32603` and noted on `console.err`. The optional `on-set-config-option` handler (an `Option<(Turn, Json) -> Reply>` on `Agent`) serves `session/set_config_option` after checking `sessionId`, `configId`, and a string-or-boolean `value`; without it that method is refused `-32601`, and malformed params are refused `-32602`.
- `acp.emit-update(turn, update)` — writes a `session/update` notification for the turn's session.
- `acp.request-permission(turn, tool-call, options)` — sends `session/request_permission` and waits for the client's outcome (agent-side ids come from the connection's own allocator). While waiting, a `session/cancel` for the session is recorded on the turn, stray notifications are ignored, and other requests are answered `-32601` so a pipelining client cannot hang the wait.
- `acp.request-read-file(turn, path, line = Option.None, limit = Option.None)` and `acp.request-write-file(turn, path, content)` — the fs reverse requests, gated on the client's advertised capabilities: an unadvertised request fails `acp-unadvertised` **before anything is written** (`acp.client-advertised(conn)` shows what the client sent at initialize).
- `acp.turn-cancelled(turn)` — whether a `session/cancel` arrived for this turn while the server was reading. The flag is cleared when the next prompt or load for the session starts, and a completed prompt turn whose flag was set has its stop reason rewritten to `"cancelled"` (preserving usage and other members), keeping the agent spec-compliant even when the handler did not notice.
- `acp.new-session-result(session-id)`, `acp.new-session-result-with-options(session-id, options)`, `acp.config-option(id, name, category, current-value, values)`, `acp.config-value(value, name)`, `acp.config-option-group(group, name, options)`, `acp.config-options-result(options)`, `acp.config-option-update(options)`, `acp.prompt-result(stop-reason, usage = Option.None)`, and `acp.permission-option(option-id, name, kind)` build the response, config-option, update, and params objects handlers need. Pass `acp.config-option-update(options)` to `acp.emit-update` to send a complete `config_option_update`.

The server is single-threaded: it cannot read stdin while a handler computes, so a `session/cancel` is observed at the next blocking read — a reverse-request wait or the next serve iteration — and buffered lines are recorded, never lost.

## Strictness and errors

ACP adds three error codes beyond JSON-RPC 2.0's five: `acp.auth-required` (−32000), `acp.resource-not-found` (−32002), and `acp.request-cancelled` (−32800). The module's own failures are application codes, never cataloged diagnostics: `acp-uninitialized` (a client word before `initialize`), `acp-invalid-state` (a second `initialize`), `acp-protocol-version` (the agent chose a version other than 1), `acp-protocol-error` (a parsed message violating the ACP shape for its method), `acp-agent-exit` (the child's stdout reached EOF while a response was pending), `acp-error` (the peer answered with a JSON-RPC error object — the message includes the numeric code and text), `acp-unadvertised` (a server handler reached an fs helper the client did not advertise), and `acp-invalid-option` (`set-config-option` named an option or value the agent did not offer; refused before sending). Malformed JSON lines surface the underlying `json.parse` errors unchanged.

## Targets

The interpreter and the native target carry the module end to end — the test suite drives a compiled Zhex client against a compiled Zhex server subprocess, including the Ctrl-C cancel turn and the clean close-stdin shutdown with no leaked children. The browser engine carries the server (it runs over the engine's stdin/stdout) and fences the client at the `proc.*` boundary as a catchable `not-available-in-build` error. Compiled WebAssembly compiles the pure helpers; client words fence at the `proc.*` seam and server words need record field defaults, which are not compiled yet, so no `acp.serve` program compiles to WebAssembly in this build — run ACP programs with `zhex run` or a native binary.
