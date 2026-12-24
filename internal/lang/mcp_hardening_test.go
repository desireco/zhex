package lang

import (
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"
)

// Regression tests from the review of std/mcp (#354): inputs that froze or
// stopped a program, discovery reaching where it should not, and
// protections that no other test would notice losing.

// mcpProbes swaps the embedded std for a copy whose std/mcp also has the
// given words, so a test can call what the module keeps private.
func mcpProbes(t *testing.T, words string) {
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
		if e.Name() == "mcp.zhex" {
			data = append(data, []byte("\n"+words)...)
		}
		swapped["std/"+e.Name()] = &fstest.MapFile{Data: data}
	}
	previous := stdSources
	stdSources = swapped
	t.Cleanup(func() { stdSources = previous })
}

// within fails the test unless f returns in the bound, which is far above
// what linear work on these inputs takes.
func within(t *testing.T, bound time.Duration, f func()) {
	t.Helper()
	started := time.Now()
	f()
	if took := time.Since(started); took > bound {
		t.Fatalf("took %v, want under %v", took, bound)
	}
}

// --- 1: scans are linear and capped -------------------------------------

func TestMCPHTTPHugeHeadersAreCheap(t *testing.T) {
	s := startMCPHTTP(t)
	huge := strings.Repeat("a", 90_000)
	call := mcpLine("1", "tools/call", `"name":"`+huge+`"`, mcpBareMeta)
	within(t, 8*time.Second, func() {
		wantReply(t, "huge name", mcpRequest(t, "POST", s.url, call), 400, "Mcp-Name is too long")
	})
	short := mcpLine("1", "tools/call", `"name":"echo"`, mcpBareMeta)
	within(t, 8*time.Second, func() {
		wantReply(t, "huge header", mcpRequest(t, "POST", s.url, short, "Mcp-Name", strings.Repeat("a", 400_000)), 400, "Mcp-Name is too long")
	})
}

func TestMCPHugeValuesAreCheap(t *testing.T) {
	mcpProbes(t, `word probe-header(value: String) -> Int
    text.length(_header-value(value))

word probe-token(value: String) -> Bool
    _token(value)

word probe-challenge(value: String) -> Int
    list.length(map.keys(_parse-challenge(value)))
`)
	within(t, 20*time.Second, func() {
		got := runMCP(t, `var big = "abcdefghij"
for _ in range(0, 16)
    big = big + big
print(mcp.probe-header(big))
print(mcp.probe-token(big))
print(mcp.probe-challenge("Bearer a=\"" + big + "\""))
print(mcp.probe-challenge("Bearer " + big))
`)
		wantOutput(t, got, "655360\nfalse\n0\n0\n")
	})
}

// --- 2: a server cannot run the client into a collection limit ----------

const mcpListTools = `word _list(client: mcp.Client)
    let tools = mcp.list-tools(client) catch problem
        print(error.code(problem))
        print(error.message(problem))
        var none: List<mcp.Tool> = []
        none

_list(client)
`

func mcpRequestID(body string) string {
	return body[strings.LastIndex(body, `"id":`)+5 : len(body)-1]
}

func TestMCPHostileListings(t *testing.T) {
	var page atomic.Int32
	for _, c := range []struct {
		name, config, want string
		result             func() string
	}{
		{"too many items", "", "mcp-protocol\ntools/list returned too many items\n", func() string {
			return `{"tools":[` + strings.Repeat("0,", 600_000) + `0],"nextCursor":"` + strconv.Itoa(int(page.Add(1))) + `"}`
		}},
		{"repeated cursor", "", "mcp-protocol\ntools/list repeated a cursor\n", func() string {
			return `{"tools":[],"nextCursor":"again"}`
		}},
		{"one deadline", "timeout-ms: 300", "mcp-protocol\ntools/list timed out\n", func() string {
			time.Sleep(40 * time.Millisecond)
			return `{"tools":[],"nextCursor":"` + strconv.Itoa(int(page.Add(1))) + `"}`
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			url := mcpMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
				mcpJSON(w, 200, `{"jsonrpc":"2.0","id":`+mcpRequestID(body)+`,"result":`+c.result()+`}`)
			})
			out := runMCPHTTPClient(t, url, c.config, mcpListTools)
			// The deadline may pass inside the last page instead.
			if c.name == "one deadline" && strings.Contains(out, "timed out") {
				return
			}
			wantOutput(t, out, c.want)
		})
	}
}

