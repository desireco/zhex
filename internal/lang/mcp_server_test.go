package lang

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// std/mcp server over stdio (#354), driven by hand-written request lines.

const mcpMeta = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{"elicitation":{},"extensions":{"io.modelcontextprotocol/tasks":{}}}}`

const mcpBareMeta = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`

// mcpLine is one request line; params are the members before _meta.
func mcpLine(id, method, params, meta string) string {
	if params != "" {
		params += ","
	}
	return `{"jsonrpc":"2.0","id":` + id + `,"method":"` + method + `","params":{` + params + meta + `}}`
}

func mcpFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// serveMCP runs the fixture server over the given request lines and returns
// the decoded reply lines. A blank output line fails the test.
func serveMCP(t *testing.T, lines ...string) []map[string]any {
	t.Helper()
	var out bytes.Buffer
	stdin := strings.Join(lines, "\n") + "\n"
	if err := RunWithModulesOptions("server.zhex", mcpFixture(t, "mcp-server.zhex"), strings.NewReader(stdin), &out, RunOptions{}, nil); err != nil {
		t.Fatalf("server: %v\noutput:\n%s", err, out.String())
	}
	var replies []map[string]any
	for _, line := range strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n") {
		if line == "" && out.Len() == 0 {
			break
		}
		var reply map[string]any
		if err := json.Unmarshal([]byte(line), &reply); err != nil {
			t.Fatalf("reply %q is not one JSON object: %v\nall:\n%s", line, err, out.String())
		}
		replies = append(replies, reply)
	}
	return replies
}

// at walks nested objects and lists by key or index.
func at(value any, path ...any) any {
	for _, step := range path {
		switch key := step.(type) {
		case string:
			object, _ := value.(map[string]any)
			value = object[key]
		case int:
			items, _ := value.([]any)
			if key >= len(items) {
				return nil
			}
			value = items[key]
		}
	}
	return value
}

func wantAt(t *testing.T, value any, want any, path ...any) {
	t.Helper()
	if got := at(value, path...); !reflect.DeepEqual(got, want) {
		t.Errorf("%v = %#v, want %#v in %v", path, got, want, value)
	}
}

func TestMCPServerDiscover(t *testing.T) {
	replies := serveMCP(t, mcpLine(`"d"`, "server/discover", "", mcpBareMeta))
	r := replies[0]
	wantAt(t, r, "d", "id")
	wantAt(t, r, "complete", "result", "resultType")
	wantAt(t, r, "2026-07-28", "result", "supportedVersions", 0)
	wantAt(t, r, "zhex-test-server", "result", "_meta", "io.modelcontextprotocol/serverInfo", "name")
	wantAt(t, r, "test instructions", "result", "instructions")
	wantAt(t, r, float64(0), "result", "ttlMs")
	wantAt(t, r, "private", "result", "cacheScope")
	wantAt(t, r, true, "result", "capabilities", "tools", "listChanged")
	wantAt(t, r, true, "result", "capabilities", "resources", "subscribe")
	wantAt(t, r, true, "result", "capabilities", "prompts", "listChanged")
	wantAt(t, r, map[string]any{}, "result", "capabilities", "extensions", "io.modelcontextprotocol/tasks")
}

func TestMCPServerListsAreCacheableAndOrdered(t *testing.T) {
	replies := serveMCP(t,
		mcpLine("1", "tools/list", "", mcpBareMeta),
		mcpLine("2", "resources/list", "", mcpBareMeta),
		mcpLine("3", "prompts/list", "", mcpBareMeta),
		mcpLine("4", "resources/templates/list", "", mcpBareMeta),
		mcpLine("5", "resources/read", `"uri":"memo://a"`, mcpBareMeta),
		mcpLine("6", "tools/list", `"cursor":""`, mcpBareMeta),
	)
	wantAt(t, replies[0], "echo", "result", "tools", 0, "name")
	wantAt(t, replies[0], "object", "result", "tools", 0, "inputSchema", "type")
	wantAt(t, replies[0], "touch", "result", "tools", 7, "name")
	wantAt(t, replies[1], "memo://a", "result", "resources", 0, "uri")
	wantAt(t, replies[2], true, "result", "prompts", 0, "arguments", 0, "required")
	wantAt(t, replies[3], []any{}, "result", "resourceTemplates")
	wantAt(t, replies[4], "remember", "result", "contents", 0, "text")
	for _, reply := range replies[:5] {
		wantAt(t, reply, "private", "result", "cacheScope")
		wantAt(t, reply, float64(0), "result", "ttlMs")
	}
	wantAt(t, replies[5], float64(-32602), "error", "code")
}

