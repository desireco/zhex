package lang

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// #459 session config options: the client keeps the options offered by
// new-session/load-session and config_option_update notifications, validates
// set-config-option locally before sending, and keeps the complete option
// list the agent answers with; the server can offer options and handle
// session/set_config_option.

func acpConfigOptions(model, thought string, thoughtValues []any) []any {
	grouped := []any{
		map[string]any{
			"group": "recommended",
			"name":  "Recommended",
			"options": []any{
				map[string]any{"value": "model-1", "name": "Model 1"},
			},
		},
		map[string]any{
			"group": "other",
			"name":  "Other",
			"options": []any{
				map[string]any{"value": "model-2", "name": "Model 2"},
			},
		},
	}
	thoughtOptions := make([]any, 0, len(thoughtValues))
	for _, value := range thoughtValues {
		thoughtOptions = append(thoughtOptions, map[string]any{"value": value, "name": strings.ToUpper(value.(string))})
	}
	return []any{
		map[string]any{
			"id": "mode", "name": "Mode", "category": "mode", "type": "select", "currentValue": "ask",
			"options": []any{
				map[string]any{"value": "ask", "name": "Ask"},
				map[string]any{"value": "code", "name": "Code"},
			},
		},
		map[string]any{
			"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": model,
			"options": grouped,
		},
		map[string]any{
			"id": "thought_level", "name": "Thought level", "category": "thought_level", "type": "select", "currentValue": thought,
			"options": thoughtOptions,
		},
		// Options the client cannot read are left out without failing.
		map[string]any{"id": "future", "name": "Future", "type": "slider", "currentValue": "50"},
		map[string]any{"id": "brave", "name": "Brave", "type": "boolean", "currentValue": true},
		map[string]any{"id": "broken", "name": "Broken", "type": "select", "currentValue": "x"},
	}
}

func acpConfigAgent(peer *acpPeer, failSet bool) {
	for {
		if !peer.readLine() {
			os.Exit(0)
		}
		switch peer.method {
		case "initialize":
			peer.initializeReply()
		case "session/new":
			peer.result(map[string]any{
				"sessionId":     "sess-cfg",
				"configOptions": acpConfigOptions("model-1", "medium", []any{"low", "medium", "high"}),
			}, nil)
		case "session/load":
			peer.result(map[string]any{
				"configOptions": acpConfigOptions("model-2", "high", []any{"low", "high"}),
			}, nil)
		case "session/set_config_option":
			if failSet {
				peer.error(-32602, "Invalid params")
				continue
			}
			configID, _ := peer.params["configId"].(string)
			value, _ := peer.params["value"].(string)
			if configID == "model" && value == "model-2" {
				peer.result(map[string]any{
					"configOptions": acpConfigOptions("model-2", "high", []any{"low", "high"}),
				}, nil)
			} else {
				peer.result(map[string]any{
					"configOptions": acpConfigOptions("model-1", "medium", []any{"low", "medium", "high"}),
				}, nil)
			}
		case "session/prompt":
			peer.notify("session/update", map[string]any{
				"sessionId": "sess-cfg",
				"update": map[string]any{
					"sessionUpdate": "config_option_update",
					"configOptions": acpConfigOptions("model-2", "low", []any{"low", "high"}),
				},
			})
			peer.result(map[string]any{"stopReason": "end_turn"}, nil)
		}
	}
}

func TestACPClientConfigOptionsFromNewSession(t *testing.T) {
	out := runACP(t, "config", `let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let sid = acp.new-session(client, "/tmp") try
print("session " + sid)
for option in acp.config-options(client, sid)
    print("option " + option.id + " " + option.name + " " + option.category + " " + option.current-value)
    for value in option.values
        print("value " + value.value + " " + value.name)
`)
	want := "session sess-cfg\n" +
		"option mode Mode mode ask\n" +
		"value ask Ask\n" +
		"value code Code\n" +
		"option model Model model model-1\n" +
		"value model-1 Model 1\n" +
		"value model-2 Model 2\n" +
		"option thought_level Thought level thought_level medium\n" +
		"value low LOW\n" +
		"value medium MEDIUM\n" +
		"value high HIGH\n"
	if out != want {
		t.Fatalf("output =\n%s\nwant:\n%s", out, want)
	}
}

