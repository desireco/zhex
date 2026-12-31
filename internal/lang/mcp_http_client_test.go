package lang

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The std/mcp HTTP client against mock servers that misbehave (#354).

// runMCPHTTPClient runs a client body against url and returns its output.
func runMCPHTTPClient(t *testing.T, url, config, body string) string {
	t.Helper()
	source := "use std/mcp\nlet client = mcp.connect-http(" + strconv.Quote(url) + ", mcp.ClientConfig(" + config + ")) try\ndefer mcp.close(client)\n" + body
	run := acpStart(source)
	if err := run.wait(t); err != nil {
		t.Fatalf("run: %v\noutput:\n%s", err, run.out.String())
	}
	return run.out.String()
}

func mcpMock(t *testing.T, handle func(w http.ResponseWriter, r *http.Request, body string)) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		handle(w, r, string(data))
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func mcpJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

const mcpDiscovered = `{"jsonrpc":"2.0","id":1,"result":{"supportedVersions":["2026-07-28"],"capabilities":{}}}`

// A token goes to the configured URL only: a redirect is not followed.
func TestMCPHTTPTokenNeverFollowsARedirect(t *testing.T) {
	var elsewhere atomic.Int32
	other := mcpMock(t, func(w http.ResponseWriter, r *http.Request, body string) { elsewhere.Add(1) })
	url := mcpMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		if r.Header.Get("Authorization") != "Bearer s3cret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		http.Redirect(w, r, other, http.StatusTemporaryRedirect)
	})
	out := runMCPHTTPClient(t, url, `bearer-token: "s3cret"`, mcpShowError)
	wantOutput(t, out, "mcp-protocol\nthe server answered HTTP 307\n")
	if elsewhere.Load() != 0 {
		t.Fatal("the redirect was followed")
	}
}

func TestMCPHTTPTokenNeedsTLSOrLoopback(t *testing.T) {
	out := runMCP(t, `word _try(url: String)
    var failed = false
    let client = mcp.connect-http(url, mcp.ClientConfig(bearer-token: "s3cret")) catch problem
        print(error.code(problem) + " " + error.message(problem))
        failed = true
        var state: Map<String, Json> = {}
        mcp.Client(mcp.Transport.Http(""), mcp.ClientConfig(), [], [], state)
    if not failed
        print("connected")

_try("http://example.com/mcp")
_try("http://127.0.0.1.example.com/mcp")
_try("ftp://localhost/mcp")
_try("https://example.com:-1/mcp")
_try("https://example.com:70000/mcp")
_try("https://example.com/mcp")
_try("http://[::1]:9/mcp")
`)
	wantOutput(t, out, "mcp-auth a bearer token needs https or a loopback host\n"+
		"mcp-auth a bearer token needs https or a loopback host\n"+
		"mcp-protocol the endpoint must be an http or https URL\n"+
		"mcp-protocol the endpoint must be an http or https URL\n"+
		"mcp-protocol the endpoint must be an http or https URL\n"+
		"connected\nconnected\n")
}

// A server that echoes the token does not get it into an error message.
func TestMCPHTTPEchoedTokenIsRedacted(t *testing.T) {
	url := mcpMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		mcpJSON(w, 200, `{"jsonrpc":"2.0","id":1,"error":{"code":-32603,"message":"bad `+r.Header.Get("Authorization")+`"}}`)
	})
	out := runMCPHTTPClient(t, url, `bearer-token: "s3cret"`, mcpShowError)
	wantOutput(t, out, "mcp-rpc\nserver error -32603: bad Bearer [redacted]\n")
}

