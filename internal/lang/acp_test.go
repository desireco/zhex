package lang

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"zhex/internal/zhexrt"
)

// #355 interpreter spec tests for std/acp: the pure helpers, the client
// lifecycle against a mock ACP agent subprocess, and the server dispatch
// against scripted stdin. The mock agent is a re-exec of the test binary in
// TestACPHelperProcess, so every wire exchange is exact.

func acpArgvExpr() string {
	return "[" + strconv.Quote(os.Args[0]) + ", \"-test.run=^TestACPHelperProcess$\"]"
}

// acpPreamble is the Zhex preamble the client tests share: the module use,
// the callback fallback words, and the spawn argv placeholder.
const acpPreamble = `use std/acp

word _skip-update(update: acp.SessionUpdate) -> Unit
    pass

word _reject-reverse(request: acp.ReverseRequest) -> acp.Reply
    acp.reject-reverse(request)

word _always-cancel(request: acp.PermissionRequest) -> acp.PermissionOutcome
    acp.PermissionOutcome.Cancelled

let acp-argv = ACPARGV
`

func acpSource(t *testing.T, mode, body string) string {
	t.Helper()
	t.Setenv("ZHEX_ACP_HELPER", "1")
	t.Setenv("ZHEX_ACP_MODE", mode)
	return strings.ReplaceAll(acpPreamble, "ACPARGV", acpArgvExpr()) + body
}

// runACP runs a client program body against a mock agent mode and returns
// its stdout.
func runACP(t *testing.T, mode string, body string) string {
	t.Helper()
	var out bytes.Buffer
	if err := Run("test.zhex", acpSource(t, mode, body), strings.NewReader(""), &out); err != nil {
		t.Fatalf("run failed: %v\noutput so far:\n%s", err, out.String())
	}
	return out.String()
}

// mustACPError runs a client program that must fail with the unhandled
// diagnostic and returns it.
func mustACPError(t *testing.T, mode string, body string) error {
	t.Helper()
	var out bytes.Buffer
	if err := Run("test.zhex", acpSource(t, mode, body), strings.NewReader(""), &out); err == nil {
		t.Fatalf("expected an error, output:\n%s", out.String())
		return nil
	} else {
		return err
	}
}

func TestACPHelperProcess(t *testing.T) {
	if os.Getenv("ZHEX_ACP_HELPER") != "1" {
		return
	}
	mode := os.Getenv("ZHEX_ACP_MODE")
	recv := os.Getenv("ZHEX_ACP_RECV")
	peer := &acpPeer{in: bufio.NewReader(os.Stdin), recv: recv}
	switch mode {
	case "echo-agent":
		for {
			if !peer.readLine() {
				os.Exit(0)
			}
			if peer.method == "initialize" {
				peer.initializeReply()
			} else if peer.method == "session/new" {
				peer.result(map[string]any{"sessionId": "sess-1"}, nil)
			} else if peer.method == "session/prompt" {
				peer.result(map[string]any{"stopReason": "end_turn"}, nil)
			}
		}
	case "updates":
		for {
			if !peer.readLine() {
				os.Exit(0)
			}
			if peer.method == "initialize" {
				peer.initializeReply()
			} else if peer.method == "session/new" {
				peer.result(map[string]any{"sessionId": "sess-7"}, nil)
			} else if peer.method == "session/load" {
				peer.result(map[string]any{}, nil)
			} else if peer.method == "session/prompt" {
				peer.notify("session/update", map[string]any{"sessionId": "sess-7", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "first"}}})
				peer.notify("session/update", map[string]any{"sessionId": "sess-7", "update": map[string]any{"sessionUpdate": "agent_thought_chunk", "content": map[string]any{"type": "text", "text": "second"}}})
				peer.notify("session/update", map[string]any{"sessionId": "sess-7", "update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": "tc-3", "title": "third"}})
				peer.result(map[string]any{"stopReason": "end_turn", "usage": map[string]any{"outputTokens": 42}}, nil)
			}
		}
	case "permission":
		for {
			if !peer.readLine() {
				os.Exit(0)
			}
			if peer.method == "initialize" {
				peer.initializeReply()
			} else if peer.method == "session/new" {
				peer.result(map[string]any{"sessionId": "sess-9"}, nil)
			} else if peer.method == "session/prompt" {
				promptID := peer.id
				peer.request(1, "session/request_permission", map[string]any{
					"sessionId": "sess-9",
					"toolCall":  map[string]any{"toolCallId": "tc-1", "title": "Write file"},
					"options": []any{
						map[string]any{"optionId": "allow-once", "name": "Allow once", "kind": "allow_once"},
						map[string]any{"optionId": "reject-once", "name": "Reject once", "kind": "reject_once"},
					},
				})
				peer.readLine()
				peer.replyTo(promptID, map[string]any{"stopReason": "end_turn"})
			}
		}
	case "fs":
		for {
			if !peer.readLine() {
				os.Exit(0)
			}
			if peer.method == "initialize" {
				peer.initializeReply()
			} else if peer.method == "session/new" {
				peer.result(map[string]any{"sessionId": "sess-fs"}, nil)
			} else if peer.method == "session/prompt" {
				promptID := peer.id
				peer.request(1, "fs/read_text_file", map[string]any{"sessionId": "sess-fs", "path": "/tmp/notes.md", "line": 2, "limit": 5})
				peer.readLine()
				peer.request(2, "fs/write_text_file", map[string]any{"sessionId": "sess-fs", "path": "/tmp/out.md", "content": "body"})
				peer.readLine()
				peer.request(3, "fs/read_text_file", map[string]any{"sessionId": "sess-fs", "path": "/tmp/fail.md"})
				peer.readLine()
				peer.replyTo(promptID, map[string]any{"stopReason": "end_turn"})
			}
		}
	case "terminal":
		for {
			if !peer.readLine() {
				os.Exit(0)
			}
			if peer.method == "initialize" {
				peer.initializeReply()
			} else if peer.method == "session/new" {
				peer.result(map[string]any{"sessionId": "sess-t"}, nil)
			} else if peer.method == "session/prompt" {
				promptID := peer.id
				peer.request(1, "terminal/create", map[string]any{"sessionId": "sess-t", "command": "sh"})
				peer.readLine()
				peer.replyTo(promptID, map[string]any{"stopReason": "end_turn"})
			}
		}
	case "collision":
		for {
			if !peer.readLine() {
				os.Exit(0)
			}
			if peer.method == "initialize" {
				peer.initializeReply()
			} else if peer.method == "session/prompt" {
				// The agent's reverse request reuses id 1 in its own id
				// space while the client's session/prompt with id 1 is in
				// flight; routing is by message kind.
				peer.request(1, "session/request_permission", map[string]any{
					"sessionId": "sess-c",
					"toolCall":  map[string]any{"toolCallId": "tc-2"},
					"options":   []any{map[string]any{"optionId": "reject-once", "name": "Reject", "kind": "reject_once"}},
				})
				peer.readLine()
				peer.result(map[string]any{"stopReason": "end_turn"}, nil)
			}
		}
	case "error":
		for {
			if !peer.readLine() {
				os.Exit(0)
			}
			if peer.method == "initialize" {
				peer.initializeReply()
			} else if peer.method == "session/prompt" {
				peer.error(-32002, "Resource not found")
			}
		}
	case "crash":
		for {
			if !peer.readLine() {
				os.Exit(0)
			}
			if peer.method == "initialize" {
				peer.initializeReply()
			} else if peer.method == "session/prompt" {
				os.Exit(0)
			}
		}
	case "garbage":
		for {
			if !peer.readLine() {
				os.Exit(0)
			}
			if peer.method == "initialize" {
				peer.initializeReply()
			} else if peer.method == "session/prompt" {
				_, _ = os.Stdout.WriteString("this is not json at all\n")
				_, _ = os.Stdout.WriteString("{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":\"plain\"}\n")
			}
		}
	case "stderr-large":
		_, _ = os.Stderr.WriteString(strings.Repeat("e", 200<<10))
		for {
			if !peer.readLine() {
				os.Exit(0)
			}
			if peer.method == "initialize" {
				peer.initializeReply()
			} else if peer.method == "session/new" {
				peer.result(map[string]any{"sessionId": "sess-e"}, nil)
			} else if peer.method == "session/prompt" {
				peer.result(map[string]any{"stopReason": "end_turn"}, nil)
			}
		}
	case "cancel":
		marker := os.Getenv("ZHEX_ACP_MARKER")
		for {
			if !peer.readLine() {
				os.Exit(0)
			}
			if peer.method == "initialize" {
				peer.initializeReply()
			} else if peer.method == "session/new" {
				peer.result(map[string]any{"sessionId": "sess-x"}, nil)
			} else if peer.method == "session/prompt" {
				promptID := peer.id
				peer.notify("session/update", map[string]any{"sessionId": "sess-x", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "working"}}})
				if marker != "" {
					_ = os.WriteFile(marker, []byte("prompted log="+os.Getenv("ZHEX_ACP_LOG")), 0o600)
				}
				// Wait for the client's session/cancel notification.
				for {
					if !peer.readLine() {
						os.Exit(0)
					}
					if peer.method == "session/cancel" {
						peer.replyTo(promptID, map[string]any{"stopReason": "cancelled"})
						// Stay alive until stdin closes to prove the child
						// was not killed by the cancellation.
						for {
							if !peer.readLine() {
								_ = os.WriteFile(marker+".done", []byte("eof"), 0o600)
								os.Exit(0)
							}
						}
					}
				}
			}
		}
	case "shutdown":
		for {
			if !peer.readLine() {
				if m := os.Getenv("ZHEX_ACP_MARKER"); m != "" {
					_ = os.WriteFile(m, []byte("eof"), 0o600)
				}
				os.Exit(0)
			}
		}
	case "version2":
		for {
			if !peer.readLine() {
				os.Exit(0)
			}
			if peer.method == "initialize" {
				peer.result(map[string]any{
					"protocolVersion":   2,
					"agentCapabilities": map[string]any{},
				}, nil)
			}
		}
	case "badsession":
		for {
			if !peer.readLine() {
				os.Exit(0)
			}
			if peer.method == "initialize" {
				peer.initializeReply()
			} else if peer.method == "session/new" {
				peer.result(map[string]any{"nope": true}, nil)
			}
		}
	case "twice":
		count := 0
		for {
			if !peer.readLine() {
				os.Exit(0)
			}
			if peer.method == "initialize" {
				count++
				if count > 1 {
					_ = os.WriteFile(os.Getenv("ZHEX_ACP_MARKER"), []byte("second"), 0o600)
				}
				peer.initializeReply()
			}
		}
	case "request-agent":
		acpRequestAgent(peer, os.Getenv("ZHEX_ACP_SCRIPT"))
	case "config":
		acpConfigAgent(peer, false)
	case "config-error":
		acpConfigAgent(peer, true)
	case "script":
		acpScriptedAgent(peer, os.Getenv("ZHEX_ACP_SCRIPT"))
	case "server":
		// Run the Zhex ACP server fixture on this process's own stdio.
		source, err := os.ReadFile(filepath.Join("testdata", "acp-server.zhex"))
		if err != nil {
			os.Exit(5)
		}
		if m := os.Getenv("ZHEX_ACP_SERVEDONE"); m != "" {
			_ = os.WriteFile(m+".started", []byte(strconv.Itoa(os.Getpid())), 0o600)
		}
		_ = Run("acp-server.zhex", string(source), os.Stdin, os.Stdout)
		if m := os.Getenv("ZHEX_ACP_SERVEDONE"); m != "" {
			_ = os.WriteFile(m, []byte("done"), 0o600)
		}
		os.Exit(0)
	}
	os.Exit(2)
}

