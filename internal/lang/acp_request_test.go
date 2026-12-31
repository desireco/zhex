package lang

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #473 acp.request: any method the module has no word for, against the
// "request-agent" mock: an answer, Json.Null, an agent error with its code,
// an unknown method, every owned-method refusal, a call before initialize,
// a call during a turn and one right after, notifications and requests that
// arrive before the answer, a time limit, and an agent that ends.

// acpRequestAgent is the "request-agent" helper mode: answers initialize and
// session/new, then behaves on quota/status and session/list by script name.
func acpRequestAgent(peer *acpPeer, script string) {
	for {
		if !peer.readLine() {
			os.Exit(0)
		}
		switch peer.method {
		case "initialize":
			peer.initializeReply()
		case "session/new":
			peer.result(map[string]any{"sessionId": "sess-r"}, nil)
		case "session/prompt":
			if script == "during-turn" {
				peer.notify("session/update", map[string]any{"sessionId": "sess-r", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "working"}}})
				peer.result(map[string]any{"stopReason": "end_turn"}, nil)
			} else if script == "during-turn-error" {
				peer.notify("session/update", map[string]any{"sessionId": "sess-r", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "working"}}})
				peer.error(-32000, "boom")
			}
		case "quota/status":
			switch script {
			case "answer", "during-turn", "during-turn-error":
				peer.result(map[string]any{"plan": "pro", "remaining": 7}, nil)
			case "error":
				peer.error(-32000, "Auth required")
			case "noise":
				id := peer.id
				peer.notify("session/update", map[string]any{"sessionId": "sess-r", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "early"}}})
				peer.request(9, "fs/read_text_file", map[string]any{"sessionId": "sess-r", "path": "/a"})
				peer.readLine()
				peer.replyTo(id, map[string]any{"plan": "pro", "remaining": 7})
			case "silent":
				for {
					if !peer.readLine() {
						os.Exit(0)
					}
				}
			case "exit":
				os.Exit(0)
			}
		case "session/list":
			if script == "answer" {
				peer.write(map[string]any{"jsonrpc": "2.0", "id": peer.id, "result": nil})
			}
		default:
			peer.error(-32601, "Method not found")
		}
	}
}

func runACPRequest(t *testing.T, script, body string) string {
	t.Helper()
	t.Setenv("ZHEX_ACP_SCRIPT", script)
	return runACP(t, "request-agent", body)
}

func mustACPRequestError(t *testing.T, script, body string) error {
	t.Helper()
	t.Setenv("ZHEX_ACP_SCRIPT", script)
	return mustACPError(t, "request-agent", body)
}

func TestACPRequestAnswerNullAndUnknownMethod(t *testing.T) {
	out := runACPRequest(t, "answer", `let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let quota = acp.request(client, "quota/status", Json.Object({})) try
print(json.encode(quota) try)
let listed = acp.request(client, "session/list", Json.Object({})) try
print(json.encode(listed) try)
let unknown = acp.request(client, "bogus/method", Json.Object({})) catch problem
    print(error.code(problem) + " " + error.detail(problem, "rpc-code"))
    Json.Null
print("done")
`)
	want := "{\"plan\":\"pro\",\"remaining\":7}\nnull\nacp-error -32601\ndone\n"
	if out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestACPRequestAgentErrorCarriesRpcCode(t *testing.T) {
	err := mustACPRequestError(t, "error", `let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
acp.request(client, "quota/status", Json.Object({})) try
`)
	acpCode(t, err, "acp-error")
	d, ok := err.(*diagnostic)
	if !ok || d.details["rpc-code"] != "-32000" {
		t.Fatalf("diagnostic = %v, details = %v", err, d)
	}
	if !strings.Contains(err.Error(), "-32000") || !strings.Contains(err.Error(), "Auth required") {
		t.Fatalf("message must name code and text: %q", err.Error())
	}
}

func TestACPRequestRefusesOwnedMethodsBeforeSending(t *testing.T) {
	dir := t.TempDir()
	recv := filepath.Join(dir, "recv.log")
	t.Setenv("ZHEX_ACP_RECV", recv)
	out := runACPRequest(t, "answer", `let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
for method in ["initialize", "session/new", "session/load", "session/prompt", "session/set_config_option", "session/cancel"]
    let refused = acp.request(client, method, Json.Object({})) catch problem
        print(error.code(problem) + ": " + error.message(problem))
        Json.Null
`)
	want := "acp-invalid-state: use acp.initialize for initialize; a raw request would miss the state the client keeps\n" +
		"acp-invalid-state: use acp.new-session for session/new; a raw request would miss the state the client keeps\n" +
		"acp-invalid-state: use acp.load-session for session/load; a raw request would miss the state the client keeps\n" +
		"acp-invalid-state: use acp.prompt for session/prompt; a raw request would miss the state the client keeps\n" +
		"acp-invalid-state: use acp.set-config-option for session/set_config_option; a raw request would miss the state the client keeps\n" +
		"acp-invalid-state: use acp.cancel for session/cancel; a raw request would miss the state the client keeps\n"
	if out != want {
		t.Fatalf("output =\n%s\nwant:\n%s", out, want)
	}
	data, err := os.ReadFile(recv)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], `"initialize"`) {
		t.Fatalf("a refused method must not be written:\n%s", string(data))
	}
}