func TestMCPHTTPClientStatusAndBodyFailures(t *testing.T) {
	for _, c := range []struct {
		name, config, want string
		handle             func(w http.ResponseWriter)
	}{
		{"unauthorized", "", "mcp-auth\nthe server answered HTTP 401\n", func(w http.ResponseWriter) { w.WriteHeader(401) }},
		{"forbidden", "", "mcp-auth\nthe server answered HTTP 403\n", func(w http.ResponseWriter) { w.WriteHeader(403) }},
		{"bare", "", "mcp-protocol\nthe server answered HTTP 500\n", func(w http.ResponseWriter) { w.WriteHeader(500) }},
		{"wrong id", "", "mcp-protocol\nthe server answered HTTP 200\n", func(w http.ResponseWriter) {
			mcpJSON(w, 200, `{"jsonrpc":"2.0","id":9,"result":{}}`)
		}},
		{"error status", "", "mcp-rpc\nserver error -32020: Header mismatch\n", func(w http.ResponseWriter) {
			mcpJSON(w, 400, `{"jsonrpc":"2.0","id":1,"error":{"code":-32020,"message":"Header mismatch"}}`)
		}},
		{"oversized", "max-bytes: 100", "mcp-protocol\nthe body exceeds max-bytes\nreason too-large\n", func(w http.ResponseWriter) {
			mcpJSON(w, 200, strings.Repeat(" ", 200)+mcpDiscovered)
		}},
		{"invalid", "", "mcp-protocol\nthe server sent an invalid message\n", func(w http.ResponseWriter) { mcpJSON(w, 200, "secret{") }},
		{"cut stream", "", "mcp-protocol\nthe stream ended without a response to server/discover\n", func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/message\"}\n\n")
		}},
		{"oversized event", "max-bytes: 100", "mcp-protocol\na message exceeds max-bytes\nreason too-large\n", func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, strings.Repeat("data: xxxxxxxx\n", 40))
		}},
		{"oversized utf8 event", "max-bytes: 100", "mcp-protocol\na message exceeds max-bytes\nreason too-large\n", func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "text/event-stream")
			// 35 three-byte UTF-8 chars = 105 bytes (> 100), but only 42 chars with "data: " + "\n".
			_, _ = io.WriteString(w, "data: "+strings.Repeat("€", 35)+"\n\n")
		}},
		{"oversized comment", "max-bytes: 100", "mcp-protocol\na message exceeds max-bytes\nreason too-large\n", func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, ": "+strings.Repeat("x", 150)+"\n\ndata: "+mcpDiscovered+"\n\n")
		}},
		{"stream", "", "discovered 2026-07-28\n", func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			_, _ = io.WriteString(w, ": hello\r\n\r\ndata: "+mcpDiscovered+"\r\n\r\n")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			url := mcpMock(t, func(w http.ResponseWriter, r *http.Request, body string) { c.handle(w) })
			wantOutput(t, runMCPHTTPClient(t, url, c.config, mcpShowError), c.want)
		})
	}
}

// heartbeats writes comments until the client leaves, then records it.
func heartbeats(w http.ResponseWriter, r *http.Request, left *atomic.Int32) {
	w.Header().Set("Content-Type", "text/event-stream")
	flusher := w.(http.Flusher)
	for {
		if _, err := io.WriteString(w, ": keep-alive\n\n"); err != nil {
			break
		}
		flusher.Flush()
		select {
		case <-r.Context().Done():
			left.Add(1)
			return
		case <-time.After(5 * time.Millisecond):
		}
	}
	left.Add(1)
}

func waitCount(t *testing.T, count *atomic.Int32, want int32) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for count.Load() < want {
		if time.Now().After(deadline) {
			t.Fatalf("count = %d, want %d", count.Load(), want)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// Heartbeats do not extend a request's deadline, and giving up closes the
// stream, which is the cancellation signal.
func TestMCPHTTPHeartbeatsDoNotOutlastTheDeadline(t *testing.T) {
	var left atomic.Int32
	url := mcpMock(t, func(w http.ResponseWriter, r *http.Request, body string) { heartbeats(w, r, &left) })
	out := runMCPHTTPClient(t, url, "timeout-ms: 200", mcpShowError)
	// The last wait may expire in the host (net-read) or between lines.
	if !strings.HasPrefix(out, "net-read\n") && !strings.HasPrefix(out, "mcp-protocol\n") || !strings.Contains(out, "timed out") {
		t.Fatalf("output = %q", out)
	}
	waitCount(t, &left, 1)
}

// Each signal ends the blocked call and closes its stream.
func TestMCPHTTPEverySignalEndsABlockedCall(t *testing.T) {
	var arrived, left atomic.Int32
	url := mcpMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		arrived.Add(1)
		heartbeats(w, r, &left)
	})
	source := "use std/mcp\nlet client = mcp.connect-http(" + strconv.Quote(url) + ", mcp.ClientConfig(timeout-ms: 0)) try\n" + mcpShowError + "_discover(client)\n"
	run := acpStart(source)
	waitCount(t, &arrived, 1)
	run.cancel.Signal()
	waitCount(t, &arrived, 2)
	run.cancel.Signal()
	if err := run.wait(t); err != nil {
		t.Fatalf("run: %v\n%s", err, run.out.String())
	}
	if got := run.out.String(); strings.Count(got, "cancelled\n") < 2 {
		t.Fatalf("output = %q", got)
	}
	waitCount(t, &left, 2)
}