// acpPeer is the mock agent's half of the wire: it reads LF-framed JSON-RPC
// lines from the client and writes strict single-line envelopes back,
// recording what it received when ZHEX_ACP_RECV names a log file.
type acpPeer struct {
	in     *bufio.Reader
	recv   string
	method string
	params map[string]any
	id     any
}

func (p *acpPeer) readLine() bool {
	line, err := p.in.ReadString('\n')
	if err != nil && line == "" {
		return false
	}
	line = strings.TrimRight(line, "\n")
	var msg struct {
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
		ID     json.RawMessage `json:"id"`
	}
	if jerr := json.Unmarshal([]byte(line), &msg); jerr != nil {
		if dbg := os.Getenv("ZHEX_ACP_LOG"); dbg != "" {
			f, ferr := os.OpenFile(dbg, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
			if ferr == nil {
				_, _ = f.WriteString("peer-bad: " + strconv.Quote(line) + " err=" + jerr.Error() + "\n")
				_ = f.Close()
			}
		}
		return false
	}
	p.method = msg.Method
	p.params = nil
	if len(msg.Params) > 0 {
		_ = json.Unmarshal(msg.Params, &p.params)
	}
	p.id = nil
	if len(msg.ID) > 0 {
		_ = json.Unmarshal(msg.ID, &p.id)
	}
	if p.recv != "" {
		f, ferr := os.OpenFile(p.recv, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if ferr == nil {
			_, _ = f.WriteString(line + "\n")
			_ = f.Close()
		}
	}
	if dbg := os.Getenv("ZHEX_ACP_LOG"); dbg != "" {
		f, ferr := os.OpenFile(dbg, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if ferr == nil {
			_, _ = f.WriteString("peer: " + line + "\n")
			_ = f.Close()
		}
	}
	return true
}

func (p *acpPeer) write(v any) {
	data, _ := json.Marshal(v)
	_, _ = os.Stdout.WriteString(string(data) + "\n")
	if dbg := os.Getenv("ZHEX_ACP_LOG"); dbg != "" {
		f, ferr := os.OpenFile(dbg, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if ferr == nil {
			_, _ = f.WriteString("mock: " + string(data) + "\n")
			_ = f.Close()
		}
	}
}

func (p *acpPeer) result(result map[string]any, _ any) {
	p.write(map[string]any{"jsonrpc": "2.0", "id": p.id, "result": result})
}

// replyTo answers the captured request id: after the mock reads a client
// response line, p.id is the response's id, not the outstanding request's.
func (p *acpPeer) replyTo(id any, result map[string]any) {
	p.write(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func (p *acpPeer) error(code int, message string) {
	p.write(map[string]any{"jsonrpc": "2.0", "id": p.id, "error": map[string]any{"code": code, "message": message}})
}

func (p *acpPeer) notify(method string, params map[string]any) {
	p.write(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

func (p *acpPeer) request(id int, method string, params map[string]any) {
	p.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
}

func (p *acpPeer) initializeReply() {
	p.result(map[string]any{
		"protocolVersion":    1,
		"agentCapabilities":  map[string]any{"loadSession": false},
		"agentInfo":          map[string]any{"name": "mock-agent", "version": "1.2.3"},
		"authMethods":        []any{map[string]any{"type": "no_auth"}},
		"clientCapabilities": p.paramObject("clientCapabilities"),
	}, nil)
}

func (p *acpPeer) paramObject(key string) map[string]any {
	if p.params == nil {
		return map[string]any{}
	}
	if v, ok := p.params[key].(map[string]any); ok {
		return v
	}
	return map[string]any{}
}

func acpWaitFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for file %s", path)
}

// ----------------------------------------------------------- module surface ---

func TestACPModuleDocsAndDoctests(t *testing.T) {
	ms, ok := StdModule("acp")
	if !ok {
		t.Fatal("StdModule(acp) missing")
	}
	p, err := parse(ms.Path, ms.Source)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.body) != 0 {
		t.Fatal("std/acp has top-level statements")
	}
	for _, name := range []string{
		"spawn", "initialize", "new-session", "load-session", "prompt", "cancel", "close",
		"config-options", "set-config-option", "request",
		"client-capabilities", "text-block", "text-prompt", "update-kind",
		"reject-reverse", "ignore-update",
		"serve", "emit-update", "request-permission", "request-read-file", "request-write-file",
		"turn-cancelled", "client-advertised",
		"config-value", "config-option", "config-option-group", "config-options-result",
		"config-option-update", "new-session-result", "new-session-result-with-options",
		"prompt-result", "permission-option",
	} {
		if !strings.Contains(ms.Source, "word "+name+"(") {
			t.Fatalf("public word %q missing from std/acp", name)
		}
	}
	for _, name := range []string{"auth-required", "resource-not-found", "request-cancelled"} {
		if !strings.Contains(ms.Source, "const "+name+" =") {
			t.Fatalf("public const %q missing from std/acp", name)
		}
	}
	for _, name := range []string{"Client", "AgentInfo", "SessionUpdate", "PermissionRequest", "PermissionOutcome", "PromptResult", "ConfigValue", "ConfigOption", "ReverseRequest", "Reply", "Conn", "Turn", "Agent"} {
		if !strings.Contains(ms.Source, "type "+name+" = record") && !strings.Contains(ms.Source, "type "+name+" = choice") {
			t.Fatalf("public type %q missing from std/acp", name)
		}
	}
	if failures := RunDoctests("main.zhex", "use std/acp\n", strings.NewReader(""), &strings.Builder{}, nil); len(failures) != 0 {
		t.Fatalf("std/acp doctests failed: %q", doctestTexts(failures))
	}
	doc, gaps, err := DocMarkdown("std/acp.zhex", ms.Source, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"acp.spawn", "acp.serve", "acp.config-options", "acp.set-config-option", "acp.prompt-result", "acp.emit-update"} {
		if !strings.Contains(doc, name) {
			t.Fatalf("doc output missing %q", name)
		}
	}
	if len(gaps) != 0 {
		var texts []string
		for _, g := range gaps {
			texts = append(texts, g.Name)
		}
		t.Fatalf("zhex doc reports gaps: %q", texts)
	}
}

func TestACPConstantsAndHelperShapes(t *testing.T) {
	source := `print(int.to-string(acp.auth-required))
print(int.to-string(acp.resource-not-found))
print(int.to-string(acp.request-cancelled))
print(json.encode(acp.client-capabilities(true)) try)
print(json.encode(acp.client-capabilities(true, true, true)) try)
print(json.encode(acp.client-capabilities()) try)
print(json.encode(acp.client-capabilities(false, true)) try)
print(json.encode(acp.text-block("hi")) try)
print(int.to-string(list.length(acp.text-prompt("hi"))))
print(json.encode(acp.new-session-result("s1")) try)
print(json.encode(acp.prompt-result("end_turn")) try)
print(json.encode(acp.prompt-result("end_turn", Option.Some(json.parse("{\"tokens\":5}") try))) try)
print(json.encode(acp.permission-option("allow-once", "Allow once", "allow_once")) try)
print(acp.update-kind(acp.SessionUpdate("s1", json.parse("{\"sessionUpdate\":\"agent_message_chunk\"}") try)))
print("[" + acp.update-kind(acp.SessionUpdate("s1", json.parse("{}") try)) + "]")
print(int.to-string(acp.AgentInfo(1, Json.Object({}), Json.Object({})).protocol-version))
print("[" + acp.AgentInfo(1, Json.Object({}), Json.Object({})).agent-name + "]")
print(_usage-shape())
print(_auth-shape())

word _skip(turn: acp.Turn, params: Json) -> acp.Reply
    acp.Reply.Failure(jsonrpc.method-not-found, "no")

word _skip-conn(conn: acp.Conn, params: Json) -> acp.Reply
    acp.Reply.Failure(jsonrpc.method-not-found, "no")

word _usage-shape() -> String
    match acp.PromptResult("x", Json.Object({})).usage
        case Option.None
            "prompt-usage-none"
        case Option.Some(_)
            "prompt-usage-some"

word _auth-shape() -> String
    let handler = _skip(_, _)
    let conn-handler = _skip-conn(_, _)
    if list.length(acp.Agent("n", "v", Json.Object({}), conn-handler, handler, handler).auth-methods) == 0
        "agent-auth-none"
    else
        "agent-auth-some"
`
	var out bytes.Buffer
	if err := Run("test.zhex", "use std/acp\nuse std/jsonrpc\n"+source, strings.NewReader(""), &out); err != nil {
		t.Fatalf("run failed: %v\n%s", err, out.String())
	}
	want := "-32000\n-32002\n-32800\n" +
		"{\"fs\":{\"readTextFile\":true}}\n" +
		"{\"fs\":{\"readTextFile\":true,\"writeTextFile\":true},\"terminal\":true}\n" +
		"{}\n" +
		"{\"fs\":{\"writeTextFile\":true}}\n" +
		"{\"type\":\"text\",\"text\":\"hi\"}\n" +
		"1\n" +
		"{\"sessionId\":\"s1\"}\n" +
		"{\"stopReason\":\"end_turn\"}\n" +
		"{\"stopReason\":\"end_turn\",\"usage\":{\"tokens\":5}}\n" +
		"{\"optionId\":\"allow-once\",\"name\":\"Allow once\",\"kind\":\"allow_once\"}\n" +
		"agent_message_chunk\n[]\n" +
		"1\n[]\n" +
		"prompt-usage-none\nagent-auth-none\n"
	if out.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out.String(), want)
	}
}

// ------------------------------------------------------------ client tests ---

func TestACPClientInitializeHandshake(t *testing.T) {
	dir := t.TempDir()
	recv := filepath.Join(dir, "recv.log")
	t.Setenv("ZHEX_ACP_RECV", recv)
	out := runACP(t, "echo-agent", `let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
let info = acp.initialize(client, acp.client-capabilities(true, true, false)) try
print(int.to-string(info.protocol-version))
print(info.agent-name)
print(info.agent-version)
print(int.to-string(list.length(info.auth-methods)))
match info.agent-capabilities
    case Json.Object(fields)
        print(int.to-string(list.length(map.keys(fields))))
    case _
        print("not-object")
`)
	want := "1\nmock-agent\n1.2.3\n1\n1\n"
	if out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	data, err := os.ReadFile(recv)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 1 {
		t.Fatalf("recv log lines = %d", len(lines))
	}
	var msg map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &msg); err != nil {
		t.Fatal(err)
	}
	if msg["method"] != "initialize" || msg["id"] != float64(0) {
		t.Fatalf("initialize wire line = %v", msg)
	}
	params := msg["params"].(map[string]any)
	if params["protocolVersion"] != float64(1) {
		t.Fatalf("protocolVersion = %v", params["protocolVersion"])
	}
	caps := params["clientCapabilities"].(map[string]any)
	fs := caps["fs"].(map[string]any)
	if fs["readTextFile"] != true || fs["writeTextFile"] != true {
		t.Fatalf("clientCapabilities = %v", caps)
	}
	if _, has := caps["terminal"]; has {
		t.Fatal("unadvertised terminal must not be sent")
	}
}

func TestACPClientInitializeRejectsUnsupportedVersion(t *testing.T) {
	err := mustACPError(t, "version2", `let client = acp.spawn(acp-argv, ".", "inherit") try
let info = acp.initialize(client, acp.client-capabilities()) try
`)
	d, ok := err.(*diagnostic)
	if !ok || string(d.code) != "acp-protocol-version" {
		t.Fatalf("diagnostic = %v", err)
	}
	if !strings.Contains(err.Error(), "protocolVersion 2") {
		t.Fatalf("message must name the version: %q", err.Error())
	}
}

func TestACPClientInitializeTwiceIsInvalidState(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "second")
	t.Setenv("ZHEX_ACP_MARKER", marker)
	err := mustACPError(t, "twice", `let client = acp.spawn(acp-argv, ".", "inherit") try
acp.initialize(client, acp.client-capabilities()) try
acp.initialize(client, acp.client-capabilities()) try
`)
	d, ok := err.(*diagnostic)
	if !ok || string(d.code) != "acp-invalid-state" {
		t.Fatalf("diagnostic = %v", err)
	}
	if _, statErr := os.Stat(marker); !os.IsNotExist(statErr) {
		t.Fatal("a second initialize request must not be written")
	}
}

func TestACPClientInitializeRejectsNonObjectCapabilities(t *testing.T) {
	err := mustACPError(t, "echo-agent", `let client = acp.spawn(acp-argv, ".", "inherit") try
acp.initialize(client, json.parse("[1]") try) try
`)
	d, ok := err.(*diagnostic)
	if !ok || string(d.code) != "acp-protocol-error" {
		t.Fatalf("diagnostic = %v", err)
	}
}

func TestACPClientRequiresInitialize(t *testing.T) {
	dir := t.TempDir()
	recv := filepath.Join(dir, "recv.log")
	t.Setenv("ZHEX_ACP_RECV", recv)
	skipBody := `let client = acp.spawn(acp-argv, ".", "inherit") try
let skip = _skip-update _
let reject = _reject-reverse _
let cancel = _always-cancel _
`
	for _, call := range []string{
		`acp.new-session(client, "/tmp") try`,
		`acp.load-session(client, "s", "/tmp", [], skip, reject) try`,
		`acp.prompt(client, "s", acp.text-prompt("hi"), skip, cancel, reject) try`,
	} {
		err := mustACPError(t, "echo-agent", skipBody+call+"\n")
		d, ok := err.(*diagnostic)
		if !ok || string(d.code) != "acp-uninitialized" {
			t.Fatalf("diagnostic = %v", err)
		}
	}
	if _, statErr := os.Stat(recv); !os.IsNotExist(statErr) {
		t.Fatal("no bytes may reach the child before initialize")
	}
}

func TestACPClientNewSession(t *testing.T) {
	out := runACP(t, "echo-agent", `let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
print(acp.new-session(client, "/tmp/work") try)
`)
	if out != "sess-1\n" {
		t.Fatalf("output = %q", out)
	}
	err := mustACPError(t, "badsession", `let client = acp.spawn(acp-argv, ".", "inherit") try
acp.initialize(client, acp.client-capabilities()) try
acp.new-session(client, "/tmp") try
`)
	d, ok := err.(*diagnostic)
	if !ok || string(d.code) != "acp-protocol-error" {
		t.Fatalf("missing sessionId diagnostic = %v", err)
	}
}

func TestACPClientLoadSession(t *testing.T) {
	out := runACP(t, "updates", `word _on-update(update: acp.SessionUpdate)
    print("replay " + acp.update-kind(update))

let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let onupd = _on-update _
let reject = _reject-reverse _
acp.load-session(client, "sess-7", "/tmp", [], onupd, reject) try
print("loaded")
`)
	if out != "loaded\n" {
		t.Fatalf("output = %q", out)
	}
}

func TestACPClientPromptStreamsUpdatesAndResult(t *testing.T) {
	dir := t.TempDir()
	recv := filepath.Join(dir, "recv.log")
	t.Setenv("ZHEX_ACP_RECV", recv)
	out := runACP(t, "updates", `word _on-update(update: acp.SessionUpdate)
    print("update " + acp.update-kind(update) + " " + _update-text(update))

word _update-text(update: acp.SessionUpdate) -> String
    match update.update
        case Json.Object(fields)
            match fields["content"]
                case Option.Some(value)
                    match value
                        case Json.Object(block)
                            match block["text"]
                                case Option.Some(inner)
                                    match inner
                                        case Json.Text(body)
                                            body
                                        case _
                                            ""
                                case Option.None
                                    ""
                        case _
                            ""
                case Option.None
                    ""
        case _
            ""

let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let sid = acp.new-session(client, "/tmp") try
let onupd = _on-update _
let cancel = _always-cancel _
let reject = _reject-reverse _
let result = acp.prompt(client, sid, acp.text-prompt("hello"), onupd, cancel, reject) try
print("stop " + result.stop-reason)
match result.usage
    case Option.Some(value)
        print("usage " + json.encode(value) try)
    case Option.None
        print("no usage")
`)
	want := "update agent_message_chunk first\nupdate agent_thought_chunk second\nupdate tool_call \n" +
		"stop end_turn\nusage {\"outputTokens\":42}\n"
	if out != want {
		t.Fatalf("output =\n%s\nwant:\n%s", out, want)
	}
	data, err := os.ReadFile(recv)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	var prompt map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &prompt); err != nil {
		t.Fatal(err)
	}
	if prompt["method"] != "session/prompt" || prompt["id"] != float64(2) {
		t.Fatalf("prompt wire line = %v (ids: initialize 0, session/new 1, prompt 2)", prompt)
	}
	params := prompt["params"].(map[string]any)
	if params["sessionId"] != "sess-7" {
		t.Fatalf("sessionId = %v", params["sessionId"])
	}
	content := params["prompt"].([]any)
	if len(content) != 1 || content[0].(map[string]any)["type"] != "text" {
		t.Fatalf("prompt content = %v", params["prompt"])
	}
}

func TestACPClientPromptPermissionSelected(t *testing.T) {
	dir := t.TempDir()
	recv := filepath.Join(dir, "recv.log")
	t.Setenv("ZHEX_ACP_RECV", recv)
	out := runACP(t, "permission", `word _on-permission(request: acp.PermissionRequest) -> acp.PermissionOutcome
    print("perm " + request.session-id + " options=" + int.to-string(list.length(request.options)))
    acp.PermissionOutcome.Selected("allow-once")

let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let sid = acp.new-session(client, "/tmp") try
let skip = _skip-update _
let permit = _on-permission _
let reject = _reject-reverse _
let result = acp.prompt(client, sid, acp.text-prompt("hi"), skip, permit, reject) try
print("stop " + result.stop-reason)
`)
	if want := "perm sess-9 options=2\nstop end_turn\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	data, err := os.ReadFile(recv)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	var reply map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &reply); err != nil {
		t.Fatal(err)
	}
	if reply["id"] != float64(1) {
		t.Fatalf("reply id = %v, want the agent's id 1", reply["id"])
	}
	result := reply["result"].(map[string]any)
	outcome := result["outcome"].(map[string]any)
	if outcome["outcome"] != "selected" || outcome["optionId"] != "allow-once" {
		t.Fatalf("permission reply = %v", reply)
	}
}