func TestMCPHostileEventLines(t *testing.T) {
	url := mcpMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, strings.Repeat("data:\n", 1_100_000))
	})
	out := runMCPHTTPClient(t, url, "", mcpShowError)
	wantOutput(t, out, "mcp-protocol\na message has too many lines\n")
}

// --- 3: discovery does not reach inside a network -----------------------

func TestMCPDiscoveryRefusesInternalAddresses(t *testing.T) {
	mcpProbes(t, `word probe-reachable(url: String, local: Bool) -> Bool
    _reachable(url, local)

word probe-document(source: String) -> Json
    json.parse(source) catch problem
        Json.Null

word probe-issuer(source: String, resource: String) -> String
    var failed = ""
    let document = probe-document(source)
    let issuer = _decode-resource-metadata(document, [resource]) catch problem
        failed = error.message(problem)
        ""
    failed + issuer
`)
	refused := []string{
		"http://127.0.0.1/", "http://localhost/", "http://example.com/",
		"https://127.0.0.1/", "https://127.9.9.9/", "https://localhost/", "https://LOCALHOST./", "https://a.localhost/",
		"https://127.0.0.0000000000001/", "https://127.0000000000001/", "https://0x000000000007f000001/", "https://0x0000000000000a9fea9fe/",
		"https://127.0000000000000.0.1/", "https://00000000000000000177.0.0.1/",
		"https://127.1/", "https://2130706433/", "https://0x7f000001/", "https://0x7f.0.0.1/", "https://0177.0.0.1/", "https://127.0.0.1./",
		"https://0/", "https://0.0.0.0/", "https://10.1.2.3/", "https://172.16.0.1/", "https://172.31.255.255/", "https://192.168.1.1/",
		"https://169.254.169.254/", "https://100.64.0.1/", "https://224.0.0.1/", "https://255.255.255.255/",
		"https://4294967296/", "https://1.2.3.4.5/", "https://08/",
		"https://[::1]/", "https://[::]/", "https://[0:0:0:0:0:0:0:1]/", "https://[fe80::1]/", "https://[fc00::1]/", "https://[fd12:3456::1]/",
		"https://[::ffff:127.0.0.1]/", "https://[::ffff:7f00:1]/", "https://[::ffff:a9fe:a9fe]/", "https://[::127.0.0.1]/",
		"https://[64:ff9b::a9fe:a9fe]/", "https://[2002:7f00:1::]/", "https://[ff02::1]/", "https://[fe80::1%25eth0]/", "https://[zz::1]/",
		"https://%31%32%37.0.0.1/", "https://\uff11\uff12\uff17.0.0.1/", "https://a b/", `https://a\b/`,
	}
	allowed := []string{
		"https://auth.example.com/", "https://auth.example.com:8443/x", "https://8.8.8.8/", "https://172.32.0.1/",
		"https://[2001:4860:4860::8888]/", "https://[::ffff:8.8.8.8]/", "https://face.example/", "https://123.example/",
	}
	var program strings.Builder
	var want strings.Builder
	for _, url := range refused {
		program.WriteString("print(mcp.probe-reachable(" + strconv.QuoteToASCII(url) + ", false))\n")
		want.WriteString("false\n")
	}
	for _, url := range allowed {
		program.WriteString("print(mcp.probe-reachable(" + strconv.Quote(url) + ", false))\n")
		want.WriteString("true\n")
	}
	// A loopback server may name loopback http, and nothing else in clear.
	for url, ok := range map[string]string{"http://127.0.0.1:1/": "true", "http://[::1]/": "true", "http://10.0.0.1/": "false", "https://10.0.0.1/": "true"} {
		program.WriteString("print(mcp.probe-reachable(" + strconv.Quote(url) + ", true))\n")
		want.WriteString(ok + "\n")
	}
	for issuer, ok := range map[string]string{
		"https://auth.example.com/t":  "https://auth.example.com/t",
		"https://auth.example.com?a":  "the authorization server issuer must not have a query or fragment",
		"https://auth.example.com/#a": "the authorization server issuer must not have a query or fragment",
		"http://127.0.0.1:9":          "the authorization server is not a public https address",
		"https://169.254.169.254":     "the authorization server is not a public https address",
	} {
		document := `{"resource":"https://mcp.example.com/mcp","authorization_servers":["` + issuer + `"]}`
		program.WriteString("print(mcp.probe-issuer(" + strconv.Quote(document) + ", \"https://mcp.example.com/mcp\"))\n")
		want.WriteString(ok + "\n")
	}
	wantOutput(t, runMCP(t, program.String()), want.String())
}

