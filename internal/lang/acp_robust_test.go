package lang

import (
	"io/fs"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"zhex/internal/zhexrt"
)

// #355 robustness: cancellation and drain, turn limits, protocol strictness,
// and shutdown, each against a scripted mock agent or a scripted client.

// acpScriptedAgent is the "script" helper mode: one mock agent whose
// behaviour on session/prompt and session/load is chosen by name.
func acpScriptedAgent(peer *acpPeer, script string) {
	if pidFile := os.Getenv("ZHEX_ACP_PID"); pidFile != "" {
		_ = os.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())), 0o600)
	}
	if script == "exit" {
		os.Exit(0)
	}
	chunk := func(text string) {
		peer.notify("session/update", map[string]any{"sessionId": "s", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": text}}})
	}
	permission := func() {
		peer.request(1, "session/request_permission", map[string]any{
			"sessionId": "s",
			"toolCall":  map[string]any{"toolCallId": "t"},
			"options":   []any{map[string]any{"optionId": "go", "name": "Go", "kind": "allow_once"}},
		})
	}
	read := func() {
		if !peer.readLine() {
			os.Exit(0)
		}
	}
	untilCancel := func() {
		for peer.method != "session/cancel" {
			read()
		}
	}
	for {
		if !peer.readLine() {
			if script == "stubborn" {
				time.Sleep(30 * time.Second)
			}
			os.Exit(0)
		}
		switch peer.method {
		case "initialize":
			peer.initializeReply()
		case "session/prompt":
			id := peer.id
			done := func(reason string) { peer.replyTo(id, map[string]any{"stopReason": reason}) }
			switch script {
			case "chatty":
				go func() {
					for {
						chunk("noise")
						time.Sleep(20 * time.Millisecond)
					}
				}()
			case "permission-after-cancel":
				untilCancel()
				permission()
				read()
				done("cancelled")
			case "update-then-permission":
				chunk("working")
				untilCancel()
				permission()
				read()
				done("cancelled")
			case "permission":
				permission()
				read()
				read()
				done("cancelled")
			case "big":
				chunk(strings.Repeat("x", 1_100_000))
				done("end_turn")
			case "garbage":
				_, _ = os.Stdout.WriteString("this is not json\n")
			case "hook":
				peer.request(1, "fs/read_text_file", map[string]any{"sessionId": "s", "path": "/a"})
				read()
				done("end_turn")
			}
		case "session/load":
			id := peer.id
			switch script {
			case "replay":
				chunk("one")
				chunk("two")
				peer.request(1, "fs/read_text_file", map[string]any{"sessionId": "s", "path": "/a"})
				read()
				permission()
				read()
				peer.replyTo(id, map[string]any{})
			case "load-cancel":
				untilCancel()
				permission()
				read()
				peer.replyTo(id, map[string]any{})
			}
		}
	}
}

const acpRobustHooks = `
word _print-update(update: acp.SessionUpdate) -> Unit
    print("update " + acp.update-kind(update))

word _allow(request: acp.PermissionRequest) -> acp.PermissionOutcome
    print("permission callback")
    acp.PermissionOutcome.Selected("go")

word _reverse(request: acp.ReverseRequest) -> acp.Reply
    print("reverse " + request.method)
    var fields: Map<String, Json> = {}
    fields = map.put(fields, "content", Json.Text("body"))
    acp.Reply.Ok(Json.Object(fields))

let onupd = _print-update _
let permit = _allow _
let onrev = _reverse _
`

const acpRobustPrompt = `let result = acp.prompt(client, "s", acp.text-prompt("hi"), onupd, permit, onrev) try
print("stop " + result.stop-reason)
`

const acpRobustLoad = `acp.load-session(client, "s", "/tmp", [], onupd, onrev) try
print("loaded")
`

func acpRobustSource(t *testing.T, script, spawnArgs, body string) (source, recv string) {
	t.Helper()
	recv = filepath.Join(t.TempDir(), "recv.log")
	t.Setenv("ZHEX_ACP_RECV", recv)
	t.Setenv("ZHEX_ACP_SCRIPT", script)
	return acpSource(t, "script", acpRobustHooks+`let client = acp.spawn(acp-argv, ".", "discard"`+spawnArgs+`) try
defer acp.close(client, 200)
acp.initialize(client, acp.client-capabilities(true)) try
`+body), recv
}

type acpRunning struct {
	cancel *zhexrt.Cancel
	out    *safeBuffer
	done   chan error
}

func acpStart(source string) acpRunning {
	r := acpRunning{cancel: zhexrt.NewCancel(), out: &safeBuffer{}, done: make(chan error, 1)}
	go func() {
		r.done <- RunWithModulesOptions("robust.zhex", source, strings.NewReader(""), r.out, RunOptions{Cancel: r.cancel}, nil)
	}()
	return r
}

func (r acpRunning) wait(t *testing.T) error {
	t.Helper()
	select {
	case err := <-r.done:
		return err
	// Well under std/acp's 30-second drain, so a second signal that stopped
	// ending the turn would still fail here.
	case <-time.After(15 * time.Second):
		t.Fatalf("the run did not finish; output:\n%.2000s", r.out.String())
		return nil
	}
}

func acpWaitText(t *testing.T, path, want string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(path); err == nil && strings.Contains(string(data), want) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %q in %s", want, path)
}

func acpCode(t *testing.T, err error, code string) {
	t.Helper()
	d, ok := err.(*diagnostic)
	if !ok || string(d.code) != code {
		t.Fatalf("diagnostic = %v, want code %s", err, code)
	}
}

func acpReceived(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestACPSecondCancelLeavesHungAgent(t *testing.T) {
	source, recv := acpRobustSource(t, "hang", "", acpRobustPrompt)
	r := acpStart(source)
	acpWaitText(t, recv, "session/prompt")
	r.cancel.Signal()
	acpWaitText(t, recv, "session/cancel")
	r.cancel.Signal()
	acpCode(t, r.wait(t), "cancelled")
}

// acpShortDrain swaps the embedded std for a copy whose cancel-drain
// deadline is short.
func acpShortDrain(t *testing.T) {
	t.Helper()
	swapped := fstest.MapFS{}
	entries, err := fs.ReadDir(stdFS, "std")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		data, err := fs.ReadFile(stdFS, "std/"+e.Name())
		if err != nil {
			t.Fatal(err)
		}
		data = []byte(strings.Replace(string(data), "const _cancel-drain-ms = 30_000", "const _cancel-drain-ms = 300", 1))
		swapped["std/"+e.Name()] = &fstest.MapFile{Data: data}
	}
	previous := stdSources
	stdSources = swapped
	t.Cleanup(func() { stdSources = previous })
}

func TestACPCancelDrainHasOverallDeadline(t *testing.T) {
	acpShortDrain(t)
	source, recv := acpRobustSource(t, "chatty", "", acpRobustPrompt)
	r := acpStart(source)
	acpWaitText(t, recv, "session/prompt")
	r.cancel.Signal()
	acpCode(t, r.wait(t), "cancelled")
}

func TestACPPermissionAfterCancelSignalIsCancelled(t *testing.T) {
	source, recv := acpRobustSource(t, "permission-after-cancel", "", acpRobustPrompt)
	r := acpStart(source)
	acpWaitText(t, recv, "session/prompt")
	r.cancel.Signal()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
	if r.out.String() != "stop cancelled\n" {
		t.Fatalf("output = %q", r.out.String())
	}
	if got := acpReceived(t, recv); !strings.Contains(got, `"outcome":{"outcome":"cancelled"}`) {
		t.Fatalf("wire:\n%s", got)
	}
}

func TestACPPermissionAfterCancelWordIsCancelled(t *testing.T) {
	// From on-update before the request, and from inside on-permission.
	for script, body := range map[string]string{
		"update-then-permission": `word _cancel-on-update(client: acp.Client, update: acp.SessionUpdate) -> Unit
    acp.cancel(client, "s") catch problem
        print("cancel failed")

let stopper = _cancel-on-update(client, _)
let result = acp.prompt(client, "s", acp.text-prompt("hi"), stopper, permit, onrev) try
print("stop " + result.stop-reason)
`,
		"permission": `word _cancel-on-permission(client: acp.Client, request: acp.PermissionRequest) -> acp.PermissionOutcome
    let sent = acp.cancel(client, "s") catch problem
        print("cancel failed")
    acp.PermissionOutcome.Selected("go")

let stopper = _cancel-on-permission(client, _)
let result = acp.prompt(client, "s", acp.text-prompt("hi"), onupd, stopper, onrev) try
print("stop " + result.stop-reason)
`,
	} {
		source, recv := acpRobustSource(t, script, "", body)
		r := acpStart(source)
		if err := r.wait(t); err != nil {
			t.Fatalf("%s: %v", script, err)
		}
		if r.out.String() != "stop cancelled\n" {
			t.Fatalf("%s: output = %q", script, r.out.String())
		}
		got := acpReceived(t, recv)
		if !strings.Contains(got, `"outcome":{"outcome":"cancelled"}`) || strings.Contains(got, "selected") || strings.Count(got, "session/cancel") != 1 {
			t.Fatalf("%s: wire:\n%s", script, got)
		}
	}
}

func TestACPLoadSessionReplaysUpdatesAndRequests(t *testing.T) {
	source, _ := acpRobustSource(t, "replay", "", acpRobustLoad)
	r := acpStart(source)
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
	want := "update agent_message_chunk\nupdate agent_message_chunk\nreverse fs/read_text_file\nreverse session/request_permission\nloaded\n"
	if r.out.String() != want {
		t.Fatalf("output = %q", r.out.String())
	}
}

func TestACPLoadSessionCancellationDrains(t *testing.T) {
	source, recv := acpRobustSource(t, "load-cancel", "", acpRobustLoad)
	r := acpStart(source)
	acpWaitText(t, recv, "session/load")
	r.cancel.Signal()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
	if r.out.String() != "loaded\n" {
		t.Fatalf("output = %q", r.out.String())
	}
	got := acpReceived(t, recv)
	if !strings.Contains(got, "session/cancel") || !strings.Contains(got, `"outcome":{"outcome":"cancelled"}`) {
		t.Fatalf("wire:\n%s", got)
	}
}

func TestACPDefaultLineCapTakesLargeMessages(t *testing.T) {
	source, _ := acpRobustSource(t, "big", "", acpRobustPrompt)
	r := acpStart(source)
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
	if r.out.String() != "update agent_message_chunk\nstop end_turn\n" {
		t.Fatalf("output = %.200q", r.out.String())
	}
}

func TestACPAbortedTurnSendsSessionCancel(t *testing.T) {
	for _, c := range []struct{ name, script, spawn, code, message string }{
		// The limit also covers the helper starting and answering the handshake.
		{"timeout", "hang", ", 3000", "process-io", "no line within"},
		{"too-large", "big", ", 0, 4096", "process-io", "max-bytes"},
		{"parse", "garbage", "", "json-syntax", ""},
	} {
		source, recv := acpRobustSource(t, c.script, c.spawn, acpRobustPrompt)
		err := acpStart(source).wait(t)
		acpCode(t, err, c.code)
		if !strings.Contains(err.Error(), c.message) {
			t.Fatalf("%s: %v", c.name, err)
		}
		acpWaitText(t, recv, "session/cancel")
	}
}

func TestACPClientUnencodableHookReplyAnswersInternalError(t *testing.T) {
	source, recv := acpRobustSource(t, "hook", "", `word _bad(request: acp.ReverseRequest) -> acp.Reply
    acp.Reply.Ok(Json.Number("nope"))

let bad = _bad _
let result = acp.prompt(client, "s", acp.text-prompt("hi"), onupd, permit, bad) try
print("stop " + result.stop-reason)
`)
	r := acpStart(source)
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
	if got := acpReceived(t, recv); !strings.Contains(got, "-32603") {
		t.Fatalf("wire:\n%s", got)
	}
}

func TestACPWriteToGoneAgentIsAgentExit(t *testing.T) {
	t.Setenv("ZHEX_ACP_SCRIPT", "exit")
	r := acpStart(acpSource(t, "script", `word _report(problem: Error)
    print(error.code(problem))
    match error.cause(problem)
        case Option.Some(cause)
            print(error.code(cause))
        case Option.None
            pass

word _handshake(client: acp.Client)
    let info = acp.initialize(client, acp.client-capabilities()) try
    print(info.agent-name)

let client = acp.spawn(acp-argv, ".", "discard") try
defer acp.close(client)
let status = proc.wait(client.child, 60000) try
_handshake(client) catch problem
    _report(problem)
`))
	if err := r.wait(t); err != nil {
		t.Fatalf("%v\n%s", err, r.out.String())
	}
	if r.out.String() != "acp-agent-exit\nprocess-io\n" {
		t.Fatalf("output = %q", r.out.String())
	}
}

func acpWaitDead(t *testing.T, pidFile string) {
	t.Helper()
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	if goruntime.GOOS == "windows" {
		return
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		process, err := os.FindProcess(pid)
		if err != nil || process.Signal(syscall.Signal(0)) != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("child %d is still running", pid)
}

// An agent that ignores end of input is killed, at once for a non-positive
// timeout and after the wait otherwise.
func TestACPCloseKillsStubbornAgent(t *testing.T) {
	for _, timeout := range []string{"0", "-1", "200"} {
		pidFile := filepath.Join(t.TempDir(), "pid")
		t.Setenv("ZHEX_ACP_PID", pidFile)
		t.Setenv("ZHEX_ACP_SCRIPT", "stubborn")
		source := acpSource(t, "script", `let client = acp.spawn(acp-argv, ".", "discard") try
acp.initialize(client, acp.client-capabilities()) try
acp.close(client, `+timeout+`)
print("closed")
`)
		r := acpStart(source)
		if err := r.wait(t); err != nil {
			t.Fatalf("close %s: %v", timeout, err)
		}
		acpWaitDead(t, pidFile)
	}
}

// ------------------------------------------------------------------ server ---

const acpInit = `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1}}
`

func TestACPServerDefaultsMissingClientCapabilities(t *testing.T) {
	out := runACPServer(t, acpInit, acpAgentFixture("a", "1", `let keep = 0`))
	if !strings.Contains(out, `"protocolVersion":1`) || strings.Contains(out, "error") {
		t.Fatalf("output = %s", out)
	}
}

func TestACPServerUnencodableReplyIsInternalError(t *testing.T) {
	fixture := strings.Replace(acpAgentFixture("a", "1", `let keep = 0`), `acp.Reply.Ok(acp.prompt-result("end_turn"))`, `acp.Reply.Ok(Json.Number("nope"))`, 1)
	script := acpInit + `{"jsonrpc":"2.0","id":7,"method":"session/prompt","params":{"sessionId":"s","prompt":[]}}
`
	out := runACPServer(t, script, fixture)
	if strings.Contains(out, "\n\n") || !strings.Contains(out, `-32603`) || !strings.Contains(out, `"id":7`) {
		t.Fatalf("output = %q", out)
	}
	bad := acpAgentFixture("a", "1", `caps-fields = map.put(caps-fields, "x", Json.Number("nope"))`)
	out = runACPServer(t, acpInit, bad)
	if strings.HasPrefix(out, "\n") || !strings.Contains(out, `-32603`) {
		t.Fatalf("initialize output = %q", out)
	}
}

func TestACPServerInvalidRequestKeepsId(t *testing.T) {
	out := runACPServer(t, `{"id":3,"method":"x"}
{"jsonrpc":"2.0","id":"abc","method":5}
nonsense
`, acpAgentFixture("a", "1", `let keep = 0`))
	lines, _ := acpSplitLines(t, out)
	if len(lines) != 3 ||
		!strings.Contains(lines[0], "-32600") || !strings.Contains(lines[0], `"id":3`) ||
		!strings.Contains(lines[1], "-32600") || !strings.Contains(lines[1], `"id":"abc"`) ||
		!strings.Contains(lines[2], "-32700") || !strings.Contains(lines[2], `"id":null`) {
		t.Fatalf("output = %s", out)
	}
}

// A line that is not UTF-8 is answered -32700 and skipped, both while serving
// and while a turn waits for the client's answer to a reverse request.
func TestACPServerSkipsLinesThatAreNotUTF8(t *testing.T) {
	fixture := acpAgentFixture("zhex-agent", "0.1.0", `let keep = 0`)
	fixture = strings.Replace(fixture, "let on-prompt = _on-prompt(_, _)", "let on-prompt = _on-permission-prompt(_, _)", 1) + "\n" + acpPermissionPromptFixture
	script := "\xff\xfe\n" + `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1}}
{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":"/tmp","mcpServers":[]}}
{"jsonrpc":"2.0","id":2,"method":"session/prompt","params":{"sessionId":"sess-1","prompt":[]}}
` + "\xff\n" + `{"jsonrpc":"2.0","result":{"outcome":{"outcome":"selected","optionId":"allow-once"}},"id":0}
`
	out := runACPServer(t, script, fixture)
	if strings.Count(out, "-32700") != 2 {
		t.Fatalf("want two parse errors:\n%s", out)
	}
	for _, want := range []string{"permission chosen allow-once", `"stopReason":"end_turn"`, "serve-done"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
}