func TestACPClientPromptReverseFsHooksWhenAdvertised(t *testing.T) {
	dir := t.TempDir()
	recv := filepath.Join(dir, "recv.log")
	t.Setenv("ZHEX_ACP_RECV", recv)
	out := runACP(t, "fs", `word _on-reverse(request: acp.ReverseRequest) -> acp.Reply
    if request.method == "fs/read_text_file"
        if _param-path(request) == "/tmp/fail.md"
            acp.Reply.Failure(acp.resource-not-found, "Resource not found")
        else
            var fields: Map<String, Json> = {}
            fields = map.put(fields, "content", Json.Text("abc"))
            acp.Reply.Ok(Json.Object(fields))
    elif request.method == "fs/write_text_file"
        acp.Reply.Ok(Json.Object({}))
    else
        acp.Reply.Failure(acp.resource-not-found, "Resource not found")

word _param-path(request: acp.ReverseRequest) -> String
    match request.params
        case Json.Object(fields)
            match fields["path"]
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

let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities(true, true)) try
let sid = acp.new-session(client, "/tmp") try
let skip = _skip-update _
let cancel = _always-cancel _
let onrev = _on-reverse _
let result = acp.prompt(client, sid, acp.text-prompt("hi"), skip, cancel, onrev) try
print("stop " + result.stop-reason)
`)
	t.Logf("DBG out=%q", out)
	if out != "stop end_turn\n" {
		t.Fatalf("output = %q", out)
	}
	data, err := os.ReadFile(recv)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 6 {
		t.Fatalf("wire lines = %d:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	var read, write, fail map[string]any
	_ = json.Unmarshal([]byte(lines[3]), &read)
	_ = json.Unmarshal([]byte(lines[4]), &write)
	_ = json.Unmarshal([]byte(lines[5]), &fail)
	if read["result"].(map[string]any)["content"] != "abc" || read["id"] != float64(1) {
		t.Fatalf("read reply = %v", read)
	}
	if len(write["result"].(map[string]any)) != 0 || write["id"] != float64(2) {
		t.Fatalf("write reply = %v", write)
	}
	verr := fail["error"].(map[string]any)
	if verr["code"] != float64(-32002) || verr["message"] != "Resource not found" {
		t.Fatalf("failure reply = %v", fail)
	}
	// The turn continued after the failing hook; the mock's next request
	// (the failing read) proves the loop stayed alive.
}

func TestACPClientPromptUnadvertisedReverseMethodsReturnMethodNotFound(t *testing.T) {
	dir := t.TempDir()
	recv := filepath.Join(dir, "recv.log")
	t.Setenv("ZHEX_ACP_RECV", recv)
	// The "fs" mock is reused but the client advertises nothing, so every
	// reverse request must be refused -32601 before the hook runs.
	out := runACP(t, "fs", `word _on-reverse(request: acp.ReverseRequest) -> acp.Reply
    acp.Reply.Ok(Json.Object({}))

let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let sid = acp.new-session(client, "/tmp") try
let skip = _skip-update _
let cancel = _always-cancel _
let onrev = _on-reverse _
let result = acp.prompt(client, sid, acp.text-prompt("hi"), skip, cancel, onrev) try
print("stop " + result.stop-reason)
`)
	if want := "stop end_turn\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	data, err := os.ReadFile(recv)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 6 {
		t.Fatalf("wire lines = %d:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	for i := 3; i <= 5; i++ {
		var reply map[string]any
		_ = json.Unmarshal([]byte(lines[i]), &reply)
		verr, hasErr := reply["error"].(map[string]any)
		if !hasErr || verr["code"] != float64(-32601) {
			t.Fatalf("wire line %d = %v, want -32601", i, reply)
		}
	}
}

func TestACPClientPromptTerminalHookWhenAdvertised(t *testing.T) {
	out := runACP(t, "terminal", `word _on-reverse(request: acp.ReverseRequest) -> acp.Reply
    var fields: Map<String, Json> = {}
    fields = map.put(fields, "terminalId", Json.Text("t1"))
    acp.Reply.Ok(Json.Object(fields))

let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities(false, false, true)) try
let sid = acp.new-session(client, "/tmp") try
let skip = _skip-update _
let cancel = _always-cancel _
let onrev = _on-reverse _
let result = acp.prompt(client, sid, acp.text-prompt("hi"), skip, cancel, onrev) try
print("stop " + result.stop-reason)
`)
	if out != "stop end_turn\n" {
		t.Fatalf("output = %q", out)
	}
	// The default reject hook answers -32601 and the turn still completes.
	out = runACP(t, "terminal", `let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities(false, false, true)) try
let sid = acp.new-session(client, "/tmp") try
let skip = _skip-update _
let cancel = _always-cancel _
let reject = _reject-reverse _
let result = acp.prompt(client, sid, acp.text-prompt("hi"), skip, cancel, reject) try
print("stop " + result.stop-reason)
`)
	if out != "stop end_turn\n" {
		t.Fatalf("reject-hook output = %q", out)
	}
}

func TestACPClientIndependentIdSpacesCollision(t *testing.T) {
	dir := t.TempDir()
	recv := filepath.Join(dir, "recv.log")
	t.Setenv("ZHEX_ACP_RECV", recv)
	out := runACP(t, "collision", `word _on-permission(request: acp.PermissionRequest) -> acp.PermissionOutcome
    acp.PermissionOutcome.Selected("reject-once")

let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let skip = _skip-update _
let permit = _on-permission _
let reject = _reject-reverse _
let result = acp.prompt(client, "sess-c", acp.text-prompt("hi"), skip, permit, reject) try
print("stop " + result.stop-reason)
`)
	if out != "stop end_turn\n" {
		t.Fatalf("output = %q", out)
	}
	data, err := os.ReadFile(recv)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	// The recv log holds what the mock received: initialize(0), prompt(1),
	// and the permission reply carrying the agent's id 1 while the client's
	// prompt with id 1 was in flight — routed by message kind, not by id
	// value. The mock's prompt reply (client id 1) is not in this log.
	if len(lines) != 3 {
		t.Fatalf("wire lines = %d:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	var perm map[string]any
	_ = json.Unmarshal([]byte(lines[2]), &perm)
	if perm["id"] != float64(1) {
		t.Fatalf("permission reply id = %v", perm["id"])
	}
	if perm["result"].(map[string]any)["outcome"].(map[string]any)["optionId"] != "reject-once" {
		t.Fatalf("permission reply = %v", perm)
	}
}

func TestACPClientPromptAgentErrorResponse(t *testing.T) {
	err := mustACPError(t, "error", `let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let skip = _skip-update _
let cancel = _always-cancel _
let reject = _reject-reverse _
let result = acp.prompt(client, "s", acp.text-prompt("hi"), skip, cancel, reject) try
`)
	d, ok := err.(*diagnostic)
	if !ok || string(d.code) != "acp-error" {
		t.Fatalf("diagnostic = %v", err)
	}
	if !strings.Contains(err.Error(), "-32002") || !strings.Contains(err.Error(), "Resource not found") {
		t.Fatalf("message must name code and text: %q", err.Error())
	}
	if d.details["rpc-code"] != "-32002" {
		t.Fatalf("details = %v", d.details)
	}
}

func TestACPClientPromptAgentExit(t *testing.T) {
	err := mustACPError(t, "crash", `let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let skip = _skip-update _
let cancel = _always-cancel _
let reject = _reject-reverse _
let result = acp.prompt(client, "s", acp.text-prompt("hi"), skip, cancel, reject) try
`)
	d, ok := err.(*diagnostic)
	if !ok || string(d.code) != "acp-agent-exit" {
		t.Fatalf("diagnostic = %v", err)
	}
}

func TestACPClientPromptMalformedPeerMessages(t *testing.T) {
	// A garbage line surfaces the underlying json-syntax error unchanged.
	err := mustACPError(t, "garbage", `let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let skip = _skip-update _
let cancel = _always-cancel _
let reject = _reject-reverse _
let result = acp.prompt(client, "s", acp.text-prompt("hi"), skip, cancel, reject) try
`)
	d, ok := err.(*diagnostic)
	if !ok || string(d.code) != "json-syntax" {
		t.Fatalf("garbage diagnostic = %v", err)
	}
}

func TestACPClientSpawnStderrModesNoDeadlock(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "log.txt")
	out := runACP(t, "stderr-large", `let client = acp.spawn(acp-argv, ".", "discard") try
defer acp.close(client)
let info = acp.initialize(client, acp.client-capabilities()) try
print(info.agent-name)
`)
	if out != "mock-agent\n" {
		t.Fatalf("discard output = %q", out)
	}
	out = runACP(t, "stderr-large", `let client = acp.spawn(acp-argv, ".", "file:`+logPath+`") try
defer acp.close(client)
let info = acp.initialize(client, acp.client-capabilities()) try
print(info.agent-name)
`)
	if out != "mock-agent\n" {
		t.Fatalf("file output = %q", out)
	}
	data, err := os.ReadFile(logPath)
	if err != nil || len(data) < 128<<10 {
		t.Fatalf("log = %d bytes, err %v", len(data), err)
	}
}

func TestACPClientCancelWord(t *testing.T) {
	dir := t.TempDir()
	recv := filepath.Join(dir, "recv.log")
	t.Setenv("ZHEX_ACP_RECV", recv)
	out := runACP(t, "shutdown", `let client = acp.spawn(acp-argv, ".", "inherit") try
acp.cancel(client, "sess-x") try
acp.close(client)
print("sent")
`)
	if out != "sent\n" {
		t.Fatalf("output = %q", out)
	}
	data, err := os.ReadFile(recv)
	if err != nil {
		t.Fatal(err)
	}
	var msg map[string]any
	if err := json.Unmarshal(data, &msg); err != nil {
		t.Fatal(err)
	}
	if msg["method"] != "session/cancel" {
		t.Fatalf("cancel wire line = %v", msg)
	}
	if _, hasID := msg["id"]; hasID {
		t.Fatal("session/cancel is a notification and must not carry an id")
	}
	if msg["params"].(map[string]any)["sessionId"] != "sess-x" {
		t.Fatalf("cancel params = %v", msg["params"])
	}
}

func TestACPClientPromptCancellationSendsSessionCancelAndDrains(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	t.Setenv("ZHEX_ACP_MARKER", marker)
	t.Setenv("ZHEX_ACP_LOG", filepath.Join(t.TempDir(), "wire.log"))
	t.Logf("wire log: %s", os.Getenv("ZHEX_ACP_LOG"))
	source := acpSource(t, "cancel", `let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let sid = acp.new-session(client, "/tmp") try
let skip = _skip-update _
let cancel = _always-cancel _
let reject = _reject-reverse _
let result = acp.prompt(client, sid, acp.text-prompt("hi"), skip, cancel, reject) try
print("stop " + result.stop-reason)
`)
	cancelFlag := zhexrt.NewCancel()
	var out safeBuffer
	done := make(chan error, 1)
	go func() {
		done <- RunWithModulesOptions("cancel.zhex", source, strings.NewReader(""), &out, RunOptions{Cancel: cancelFlag}, nil)
	}()
	acpWaitFile(t, marker)
	if data, rerr := os.ReadFile(marker); rerr == nil {
		t.Logf("marker: %s", data)
	}
	time.Sleep(50 * time.Millisecond)
	cancelFlag.Signal()
	err := <-done
	if data, rerr := os.ReadFile(os.Getenv("ZHEX_ACP_LOG")); rerr == nil {
		t.Logf("wire:\n%s", data)
	} else {
		t.Logf("wire read err: %v", rerr)
	}
	if err != nil {
		t.Fatalf("run failed: %v\noutput:\n%s", err, out.String())
	}
	if out.String() != "stop cancelled\n" {
		t.Fatalf("output = %q, want the drained cancelled stop reason", out.String())
	}
	if cancelFlag.Pending() {
		t.Fatal("pending flag must be consumed")
	}
	// The child stayed alive after the cancellation and saw the
	// session/cancel notification; it exits on stdin EOF when close runs.
	acpWaitFile(t, marker+".done")
}

func TestACPClientCloseShutdownNoLeak(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	t.Setenv("ZHEX_ACP_MARKER", marker)
	out := runACP(t, "shutdown", `let client = acp.spawn(acp-argv, ".", "inherit") try
acp.close(client)
print("closed")
`)
	if out != "closed\n" {
		t.Fatalf("output = %q", out)
	}
	acpWaitFile(t, marker)
	// A second close is a no-op.
	out = runACP(t, "shutdown", `let client = acp.spawn(acp-argv, ".", "inherit") try
acp.close(client)
acp.close(client)
print("closed twice")
`)
	if out != "closed twice\n" {
		t.Fatalf("second close output = %q", out)
	}
	// The deferred close runs on a propagated failure.
	err := mustACPError(t, "error", `let client = acp.spawn(acp-argv, ".", "inherit") try
defer acp.close(client)
acp.initialize(client, acp.client-capabilities()) try
let skip = _skip-update _
let cancel = _always-cancel _
let reject = _reject-reverse _
let result = acp.prompt(client, "s", acp.text-prompt("hi"), skip, cancel, reject) try
`)
	d, ok := err.(*diagnostic)
	if !ok || string(d.code) != "acp-error" {
		t.Fatalf("deferred close diagnostic = %v", err)
	}
}

func TestACPApplicationCodesAreNotCataloged(t *testing.T) {
	codes := DiagnosticCodes()
	for _, code := range []string{
		"acp-uninitialized", "acp-invalid-state", "acp-protocol-version",
		"acp-protocol-error", "acp-agent-exit", "acp-error", "acp-unadvertised", "acp-invalid-option",
	} {
		for _, listed := range codes {
			if listed == code {
				t.Fatalf("code %q must stay an application code, not a catalog code", code)
			}
		}
	}
}

// ------------------------------------------------------------- server tests ---

// runACPServer runs a Zhex ACP server fixture against scripted stdin and
// returns the flushed stdout. The script contains the client's lines in
// order, so the single-threaded server is deterministic.
func runACPServer(t *testing.T, script, fixture string) string {
	t.Helper()
	var out bytes.Buffer
	if err := RunWithModulesOptions("server.zhex", fixture, strings.NewReader(script), &out, RunOptions{}, nil); err != nil {
		t.Fatalf("server run failed: %v\noutput:\n%s", err, out.String())
	}
	return out.String()
}

// acpServerFixture is the Zhex server used by the scripted tests: handlers
// record what they saw as printed lines.
const acpServerFixture = `use std/acp

word _on-new-session(conn: acp.Conn, params: Json) -> acp.Reply
    print("new-session cwd=" + _cwd(params))
    acp.Reply.Ok(acp.new-session-result("sess-1"))

word _cwd(params: Json) -> String
    match params
        case Json.Object(fields)
            match fields["cwd"]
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

word _nothing() -> Unit
    pass

word _chunk(text: String) -> Json
    var fields: Map<String, Json> = {}
    fields = map.put(fields, "sessionUpdate", Json.Text("agent_message_chunk"))
    fields = map.put(fields, "content", acp.text-block(text))
    Json.Object(fields)

word _emit(turn: acp.Turn, update: Json)
    acp.emit-update(turn, update) try

word _on-prompt(turn: acp.Turn, params: Json) -> acp.Reply
    let first = _emit(turn, _chunk("hi")) catch problem
        _nothing()
    let second = _emit(turn, _chunk("again")) catch problem
        _nothing()
    acp.Reply.Ok(acp.prompt-result("end_turn"))

word _on-load(turn: acp.Turn, params: Json) -> acp.Reply
    print("loaded")
    acp.Reply.Ok(Json.Object({}))
`

// acpAgentFixture appends the Agent construction with partials bound as
// locals (partials never appear inside call arguments).
func acpAgentFixture(name, version, capsLines string) string {
	return acpServerFixture + `
var caps-fields: Map<String, Json> = {}
` + capsLines + `
let on-new = _on-new-session(_, _)
let on-prompt = _on-prompt(_, _)
let on-load = _on-load(_, _)
let agent = acp.Agent("` + name + `", "` + version + `", Json.Object(caps-fields), on-new, on-prompt, on-load)
acp.serve(agent) try
print("serve-done")
`
}

func TestACPServerInitializeSessionNewLoad(t *testing.T) {
	script := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{"fs":{"readTextFile":true}}}}
{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":"/tmp/work","mcpServers":[]}}
{"jsonrpc":"2.0","id":2,"method":"session/load","params":{"sessionId":"old","cwd":"/tmp/work","mcpServers":[]}}
`
	fixture := acpAgentFixture("zhex-agent", "0.1.0", `caps-fields = map.put(caps-fields, "loadSession", Json.Bool(true))`)
	out := runACPServer(t, script, fixture)
	jsonLines, printLines := acpSplitLines(t, out)
	if len(jsonLines) != 3 {
		t.Fatalf("json lines = %d:\n%s", len(jsonLines), out)
	}
	var init, newSession, load map[string]any
	if err := json.Unmarshal([]byte(jsonLines[0]), &init); err != nil {
		t.Fatal(err)
	}
	if init["id"] != float64(0) {
		t.Fatalf("initialize reply = %v", init)
	}
	result := init["result"].(map[string]any)
	if result["protocolVersion"] != float64(1) {
		t.Fatalf("protocolVersion = %v", result["protocolVersion"])
	}
	info := result["agentInfo"].(map[string]any)
	if info["name"] != "zhex-agent" || info["version"] != "0.1.0" {
		t.Fatalf("agentInfo = %v", info)
	}
	if auth, ok := result["authMethods"].([]any); !ok || len(auth) != 0 {
		t.Fatalf("authMethods default = %v", result["authMethods"])
	}
	if err := json.Unmarshal([]byte(jsonLines[1]), &newSession); err != nil {
		t.Fatal(err)
	}
	if newSession["result"].(map[string]any)["sessionId"] != "sess-1" {
		t.Fatalf("session/new reply = %v", newSession)
	}
	if err := json.Unmarshal([]byte(jsonLines[2]), &load); err != nil {
		t.Fatal(err)
	}
	if load["result"] == nil || len(load["result"].(map[string]any)) != 0 {
		t.Fatalf("session/load reply = %v", load)
	}
	wantPrints := []string{"new-session cwd=/tmp/work", "loaded", "serve-done"}
	if !slices.Equal(printLines, wantPrints) {
		t.Fatalf("handler output = %q", printLines)
	}
}

// acpSplitLines separates the server's protocol lines (JSON) from the
// fixture's handler print lines.
func acpSplitLines(t *testing.T, out string) ([]string, []string) {
	t.Helper()
	var jsonLines, printLines []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.HasPrefix(line, "{") {
			jsonLines = append(jsonLines, line)
		} else {
			printLines = append(printLines, line)
		}
	}
	return jsonLines, printLines
}

func TestACPServerLoadGatedOnCapability(t *testing.T) {
	script := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{}}}
{"jsonrpc":"2.0","id":1,"method":"session/load","params":{"sessionId":"old","cwd":"/tmp","mcpServers":[]}}
`
	fixture := acpAgentFixture("zhex-agent", "0.1.0", `let keep = 0`)
	out := runACPServer(t, script, fixture)
	jsonLines, printLines := acpSplitLines(t, out)
	if len(jsonLines) != 2 {
		t.Fatalf("json lines = %d:\n%s", len(jsonLines), out)
	}
	var reply map[string]any
	if err := json.Unmarshal([]byte(jsonLines[1]), &reply); err != nil {
		t.Fatal(err)
	}
	verr := reply["error"].(map[string]any)
	if verr["code"] != float64(-32601) {
		t.Fatalf("load without loadSession = %v", reply)
	}
	if !slices.Equal(printLines, []string{"serve-done"}) {
		t.Fatalf("handler output = %q", printLines)
	}
}

func TestACPServerPreInitializeRequestsRejected(t *testing.T) {
	script := `{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":"/tmp","mcpServers":[]}}
{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{}}}
{"jsonrpc":"2.0","id":2,"method":"session/new","params":{"cwd":"/tmp","mcpServers":[]}}
`
	fixture := acpAgentFixture("zhex-agent", "0.1.0", `let keep = 0`)
	out := runACPServer(t, script, fixture)
	jsonLines, printLines := acpSplitLines(t, out)
	if len(jsonLines) != 3 {
		t.Fatalf("json lines = %d:\n%s", len(jsonLines), out)
	}
	var first, second map[string]any
	_ = json.Unmarshal([]byte(jsonLines[0]), &first)
	_ = json.Unmarshal([]byte(jsonLines[1]), &second)
	if first["error"].(map[string]any)["code"] != float64(-32600) {
		t.Fatalf("pre-initialize reply = %v", first)
	}
	if first["id"] != float64(1) {
		t.Fatalf("pre-initialize id = %v", first["id"])
	}
	if second["result"] == nil {
		t.Fatalf("initialize then session/new = %v", second)
	}
	if !slices.Equal(printLines, []string{"new-session cwd=/tmp", "serve-done"}) {
		t.Fatalf("handler output = %q", printLines)
	}
}

func TestACPServerMethodNotFoundAndInvalidParams(t *testing.T) {
	script := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{}}}
{"jsonrpc":"2.0","id":1,"method":"authenticate","params":{}}
{"jsonrpc":"2.0","id":2,"method":"session/set_mode","params":{}}
{"jsonrpc":"2.0","id":3,"method":"bogus","params":{}}
{"jsonrpc":"2.0","id":4,"method":"session/new","params":{"mcpServers":[]}}
{"jsonrpc":"2.0","id":5,"method":"session/new","params":{"cwd":"/tmp","mcpServers":"x"}}
{"jsonrpc":"2.0","id":6,"method":"session/prompt","params":{"prompt":[]}}
{"jsonrpc":"2.0","id":7,"method":"session/prompt","params":{"sessionId":5,"prompt":"x"}}
{"jsonrpc":"2.0","id":8,"method":"initialize","params":{"protocolVersion":"1","clientCapabilities":{}}}
`
	fixture := acpAgentFixture("zhex-agent", "0.1.0", `let keep = 0`)
	out := runACPServer(t, script, fixture)
	jsonLines, printLines := acpSplitLines(t, out)
	// initialize reply + 8 error replies; no handler output.
	if len(jsonLines) != 9 {
		t.Fatalf("json lines = %d:\n%s", len(jsonLines), out)
	}
	for i, wantCode := range []float64{-32601, -32601, -32601, -32602, -32602, -32602, -32602, -32602} {
		var reply map[string]any
		_ = json.Unmarshal([]byte(jsonLines[i+1]), &reply)
		verr, hasErr := reply["error"].(map[string]any)
		if !hasErr || verr["code"] != wantCode {
			t.Fatalf("line %d = %v, want code %v", i+1, reply, wantCode)
		}
	}
	if !slices.Equal(printLines, []string{"serve-done"}) {
		t.Fatalf("handler output = %q", printLines)
	}
}

func TestACPServerPromptStreamsUpdates(t *testing.T) {
	script := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{}}}
{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":"/tmp","mcpServers":[]}}
{"jsonrpc":"2.0","id":2,"method":"session/prompt","params":{"sessionId":"sess-1","prompt":[{"type":"text","text":"hi"}]}}
`
	fixture := acpAgentFixture("zhex-agent", "0.1.0", `let keep = 0`)
	out := runACPServer(t, script, fixture)
	jsonLines, printLines := acpSplitLines(t, out)
	// init reply, session/new reply, two updates, prompt reply.
	if len(jsonLines) != 5 {
		t.Fatalf("json lines = %d:\n%s", len(jsonLines), out)
	}
	var update1, update2 map[string]any
	_ = json.Unmarshal([]byte(jsonLines[2]), &update1)
	_ = json.Unmarshal([]byte(jsonLines[3]), &update2)
	for i, update := range []map[string]any{update1, update2} {
		if _, hasID := update["id"]; hasID {
			t.Fatalf("update %d carried an id: %v", i, update)
		}
		if update["method"] != "session/update" {
			t.Fatalf("update %d method = %v", i, update["method"])
		}
		params := update["params"].(map[string]any)
		if params["sessionId"] != "sess-1" {
			t.Fatalf("update %d params = %v", i, params)
		}
	}
	var reply map[string]any
	_ = json.Unmarshal([]byte(jsonLines[4]), &reply)
	if reply["id"] != float64(2) || reply["result"].(map[string]any)["stopReason"] != "end_turn" {
		t.Fatalf("prompt reply = %v", reply)
	}
	if !slices.Equal(printLines, []string{"new-session cwd=/tmp", "serve-done"}) {
		t.Fatalf("handler output = %q", printLines)
	}
}