// --- 4: a bad line does not end the stdio server ------------------------

func TestMCPServerSurvivesNonUTF8Input(t *testing.T) {
	replies := serveMCP(t, "\xff\xfe secret", mcpLine("2", "server/discover", "", mcpBareMeta))
	if len(replies) != 2 {
		t.Fatalf("replies = %v", replies)
	}
	wantAt(t, replies[0], float64(-32700), "error", "code")
	wantAt(t, replies[0], nil, "id")
	wantAt(t, replies[1], float64(2), "id")
}

// --- 5, 6: deadlines and close over HTTP --------------------------------

func TestMCPHTTPTrickleCannotOutlastTheDeadline(t *testing.T) {
	url := mcpMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		w.Header().Set("Content-Type", "text/event-stream")
		for r.Context().Err() == nil {
			if _, err := io.WriteString(w, "x"); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			time.Sleep(10 * time.Millisecond)
		}
	})
	out := runMCPHTTPClient(t, url, "timeout-ms: 300", mcpShowError)
	if !strings.Contains(out, "timed out") || !strings.Contains(out, "\nreason timeout\n") {
		t.Fatalf("output = %q", out)
	}
}

// Lines and characters split across chunks arrive whole.
func TestMCPHTTPEventsSplitAnywhere(t *testing.T) {
	url := mcpMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		w.Header().Set("Content-Type", "text/event-stream")
		event := ": c\r\ndata: {\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"supportedVersions\":[\"2026-07-28\"],\r\ndata: \"capabilities\":{},\"instructions\":\"h\u00e9\u4e16\U0001F600\"}}\r\n\r\n"
		for i := range len(event) {
			_, _ = w.Write([]byte{event[i]})
			w.(http.Flusher).Flush()
		}
	})
	out := runMCPHTTPClient(t, url, "", "print((mcp.discover(client) try).instructions)\n")
	wantOutput(t, out, "h\u00e9\u4e16\U0001F600\n")
}

func TestMCPHTTPCloseClosesSubscriptions(t *testing.T) {
	var left atomic.Int32
	url := mcpMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"jsonrpc":"2.0","method":"notifications/subscriptions/acknowledged","params":{"_meta":{"io.modelcontextprotocol/subscriptionId":`+mcpRequestID(body)+`},"notifications":{}}}`+"\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		left.Add(1)
	})
	release := filepath.Join(t.TempDir(), "release")
	source := "use std/mcp\nlet client = mcp.connect-http(" + strconv.Quote(url) + ") try\n" + `let one = mcp.listen(client, mcp.Filter(tools: true)) try
let two = mcp.listen(client, mcp.Filter(tools: true)) try
mcp.close(client)
mcp.close(client)
while not file.exists(` + strconv.Quote(release) + `)
    let slept = duration.sleep(duration.from-milliseconds(5)) catch problem
        print("")
