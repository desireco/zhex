---
title: Model Context Protocol
description: The embedded std/mcp module — a stateless MCP 2026-07-28 client and server over stdio and Streamable HTTP, in pure Zhex.
section: Standard library
order: 113
---

`std/mcp` is an embedded pure-Zhex standard module (`use std/mcp`, #354) with both halves of the [Model Context Protocol](https://modelcontextprotocol.io/specification/2026-07-28), revision `2026-07-28` only: a client for stdio and Streamable HTTP servers, and a server for either transport. It adds no host words, types, or diagnostic codes. It has been tested only against itself (Zhex client to Zhex server) and against hand-written mock peers, not against any other MCP implementation.

The protocol is stateless. There is no `initialize` handshake and no session: every request carries the protocol version and the client's capabilities in `_meta`, and `server/discover` reports what a server offers.

## A server

```zhex
use std/mcp

word _echo(context: mcp.Context, arguments: Json) -> mcp.ToolReply
    let sent = json.encode(arguments) catch problem
        "?"
    mcp.ToolReply.Done(mcp.tool-text("you sent " + sent))

var server = mcp.server("demo", "1.0.0")
let schema = json.parse("{\"type\":\"object\"}") try
let tool = mcp.Tool("echo", schema, "Repeat the arguments")
server = mcp.add-tool(server, tool, _echo(_, _))
mcp.serve-stdio(server) try
```

For HTTP, replace the last line:

```zhex
let listener = mcp.listen-http(8080) try
mcp.serve-http(server, listener) try
```

- `mcp.server(name, version, instructions = "")` builds an empty description. `add-tool`, `add-resource`, `add-prompt`, `with-tasks`, and `with-notifications` each return a new one.
- A tool handler is `(mcp.Context, Json) -> mcp.ToolReply`: `Done(result)`, `NeedsInput(input)`, `Started(task)`, or `Failed(code, message)` for a JSON-RPC error. A tool that ran and failed answers `Done(mcp.tool-error(message))`. Resource handlers take the uri and answer a `ResourceReply`; prompt handlers take the arguments and answer a `PromptReply`.
- `mcp.progress(context, value, total, message)` reports progress to a request that asked for it, and `mcp.cancelled(context)` says whether an HTTP client has closed the stream.
- `mcp.notify-tools-changed`, `notify-prompts-changed`, `notify-resources-changed`, `notify-resource-updated`, and `notify-task` send to open subscriptions. They take the context, so notifications are sent only from handlers.

### Trust

Tool names and arguments, input responses, and `requestState` come from the client. The module checks that the tool exists, that arguments are an object, and that required prompt arguments are present. It does not validate arguments against the input schema; the handler does. Protect a `requestState` you act on, for instance with `hash.hmac-sha256`. Rate limits and per-caller access control are the application's. A runtime error in a handler (an index out of range, say) stops the server, as it stops any Zhex program. Handlers on a stdio server must not print: stdout carries only protocol messages.

### HTTP security

- `listen-http(port = 0, host = "127.0.0.1")` binds loopback unless told otherwise.
- A request with an `Origin` header is refused with 403 unless the origin is in `allowed-origins`.
- The `Host` header must be a loopback name unless `allowed-hosts` lists others (`"*"` accepts any). A server bound to another address needs this set.
- The body is limited to `max-bytes` (413) and must arrive within `timeout-ms` (408).
- With `authorize`, every request needs a bearer token the word accepts (401 with a `WWW-Authenticate` challenge), and the server publishes RFC 9728 metadata naming `authorization-servers`. Checking that the token is valid and meant for this server is `authorize`'s job.

`mcp.HttpOptions(path = "/mcp", allowed-origins = [], allowed-hosts = [], max-bytes = 4_194_304, timeout-ms = 10_000, stream = false, resource = "", authorization-servers = [], scopes = [], authorize = Option.None)`.

The server handles one exchange at a time, so a slow handler delays the others. A request is answered with one JSON object, or with an event stream once its handler reports progress (always, with `stream: true`). One known limit: response writes have no deadline, so a client that stops reading a large response or a subscription stream holds the server until a signal interrupts it. Put a proxy in front of a server that untrusted clients can reach.

## A client

```zhex
use std/mcp

let config = mcp.ClientConfig(capabilities: mcp.capabilities(true))
let client = mcp.connect-stdio(["zhex", "run", "server.zhex"], config) try
defer mcp.close(client)
for tool in mcp.list-tools(client) try
    print(tool.name)
let arguments = json.parse("{\"text\":\"hi\"}") try
match mcp.call-tool(client, "echo", arguments) try
    case mcp.CallResult.Done(result)
        print(result.is-error)
    case mcp.CallResult.NeedsInput(input)
        print("the server needs input")
    case mcp.CallResult.Started(task)
        print("task " + task.id)
```

- `mcp.connect-stdio(argv, config, workdir = ".", stderr-mode = "discard")` spawns a server. `mcp.connect-http(url, config)` names a Streamable HTTP endpoint; nothing is sent yet.
- `mcp.ClientConfig(name = "zhex", version = "0", capabilities = {}, bearer-token = "", timeout-ms = 300_000, max-bytes = 16_777_216)`. `timeout-ms` bounds a whole request, progress included (0 waits forever); `max-bytes` bounds each message.
- `discover`, `list-tools`, `call-tool`, `list-resources`, `list-resource-templates`, `read-resource`, `list-prompts`, `get-prompt`, `task-get`, `task-update`, `task-cancel`. The list words follow pagination.
- `call-tool`, `read-resource`, and `get-prompt` may answer `NeedsInput`. Read each entry with `mcp.elicitation`, then call again with `Option.Some(mcp.answer(input, responses))`, building responses with `mcp.accept`, `mcp.decline`, or `mcp.dismiss`.
- `mcp.listen(client, mcp.Filter(tools: true))` opens a subscription; `mcp.next-event(client, subscription, timeout-ms = 0)` reads it and returns `Option.None` once the server ends it; `mcp.unlisten` ends it.
- `mcp.close(client, timeout-ms = 5000)` is idempotent. Over stdio it closes the server's input, waits, then kills the process group.

A signal during a call ends it with `cancelled`. Over stdio the client sends `notifications/cancelled` and drops any late response; over HTTP it closes the response stream.

The bearer token is sent only to the configured URL, redirects are never followed, and a token is refused over plain `http` except to a loopback host. A server that echoes the token in an error message has it redacted. `--trace` renders word arguments, so treat a trace of a program that holds a token as secret.

## Authorization discovery

`mcp.discover-auth(server-url, timeout-ms = 30_000, max-bytes = 1_048_576) -> Result<AuthInfo, Error>` asks the server without a token, reads its protected resource metadata (RFC 9728), then its authorization server's metadata (RFC 8414 or OpenID Connect). `AuthInfo` holds `resource` (the server URL, for RFC 8707), `issuer`, the authorization, token, and registration endpoints, `scopes`, and the two metadata documents. A metadata URL named by the server must be on the server's own origin, the issuer must match exactly, endpoints must use `https` (or a loopback host), and PKCE with `S256` must be listed.

Getting the token is not part of this module yet: there is no word that turns `AuthInfo` into a `std/oauth` provider.

## Errors

A tool failure is data: `Ok` with `is-error` true. Protocol failures are application codes raised with `error.new`: `mcp-protocol` (a message or peer that breaks the protocol, including a server that exits), `mcp-rpc` (the peer answered with a JSON-RPC error; the message starts `server error <code>: `, and `mcp.rpc-code(problem)` reads the code), and `mcp-auth`. Host `net-*`, `process-*`, and `cancelled` errors pass through unchanged, so a timeout may arrive as `process-io` or `net-read`.

## Not supported

Earlier protocol revisions and their `initialize` handshake; the legacy HTTP+SSE transport; sampling, roots, and logging (deprecated); completion; resource templates and pagination on the server; JSON Schema validation; OAuth token acquisition, client registration, and scope step-up; client-side caching of results (the server marks them `ttlMs: 0`). A stdio server handles one request to its end before reading the next, so `notifications/cancelled` ends a subscription but not a call in progress.

## Targets

The interpreter and the native target carry the module. The browser engine carries the stdio server and stops both client transports at their host seams with a catchable `not-available-in-build`. Compiled WebAssembly compiles the pure helpers (the content, elicitation, `_meta`, and metadata-URL builders); clients fence at the `proc.*` and `net.*` seams and servers at the `error.new` fence.