const acpPermissionPromptFixture = `word _on-permission-prompt(turn: acp.Turn, params: Json) -> acp.Reply
    let options = [acp.permission-option("allow-once", "Allow once", "allow_once"), acp.permission-option("reject-once", "Reject once", "allow_once")]
    var call: Map<String, Json> = {}
    call = map.put(call, "toolCallId", Json.Text("tc-1"))
    let outcome = acp.request-permission(turn, Json.Object(call), options) catch problem
        acp.PermissionOutcome.Cancelled
    print("permission chosen " + _outcome-id(outcome))
    acp.Reply.Ok(acp.prompt-result("end_turn"))

word _outcome-id(outcome: acp.PermissionOutcome) -> String
    match outcome
        case acp.PermissionOutcome.Selected(option-id)
            option-id
        case acp.PermissionOutcome.Cancelled
            "cancelled"
`

func TestACPServerPermissionRoundTrip(t *testing.T) {
	fixture := acpAgentFixture("zhex-agent", "0.1.0", `let keep = 0`)
	fixture = strings.Replace(fixture, "let on-prompt = _on-prompt(_, _)", "let on-prompt = _on-permission-prompt(_, _)", 1) + "\n" + acpPermissionPromptFixture
	script := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{}}}
{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":"/tmp","mcpServers":[]}}
{"jsonrpc":"2.0","id":2,"method":"session/prompt","params":{"sessionId":"sess-1","prompt":[]}}
{"jsonrpc":"2.0","result":{"outcome":{"outcome":"selected","optionId":"allow-once"}},"id":0}
`
	out := runACPServer(t, script, fixture)
	jsonLines, printLines := acpSplitLines(t, out)
	if len(jsonLines) != 4 {
		t.Fatalf("json lines = %d:\n%s", len(jsonLines), out)
	}
	var request, reply map[string]any
	_ = json.Unmarshal([]byte(jsonLines[2]), &request)
	_ = json.Unmarshal([]byte(jsonLines[3]), &reply)
	if request["method"] != "session/request_permission" || request["id"] != float64(0) {
		t.Fatalf("permission request = %v", request)
	}
	params := request["params"].(map[string]any)
	if params["sessionId"] != "sess-1" {
		t.Fatalf("permission params = %v", params)
	}
	if options, ok := params["options"].([]any); !ok || len(options) != 2 {
		t.Fatalf("permission options = %v", params["options"])
	}
	outcome := printLines[1]
	if outcome != "permission chosen allow-once" {
		t.Fatalf("permission outcome = %q", printLines)
	}
	if reply["id"] != float64(2) || reply["result"].(map[string]any)["stopReason"] != "end_turn" {
		t.Fatalf("prompt reply = %v", reply)
	}
	if !slices.Equal(printLines, []string{"new-session cwd=/tmp", "permission chosen allow-once", "serve-done"}) {
		t.Fatalf("handler output = %q", printLines)
	}

	// A cancelled outcome reaches the handler as PermissionOutcome.Cancelled.
	cancelledScript := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{}}}
{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":"/tmp","mcpServers":[]}}
{"jsonrpc":"2.0","id":2,"method":"session/prompt","params":{"sessionId":"sess-1","prompt":[]}}
{"jsonrpc":"2.0","result":{"outcome":{"outcome":"cancelled"}},"id":0}
`
	out = runACPServer(t, cancelledScript, fixture)
	_, printLines = acpSplitLines(t, out)
	if !slices.Equal(printLines, []string{"new-session cwd=/tmp", "permission chosen cancelled", "serve-done"}) {
		t.Fatalf("cancelled output = %q", printLines)
	}
}