func TestACPRequestRequiresInitialize(t *testing.T) {
	dir := t.TempDir()
	recv := filepath.Join(dir, "recv.log")
	t.Setenv("ZHEX_ACP_RECV", recv)
	err := mustACPRequestError(t, "answer", `let client = acp.spawn(acp-argv, ".", "inherit") try
acp.request(client, "quota/status", Json.Object({})) try
`)
	acpCode(t, err, "acp-uninitialized")
	if _, statErr := os.Stat(recv); !os.IsNotExist(statErr) {
		t.Fatal("no bytes may reach the child before initialize")
	}
}

func TestACPRequestRejectsNonObjectParamsBeforeSending(t *testing.T) {
	dir := t.TempDir()
	recv := filepath.Join(dir, "recv.log")
	t.Setenv("ZHEX_ACP_RECV", recv)
	out := runACPRequest(t, "answer", `let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let bad = acp.request(client, "quota/status", Json.Number("1")) catch problem
    print(error.code(problem))
    Json.Null
print("done")
`)
	if want := "acp-protocol-error\ndone\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	data, err := os.ReadFile(recv)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "quota/status") {
		t.Fatalf("a non-object params must fail before sending:\n%s", string(data))
	}
}

func TestACPRequestRefusedDuringTurnAndWorksAfter(t *testing.T) {
	dir := t.TempDir()
	recv := filepath.Join(dir, "recv.log")
	t.Setenv("ZHEX_ACP_RECV", recv)
	out := runACPRequest(t, "during-turn", `word _on-update(client: acp.Client, update: acp.SessionUpdate) -> Unit
    let refused = acp.request(client, "quota/status", Json.Object({})) catch problem
        print("during " + error.code(problem))
        return
    print("answered mid-turn")

let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let sid = acp.new-session(client, "/tmp") try
let onupd = _on-update(client, _)
let cancel = _always-cancel _
let reject = _reject-reverse _
let result = acp.prompt(client, sid, acp.text-prompt("hi"), onupd, cancel, reject) try
print("stop " + result.stop-reason)
let after = acp.request(client, "quota/status", Json.Object({})) try
print("after " + json.encode(after) try)
`)
	want := "during acp-invalid-state\nstop end_turn\nafter {\"plan\":\"pro\",\"remaining\":7}\n"
	if out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	data, err := os.ReadFile(recv)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 4 {
		t.Fatalf("wire lines = %d:\n%s", len(lines), string(data))
	}
	if !strings.Contains(lines[2], `"session/prompt"`) || !strings.Contains(lines[3], `"quota/status"`) {
		t.Fatalf("the refused call wrote nothing; the after-turn call followed the prompt:\n%s", string(data))
	}
}