func TestACPClientConfigOptionsEmptyWhenNoneOffered(t *testing.T) {
	out := runACP(t, "echo-agent", `let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let sid = acp.new-session(client, "/tmp") try
print(int.to-string(list.length(acp.config-options(client, sid))))
`)
	if out != "0\n" {
		t.Fatalf("output = %q, want 0 options", out)
	}
}

func TestACPClientConfigOptionsFromLoadSession(t *testing.T) {
	out := runACP(t, "config", `let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let skip = _skip-update _
let reject = _reject-reverse _
acp.load-session(client, "sess-cfg", "/tmp", [], skip, reject) try
for option in acp.config-options(client, "sess-cfg")
    print("option " + option.id + " " + option.current-value + " values=" + int.to-string(list.length(option.values)))
`)
	want := "option mode ask values=2\noption model model-2 values=2\noption thought_level high values=2\n"
	if out != want {
		t.Fatalf("output =\n%s\nwant:\n%s", out, want)
	}
}

func TestACPClientSetConfigOptionKeepsFullList(t *testing.T) {
	dir := t.TempDir()
	recv := filepath.Join(dir, "recv.log")
	t.Setenv("ZHEX_ACP_RECV", recv)
	out := runACP(t, "config", `let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let sid = acp.new-session(client, "/tmp") try
acp.set-config-option(client, sid, "model", "model-2") try
for option in acp.config-options(client, sid)
    print(option.id + "=" + option.current-value + ":" + int.to-string(list.length(option.values)))
`)
	want := "mode=ask:2\nmodel=model-2:2\nthought_level=high:2\n"
	if out != want {
		t.Fatalf("output =\n%s\nwant:\n%s", out, want)
	}
	data, err := os.ReadFile(recv)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 3 {
		t.Fatalf("wire lines = %d:\n%s", len(lines), string(data))
	}
	var msg map[string]any
	if err := json.Unmarshal([]byte(lines[2]), &msg); err != nil {
		t.Fatal(err)
	}
	if msg["method"] != "session/set_config_option" || msg["id"] != float64(2) {
		t.Fatalf("set-config wire line = %v", msg)
	}
	params := msg["params"].(map[string]any)
	if params["sessionId"] != "sess-cfg" || params["configId"] != "model" || params["value"] != "model-2" {
		t.Fatalf("set-config params = %v", params)
	}
	if _, has := params["type"]; has {
		t.Fatalf("select set-config must not send a boolean type: %v", params)
	}
}

func TestACPClientSetConfigOptionRejectsUnofferedBeforeSending(t *testing.T) {
	dir := t.TempDir()
	recv := filepath.Join(dir, "recv.log")
	t.Setenv("ZHEX_ACP_RECV", recv)
	out := runACP(t, "config", `let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let sid = acp.new-session(client, "/tmp") try
let unknown = acp.set-config-option(client, sid, "nope", "x") catch problem
    print("unknown " + error.code(problem))
let bad-value = acp.set-config-option(client, sid, "model", "model-9") catch problem
    print("value " + error.code(problem))
let hidden = acp.set-config-option(client, sid, "future", "50") catch problem
    print("hidden " + error.code(problem))
print(int.to-string(list.length(acp.config-options(client, sid))))
`)
	want := "unknown acp-invalid-option\nvalue acp-invalid-option\nhidden acp-invalid-option\n3\n"
	if out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	data, err := os.ReadFile(recv)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "session/set_config_option") {
		t.Fatalf("unoffered option/value must fail before sending:\n%s", string(data))
	}
}

func TestACPClientSetConfigOptionAgentErrorIsACPError(t *testing.T) {
	err := mustACPError(t, "config-error", `let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let sid = acp.new-session(client, "/tmp") try
acp.set-config-option(client, sid, "model", "model-2") try
`)
	d, ok := err.(*diagnostic)
	if !ok || string(d.code) != "acp-error" {
		t.Fatalf("diagnostic = %v", err)
	}
	if d.details["rpc-code"] != "-32602" {
		t.Fatalf("details = %v", d.details)
	}
}