// The client sends Mcp-Param headers from the listed schema, encodes what a
// header cannot carry, and leaves out a tool whose annotations are invalid.
func TestMCPHTTPClientMirrorsParameters(t *testing.T) {
	const tools = `{"tools":[
		{"name":"q","inputSchema":{"type":"object","properties":{"a":{"type":"string","x-mcp-header":"A"},"b":{"type":"string","x-mcp-header":"B"},"c":{"type":"string","x-mcp-header":"C"},"d":{"type":"integer","x-mcp-header":"D"}}}},
		{"name":"nested-in-items","inputSchema":{"type":"object","properties":{"a":{"type":"array","items":{"type":"string","x-mcp-header":"A"}}}}},
		{"name":"number","inputSchema":{"type":"object","properties":{"a":{"type":"number","x-mcp-header":"A"}}}},
		{"name":"twice","inputSchema":{"type":"object","properties":{"a":{"type":"string","x-mcp-header":"A"},"b":{"type":"string","x-mcp-header":"a"}}}},
		{"name":"spaced","inputSchema":{"type":"object","properties":{"a":{"type":"string","x-mcp-header":"a b"}}}}]}`
	var seen atomic.Value
	url := mcpMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		id := body[strings.LastIndex(body, `"id":`)+5 : len(body)-1]
		if r.Header.Get("Mcp-Method") == "tools/list" {
			mcpJSON(w, 200, `{"jsonrpc":"2.0","id":`+id+`,"result":`+tools+`}`)
			return
		}
		seen.Store(strings.Join([]string{r.Header.Get("Mcp-Name"), r.Header.Get("Mcp-Param-A"), r.Header.Get("Mcp-Param-B"), r.Header.Get("Mcp-Param-C"), r.Header.Get("Mcp-Param-D")}, "|"))
		mcpJSON(w, 200, `{"jsonrpc":"2.0","id":`+id+`,"result":{"content":[]}}`)
	})
	out := runMCPHTTPClient(t, url, "", `for tool in mcp.list-tools(client) try
    print(tool.name)
let result = mcp.call-tool(client, "q", json.parse("{\"a\":\"Hello, \u4e16\u754c\",\"b\":\" padded \",\"c\":\"=?base64?literal?=\",\"d\":-7}") try) try
`)
	wantOutput(t, out, "q\n")
	want := "q|=?base64?SGVsbG8sIOS4lueVjA==?=|=?base64?IHBhZGRlZCA=?=|=?base64?PT9iYXNlNjQ/bGl0ZXJhbD89?=|-7"
	if seen.Load() != want {
		t.Fatalf("headers = %q, want %q", seen.Load(), want)
	}
}

// A HeaderMismatch on tools/call lists the tools and retries once.
func TestMCPHTTPHeaderMismatchRetriesOnce(t *testing.T) {
	var calls, lists atomic.Int32
	url := mcpMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		id := body[strings.LastIndex(body, `"id":`)+5 : len(body)-1]
		if r.Header.Get("Mcp-Method") == "tools/list" {
			lists.Add(1)
			mcpJSON(w, 200, `{"jsonrpc":"2.0","id":`+id+`,"result":{"tools":[{"name":"q","inputSchema":{"type":"object","properties":{"a":{"type":"string","x-mcp-header":"A"}}}}]}}`)
			return
		}
		calls.Add(1)
		if r.Header.Get("Mcp-Param-A") == "" {
			mcpJSON(w, 400, `{"jsonrpc":"2.0","id":`+id+`,"error":{"code":-32020,"message":"Header mismatch"}}`)
			return
		}
		mcpJSON(w, 200, `{"jsonrpc":"2.0","id":`+id+`,"result":{"content":[]}}`)
	})
	out := runMCPHTTPClient(t, url, "", `let result = mcp.call-tool(client, "q", json.parse("{\"a\":\"x\"}") try) try
print("called")
`)
	wantOutput(t, out, "called\n")
	if calls.Load() != 2 || lists.Load() != 1 {
		t.Fatalf("calls = %d, lists = %d", calls.Load(), lists.Load())
	}
}

// A subscription read that times out loses nothing, and a stream that ends
// without a result is an error.
func TestMCPHTTPSubscriptionReads(t *testing.T) {
	release := make(chan struct{})
	url := mcpMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		tag := `"_meta":{"io.modelcontextprotocol/subscriptionId":1}`
		_, _ = io.WriteString(w, `data: {"jsonrpc":"2.0","method":"notifications/subscriptions/acknowledged","params":{`+tag+`,"notifications":{}}}`+"\n\n")
		_, _ = io.WriteString(w, "data: {\"jsonrpc\":\"2.0\",\"method\":\"n\",\n")
		flusher.Flush()
		<-release
		_, _ = io.WriteString(w, "data: \"params\":{"+tag+"}}\n\n")
	})
	source := "use std/mcp\nlet client = mcp.connect-http(" + strconv.Quote(url) + ") try\n" + `let sub = mcp.listen(client, mcp.Filter(tools: true)) try
word _next(client: mcp.Client, sub: mcp.Subscription, timeout-ms: Int)
    var failed = false
    let event = mcp.next-event(client, sub, timeout-ms) catch problem
        print(error.code(problem))
        failed = true
        Option.None
    if not failed
        match event
            case Option.Some(found)
                print("event " + found.method)
            case Option.None
                print("ended")

_next(client, sub, 100)
file.write("x", "` + t.TempDir() + `/x") try
_next(client, sub, 5000)
_next(client, sub, 5000)
_next(client, sub, 5000)
`
	run := acpStart(source)
	deadline := time.Now().Add(20 * time.Second)
	for !strings.Contains(run.out.String(), "net-read") {
		if time.Now().After(deadline) {
			t.Fatalf("no timeout: %q", run.out.String())
		}
		time.Sleep(2 * time.Millisecond)
	}
	close(release)
	if err := run.wait(t); err != nil {
		t.Fatalf("run: %v\n%s", err, run.out.String())
	}
	wantOutput(t, run.out.String(), "net-read\nevent n\nmcp-protocol\nended\n")
}