`
	run := acpStart(source)
	waitCount(t, &left, 2)
	mustWrite(t, release)
	if err := run.wait(t); err != nil {
		t.Fatalf("run: %v\n%s", err, run.out.String())
	}
}

// --- 7, 8: server text in messages --------------------------------------

func TestMCPHTTPServerTextIsCleaned(t *testing.T) {
	url := mcpMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		mcpJSON(w, 200, `{"jsonrpc":"2.0","id":`+mcpRequestID(body)+`,"result":{"tools":[{"name":"a\u001b[31m\n\u202eb s3cret `+strings.Repeat("z", 500)+`","inputSchema":{"type":"object","properties":{"a":{"type":"number","x-mcp-header":"A"}}}}]}}`)
	})
	var stderr safeBuffer
	source := "use std/mcp\nlet client = mcp.connect-http(" + strconv.Quote(url) + ", mcp.ClientConfig(bearer-token: \"s3cret\")) try\n" + mcpListTools
	var out safeBuffer
	if err := RunWithModulesOptions("t.zhex", source, strings.NewReader(""), &out, RunOptions{Diagnostics: &stderr}, nil); err != nil {
		t.Fatal(err)
	}
	got := stderr.String()
	if strings.Contains(got, "s3cret") || strings.ContainsAny(got[:len(got)-1], "\x1b\n\u202e") || len(got) > 200 || !strings.Contains(got, "[redacted]") {
		t.Fatalf("warning = %q", got)
	}
}

func TestMCPHTTPRedactionKeepsErrorData(t *testing.T) {
	url := mcpMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		mcpJSON(w, 400, `{"jsonrpc":"2.0","id":1,"error":{"code":-32022,"message":"no s3cret","data":{"supported":["2027-01-01","s3cret"]}}}`)
	})
	out := runMCPHTTPClient(t, url, `bearer-token: "s3cret"`, mcpShowError)
	wantOutput(t, out, "mcp-rpc\nserver error -32022: no [redacted] (server supports 2027-01-01, [redacted])\n")
}

// --- 9, 10, 11 ----------------------------------------------------------

func TestMCPHTTPStringParamsCompareExactly(t *testing.T) {
	s := startMCPHTTP(t)
	call := mcpLine("1", "tools/call", `"name":"route","arguments":{"region":"42"}`, mcpBareMeta)
	wantReply(t, "exact", mcpRequest(t, "POST", s.url, call, "Mcp-Param-Region", "42"), 200, "routed 42")
	wantReply(t, "not numeric", mcpRequest(t, "POST", s.url, call, "Mcp-Param-Region", "42.0"), 400, `"code":-32020`)
	name := mcpLine("1", "tools/call", `"name":"echo"`, mcpBareMeta)
	wantReply(t, "name", mcpRequest(t, "POST", s.url, name, "Mcp-Name", "echo.0"), 400, `"code":-32020`)
}

func TestMCPHTTPStreamsAskProxiesNotToBuffer(t *testing.T) {
	s := startMCPHTTP(t, "MCP_STREAM", "1")
	got := mcpRequest(t, "POST", s.url, mcpLine("1", "tools/list", "", mcpBareMeta))
	if got.header.Get("Content-Type") != "text/event-stream" || got.header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("headers = %v", got.header)
	}
	response := mcpStreamRequest(t, s.url, mcpLine("1", "subscriptions/listen", `"notifications":{}`, mcpBareMeta), "")
	if response.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("headers = %v", response.Header)
	}
}

func TestMCPHTTPAuthorizeNeedsAnAuthorizationServer(t *testing.T) {
	got := runMCP(t, `use std/http

word _gate(token: String) -> Bool
    false

let listener = mcp.listen-http() try
let options = mcp.HttpOptions(authorize: Option.Some(_gate(_)))
let served = mcp.serve-http(mcp.server("s", "1"), listener, options) catch problem
    print(error.code(problem) + " " + error.message(problem))
`)
	wantOutput(t, got, "mcp-auth authorize needs authorization-servers\n")
}

func TestMCPRequestIDsUseNoStorage(t *testing.T) {
	out, recv := runMCPScript(t, "no-result-type", "", `word _three(client: mcp.Client)
    for _ in range(0, 3)
        let info = mcp.discover(client) try

