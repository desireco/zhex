package lang

import (
	"bytes"
	"strings"
	"testing"
)

// std/mcp unit tests (#354): builders and decoders with no I/O. The stdio,
// HTTP, and authorization tests live beside this file in mcp_*_test.go.

// runMCP runs a program that imports std/mcp and returns its stdout.
func runMCP(t *testing.T, source string) string {
	t.Helper()
	var out bytes.Buffer
	if err := Run("test.zhex", "use std/mcp\n"+source, strings.NewReader(""), &out); err != nil {
		t.Fatalf("run failed: %v\noutput so far: %q", err, out.String())
	}
	return out.String()
}

func wantOutput(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestMCPRequestMetaCarriesVersionAndCapabilities(t *testing.T) {
	got := runMCP(t, `print(json.encode(mcp.request-meta("c", "2", mcp.capabilities(true, true, true))) try)
`)
	wantOutput(t, got, `{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"c","version":"2"},"io.modelcontextprotocol/clientCapabilities":{"elicitation":{"form":{},"url":{}},"extensions":{"io.modelcontextprotocol/tasks":{}}}}`+"\n")
}

func TestMCPDecodeToolAndResults(t *testing.T) {
	got := runMCP(t, `let tool = mcp.decode-tool(json.parse("{\"name\":\"t\",\"inputSchema\":{\"type\":\"object\"},\"title\":\"T\"}") try) try
print(tool.name + " " + tool.title)
let bad = mcp.decode-tool(json.parse("{\"name\":\"t\",\"inputSchema\":null}") try) catch problem
    print(error.code(problem))
    tool
let result = mcp.decode-tool-result(json.parse("{\"content\":[{\"type\":\"text\",\"text\":\"x\"}],\"isError\":true,\"structuredContent\":[1]}") try) try
print(result.is-error)
print(list.length(result.content))
let empty = mcp.decode-tool-result(json.parse("{}") try) catch problem
    print(error.code(problem))
    result
let res = mcp.decode-resource(json.parse("{\"uri\":\"memo://a\",\"name\":\"a\",\"mimeType\":\"text/plain\"}") try) try
print(res.mime-type)
let prompt = mcp.decode-prompt(json.parse("{\"name\":\"p\",\"arguments\":[{\"name\":\"a\"}]}") try) try
print(list.length(prompt.arguments))
let info = mcp.decode-server-info(json.parse("{\"supportedVersions\":[\"2026-07-28\"],\"capabilities\":{},\"instructions\":\"i\",\"_meta\":{\"io.modelcontextprotocol/serverInfo\":{\"name\":\"s\",\"version\":\"3\"}}}") try) try
print(info.name + " " + info.version + " " + info.instructions + " " + info.supported-versions[0])
`)
	wantOutput(t, got, "t T\nmcp-protocol\ntrue\n1\nmcp-protocol\ntext/plain\n1\ns 3 i 2026-07-28\n")
}

func TestMCPMultiRoundTripAndElicitationEnvelopes(t *testing.T) {
	got := runMCP(t, `var requests: Map<String, Json> = {}
let input = mcp.decode-input-required(json.parse("{\"resultType\":\"input_required\",\"requestState\":\"st\",\"inputRequests\":{\"a\":{\"method\":\"elicitation/create\",\"params\":{\"message\":\"m\",\"requestedSchema\":{}}},\"b\":{\"method\":\"elicitation/create\",\"params\":{\"mode\":\"url\",\"message\":\"go\",\"url\":\"https://x.test/\"}}}}") try) try
for key, request in input.requests
    let parsed = mcp.elicitation(request) try
    print(key + " " + parsed.mode + " " + parsed.message + " " + parsed.url)
requests = map.put(requests, "a", mcp.accept(Json.Object({})))
var retry = mcp.answer(input, requests)
requests = map.put(requests, "late", mcp.decline())
print(text.join(map.keys(retry.input-responses), ","))
match retry.request-state
    case Option.Some(state)
        print(state)
    case Option.None
        print("none")
let neither = mcp.decode-input-required(json.parse("{}") try) catch problem
    print(error.code(problem))
    input
let other = mcp.elicitation(json.parse("{\"method\":\"sampling/createMessage\"}") try) catch problem
    print(error.code(problem))
    mcp.Elicitation("form", "")
`)
	wantOutput(t, got, "a form m \nb url go https://x.test/\na\nst\nmcp-protocol\nmcp-protocol\n")
}

func TestMCPTaskDecodeAndEncode(t *testing.T) {
	got := runMCP(t, `let task = mcp.decode-task(json.parse("{\"taskId\":\"t1\",\"status\":\"completed\",\"createdAt\":\"c\",\"lastUpdatedAt\":\"u\",\"ttlMs\":null,\"pollIntervalMs\":5,\"result\":{\"content\":[]}}") try) try
print(json.encode(mcp.task-json(task)) try)
let bad = mcp.decode-task(json.parse("{\"taskId\":\"t1\",\"status\":\"done\"}") try) catch problem
    print(error.code(problem))
    task
print(json.encode(mcp.task-json(mcp.Task("t2", "working"))) try)
`)
	wantOutput(t, got, `{"taskId":"t1","status":"completed","createdAt":"c","lastUpdatedAt":"u","ttlMs":null,"pollIntervalMs":5,"result":{"content":[]}}`+"\nmcp-protocol\n"+`{"taskId":"t2","status":"working","createdAt":"","lastUpdatedAt":"","ttlMs":null}`+"\n")
}

func TestMCPRPCCode(t *testing.T) {
	got := runMCP(t, `word _show(problem: Error)
    match mcp.rpc-code(problem)
        case Option.Some(code)
            print(code)
        case Option.None
            print("none")

_show(error.new("mcp-rpc", "server error -32601: Method not found"))
_show(error.new("mcp-rpc", "something else"))
_show(error.new("mcp-auth", "server error -32601: x"))
`)
	wantOutput(t, got, "-32601\nnone\nnone\n")
}