func TestACPServerSessionCancelDuringWaitAndStopRewrite(t *testing.T) {
	fixture := acpAgentFixture("zhex-agent", "0.1.0", `let keep = 0`)
	fixture = strings.Replace(fixture, "let on-prompt = _on-prompt(_, _)", "let on-prompt = _on-permission-prompt(_, _)", 1) + "\n" + acpPermissionPromptFixture
	script := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{}}}
{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":"/tmp","mcpServers":[]}}
{"jsonrpc":"2.0","id":2,"method":"session/prompt","params":{"sessionId":"sess-1","prompt":[]}}
{"jsonrpc":"2.0","method":"session/cancel","params":{"sessionId":"sess-1"}}
{"jsonrpc":"2.0","result":{"outcome":{"outcome":"cancelled"}},"id":0}
`
	out := runACPServer(t, script, fixture)
	jsonLines, printLines := acpSplitLines(t, out)
	if len(jsonLines) != 4 {
		t.Fatalf("json lines = %d:\n%s", len(jsonLines), out)
	}
	var reply map[string]any
	_ = json.Unmarshal([]byte(jsonLines[3]), &reply)
	// The handler returned end_turn but the turn's cancel flag was set, so
	// serve rewrites the stop reason.
	result := reply["result"].(map[string]any)
	if result["stopReason"] != "cancelled" {
		t.Fatalf("rewritten reply = %v", reply)
	}
	if !slices.Equal(printLines, []string{"new-session cwd=/tmp", "permission chosen cancelled", "serve-done"}) {
		t.Fatalf("handler output = %q", printLines)
	}
}

const acpFsPromptFixture = `word _on-fs-prompt(turn: acp.Turn, params: Json) -> acp.Reply
    let text = acp.request-read-file(turn, "/tmp/notes.md") catch problem
        "<failed>"
    print("read " + text)
    let wrote = acp.request-write-file(turn, "/tmp/out.md", "body") catch problem
        _nothing()
    print("write ok")
    let failed = acp.request-read-file(turn, "/tmp/fail.md") catch problem
        print("read failed " + error.code(problem))
        "skipped"
    acp.Reply.Ok(acp.prompt-result("end_turn"))
`

func TestACPServerRequestFsHelpers(t *testing.T) {
	fixture := acpAgentFixture("zhex-agent", "0.1.0", `let keep = 0`)
	fixture = strings.Replace(fixture, "let on-prompt = _on-prompt(_, _)", "let on-prompt = _on-fs-prompt(_, _)", 1) + "\n" + acpFsPromptFixture
	script := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{"fs":{"readTextFile":true,"writeTextFile":true}}}}
{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":"/tmp","mcpServers":[]}}
{"jsonrpc":"2.0","id":2,"method":"session/prompt","params":{"sessionId":"sess-1","prompt":[]}}
{"jsonrpc":"2.0","result":{"content":"file body"},"id":0}
{"jsonrpc":"2.0","result":{},"id":1}
{"jsonrpc":"2.0","error":{"code":-32002,"message":"Resource not found"},"id":2}
`
	out := runACPServer(t, script, fixture)
	jsonLines, printLines := acpSplitLines(t, out)
	if len(jsonLines) != 6 {
		t.Fatalf("json lines = %d:\n%s", len(jsonLines), out)
	}
	var read, write map[string]any
	_ = json.Unmarshal([]byte(jsonLines[2]), &read)
	_ = json.Unmarshal([]byte(jsonLines[3]), &write)
	if read["method"] != "fs/read_text_file" {
		t.Fatalf("read request = %v", read)
	}
	params := read["params"].(map[string]any)
	if params["path"] != "/tmp/notes.md" || params["sessionId"] != "sess-1" {
		t.Fatalf("read params = %v", params)
	}
	if _, has := params["line"]; has {
		t.Fatal("line must be encoded only when Some")
	}
	if write["method"] != "fs/write_text_file" {
		t.Fatalf("write request = %v", write)
	}
	if !slices.Equal(printLines, []string{"new-session cwd=/tmp", "read file body", "write ok", "read failed acp-error", "serve-done"}) {
		t.Fatalf("handler output = %q", printLines)
	}
}