func TestACPClientRequiresInitializeForSetConfigOption(t *testing.T) {
	dir := t.TempDir()
	recv := filepath.Join(dir, "recv.log")
	t.Setenv("ZHEX_ACP_RECV", recv)
	err := mustACPError(t, "config", `let client = acp.spawn(acp-argv, ".", "inherit") try
acp.set-config-option(client, "sess-cfg", "model", "model-2") try
`)
	acpCode(t, err, "acp-uninitialized")
	if _, statErr := os.Stat(recv); !os.IsNotExist(statErr) {
		t.Fatal("no bytes may reach the child before initialize")
	}
}

func TestACPClientConfigOptionUpdateDuringTurn(t *testing.T) {
	out := runACP(t, "config", `word _on-update(update: acp.SessionUpdate)
    print("update " + acp.update-kind(update))

let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let sid = acp.new-session(client, "/tmp") try
let onupd = _on-update _
let cancel = _always-cancel _
let reject = _reject-reverse _
let result = acp.prompt(client, sid, acp.text-prompt("hello"), onupd, cancel, reject) try
print("stop " + result.stop-reason)
for option in acp.config-options(client, sid)
    print(option.id + "=" + option.current-value + ":" + int.to-string(list.length(option.values)))
`)
	want := "update config_option_update\nstop end_turn\nmode=ask:2\nmodel=model-2:2\nthought_level=low:2\n"
	if out != want {
		t.Fatalf("output =\n%s\nwant:\n%s", out, want)
	}
}

func TestACPConfigHelperShapes(t *testing.T) {
	source := `use std/acp
let values = [acp.config-value("m1", "Model 1"), acp.config-value("m2", "Model 2")]
print(json.encode(acp.config-value("m1", "Model 1")) try)
print(json.encode(acp.config-option("model", "Model", "model", "m1", values)) try)
print(json.encode(acp.config-option-group("recommended", "Recommended", values)) try)
print(json.encode(acp.config-options-result(values)) try)
print(json.encode(acp.config-option-update(values)) try)
print(json.encode(acp.new-session-result-with-options("s1", values)) try)
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatalf("run failed: %v\n%s", err, out.String())
	}
	want := "{\"value\":\"m1\",\"name\":\"Model 1\"}\n" +
		"{\"id\":\"model\",\"name\":\"Model\",\"category\":\"model\",\"type\":\"select\",\"currentValue\":\"m1\",\"options\":[{\"value\":\"m1\",\"name\":\"Model 1\"},{\"value\":\"m2\",\"name\":\"Model 2\"}]}\n" +
		"{\"group\":\"recommended\",\"name\":\"Recommended\",\"options\":[{\"value\":\"m1\",\"name\":\"Model 1\"},{\"value\":\"m2\",\"name\":\"Model 2\"}]}\n" +
		"{\"configOptions\":[{\"value\":\"m1\",\"name\":\"Model 1\"},{\"value\":\"m2\",\"name\":\"Model 2\"}]}\n" +
		"{\"sessionUpdate\":\"config_option_update\",\"configOptions\":[{\"value\":\"m1\",\"name\":\"Model 1\"},{\"value\":\"m2\",\"name\":\"Model 2\"}]}\n" +
		"{\"sessionId\":\"s1\",\"configOptions\":[{\"value\":\"m1\",\"name\":\"Model 1\"},{\"value\":\"m2\",\"name\":\"Model 2\"}]}\n"
	if out.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out.String(), want)
	}
}

const acpConfigServerFixture = `use std/acp

word _field(params: Json, key: String) -> String
    match params
        case Json.Object(fields)
            match fields[key]
                case Option.Some(value)
                    match value
                        case Json.Text(body)
                            body
                        case _
                            ""
                case Option.None
                    ""
        case _
            ""

word _options(model: String) -> List<Json>
    let model-values = [acp.config-value("m1", "Model 1"), acp.config-value("m2", "Model 2")]
    let thought-values = [acp.config-value("low", "Low"), acp.config-value("high", "High")]
    [acp.config-option("model", "Model", "model", model, model-values), acp.config-option("thought_level", "Thought level", "thought_level", "high", thought-values)]

word _on-new(conn: acp.Conn, params: Json) -> acp.Reply
    acp.Reply.Ok(acp.new-session-result-with-options("sess-1", _options("m1")))

word _on-load(turn: acp.Turn, params: Json) -> acp.Reply
    acp.Reply.Ok(Json.Object({}))

word _on-prompt(turn: acp.Turn, params: Json) -> acp.Reply
    acp.Reply.Ok(acp.prompt-result("end_turn"))

word _on-set(turn: acp.Turn, params: Json) -> acp.Reply
    let config-id = _field(params, "configId")
    let value = _field(params, "value")
    print("set " + config-id + "=" + value)
    acp.Reply.Ok(acp.config-options-result(_options(value)))

var caps-fields: Map<String, Json> = {}
let on-new = _on-new(_, _)
let on-load = _on-load(_, _)
let on-prompt = _on-prompt(_, _)
let on-set = _on-set(_, _)
let agent = acp.Agent("zhex-config-agent", "0.1.0", Json.Object(caps-fields), on-new, on-prompt, on-load, [], Option.Some(on-set))
acp.serve(agent) try
print("serve-done")
`

func TestACPServerSetConfigOption(t *testing.T) {
	script := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{}}}
{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":"/tmp","mcpServers":[]}}
{"jsonrpc":"2.0","id":2,"method":"session/set_config_option","params":{"sessionId":"sess-1","configId":"model","value":"m2"}}
`
	out := runACPServer(t, script, acpConfigServerFixture)
	jsonLines, printLines := acpSplitLines(t, out)
	if len(jsonLines) != 3 {
		t.Fatalf("json lines = %d:\n%s", len(jsonLines), out)
	}
	var newSession, setReply map[string]any
	_ = json.Unmarshal([]byte(jsonLines[1]), &newSession)
	_ = json.Unmarshal([]byte(jsonLines[2]), &setReply)
	newResult := newSession["result"].(map[string]any)
	if newResult["sessionId"] != "sess-1" || len(newResult["configOptions"].([]any)) != 2 {
		t.Fatalf("session/new result = %v", newResult)
	}
	setResult := setReply["result"].(map[string]any)
	options := setResult["configOptions"].([]any)
	if len(options) != 2 {
		t.Fatalf("set result = %v", setResult)
	}
	if options[0].(map[string]any)["currentValue"] != "m2" {
		t.Fatalf("updated model option = %v", options[0])
	}
	if !slices.Equal(printLines, []string{"set model=m2", "serve-done"}) {
		t.Fatalf("handler output = %q", printLines)
	}
}

