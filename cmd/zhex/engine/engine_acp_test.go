package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// #355 browser-engine parity for std/acp: the engine carries the pure
// module, so a scripted Zhex ACP server runs over the engine's stdin/stdout
// with deterministic output, while the client half hits the proc.* boundary
// fence as a catchable not-available-in-build error (no Proc value can
// exist in the engine build).

func TestEngineACPServer(t *testing.T) {
	t.Parallel()
	engineModule(t)
	source := `use std/acp

word _nothing() -> Unit
    pass

word _chunk(text: String) -> Json
    var fields: Map<String, Json> = {}
    fields = map.put(fields, "sessionUpdate", Json.Text("agent_message_chunk"))
    fields = map.put(fields, "text", Json.Text(text))
    Json.Object(fields)

word _emit(turn: acp.Turn, update: Json)
    acp.emit-update(turn, update) try

word _on-new(conn: acp.Conn, params: Json) -> acp.Reply
    acp.Reply.Ok(acp.new-session-result("sess-1"))

word _on-prompt(turn: acp.Turn, params: Json) -> acp.Reply
    let first = _emit(turn, _chunk("hello")) catch problem
        _nothing()
    acp.Reply.Ok(acp.prompt-result("end_turn", Option.None))

word _on-load(turn: acp.Turn, params: Json) -> acp.Reply
    acp.Reply.Ok(Json.Object({}))

var caps-fields: Map<String, Json> = {}
let on-new = _on-new(_, _)
let on-prompt = _on-prompt(_, _)
let on-load = _on-load(_, _)
let agent = acp.Agent("zhex-engine-agent", "0.1.0", Json.Object(caps-fields), on-new, on-prompt, on-load)
acp.serve(agent) try
`
	stdin := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{}}}
{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":"/tmp","mcpServers":[]}}
{"jsonrpc":"2.0","id":2,"method":"session/prompt","params":{"sessionId":"sess-1","prompt":[]}}
`
	result := runProbe(t, source, stdin)
	if result.Exit != 0 {
		t.Fatalf("exit = %d, want 0; diagnostics:\n%s", result.Exit, result.Diagnostics)
	}
	if result.Diagnostics != "" {
		t.Fatalf("diagnostics = %q", result.Diagnostics)
	}
	lines := strings.Split(strings.TrimSpace(result.Output), "\n")
	if len(lines) != 4 {
		t.Fatalf("output lines = %d:\n%s", len(lines), result.Output)
	}
	var init, newSession, update, reply map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &init); err != nil {
		t.Fatal(err)
	}
	if init["id"] != float64(0) || init["result"].(map[string]any)["protocolVersion"] != float64(1) {
		t.Fatalf("initialize reply = %v", init)
	}
	if err := json.Unmarshal([]byte(lines[1]), &newSession); err != nil {
		t.Fatal(err)
	}
	if newSession["result"].(map[string]any)["sessionId"] != "sess-1" {
		t.Fatalf("session/new reply = %v", newSession)
	}
	if err := json.Unmarshal([]byte(lines[2]), &update); err != nil {
		t.Fatal(err)
	}
	if _, hasID := update["id"]; hasID || update["method"] != "session/update" {
		t.Fatalf("update = %v", update)
	}
	if err := json.Unmarshal([]byte(lines[3]), &reply); err != nil {
		t.Fatal(err)
	}
	if reply["id"] != float64(2) || reply["result"].(map[string]any)["stopReason"] != "end_turn" {
		t.Fatalf("prompt reply = %v", reply)
	}
}

func TestEngineACPClientBoundary(t *testing.T) {
	t.Parallel()
	engineModule(t)
	// acp.spawn sits on proc.spawn, a boundary word: the fence propagates
	// through the std module and is catchable, like the net.listen row.
	result := runProbe(t, `use std/acp
let v = acp.spawn(["true"], ".", "inherit") catch problem
    print("fenced:" + error.code(problem))
    console.exit(0)
print("unreachable")
`, "")
	if result.Exit != 0 {
		t.Fatalf("exit = %d, want 0; diagnostics:\n%s", result.Exit, result.Diagnostics)
	}
	if result.Output != "fenced:not-available-in-build\n" {
		t.Fatalf("output = %q, want the catchable boundary error", result.Output)
	}
	if result.Diagnostics != "" {
		t.Fatalf("diagnostics = %q", result.Diagnostics)
	}
}