_three(client) try
print(list.length(client.ids))
print(list.length(map.keys(client.state)))
`)
	wantOutput(t, out, "1\n0\n")
	if got := acpReceived(t, recv); !strings.Contains(got, `"id":3`) {
		t.Fatalf("requests:\n%s", got)
	}
}

func TestMCPServerBoundsSubscriptionFilters(t *testing.T) {
	many := strings.Repeat(`"memo://a",`, 1000) + `"memo://a"`
	long := `"` + strings.Repeat("u", 9000) + `"`
	var lines []string
	for _, filter := range []string{`"resourceSubscriptions":[` + many + `]`, `"resourceSubscriptions":[` + long + `]`, `"resourceSubscriptions":[1]`, `"taskIds":[` + many + `]`} {
		lines = append(lines, mcpLine("1", "subscriptions/listen", `"notifications":{`+filter+`}`, mcpMeta))
	}
	for i, reply := range serveMCP(t, lines...) {
		if at(reply, "error", "code") != float64(-32602) {
			t.Errorf("filter %d: %v", i, reply)
		}
	}
}

// --- 12: protections no other test notices ------------------------------

func TestMCPHTTPDefaultListenIsLoopbackOnly(t *testing.T) {
	if goruntime.GOOS != "linux" {
		t.Skip("needs a second loopback address")
	}
	s := startMCPHTTP(t)
	port := s.url[strings.LastIndex(s.url, ":")+1 : strings.LastIndex(s.url, "/")]
	// A listener on every address would hold this one too.
	other, err := net.Listen("tcp4", "127.0.0.2:"+port)
	if err != nil {
		t.Fatalf("the server is not bound to 127.0.0.1 alone: %v", err)
	}
	_ = other.Close()
}

func TestMCPHTTPNextEventRedactsTheToken(t *testing.T) {
	url := mcpMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		id := mcpRequestID(body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"jsonrpc":"2.0","method":"notifications/subscriptions/acknowledged","params":{"_meta":{"io.modelcontextprotocol/subscriptionId":`+id+`},"notifications":{}}}`+"\n\n")
		_, _ = io.WriteString(w, `data: {"jsonrpc":"2.0","id":`+id+`,"error":{"code":-32603,"message":"bad s3cret"}}`+"\n\n")
	})
	out := runMCPHTTPClient(t, url, `bearer-token: "s3cret"`, `let sub = mcp.listen(client, mcp.Filter(tools: true)) try
word _next(client: mcp.Client, sub: mcp.Subscription)
    let event = mcp.next-event(client, sub) catch problem
        print(error.message(problem))
        Option.None

_next(client, sub)
`)
	wantOutput(t, out, "server error -32603: bad [redacted]\n")
}

func TestMCPHTTPMatchesResponseAndProgressIDs(t *testing.T) {
	url := mcpMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		w.Header().Set("Content-Type", "text/event-stream")
		id := mcpRequestID(body)
		for _, message := range []string{
			`"method":"notifications/progress","params":{"progressToken":999,"progress":1}`,
			`"method":"notifications/progress","params":{"progressToken":` + id + `,"progress":2}`,
			`"id":999,"result":{"content":[{"type":"text","text":"wrong"}]}`,
			`"id":` + id + `,"result":{"content":[{"type":"text","text":"right"}]}`,
		} {
			_, _ = io.WriteString(w, `data: {"jsonrpc":"2.0",`+message+"}\n\n")
		}
	})
	out := runMCPHTTPClient(t, url, "", `word _progress(params: Json) -> Unit
    let line = json.encode(params) catch problem
        "?"
    print(line)

match mcp.call-tool(client, "t", json.parse("{}") try, Option.None, Option.Some(_progress(_))) try
    case mcp.CallResult.Done(result)
        print(json.encode(Json.List(result.content)) try)
    case _
        print("other")
`)
	wantOutput(t, out, "{\"progressToken\":1,\"progress\":2}\n[{\"type\":\"text\",\"text\":\"right\"}]\n")
}