func TestACPServerSetConfigOptionInvalidParamsAndUnhandled(t *testing.T) {
	// Invalid params are refused -32602 before the handler runs.
	script := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{}}}
{"jsonrpc":"2.0","id":1,"method":"session/set_config_option","params":{"sessionId":"sess-1","configId":"model"}}
{"jsonrpc":"2.0","id":2,"method":"session/set_config_option","params":{"sessionId":"sess-1","value":"m2"}}
{"jsonrpc":"2.0","id":3,"method":"session/set_config_option","params":{"sessionId":"sess-1","configId":"model","value":5}}
`
	out := runACPServer(t, script, acpConfigServerFixture)
	jsonLines, printLines := acpSplitLines(t, out)
	if len(jsonLines) != 4 {
		t.Fatalf("json lines = %d:\n%s", len(jsonLines), out)
	}
	for i := 1; i <= 3; i++ {
		var reply map[string]any
		_ = json.Unmarshal([]byte(jsonLines[i]), &reply)
		verr, hasErr := reply["error"].(map[string]any)
		if !hasErr || verr["code"] != float64(-32602) {
			t.Fatalf("line %d = %v, want -32602", i, reply)
		}
	}
	if !slices.Equal(printLines, []string{"serve-done"}) {
		t.Fatalf("handler must not run: %q", printLines)
	}

	// An agent without a handler answers -32601.
	script = `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{}}}
{"jsonrpc":"2.0","id":1,"method":"session/set_config_option","params":{"sessionId":"sess-1","configId":"model","value":"m2"}}
`
	out = runACPServer(t, script, acpAgentFixture("zhex-agent", "0.1.0", `let keep = 0`))
	jsonLines, _ = acpSplitLines(t, out)
	if len(jsonLines) != 2 {
		t.Fatalf("json lines = %d:\n%s", len(jsonLines), out)
	}
	var reply map[string]any
	_ = json.Unmarshal([]byte(jsonLines[1]), &reply)
	if verr, hasErr := reply["error"].(map[string]any); !hasErr || verr["code"] != float64(-32601) {
		t.Fatalf("unhandled set-config reply = %v", reply)
	}
}
