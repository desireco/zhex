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
- Build content with `mcp.text-content`, `mcp.tool-text`, `mcp.tool-error`, `mcp.text-resource`, `mcp.prompt-message`, and `mcp.prompt-argument`. Ask the client for input with `mcp.elicit-form` or `mcp.elicit-url` in `NeedsInput`.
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

`mcp.HttpOptions(path = "/mcp", allowed-origins = [], allowed-hosts = [], max-bytes = 4_194_304, timeout-ms = 10_000, stream = false, resource = "", authorization-servers = [], scopes = [], authorize = Option.None)`. `serve-http` refuses `authorize` without `authorization-servers` (`mcp-auth`).

A header that mirrors the body (`Mcp-Name`, and `Mcp-Param-*` for tool arguments) holds at most 65536 characters, counted as sent, so the Base64 form of non-ASCII text counts. A longer name, URI, or mirrored argument is refused with -32020 as too long, over HTTP only.

The server handles one exchange at a time, so a slow handler delays the others. A request is answered with one JSON object, or with an event stream once its handler reports progress (always, with `stream: true`). Event streams carry `X-Accel-Buffering: no`. A client that stops reading is dropped by the host's write deadline, but until then, up to 30 seconds for each 64 KiB, it delays the others.

A subscription ends with its result and a `notifications/cancelled` when the server stops. Its filter may name at most 1000 resources and 1000 tasks, each at most 8192 characters, and a server holds at most 64 subscriptions. A stream whose client left is dropped at the next `subscriptions/listen`.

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
- `mcp.ClientConfig(name = "zhex", version = "0", capabilities = {}, bearer-token = "", timeout-ms = 300_000, max-bytes = 16_777_216)`. `timeout-ms` bounds a whole request, progress included, and a whole listing with all its pages (0 waits forever); `max-bytes` bounds each message. Over HTTP the deadline holds however slowly bytes arrive. Over stdio it is checked between lines: while one line is arriving, the limit is the time since its last byte, so a server that trickles a single line holds the call until the line ends or passes `max-bytes`.
- `discover`, `list-tools`, `call-tool`, `list-resources`, `list-resource-templates`, `read-resource`, `list-prompts`, `get-prompt`, `task-get`, `task-update`, `task-cancel`. The list words follow pagination, and fail `mcp-protocol` on a repeated cursor, more than 1000 pages, or more than 100_000 items.
- `call-tool`, `read-resource`, and `get-prompt` may answer `NeedsInput`. Read each entry with `mcp.elicitation`, then call again with `Option.Some(mcp.answer(input, responses))`, building responses with `mcp.accept`, `mcp.decline`, or `mcp.dismiss`.
- `mcp.listen(client, mcp.Filter(tools: true))` opens a subscription; `mcp.next-event(client, subscription, timeout-ms = 0)` reads it and returns `Option.None` once the server ends it; `mcp.unlisten` ends it.
- `mcp.close(client, timeout-ms = 5000)` is idempotent. It closes any subscription streams; over stdio it also closes the server's input, waits, then kills the process group.

A signal during a call ends it with `cancelled`. Over stdio the client sends `notifications/cancelled` and drops any late response; over HTTP it closes the response stream.

The bearer token is sent only to the configured URL, redirects are never followed, and a token is refused over plain `http` except to a loopback host. A server that echoes the token in an error message has it redacted. `--trace` renders word arguments, so treat a trace of a program that holds a token as secret.

## Authorization

`mcp.discover-auth(server-url, timeout-ms = 30_000, max-bytes = 1_048_576) -> Result<AuthInfo, Error>` asks the server without a token, reads its protected resource metadata (RFC 9728), then its authorization server's metadata (RFC 8414 or OpenID Connect). `AuthInfo` holds `resource` (the server URL, for RFC 8707), `issuer`, the authorization, token, and registration endpoints, `scopes`, and the two metadata documents.

- `mcp.oauth-provider(info, client-id, redirect-port = 0, scope = "") -> oauth.Provider` builds the [`std/oauth`](oauth.html) provider. An empty scope asks for the scopes the server's challenge named, or else those its metadata lists. Registering the client id is up to you.
- The provider carries the discovered issuer, so `oauth.login` and `oauth.wait-callback` refuse a callback from another one (RFC 9207), and one that leaves `iss` out when the server says it sends it. Nothing of such a callback is used or shown.
- The access token goes in `mcp.ClientConfig(bearer-token: ...)`. Refreshing it is `oauth.refresh`, then a new client.

```zhex
use std/mcp
use std/oauth

word _sign-in(url: String) -> Result<String, Error>
    let info = mcp.discover-auth(url) try
    let tokens = oauth.login(mcp.oauth-provider(info, "my-client")) try
    ok(tokens.access-token)

word _run(url: String) -> Result<Unit, Error>
    let token = _sign-in(url) try
    print("signed in")
    let client = mcp.connect-http(url, mcp.ClientConfig(bearer-token: token)) try
    defer mcp.close(client)
    let info = mcp.discover(client) try
    print(info.name)
    ok(_done())

word _done() -> Unit
    pass

word main()
    _run("https://mcp.example.com/mcp") catch problem
        print(error.code(problem) + " " + error.message(problem))
```

Discovery is careful about where the server sends it. A metadata URL named by the server must be on the server's own origin, and the issuer must match exactly and have no query or fragment. Every URL must use `https`; only a loopback server may name loopback `http`. For any other server, loopback, private, and link-local address literals are refused, in IPv6, mapped, and odd IPv4 spellings too. Names are not resolved: a name that points at a private address is not detected. PKCE with `S256` must be listed.

## Errors

A tool failure is data: `Ok` with `is-error` true. Protocol failures are application codes raised with `error.new`: `mcp-protocol` (a message or peer that breaks the protocol, including a server that exits), `mcp-rpc` (the peer answered with a JSON-RPC error; the code is its `rpc-code` detail, and `mcp.rpc-code(problem)` reads it as an `Int`, to compare with `mcp.header-mismatch`, `mcp.missing-capability`, or `mcp.unsupported-version`), and `mcp-auth`. An `mcp-protocol` error for a deadline carries the `reason` detail `timeout`, and one for a `max-bytes` cap carries `too-large`. Host `net-*`, `process-*`, and `cancelled` errors pass through unchanged, so a timeout may arrive as `process-io` or `net-read`.

## Not supported

Earlier protocol revisions and their `initialize` handshake; the legacy HTTP+SSE transport; sampling, roots, and logging (deprecated); completion; resource templates and pagination on the server; JSON Schema validation; client registration and scope step-up; client-side caching of results (the server marks them `ttlMs: 0`). A stdio server handles one request to its end before reading the next, so `notifications/cancelled` ends a subscription but not a call in progress.

## Targets

The interpreter and the native target carry the module. The browser engine carries the stdio server and stops both client transports at their host seams with a catchable `not-available-in-build`. Compiled WebAssembly compiles the pure helpers (the content and elicitation builders); clients fence at the `proc.*` and `net.*` seams and servers at the `NetStream` type that `std/http` declares.