// A new subscription finds the streams whose clients left, so they cannot
// fill the server up.
func TestMCPHTTPDeadSubscriptionsArePruned(t *testing.T) {
	s := startMCPHTTP(t)
	listen := mcpLine("1", "subscriptions/listen", `"notifications":{}`, mcpBareMeta)
	for range 64 {
		response := mcpStreamRequest(t, s.url, listen, "")
		readEvent(t, response.Body)
		_ = response.Body.Close()
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		response := mcpStreamRequest(t, s.url, listen, "")
		event := readEvent(t, response.Body)
		_ = response.Body.Close()
		if strings.Contains(event, "acknowledged") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("still full: %q", event)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A client keeps at most 1000 unread notifications.
func TestMCPStdioInboxIsBounded(t *testing.T) {
	out, _ := runMCPScript(t, "flood", "", `word _count(client: mcp.Client)
    let sub = mcp.listen(client, mcp.Filter(tools: true)) try
    let info = mcp.discover(client) try
    var seen = 0
    var first = ""
    var open = true
    while open
        match mcp.next-event(client, sub) try
            case Option.Some(event)
                if seen == 0
                    first = json.encode(event.params) try
                seen = seen + 1
            case Option.None
                open = false
    print(seen)
    print(text.contains(first, "\"n\":200,"))

_count(client) try
`)
	wantOutput(t, out, "1000\ntrue\n")
}

// Once the client is gone the response is not written.
func TestMCPHTTPNoFinalSendAfterTheClientLeft(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "gone")
	trace := &safeBuffer{}
	s := startMCPHTTPTraced(t, trace)
	call := mcpLine("1", "tools/call", `"name":"until-gone","arguments":{"mark":`+strconv.Quote(mark)+`}`, mcpProgressMeta)
	response := mcpStreamRequest(t, s.url, call, "until-gone")
	readEvent(t, response.Body)
	_ = response.Body.Close()
	acpWaitText(t, mark, "gone")
	wantReply(t, "next", mcpRequest(t, "POST", s.url, mcpLine("2", "tools/list", "", mcpBareMeta)), 200, `"tools"`)
	s.stop(t)
	// The handler's answer reaches _send-answer; nothing may be written from
	// there on for this request.
	writes, answering, answered := 0, false, false
	for _, line := range strings.Split(trace.String(), "\n") {
		call := strings.Contains(line, `"event":"word-call"`)
		switch {
		case strings.Contains(line, `"word":"mcp._send-answer"`):
			if call && strings.Contains(line, "stopped") {
				answering, answered = true, true
			} else {
				answering = false
			}
		case call && strings.Contains(line, `"word":"sse.write"`):
			writes++
			if answering {
				t.Fatalf("the response was written to a client that left: %s", line)
			}
		}
	}
	if writes == 0 || !answered {
		t.Fatalf("the trace shows %d writes, answered %v", writes, answered)
	}
}

func mustWrite(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("go"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// mcpDecoders gives the private decoders and builders their old public
// names, so the unit tests can call them.
func mcpDecoders(t *testing.T) {
	t.Helper()
	var words strings.Builder
	for _, w := range []struct{ name, params, args, result string }{
		{"decode-server-info", "a: Json", "a", "ServerInfo"},
		{"decode-tool", "a: Json", "a", "Tool"},
		{"decode-tool-result", "a: Json", "a", "ToolResult"},
		{"decode-resource", "a: Json", "a", "Resource"},
		{"decode-prompt", "a: Json", "a", "Prompt"},
		{"decode-input-required", "a: Json", "a", "InputRequired"},
		{"decode-task", "a: Json", "a", "Task"},
	} {
		words.WriteString("word " + w.name + "(" + w.params + ") -> Result<" + w.result + ", Error>\n    ok(_" + w.name + "(" + w.args + ") try)\n\n")
	}
	words.WriteString(`word task-json(a: Task) -> Json
    _task-json(a)

word request-meta(a: String, b: String, c: Json) -> Json
    _request-meta(a, b, c)

word parse-challenge(a: String) -> Map<String, String>
    _parse-challenge(a)

word resource-metadata-urls(a: String) -> List<String>
    _resource-metadata-urls(a)

word authorization-metadata-urls(a: String) -> List<String>
    _authorization-metadata-urls(a)
`)
	mcpProbes(t, words.String())
}

// A mirrored argument over the header limit is refused as too long, not as a
// mismatch.
func TestMCPHTTPLongMirroredArgumentIsNamedTooLong(t *testing.T) {
	s := startMCPHTTP(t)
	long := strings.Repeat("r", 70_000)
	call := mcpLine("1", "tools/call", `"name":"route","arguments":{"region":"`+long+`"}`, mcpBareMeta)
	wantReply(t, "long", mcpRequest(t, "POST", s.url, call, "Mcp-Param-Region", long), 400, "Mcp-Param-Region is too long")
}

// A signal while the rest of an oversized body is being discarded stops the
// server.
func TestMCPHTTPSignalDuringDiscardStopsTheServer(t *testing.T) {
	s := startMCPHTTP(t, "MCP_BODY_MS", "60000")
	address := strings.TrimSuffix(strings.TrimPrefix(s.url, "http://"), "/mcp")
	conn, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		t.Fatal(err)
	}
	// The write returns once the server has taken nearly all of it, well
	// past max-bytes; the rest never comes.
	if _, err := io.WriteString(conn, "POST /mcp HTTP/1.1\r\nHost: "+address+"\r\nContent-Length: 9000000\r\n\r\n"+strings.Repeat("x", 5_000_000)); err != nil {
		t.Fatal(err)
	}
	s.cancel.Signal()
	select {
	case err := <-s.done:
		s.done = nil
		if err != nil {
			t.Fatalf("server: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the signal was swallowed and the server runs on")
	}
}

// --- the remaining bounds ------------------------------------------------

// Messages nobody asked for leave nothing behind.
func TestMCPStdioStraysAreNotRemembered(t *testing.T) {
	out, _ := runMCPScript(t, "strays", "", `word _twice(client: mcp.Client)
    for _ in range(0, 2)
        let info = mcp.discover(client) try

_twice(client) try
print(list.length(map.keys(client.state)))
print(list.length(client.inbox))
`)
	wantOutput(t, out, "0\n0\n")
}

func TestMCPHTTPTooManyVersions(t *testing.T) {
	url := mcpMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
		mcpJSON(w, 200, `{"jsonrpc":"2.0","id":1,"result":{"supportedVersions":[`+strings.Repeat(`"v",`, 100)+`"v"],"capabilities":{}}}`)
	})
	wantOutput(t, runMCPHTTPClient(t, url, "", mcpShowError), "mcp-protocol\nserver/discover result lists too many versions\n")
}

// A schema too large to check for header annotations leaves its tool out.
func TestMCPHTTPSchemaWalkIsBounded(t *testing.T) {
	var keys strings.Builder
	for i := range 20_000 {
		keys.WriteString(`"k` + strconv.Itoa(i) + `":0,`)
	}
	for name, schema := range map[string]string{
		"keys":       `{` + keys.String() + `"type":"object"}`,
		"properties": `{"type":"object","properties":{` + strings.TrimSuffix(keys.String(), ",") + `}}`,
		"items":      `{"type":"object","allOf":[` + strings.Repeat("0,", 20_000) + `0]}`,
	} {
		t.Run(name, func(t *testing.T) {
			url := mcpMock(t, func(w http.ResponseWriter, r *http.Request, body string) {
				mcpJSON(w, 200, `{"jsonrpc":"2.0","id":`+mcpRequestID(body)+`,"result":{"tools":[{"name":"big","inputSchema":`+schema+`},{"name":"small","inputSchema":{"type":"object"}}]}}`)
			})
			out := runMCPHTTPClient(t, url, "", "for tool in mcp.list-tools(client) try\n    print(tool.name)\n")
			wantOutput(t, out, "small\n")
		})
	}
}