const acpFsUnadvertisedFixture = `word _on-fs-refused(turn: acp.Turn, params: Json) -> acp.Reply
    let text = acp.request-read-file(turn, "/tmp/notes.md") catch problem
        print("fs refused " + error.code(problem))
        "?refused"
    if text == "?refused"
        acp.Reply.Failure(-32603, "not advertised")
    else
        acp.Reply.Ok(acp.prompt-result("end_turn"))
`

func TestACPServerRequestFsUnadvertisedNoWrite(t *testing.T) {
	// caps {} → acp-unadvertised before any line is written.
	fixture := acpAgentFixture("zhex-agent", "0.1.0", `let keep = 0`)
	fixture = strings.Replace(fixture, "let on-prompt = _on-prompt(_, _)", "let on-prompt = _on-fs-refused(_, _)", 1) + "\n" + acpFsUnadvertisedFixture
	script := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{}}}
{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":"/tmp","mcpServers":[]}}
{"jsonrpc":"2.0","id":2,"method":"session/prompt","params":{"sessionId":"sess-1","prompt":[]}}
`
	out := runACPServer(t, script, fixture)
	jsonLines, printLines := acpSplitLines(t, out)
	if len(jsonLines) != 3 {
		t.Fatalf("json lines = %d:\n%s", len(jsonLines), out)
	}
	var reply map[string]any
	_ = json.Unmarshal([]byte(jsonLines[2]), &reply)
	if reply["error"].(map[string]any)["code"] != float64(-32603) {
		t.Fatalf("unadvertised failure reply = %v", reply)
	}
	if strings.Contains(out, "fs/read_text_file") {
		t.Fatal("nothing may be written for an unadvertised request")
	}
	if !slices.Equal(printLines, []string{"new-session cwd=/tmp", "fs refused acp-unadvertised", "serve-done"}) {
		t.Fatalf("handler output = %q", printLines)
	}
}

func TestACPServerCleanShutdownAndParseErrors(t *testing.T) {
	// EOF on stdin is a clean shutdown.
	out := runACPServer(t, "", acpAgentFixture("zhex-agent", "0.1.0", `let keep = 0`))
	if out != "serve-done\n" {
		t.Fatalf("EOF shutdown output = %q", out)
	}

	// A malformed line is answered -32700 with id null and the loop
	// continues; a stray response and a malformed session/cancel are
	// ignored with stderr notes.
	script := "not json at all\n" +
		`{"jsonrpc":"2.0","id":9,"result":{}}` + "\n" +
		`{"jsonrpc":"2.0","method":"session/cancel","params":{}}` + "\n" +
		`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{}}}` + "\n"
	out = runACPServer(t, script, acpAgentFixture("zhex-agent", "0.1.0", `let keep = 0`))
	jsonLines, printLines := acpSplitLines(t, out)
	if len(jsonLines) != 2 {
		t.Fatalf("json lines = %d:\n%s", len(jsonLines), out)
	}
	var parseErr, init map[string]any
	_ = json.Unmarshal([]byte(jsonLines[0]), &parseErr)
	_ = json.Unmarshal([]byte(jsonLines[1]), &init)
	if parseErr["error"].(map[string]any)["code"] != float64(-32700) || parseErr["id"] != nil {
		t.Fatalf("parse error reply = %v", parseErr)
	}
	if init["result"] == nil {
		t.Fatalf("loop must continue after bad lines: %v", init)
	}
	if !slices.Equal(printLines, []string{"serve-done"}) {
		t.Fatalf("handler output = %q", printLines)
	}
}

func TestACPServerSessionCancelFlagObservedAndCleared(t *testing.T) {
	// The flag is observable through turn-cancelled and cleared by the next
	// prompt for the same session.
	fixture := acpAgentFixture("zhex-agent", "0.1.0", `let keep = 0`)
	fixture = strings.Replace(fixture, "let on-prompt = _on-prompt(_, _)", "let on-prompt = _on-cancel-flag(_, _)", 1) + "\n" + acpCancelFlagFixture
	script := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{}}}
{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":"/tmp","mcpServers":[]}}
{"jsonrpc":"2.0","id":2,"method":"session/prompt","params":{"sessionId":"sess-1","prompt":[]}}
{"jsonrpc":"2.0","method":"session/cancel","params":{"sessionId":"sess-1"}}
{"jsonrpc":"2.0","result":{"outcome":{"outcome":"cancelled"}},"id":0}
{"jsonrpc":"2.0","id":3,"method":"session/prompt","params":{"sessionId":"sess-1","prompt":[]}}
{"jsonrpc":"2.0","result":{"outcome":{"outcome":"cancelled"}},"id":0}
`
	out := runACPServer(t, script, fixture)
	jsonLines, printLines := acpSplitLines(t, out)
	if len(jsonLines) != 6 {
		t.Fatalf("json lines = %d:\n%s", len(jsonLines), out)
	}
	// The cancel flag was set during the first turn (serve rewrote the stop
	// reason) and the second prompt for the session cleared it.
	var first, second map[string]any
	_ = json.Unmarshal([]byte(jsonLines[3]), &first)
	_ = json.Unmarshal([]byte(jsonLines[5]), &second)
	if first["result"].(map[string]any)["stopReason"] != "cancelled" {
		t.Fatalf("first turn reply = %v", first)
	}
	if second["result"].(map[string]any)["stopReason"] != "end_turn" {
		t.Fatalf("second turn reply = %v", second)
	}
	if !slices.Equal(printLines, []string{"new-session cwd=/tmp", "cancelled during turn: true", "cancelled during turn: false", "serve-done"}) {
		t.Fatalf("handler output = %q", printLines)
	}
}