func TestMCPServerToolFailureIsDataAndProtocolFailureIsError(t *testing.T) {
	replies := serveMCP(t,
		mcpLine("1", "tools/call", `"name":"fail"`, mcpBareMeta),
		mcpLine("2", "tools/call", `"name":"nope","arguments":{}`, mcpBareMeta),
		mcpLine("3", "tools/call", `"name":"echo","arguments":[1]`, mcpBareMeta),
		mcpLine("4", "tools/call", `"arguments":{}`, mcpBareMeta),
		mcpLine("5", "tools/call", `"name":"refuse"`, mcpBareMeta),
		mcpLine("6", "resources/read", `"uri":"file:///etc/passwd"`, mcpBareMeta),
		mcpLine("7", "prompts/get", `"name":"review","arguments":{}`, mcpBareMeta),
	)
	wantAt(t, replies[0], true, "result", "isError")
	wantAt(t, replies[0], "no luck", "result", "content", 0, "text")
	for _, reply := range replies[1:4] {
		wantAt(t, reply, float64(-32602), "error", "code")
	}
	wantAt(t, replies[4], "the handler's own words", "error", "message")
	wantAt(t, replies[5], "Resource not found", "error", "message")
	wantAt(t, replies[6], float64(-32602), "error", "code")
}

// A value JSON cannot hold answers an internal error for the same id, with
// nothing of the value in it.
func TestMCPServerUnencodableReplyIsInternalError(t *testing.T) {
	replies := serveMCP(t, mcpLine("9", "tools/call", `"name":"unencodable"`, mcpBareMeta))
	wantAt(t, replies[0], float64(9), "id")
	wantAt(t, replies[0], map[string]any{"code": float64(-32603), "message": "Internal error"}, "error")
}

func TestMCPServerRejectsBadMessages(t *testing.T) {
	replies := serveMCP(t,
		`this is secret not json`,
		`[]`,
		`{"jsonrpc":"2.0","id":3,"method":"ping","extra":1}`,
		mcpLine("4", "ping", "", mcpBareMeta),
		mcpLine("5", "initialize", "", mcpBareMeta),
		`{"jsonrpc":"2.0","id":6,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`,
		`{"jsonrpc":"2.0","id":9,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"1900-01-01","io.modelcontextprotocol/clientCapabilities":{}}}}`,
	)
	wantAt(t, replies[0], float64(-32700), "error", "code")
	wantAt(t, replies[0], "Parse error", "error", "message")
	wantAt(t, replies[1], float64(-32600), "error", "code")
	wantAt(t, replies[2], float64(3), "id")
	wantAt(t, replies[2], float64(-32600), "error", "code")
	wantAt(t, replies[3], float64(-32601), "error", "code")
	wantAt(t, replies[4], float64(-32601), "error", "code")
	wantAt(t, replies[5], float64(-32601), "error", "code")
	wantAt(t, replies[6], float64(-32602), "error", "code")
	wantAt(t, replies[7], float64(-32602), "error", "code")
	wantAt(t, replies[8], float64(-32022), "error", "code")
	wantAt(t, replies[8], "1900-01-01", "error", "data", "requested")
	wantAt(t, replies[8], "2026-07-28", "error", "data", "supported", 0)
}

func TestMCPServerAsksOnlyDeclaredCapabilities(t *testing.T) {
	replies := serveMCP(t,
		mcpLine("1", "tools/call", `"name":"greet"`, mcpBareMeta),
		mcpLine("2", "tools/call", `"name":"greet"`, mcpMeta),
		mcpLine("3", "tools/call", `"name":"greet","inputResponses":{"who":{"action":"accept","content":{"name":"Ann"}}},"requestState":"s1"`, mcpMeta),
		mcpLine("4", "tools/call", `"name":"start"`, mcpBareMeta),
		mcpLine("5", "tools/call", `"name":"start"`, mcpMeta),
	)
	wantAt(t, replies[0], float64(-32021), "error", "code")
	wantAt(t, replies[0], map[string]any{}, "error", "data", "requiredCapabilities", "elicitation", "form")
	wantAt(t, replies[1], "input_required", "result", "resultType")
	wantAt(t, replies[1], "s1", "result", "requestState")
	wantAt(t, replies[1], "elicitation/create", "result", "inputRequests", "who", "method")
	wantAt(t, replies[2], "hello Ann s1", "result", "content", 0, "text")
	wantAt(t, replies[3], float64(-32021), "error", "code")
	wantAt(t, replies[4], "task", "result", "resultType")
	wantAt(t, replies[4], "task-1", "result", "taskId")
}

