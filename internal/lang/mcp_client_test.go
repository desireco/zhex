package lang

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// std/mcp client over stdio (#354): against the Zhex fixture server, and
// against scripted Go mocks of a misbehaving one. Both run as this test
// binary through TestMCPHelperProcess.

func TestMCPHelperProcess(t *testing.T) {
	if os.Getenv("ZHEX_MCP_HELPER") != "1" {
		return
	}
	if pid := os.Getenv("ZHEX_MCP_PID"); pid != "" {
		_ = os.WriteFile(pid, []byte(strconv.Itoa(os.Getpid())), 0o600)
	}
	script := os.Getenv("ZHEX_MCP_SCRIPT")
	if script == "" {
		source := mcpFixture(t, "mcp-server.zhex")
		if err := RunWithModulesOptions("server.zhex", source, os.Stdin, os.Stdout, RunOptions{}, nil); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	mcpScripted(script, os.Getenv("ZHEX_MCP_RECV"))
}

// mcpScripted is a mock server whose behaviour on a request is chosen by
// name. Every line received is appended to recv.
func mcpScripted(script, recv string) {
	if script == "exit" {
		os.Exit(0)
	}
	log, _ := os.OpenFile(recv, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	in := bufio.NewReader(os.Stdin)
	listening := ""
	send := func(line string) { _, _ = os.Stdout.WriteString(line + "\n") }
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			if script == "stubborn" {
				time.Sleep(30 * time.Second)
			}
			os.Exit(0)
		}
		_, _ = log.WriteString(line)
		var msg struct {
			Method string `json:"method"`
			ID     any    `json:"id"`
		}
		_ = json.Unmarshal([]byte(line), &msg)
		if msg.ID == nil {
			continue
		}
		id, _ := json.Marshal(msg.ID)
		result := func(body string) {
			send(`{"jsonrpc":"2.0","id":` + string(id) + `,"result":` + body + `}`)
		}
		const discovered = `{"supportedVersions":["2026-07-28"],"capabilities":{}}`
		switch script {
		case "die":
			os.Exit(0)
		case "hang", "stubborn-hang":
		case "chatty":
			go func() {
				for {
					send(`{"jsonrpc":"2.0","method":"notifications/message","params":{}}`)
					time.Sleep(10 * time.Millisecond)
				}
			}()
		case "same-id":
			send(`{"jsonrpc":"2.0","id":` + string(id) + `,"method":"sampling/createMessage","params":{}}`)
			send(`{"jsonrpc":"2.0","id":999,"result":{"resultType":"nonsense"}}`)
			send(`{"jsonrpc":"2.0","id":"` + string(id) + `","result":{"resultType":"nonsense"}}`)
			result(discovered)
		case "stubborn", "no-result-type":
			result(discovered)
		case "bad-result-type":
			result(`{"resultType":"later","content":[]}`)
		case "uninvited-task":
			result(`{"resultType":"task","taskId":"t","status":"working"}`)
		case "version":
			send(`{"jsonrpc":"2.0","id":` + string(id) + `,"error":{"code":-32022,"message":"Unsupported protocol version","data":{"supported":["2027-01-01"]}}}`)
		case "null-id":
			send(`{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"Parse error"}}`)
		case "garbage":
			send(`not json`)
		case "big":
			result(`{"supportedVersions":["` + strings.Repeat("x", 4000) + `"],"capabilities":{}}`)
		case "strays":
			send(`{"jsonrpc":"2.0","id":999,"result":{}}`)
			send(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":77}}`)
			send(`{"jsonrpc":"2.0","method":"notifications/tools/list_changed","params":{"_meta":{"io.modelcontextprotocol/subscriptionId":88}}}`)
			result(discovered)
		case "flood":
			if msg.Method == "subscriptions/listen" {
				listening = string(id)
				send(`{"jsonrpc":"2.0","method":"notifications/subscriptions/acknowledged","params":{"_meta":{"io.modelcontextprotocol/subscriptionId":` + listening + `},"notifications":{}}}`)
				continue
			}
			tag := `"_meta":{"io.modelcontextprotocol/subscriptionId":` + listening + `}`
			for i := range 1200 {
				send(`{"jsonrpc":"2.0","method":"notifications/tools/list_changed","params":{"n":` + strconv.Itoa(i) + `,` + tag + `}}`)
			}
			result(discovered)
			send(`{"jsonrpc":"2.0","id":` + listening + `,"result":{"resultType":"complete",` + tag + `}}`)
		case "pages":
			result(`{"tools":[],"nextCursor":""}`)
		}
	}
}

// mcpClientSource is a client program whose `client` talks to this test
// binary; config is the text of extra ClientConfig arguments.
func mcpClientSource(t *testing.T, script, config, body string) (source, recv string) {
	t.Helper()
	recv = filepath.Join(t.TempDir(), "recv.log")
	t.Setenv("ZHEX_MCP_HELPER", "1")
	t.Setenv("ZHEX_MCP_SCRIPT", script)
	t.Setenv("ZHEX_MCP_RECV", recv)
	argv := `[` + strconv.Quote(os.Args[0]) + `, "-test.run=^TestMCPHelperProcess$"]`
	return "use std/mcp\nlet client = mcp.connect-stdio(" + argv + ", mcp.ClientConfig(" + config + "), \".\", \"inherit\") try\ndefer mcp.close(client, 10000)\n" + body, recv
}

// runMCPScript runs a client body to completion and returns its output.
func runMCPScript(t *testing.T, script, config, body string) (string, string) {
	t.Helper()
	source, recv := mcpClientSource(t, script, config, body)
	run := acpStart(source)
	if err := run.wait(t); err != nil {
		t.Fatalf("run: %v\noutput:\n%s", err, run.out.String())
	}
	return run.out.String(), recv
}

// mcpShowError prints what a discover came to; it may be repeated through
// its word, _discover.
const mcpShowError = `word _discover(client: mcp.Client)
    var failed = false
    let info = mcp.discover(client) catch problem
        print(error.code(problem))
        print(error.message(problem))
        let reason = error.detail(problem, "reason")
        if reason != ""
            print("reason " + reason)
        failed = true
        mcp.ServerInfo([""], Json.Null, Json.Null)
    if not failed
        print("discovered " + info.supported-versions[0])

_discover(client)
`

func TestMCPStdioClientDrivesZhexServer(t *testing.T) {
	source, _ := mcpClientSource(t, "", `capabilities: mcp.capabilities(true, false, true)`, mcpFixture(t, "mcp-client-body.zhex"))
	run := acpStart(source)
	if err := run.wait(t); err != nil {
		t.Fatalf("run: %v\noutput:\n%s", err, run.out.String())
	}
	wantOutput(t, run.out.String(), mcpFixture(t, "mcp-client.out"))
}

// Every way a child can go early is the same code.
func TestMCPStdioEarlyExitIsOneErrorCode(t *testing.T) {
	for _, script := range []string{"exit", "die"} {
		t.Run(script, func(t *testing.T) {
			out, _ := runMCPScript(t, script, "", mcpShowError+"_discover(client)\n")
			if !strings.HasPrefix(out, "mcp-protocol\n") {
				t.Fatalf("output = %q", out)
			}
		})
	}
	// Writing after the exit was noticed fails the same way.
	out, _ := runMCPScript(t, "die", "", `word _try(client: mcp.Client) -> Unit
    let info = mcp.discover(client) catch problem
        print(error.code(problem))
        mcp.ServerInfo([], Json.Null, Json.Null)

_try(client)
_try(client)
_try(client)
`)
	wantOutput(t, out, "mcp-protocol\nmcp-protocol\nmcp-protocol\n")
}

func TestMCPStdioCloseIsIdempotentAndKillsAStubbornChild(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("process liveness probe is Unix only")
	}
	pidFile := filepath.Join(t.TempDir(), "pid")
	t.Setenv("ZHEX_MCP_PID", pidFile)
	out, _ := runMCPScript(t, "stubborn", "", mcpShowError+`mcp.close(client, 100)
mcp.close(client, 100)
_discover(client)
`)
	wantOutput(t, out, "discovered 2026-07-28\nmcp-protocol\nthe client is closed\n")
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(string(data))
	deadline := time.Now().Add(20 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			t.Fatalf("child %d is still alive after close", pid)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A server request reusing the client's id, a stale response, and a text id
// are none of them the response; a client writes no response of its own.
func TestMCPStdioResponsesMatchByKindAndID(t *testing.T) {
	out, recv := runMCPScript(t, "same-id", "", mcpShowError)
	wantOutput(t, out, "discovered 2026-07-28\n")
	if got := acpReceived(t, recv); strings.Count(got, "\n") != 1 {
		t.Fatalf("the client wrote more than its request:\n%s", got)
	}
}

func TestMCPStdioResultTypes(t *testing.T) {
	out, _ := runMCPScript(t, "no-result-type", "", mcpShowError)
	wantOutput(t, out, "discovered 2026-07-28\n")
	call := `word _call(client: mcp.Client)
    var failed = false
    let result = mcp.call-tool(client, "t", Json.Object({})) catch problem
        print(error.code(problem))
        failed = true
        mcp.CallResult.Done(mcp.tool-text(""))
    if not failed
        print("accepted")

_call(client)
`
	for _, script := range []string{"bad-result-type", "uninvited-task"} {
		out, _ := runMCPScript(t, script, "", call)
		wantOutput(t, out, "mcp-protocol\n")
	}
}

func TestMCPStdioServerErrors(t *testing.T) {
	out, _ := runMCPScript(t, "version", "", mcpShowError)
	wantOutput(t, out, "mcp-rpc\nserver error -32022: Unsupported protocol version (server supports 2027-01-01)\n")
	out, _ = runMCPScript(t, "null-id", "", mcpShowError)
	wantOutput(t, out, "mcp-rpc\nserver error -32700: Parse error\n")
	out, _ = runMCPScript(t, "garbage", "", mcpShowError)
	wantOutput(t, out, "mcp-protocol\nthe server sent an invalid message\n")
}

func TestMCPStdioTimeoutAndLineCap(t *testing.T) {
	// A silent server: the host's own timeout, and the server is told.
	out, recv := runMCPScript(t, "hang", "timeout-ms: 1000", mcpShowError)
	if !strings.HasPrefix(out, "process-io\n") {
		t.Fatalf("output = %q", out)
	}
	acpWaitText(t, recv, `"notifications/cancelled"`)
	// A chatty one cannot hold the call past its deadline.
	out, recv = runMCPScript(t, "chatty", "timeout-ms: 1000", mcpShowError)
	if !strings.HasPrefix(out, "mcp-protocol\n") && !strings.HasPrefix(out, "process-io\n") {
		t.Fatalf("output = %q", out)
	}
	acpWaitText(t, recv, `"notifications/cancelled"`)
	out, _ = runMCPScript(t, "big", "max-bytes: 1000", mcpShowError)
	if !strings.HasPrefix(out, "process-io\n") {
		t.Fatalf("output = %q", out)
	}
}

func TestMCPStdioEndlessPaginationIsBounded(t *testing.T) {
	out, _ := runMCPScript(t, "pages", "", `word _list(client: mcp.Client)
    let tools = mcp.list-tools(client) catch problem
        print(error.message(problem))
        var none: List<mcp.Tool> = []
        none

_list(client)
`)
	wantOutput(t, out, "tools/list repeated a cursor\n")
}

// Each signal ends the call it blocks, the server is told, and a program
// that calls again is ended by the next one.
func TestMCPStdioEverySignalEndsABlockedCall(t *testing.T) {
	source, recv := mcpClientSource(t, "hang", "timeout-ms: 0", `word _blocked(client: mcp.Client, name: String) -> Unit
    let info = mcp.discover(client) catch problem
        print(name + " " + error.code(problem))
        mcp.ServerInfo([], Json.Null, Json.Null)

_blocked(client, "first")
_blocked(client, "second")
`)
	run := acpStart(source)
	acpWaitText(t, recv, `"id":1`)
	run.cancel.Signal()
	acpWaitText(t, recv, `"id":2`)
	run.cancel.Signal()
	if err := run.wait(t); err != nil {
		t.Fatalf("run: %v\noutput:\n%s", err, run.out.String())
	}
	wantOutput(t, run.out.String(), "first cancelled\nsecond cancelled\n")
	acpWaitText(t, recv, `"requestId":2`)
}
