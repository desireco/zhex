package native

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"zhex/internal/lang"
)

// #355 native parity for std/acp: the pure helpers are byte-identical
// interpreted and compiled, a scripted Zhex ACP server runs identically on
// both, and the compiled Zhex client drives the compiled Zhex server
// subprocess over proc.spawn — including the #337 SIGINT cancel turn and
// the clean close-stdin shutdown with no leaked children.

func TestNativeACPPureHelperParity(t *testing.T) {
	source := `use std/acp
print(int.to-string(acp.auth-required))
print(int.to-string(acp.resource-not-found))
print(int.to-string(acp.request-cancelled))
print(json.encode(acp.client-capabilities(true, false, false)) try)
print(json.encode(acp.client-capabilities(true, true, true)) try)
print(json.encode(acp.client-capabilities(false, false, false)) try)
print(json.encode(acp.text-block("hi")) try)
print(int.to-string(list.length(acp.text-prompt("hi"))))
print(json.encode(acp.new-session-result("s1")) try)
let config-values = [acp.config-value("m1", "Model 1"), acp.config-value("m2", "Model 2")]
print(json.encode(acp.config-option("model", "Model", "model", "m1", config-values)) try)
print(json.encode(acp.config-option-group("recommended", "Recommended", config-values)) try)
print(json.encode(acp.config-options-result(config-values)) try)
print(json.encode(acp.config-option-update(config-values)) try)
print(json.encode(acp.new-session-result-with-options("s1", config-values)) try)
print(json.encode(acp.prompt-result("end_turn", Option.None)) try)
print(json.encode(acp.permission-option("allow-once", "Allow once", "allow_once")) try)
print("[" + acp.update-kind(acp.SessionUpdate("s1", json.parse("{}") try)) + "]")
print(acp.update-kind(acp.SessionUpdate("s1", json.parse("{\"sessionUpdate\":\"tool_call\"}") try)))
`
	diffCase(t, "acp-helpers", source, "")
}

// The scripted native server: a deterministic Zhex agent over stdio whose
// output the interpreter and the compiled binary produce byte for byte.
const nativeACPServer = `use std/acp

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
let agent = acp.Agent("zhex-native-agent", "0.1.0", Json.Object(caps-fields), on-new, on-prompt, on-load)
acp.serve(agent) try
`