const acpCancelFlagFixture = `word _on-cancel-flag(turn: acp.Turn, params: Json) -> acp.Reply
    let options = [acp.permission-option("cancel-me", "Cancel", "reject_once")]
    let outcome = acp.request-permission(turn, Json.Object({}), options) catch problem
        acp.PermissionOutcome.Cancelled
    print("cancelled during turn: " + _bool(acp.turn-cancelled(turn)))
    acp.Reply.Ok(acp.prompt-result("end_turn"))

word _bool(flag: Bool) -> String
    if flag
        "true"
    else
        "false"
`

func TestACPServerClientAdvertised(t *testing.T) {
	fixture := acpAgentFixture("zhex-agent", "0.1.0", `let keep = 0`)
	fixture = strings.Replace(fixture, "let on-prompt = _on-prompt(_, _)", "let on-prompt = _on-advertised(_, _)", 1) + "\n" + acpAdvertisedFixture
	script := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{"fs":{"readTextFile":true},"terminal":true}}}
{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":"/tmp","mcpServers":[]}}
{"jsonrpc":"2.0","id":2,"method":"session/prompt","params":{"sessionId":"sess-1","prompt":[]}}
`
	out := runACPServer(t, script, fixture)
	if !strings.Contains(out, "{\"fs\":{\"readTextFile\":true},\"terminal\":true}") {
		t.Fatalf("client-advertised missing: %s", out)
	}
}

const acpAdvertisedFixture = `word _on-advertised(turn: acp.Turn, params: Json) -> acp.Reply
    let caps = acp.client-advertised(turn.conn)
    let encoded = json.encode(caps) catch problem
        "unencodable"
    print(encoded)
    acp.Reply.Ok(acp.prompt-result("end_turn"))
`

func TestACPServerCancellationIsCleanShutdown(t *testing.T) {
	// A #337 signal while serve is blocked in a read is a clean shutdown
	// returning Ok(Unit): the pinned cancelled-error message marks it.
	cancel := zhexrt.NewCancel()
	var out safeBuffer
	done := make(chan error, 1)
	go func() {
		done <- RunWithModulesOptions("serve.zhex", acpAgentFixture("zhex-agent", "0.1.0", `let keep = 0`), strings.NewReader(""), &out, RunOptions{Cancel: cancel}, nil)
	}()
	time.Sleep(100 * time.Millisecond)
	cancel.Signal()
	err := <-done
	if err != nil {
		t.Fatalf("serve must shut down cleanly on cancellation: %v", err)
	}
	if out.String() != "serve-done\n" {
		t.Fatalf("output = %q", out.String())
	}
}