func TestMCPServerTasks(t *testing.T) {
	replies := serveMCP(t,
		mcpLine("1", "tasks/get", `"taskId":"task-1"`, mcpMeta),
		mcpLine("2", "tasks/update", `"taskId":"task-1","inputResponses":{}`, mcpMeta),
		mcpLine("3", "tasks/cancel", `"taskId":"task-1"`, mcpMeta),
		mcpLine("4", "tasks/get", `"taskId":"other"`, mcpMeta),
		mcpLine("5", "tasks/get", `"taskId":"task-1"`, mcpBareMeta),
		mcpLine("6", "tasks/list", "", mcpMeta),
	)
	wantAt(t, replies[0], "completed", "result", "status")
	wantAt(t, replies[0], "complete", "result", "resultType")
	wantAt(t, replies[0], []any{}, "result", "result", "content")
	wantAt(t, replies[1], "complete", "result", "resultType")
	wantAt(t, replies[2], "complete", "result", "resultType")
	wantAt(t, replies[3], float64(-32602), "error", "code")
	wantAt(t, replies[4], float64(-32021), "error", "code")
	wantAt(t, replies[5], float64(-32601), "error", "code")
}

func TestMCPServerProgressGoesOnlyToRequestsThatAsked(t *testing.T) {
	asked := `"_meta":{"progressToken":"p","io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`
	replies := serveMCP(t,
		mcpLine("1", "tools/call", `"name":"report"`, asked),
		mcpLine("2", "tools/call", `"name":"report"`, mcpBareMeta),
	)
	if len(replies) != 4 {
		t.Fatalf("replies = %v", replies)
	}
	wantAt(t, replies[0], "notifications/progress", "method")
	wantAt(t, replies[0], "p", "params", "progressToken")
	wantAt(t, replies[0], float64(1), "params", "progress")
	wantAt(t, replies[1], float64(2), "params", "progress")
	wantAt(t, replies[2], float64(1), "id")
	wantAt(t, replies[3], float64(2), "id")
}

func TestMCPServerSubscriptions(t *testing.T) {
	listen := `"notifications":{"toolsListChanged":true,"promptsListChanged":false,"resourceSubscriptions":["memo://a"],"taskIds":["task-1"]}`
	replies := serveMCP(t,
		mcpLine(`"sub"`, "subscriptions/listen", listen, mcpMeta),
		mcpLine("2", "tools/call", `"name":"touch"`, mcpBareMeta),
		mcpLine(`"gone"`, "subscriptions/listen", listen, mcpMeta),
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"gone"}}`,
	)
	var methods []string
	for _, reply := range replies {
		method, _ := reply["method"].(string)
		methods = append(methods, method)
	}
	want := []string{
		"notifications/subscriptions/acknowledged",
		"notifications/tools/list_changed",
		"notifications/resources/updated",
		"notifications/tasks",
		"",
		"notifications/subscriptions/acknowledged",
		"",
		"notifications/cancelled",
	}
	if !reflect.DeepEqual(methods, want) {
		t.Fatalf("methods = %q\n%v", methods, replies)
	}
	for _, reply := range replies[:4] {
		wantAt(t, reply, "sub", "params", "_meta", "io.modelcontextprotocol/subscriptionId")
	}
	wantAt(t, replies[0], true, "params", "notifications", "toolsListChanged")
	wantAt(t, replies[0], nil, "params", "notifications", "promptsListChanged")
	wantAt(t, replies[2], "memo://a", "params", "uri")
	// The graceful end of the one subscription still open at end of input;
	// the cancelled one gets nothing.
	wantAt(t, replies[6], "sub", "id")
	wantAt(t, replies[6], "complete", "result", "resultType")
	wantAt(t, replies[6], "sub", "result", "_meta", "io.modelcontextprotocol/subscriptionId")
	// The server says which subscription it tore down.
	wantAt(t, replies[7], "sub", "params", "requestId")
}

func TestMCPServerTaskSubscriptionNeedsTheExtension(t *testing.T) {
	replies := serveMCP(t, mcpLine("1", "subscriptions/listen", `"notifications":{"taskIds":["task-1"]}`, mcpBareMeta))
	wantAt(t, replies[0], float64(-32021), "error", "code")
}

func TestMCPServerBoundsSubscriptions(t *testing.T) {
	var lines []string
	for id := range 65 {
		lines = append(lines, mcpLine(strconv.Itoa(id), "subscriptions/listen", `"notifications":{}`, mcpBareMeta))
	}
	replies := serveMCP(t, lines...)
	wantAt(t, replies[63], "notifications/subscriptions/acknowledged", "method")
	wantAt(t, replies[64], "Too many subscriptions", "error", "message")
}