func TestNativeACPServerScripted(t *testing.T) {
	script := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{}}}
{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":"/tmp","mcpServers":[]}}
{"jsonrpc":"2.0","id":2,"method":"session/prompt","params":{"sessionId":"sess-1","prompt":[]}}
`
	diffCase(t, "acp-server", nativeACPServer, script)
}

func TestNativeACPServerCleanShutdownOnEOF(t *testing.T) {
	// EOF on stdin is a clean shutdown: exit 0, no diagnostic.
	wantOut, wantDiag, wantCode := interpret(t, "acp-server-eof", nativeACPServer, "")
	if wantCode != 0 || wantDiag != "" {
		t.Fatalf("interpreter baseline = %d %q", wantCode, wantDiag)
	}
	binary := compileAndBuild(t, "acp-server-eof", nativeACPServer)
	out, stderr, code := runBinary(t, binary, "")
	if code != wantCode || out != wantOut || stderr != wantDiag {
		t.Fatalf("native = %d %q %q, want %d %q %q", code, out, stderr, wantCode, out, wantDiag)
	}
}

func TestNativeACPClientServerEndToEnd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the #337 cancel turn needs a real SIGINT; Unix only, as in #352/#337")
	}
	dir := t.TempDir()
	serverBinary := compileAndBuild(t, "acp-e2e-server", readACPFixture(t, "acp-server.zhex"))
	clientBinary := compileAndBuild(t, "acp-e2e-client", readACPFixture(t, "acp-client.zhex"))

	servedone := filepath.Join(dir, "servedone")
	cmd := exec.Command(clientBinary, serverBinary)
	cmd.Env = append(os.Environ(), "ZHEX_ACP_SERVEDONE="+servedone)
	out, diag, waitErr := startACPProc(t, cmd)

	// Signal #337 cancellation once the client announces its cancel turn.
	waitForACPLine(t, out, "cancel-marker", 10*time.Second)
	time.Sleep(100 * time.Millisecond)
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatalf("SIGINT: %v", err)
	}
	var err error
	select {
	case err = <-waitErr:
	case <-time.After(30 * time.Second):
		t.Fatalf("client did not exit; stdout:\n%s\nstderr:\n%s", out.String(), diag.String())
	}
	if err != nil {
		t.Fatalf("client exit: %v\nstdout:\n%s\nstderr:\n%s", err, out.String(), diag.String())
	}
	if out.String() != acpExpectedNativeOutput() {
		t.Fatalf("client output =\n%s\nwant:\n%s", out.String(), acpExpectedNativeOutput())
	}
	if diag.String() != "" {
		t.Fatalf("client stderr = %q", diag.String())
	}
	// The client's acp.close waits for the server child before exiting, so
	// a written servedone marker proves the clean close-stdin shutdown with
	// no leaked child.
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(servedone); err == nil && strings.TrimSpace(string(data)) == "done" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("server child never wrote its servedone marker; the clean close-stdin shutdown leaked it")
}

func readACPFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "lang", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func acpExpectedNativeOutput() string {
	return "agent zhex-test-agent\n" +
		"session sess-1\n" +
		"config model model model-1 [model-1:Model 1,model-2:Model 2]\n" +
		"config thought_level thought_level medium [low:Low,medium:Medium,high:High]\n" +
		"set model model-2\n" +
		"config model model model-2 [model-1:Model 1,model-2:Model 2]\n" +
		"config thought_level thought_level high [low:Low,high:High]\n" +
		"update agent_message_chunk: hello from zhex\n" +
		"update agent_message_chunk: still working\n" +
		"update config_option_update: \n" +
		"stop end_turn\n" +
		"config model model model-2 [model-1:Model 1,model-2:Model 2]\n" +
		"config thought_level thought_level low [low:Low,high:High]\n" +
		"update agent_message_chunk: hello from zhex\n" +
		"update agent_message_chunk: still working\n" +
		"update tool_call_update: chose allow-once\n" +
		"stop end_turn\n" +
		"cancel-marker\n" +
		"update agent_message_chunk: hello from zhex\n" +
		"update agent_message_chunk: still working\n" +
		"update tool_call_update: chose cancelled\n" +
		"stop cancelled\n"
}

func startACPProc(t *testing.T, cmd *exec.Cmd) (*syncBuffer, *syncBuffer, chan error) {
	t.Helper()
	out, diag := &syncBuffer{}, &syncBuffer{}
	cmd.Stdout = out
	cmd.Stderr = diag
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitErr := make(chan error, 1)
	go func() {
		waitErr <- cmd.Wait()
	}()
	t.Cleanup(func() {
		select {
		case <-waitErr:
		default:
			_ = cmd.Process.Kill()
		}
	})
	return out, diag, waitErr
}

type syncBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func waitForACPLine(t *testing.T, buf *syncBuffer, want string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if strings.Contains(buf.String(), want) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %q in output:\n%s", want, buf.String())
}

// The client fixture compiles to native with the same embedded std module;
// a compile smoke check keeps the fixture in the native corpus.
func TestNativeACPClientCompiles(t *testing.T) {
	source := readACPFixture(t, "acp-client.zhex")
	if _, err := lang.CompileNativeSource("acp-client.zhex", source, nil); err != nil {
		t.Fatalf("client fixture must compile to native: %v", err)
	}
}

// #473 acp.request interpreted and native: a compiled Zhex scripted agent
// answers initialize, quota/status and session/list (Json.Null) and refuses
// anything else -32601; the same client source produces byte-identical
// output under the interpreter and compiled native.
const nativeACPRequestAgent = `use std/jsonrpc

word _result(id: jsonrpc.Id, value: Json) -> String
    jsonrpc.encode-result(id, value) try

word _respond(req: jsonrpc.Request)
    if req.method == "initialize"
        console.write(_result(req.id, json.parse("{\"protocolVersion\":1,\"agentCapabilities\":{}}") try) try + "\n")
    elif req.method == "quota/status"
        console.write(_result(req.id, json.parse("{\"plan\":\"pro\",\"remaining\":7}") try) try + "\n")
    elif req.method == "session/list"
        console.write(_result(req.id, Json.Null) try + "\n")
    else
        console.write(jsonrpc.encode-error(Option.Some(req.id), jsonrpc.RpcError(jsonrpc.method-not-found, "Method not found")) try + "\n")

for line in console.lines()
    match jsonrpc.parse(line) try
        case jsonrpc.Message.Request(req)
            _respond(req) try
        case _
            pass
`

const nativeACPRequestClient = `use std/acp

let client = acp.spawn(["AGENTBIN"], ".", "discard") try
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
`

func TestNativeACPRequestInterpretedAndNative(t *testing.T) {
	agentBinary := compileAndBuild(t, "acp-request-agent", nativeACPRequestAgent)
	source := strings.ReplaceAll(nativeACPRequestClient, "AGENTBIN", agentBinary)
	want := "{\"plan\":\"pro\",\"remaining\":7}\nnull\nacp-error -32601\ndone\n"
	out, diag, code := interpret(t, "acp-request-client", source, "")
	if code != 0 || diag != "" || out != want {
		t.Fatalf("interpreter = %d %q %q, want 0 %q %q", code, out, diag, want, "")
	}
	clientBinary := compileAndBuild(t, "acp-request-client", source)
	out, diag, code = runBinary(t, clientBinary, "")
	if code != 0 || diag != "" || out != want {
		t.Fatalf("native = %d %q %q, want 0 %q %q", code, out, diag, want, "")
	}
}