func TestACPRequestWorksAfterFailedTurn(t *testing.T) {
	out := runACPRequest(t, "during-turn-error", `word _on-update(client: acp.Client, update: acp.SessionUpdate) -> Unit
    let refused = acp.request(client, "quota/status", Json.Object({})) catch problem
        print("during " + error.code(problem))
        return

let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let sid = acp.new-session(client, "/tmp") try
let onupd = _on-update(client, _)
let cancel = _always-cancel _
let reject = _reject-reverse _
let failed = acp.prompt(client, sid, acp.text-prompt("hi"), onupd, cancel, reject) catch problem
    print("turn " + error.code(problem))
    acp.PromptResult("failed", Json.Object({}), Option.None)
print("stop " + failed.stop-reason)
let after = acp.request(client, "quota/status", Json.Object({})) try
print("after " + json.encode(after) try)
`)
	want := "during acp-invalid-state\nturn acp-error\nstop failed\nafter {\"plan\":\"pro\",\"remaining\":7}\n"
	if out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestACPRequestIgnoresNotificationsAndAnswersRequestsBeforeTheAnswer(t *testing.T) {
	dir := t.TempDir()
	recv := filepath.Join(dir, "recv.log")
	t.Setenv("ZHEX_ACP_RECV", recv)
	out := runACPRequest(t, "noise", `let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let answer = acp.request(client, "quota/status", Json.Object({})) try
print(json.encode(answer) try)
`)
	if want := "{\"plan\":\"pro\",\"remaining\":7}\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	data, err := os.ReadFile(recv)
	if err != nil {
		t.Fatal(err)
	}
	var reply map[string]any
	found := false
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if !strings.Contains(line, "-32601") {
			continue
		}
		found = true
		if err := json.Unmarshal([]byte(line), &reply); err != nil {
			t.Fatal(err)
		}
	}
	if !found {
		t.Fatalf("the agent's request was not answered -32601:\n%s", string(data))
	}
	if reply["id"] != float64(9) {
		t.Fatalf("the agent's request was not answered:\n%s", string(data))
	}
	verr, hasErr := reply["error"].(map[string]any)
	if !hasErr || verr["code"] != float64(-32601) {
		t.Fatalf("reply to the agent's request = %v, want -32601", reply)
	}
}

func TestACPRequestTimesOutLikeTheOtherReads(t *testing.T) {
	err := mustACPRequestError(t, "silent", `let client = acp.spawn(acp-argv, ".", "discard", 500) try
defer acp.close(client, 200)
acp.initialize(client, acp.client-capabilities()) try
acp.request(client, "quota/status", Json.Object({})) try
`)
	acpCode(t, err, "process-io")
}

func TestACPRequestAgentEndsWhilePending(t *testing.T) {
	err := mustACPRequestError(t, "exit", `let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
acp.request(client, "quota/status", Json.Object({})) try
`)
	acpCode(t, err, "acp-agent-exit")
}

func TestACPReentrancyRefusedDuringTurnAndBoundedIDs(t *testing.T) {
	dir := t.TempDir()
	recv := filepath.Join(dir, "recv.log")
	t.Setenv("ZHEX_ACP_RECV", recv)
	out := runACPRequest(t, "during-turn", `word _ignore-update(update: acp.SessionUpdate) -> Unit
    pass

word _on-update(client: acp.Client, sid: String, update: acp.SessionUpdate) -> Unit
    let r1 = acp.new-session(client, "/tmp") catch problem
        print("new " + error.code(problem))
        ""
    let r2 = acp.set-config-option(client, sid, "model", "m1") catch problem
        print("cfg " + error.code(problem))
    let r3 = acp.load-session(client, sid, "/tmp", [], _ignore-update, _reject-reverse) catch problem
        print("load " + error.code(problem))
    let r4 = acp.prompt(client, sid, acp.text-prompt("nested"), _ignore-update, _always-cancel, _reject-reverse) catch problem
        print("prompt " + error.code(problem))
        acp.PromptResult("", Json.Object({}), Option.None)

let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let sid = acp.new-session(client, "/tmp") try
let onupd = _on-update(client, sid, _)
let result = acp.prompt(client, sid, acp.text-prompt("hi"), onupd, _always-cancel, _reject-reverse) try
print("stop " + result.stop-reason)
let q1 = acp.request(client, "quota/status", Json.Object({})) try
let q2 = acp.request(client, "quota/status", Json.Object({})) try
print("ids " + int.to-string(list.length(client.ids)))
`)
	want := "new acp-invalid-state\ncfg acp-invalid-state\nload acp-invalid-state\nprompt acp-invalid-state\nstop end_turn\nids 1\n"
	if out != want {
		t.Fatalf("output =\n%s\nwant:\n%s", out, want)
	}
	data, err := os.ReadFile(recv)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	// initialize, session/new, session/prompt, quota/status, quota/status — none of the 4 refused calls wrote anything.
	if len(lines) != 5 {
		t.Fatalf("wire lines = %d, want 5:\n%s", len(lines), string(data))
	}
}
