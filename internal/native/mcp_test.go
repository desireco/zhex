package native

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// #354 native parity for std/mcp, as one compiled program: it serves over
// stdio or HTTP, and as a client spawns itself for both.

const nativeMCPClient = `word _args(key: String, value: String) -> Json
    var fields: Map<String, Json> = {}
    fields = map.put(fields, key, Json.Text(value))
    Json.Object(fields)

word _print-result(result: mcp.CallResult)
    match result
        case mcp.CallResult.Done(done)
            print(json.encode(Json.List(done.content)) try)
            print(done.is-error)
        case mcp.CallResult.NeedsInput(input)
            var responses: Map<String, Json> = {}
            responses = map.put(responses, "who", mcp.accept(_args("name", "Ann")))
            print("needs input " + text.join(map.keys(input.requests), ","))
        case mcp.CallResult.Started(task)
            print("task " + task.id)

word _progressed(params: Json) -> Unit
    let line = json.encode(params) catch problem
        "?"
    print("progress " + line)

word _exercise(client: mcp.Client)
    let info = mcp.discover(client) try
    print("server " + info.name)
    print(list.length(mcp.list-tools(client) try))
    _print-result(mcp.call-tool(client, "echo", _args("text", "h\u00e9")) try) try
    _print-result(mcp.call-tool(client, "fail", _args("a", "b")) try) try
    _print-result(mcp.call-tool(client, "report", _args("a", "b"), Option.None, Option.Some(_progressed(_))) try) try
    _print-result(mcp.call-tool(client, "greet", _args("a", "b")) try) try
    _print-result(mcp.call-tool(client, "route", _args("region", " \u00fc ")) try) try
    let subscription = mcp.listen(client, mcp.Filter(tools: true)) try
    _print-result(mcp.call-tool(client, "touch", _args("a", "b")) try) try
    match mcp.next-event(client, subscription, 10_000) try
        case Option.Some(event)
            print("event " + event.method)
        case Option.None
            print("ended")
    mcp.unlisten(client, subscription)
    let task = mcp.task-get(client, "task-1") try
    print(task.status)
    let refused = mcp.call-tool(client, "nope", _args("a", "b")) catch problem
        print(error.code(problem) + " " + error.message(problem))
        mcp.CallResult.Done(mcp.tool-text(""))

word _client(self: String)
    let config = mcp.ClientConfig(capabilities: mcp.capabilities(true, false, true))
    let local = mcp.connect-stdio([self], config, ".", "inherit") try
    _exercise(local) try
    mcp.close(local)
    mcp.close(local)
    var no-env: Map<String, String> = {}
    let child = proc.spawn([self, "http"], ".", true, no-env, "inherit") try
    defer proc.kill(child)
    let first = proc.read-line(child, 30_000) try
    match first
        case Option.Some(line)
            let url = "http://127.0.0.1:" + text.slice(line, 5, text.length(line)) + "/mcp"
            let remote = mcp.connect-http(url, config) try
            _exercise(remote) try
            mcp.close(remote)
        case Option.None
            print("no port")

if console.args-count() == 0
    mcp.serve-stdio(_build()) try
else
    if console.arg(0) try == "http"
        _serve-http() try
    else
        _client(console.arg(0) try) try
`

const nativeMCPWant = `server zhex-test-server
11
[{"type":"text","text":"echo hé"}]
false
[{"type":"text","text":"no luck"}]
true
progress {"progressToken":5,"progress":1,"total":2,"message":"half"}
progress {"progressToken":5,"progress":2,"total":2,"message":"done"}
[{"type":"text","text":"reported"}]
false
needs input who
[{"type":"text","text":"routed  ü "}]
false
[{"type":"text","text":"touched"}]
false
event notifications/tools/list_changed
completed
mcp-rpc server error -32602: Unknown tool: nope
`

func TestNativeMCPClientServer(t *testing.T) {
	t.Parallel()
	fixture := readACPFixture(t, "mcp-server.zhex")
	server, _, found := strings.Cut(fixture, "if console.args-count() == 0")
	if !found {
		t.Fatal("the fixture no longer ends in its mode switch")
	}
	binary := compileAndBuild(t, "mcp-e2e", server+nativeMCPClient)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, binary)
	cmd.Env = append(os.Environ(), "MCP_TOKEN=", "MCP_STREAM=", "MCP_ORIGIN=", "MCP_AUTH_SERVER=")
	out, diag := &syncBuffer{}, &syncBuffer{}
	cmd.Stdout, cmd.Stderr = out, diag
	if err := cmd.Run(); err != nil {
		t.Fatalf("run: %v\nstdout:\n%s\nstderr:\n%s", err, out.String(), diag.String())
	}
	want := nativeMCPWant + nativeMCPWant
	if out.String() != want || diag.String() != "" {
		t.Fatalf("stdout:\n%s\nwant:\n%s\nstderr:\n%s", out.String(), want, diag.String())
	}
}
