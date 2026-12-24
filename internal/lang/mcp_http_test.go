package lang

import (
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"zhex/internal/zhexrt"
)

// std/mcp over Streamable HTTP (#354): the fixture server driven by raw
// requests (routing headers, status codes, and what it refuses), and by the
// Zhex client with JSON and with event-stream answers.

type mcpHTTPServer struct {
	url    string
	cancel *zhexrt.Cancel
	out    *safeBuffer
	done   chan error
}

var mcpPortLine = regexp.MustCompile(`port (\d+)\n`)

// startMCPHTTP runs the fixture server on a free loopback port. env holds
// name, value pairs the fixture reads.
func startMCPHTTP(t *testing.T, env ...string) *mcpHTTPServer {
	t.Helper()
	return startMCPServer(t, nil, env...)
}

func startMCPHTTPTraced(t *testing.T, trace io.Writer) *mcpHTTPServer {
	t.Helper()
	return startMCPServer(t, trace)
}

func startMCPServer(t *testing.T, trace io.Writer, env ...string) *mcpHTTPServer {
	t.Helper()
	values := map[string]string{"MCP_TOKEN": "", "MCP_STREAM": "", "MCP_ORIGIN": "", "MCP_AUTH_SERVER": "", "MCP_BODY_MS": ""}
	for i := 0; i+1 < len(env); i += 2 {
		values[env[i]] = env[i+1]
	}
	for name, value := range values {
		t.Setenv(name, value)
	}
	source := mcpFixture(t, "mcp-server.zhex")
	s := &mcpHTTPServer{cancel: zhexrt.NewCancel(), out: &safeBuffer{}, done: make(chan error, 1)}
	go func() {
		s.done <- RunWithModulesOptions("server.zhex", source, strings.NewReader(""), s.out, RunOptions{Cancel: s.cancel, Args: []string{"http"}, Trace: trace}, nil)
	}()
	deadline := time.Now().Add(20 * time.Second)
	for s.url == "" {
		if match := mcpPortLine.FindStringSubmatch(s.out.String()); match != nil {
			s.url = "http://127.0.0.1:" + match[1] + "/mcp"
		} else if time.Now().After(deadline) {
			t.Fatalf("the server did not start: %q", s.out.String())
		} else {
			time.Sleep(2 * time.Millisecond)
		}
	}
	t.Cleanup(func() { s.stop(t) })
	return s
}

// stop cancels the server and waits for its clean end.
func (s *mcpHTTPServer) stop(t *testing.T) {
	t.Helper()
	if s.done == nil {
		return
	}
	s.cancel.Signal()
	select {
	case err := <-s.done:
		if err != nil {
			t.Errorf("server: %v\n%s", err, s.out.String())
		}
	case <-time.After(10 * time.Second):
		t.Errorf("the server did not stop: %s", s.out.String())
	}
	s.done = nil
}

type mcpReply struct {
	status int
	header http.Header
	body   string
}

// request sends one raw request. headers are name, value pairs, applied over
// the routing headers that match body; an empty value removes one.
func mcpRequest(t *testing.T, method, url, body string, headers ...string) mcpReply {
	t.Helper()
	request, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	request.Header.Set("MCP-Protocol-Version", "2026-07-28")
	for _, part := range []struct{ header, pattern string }{
		{"Mcp-Method", `"method":"([^"]*)"`},
		{"Mcp-Name", `"params":\{"(?:name|uri|taskId)":"([^"]*)"`},
	} {
		if match := regexp.MustCompile(part.pattern).FindStringSubmatch(body); match != nil {
			request.Header.Set(part.header, match[1])
		}
	}
	for i := 0; i+1 < len(headers); i += 2 {
		switch {
		case headers[i] == "Host":
			request.Host = headers[i+1]
		case headers[i+1] == "":
			request.Header.Del(headers[i])
		default:
			request.Header.Set(headers[i], headers[i+1])
		}
	}
	client := &http.Client{Timeout: 10 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return mcpReply{response.StatusCode, response.Header, string(data)}
}

func wantReply(t *testing.T, name string, got mcpReply, status int, contains string) {
	t.Helper()
	if got.status != status || !strings.Contains(got.body, contains) {
		t.Errorf("%s: %d %q, want %d containing %q", name, got.status, got.body, status, contains)
	}
}

func TestMCPHTTPRoutingHeaders(t *testing.T) {
	s := startMCPHTTP(t)
	echo := mcpLine("1", "tools/call", `"name":"echo","arguments":{}`, mcpBareMeta)
	post := func(headers ...string) mcpReply { return mcpRequest(t, "POST", s.url, echo, headers...) }
	ok := post()
	wantReply(t, "plain", ok, 200, `"text":"echo "`)
	if got := ok.header.Get("Content-Type"); got != "application/json" {
		t.Errorf("content type = %q", got)
	}
	wantReply(t, "encoded name", post("Mcp-Name", "=?base64?"+base64.StdEncoding.EncodeToString([]byte("echo"))+"?="), 200, "echo ")
	for name, headers := range map[string][]string{
		"no version":     {"MCP-Protocol-Version", ""},
		"other version":  {"MCP-Protocol-Version", "2025-11-25"},
		"no method":      {"Mcp-Method", ""},
		"other method":   {"Mcp-Method", "tools/list"},
		"method case":    {"Mcp-Method", "Tools/Call"},
		"no name":        {"Mcp-Name", ""},
		"other name":     {"Mcp-Name", "fail"},
		"bad encoding":   {"Mcp-Name", "=?base64?!!!?="},
		"bad characters": {"Mcp-Name", "ech\u00f6"},
	} {
		wantReply(t, name, post(headers...), 400, `"code":-32020`)
	}
}

func TestMCPHTTPStatusCodes(t *testing.T) {
	s := startMCPHTTP(t)
	post := func(body string, headers ...string) mcpReply {
		return mcpRequest(t, "POST", s.url, body, headers...)
	}
	old := strings.Replace(mcpLine("1", "tools/list", "", mcpBareMeta), "2026-07-28", "1900-01-01", 1)
	wantReply(t, "version", post(old, "MCP-Protocol-Version", "1900-01-01"), 400, `"code":-32022`)
	wantReply(t, "no meta", post(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`), 400, `"code":-32602`)
	wantReply(t, "unknown method", post(mcpLine("1", "ping", "", mcpBareMeta)), 404, `"code":-32601`)
	wantReply(t, "initialize", post(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`, "MCP-Protocol-Version", ""), 404, "2026-07-28")
	wantReply(t, "capability", post(mcpLine("1", "tools/call", `"name":"greet"`, mcpBareMeta)), 400, `"code":-32021`)
	wantReply(t, "unknown tool", post(mcpLine("1", "tools/call", `"name":"nope"`, mcpBareMeta)), 200, `"code":-32602`)
	wantReply(t, "parse", post(`secret{`), 400, `"message":"Parse error"`)
	wantReply(t, "response", post(`{"jsonrpc":"2.0","id":1,"result":{}}`), 400, "")
	accepted := post(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`)
	if accepted.status != 202 || accepted.body != "" {
		t.Errorf("notification = %d %q", accepted.status, accepted.body)
	}
	for _, method := range []string{"GET", "DELETE"} {
		got := mcpRequest(t, method, s.url, "")
		wantReply(t, method, got, 405, "")
		if got.header.Get("Allow") != "POST" {
			t.Errorf("Allow = %q", got.header.Get("Allow"))
		}
	}
	list := mcpLine("1", "tools/list", "", mcpBareMeta)
	wantReply(t, "path", mcpRequest(t, "POST", strings.TrimSuffix(s.url, "mcp")+"other", list), 404, "")
	wantReply(t, "query", mcpRequest(t, "POST", s.url+"?a=b", list), 200, `"tools"`)
}

func TestMCPHTTPParamHeaders(t *testing.T) {
	s := startMCPHTTP(t)
	call := mcpLine("1", "tools/call", `"name":"route","arguments":{"region":"eu","at":{"count":42,"dry":true}}`, mcpBareMeta)
	right := []string{"Mcp-Param-Region", "eu", "Mcp-Param-Count", "42", "Mcp-Param-Dry", "true"}
	wantReply(t, "right", mcpRequest(t, "POST", s.url, call, right...), 200, "routed eu")
	wantReply(t, "numeric", mcpRequest(t, "POST", s.url, call, "Mcp-Param-Region", "eu", "Mcp-Param-Count", "42.0", "Mcp-Param-Dry", "true"), 200, "routed eu")
	wantReply(t, "missing", mcpRequest(t, "POST", s.url, call, right[:4]...), 400, `"code":-32020`)
	wantReply(t, "wrong", mcpRequest(t, "POST", s.url, call, "Mcp-Param-Region", "us", "Mcp-Param-Count", "42", "Mcp-Param-Dry", "true"), 400, `"code":-32020`)
	null := mcpLine("1", "tools/call", `"name":"route","arguments":{"region":null}`, mcpBareMeta)
	wantReply(t, "null omits", mcpRequest(t, "POST", s.url, null), 200, "routed ")
	wantReply(t, "unexpected", mcpRequest(t, "POST", s.url, null, "Mcp-Param-Region", "eu"), 400, `"code":-32020`)
}

func TestMCPHTTPOriginAndHost(t *testing.T) {
	s := startMCPHTTP(t, "MCP_ORIGIN", "https://app.example.com")
	list := mcpLine("1", "tools/list", "", mcpBareMeta)
	post := func(headers ...string) mcpReply { return mcpRequest(t, "POST", s.url, list, headers...) }
	wantReply(t, "no origin", post(), 200, `"tools"`)
	wantReply(t, "listed origin", post("Origin", "https://app.example.com"), 200, `"tools"`)
	port := s.url[strings.LastIndex(s.url, ":")+1 : strings.LastIndex(s.url, "/")]
	for _, origin := range []string{"http://evil.example.com", "null", "http://localhost:" + port, "https://app.example.com.evil.com"} {
		wantReply(t, origin, post("Origin", origin), 403, "")
	}
	wantReply(t, "localhost", post("Host", "localhost:"+port), 200, `"tools"`)
	// DNS rebinding: a foreign name resolving to loopback.
	for _, host := range []string{"evil.example.com:" + port, "127.0.0.1.evil.com", "localhost@evil.com"} {
		if got := post("Host", host); got.status != 403 && got.status != 400 {
			t.Errorf("Host %q: %d %q", host, got.status, got.body)
		}
	}
}

// One oversized, silent, or stalled client does not stop the server.
func TestMCPHTTPBadClientsDoNotStopTheServer(t *testing.T) {
	s := startMCPHTTP(t)
	address := strings.TrimSuffix(strings.TrimPrefix(s.url, "http://"), "/mcp")
	list := mcpLine("1", "tools/list", "", mcpBareMeta)

	huge := mcpLine("1", "tools/list", `"pad":"`+strings.Repeat("x", 300_000)+`"`, mcpBareMeta)
	wantReply(t, "oversized", mcpRequest(t, "POST", s.url, huge), 413, "")

	silent, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	wantReply(t, "after a silent client", mcpRequest(t, "POST", s.url, list), 200, `"tools"`)

	stalled, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer stalled.Close()
	if _, err := io.WriteString(stalled, "POST /mcp HTTP/1.1\r\nHost: "+address+"\r\nContent-Length: 100\r\n\r\n{"); err != nil {
		t.Fatal(err)
	}
	wantReply(t, "after a stalled body", mcpRequest(t, "POST", s.url, list), 200, `"tools"`)
	answer, err := io.ReadAll(stalled)
	if err != nil || !strings.HasPrefix(string(answer), "HTTP/1.1 408") {
		t.Errorf("stalled client got %q (%v)", answer, err)
	}

	garbage, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(garbage, "nonsense\r\n\r\n")
	_ = garbage.Close()
	wantReply(t, "after garbage", mcpRequest(t, "POST", s.url, list), 200, `"tools"`)
}

func TestMCPHTTPBearerAndResourceMetadata(t *testing.T) {
	s := startMCPHTTP(t, "MCP_TOKEN", "s3cret-token")
	list := mcpLine("1", "tools/list", "", mcpBareMeta)
	base := strings.TrimSuffix(s.url, "/mcp")
	for _, authorization := range []string{"", "Bearer wrong", "Basic s3cret-token"} {
		got := mcpRequest(t, "POST", s.url, list, "Authorization", authorization)
		wantReply(t, authorization, got, 401, "")
		want := `Bearer resource_metadata="` + base + `/.well-known/oauth-protected-resource/mcp"`
		if challenge := got.header.Get("WWW-Authenticate"); challenge != want {
			t.Errorf("challenge = %q, want %q", challenge, want)
		}
	}
	wantReply(t, "token", mcpRequest(t, "POST", s.url, list, "Authorization", "Bearer s3cret-token"), 200, `"tools"`)
	metadata := mcpRequest(t, "GET", base+"/.well-known/oauth-protected-resource/mcp", "")
	wantReply(t, "metadata", metadata, 200, `"resource":"`+s.url+`"`)
	wantReply(t, "servers", metadata, 200, `"authorization_servers":["https://auth.example.com"]`)
	s.stop(t)
	if strings.Contains(s.out.String(), "s3cret") {
		t.Errorf("the token reached the output: %s", s.out.String())
	}
}

// readEvent reads one blank-line terminated event, skipping comments.
func readEvent(t *testing.T, body io.Reader) string {
	t.Helper()
	done := make(chan string, 1)
	go func() {
		var event strings.Builder
		one := make([]byte, 1)
		for {
			if _, err := body.Read(one); err != nil {
				done <- event.String() + "EOF"
				return
			}
			event.WriteByte(one[0])
			if strings.HasSuffix(event.String(), "\n\n") {
				if strings.HasPrefix(event.String(), ":") {
					event.Reset()
					continue
				}
				done <- event.String()
				return
			}
		}
	}()
	select {
	case event := <-done:
		return event
	case <-time.After(5 * time.Second):
		t.Fatal("no event arrived")
		return ""
	}
}

func mcpStreamRequest(t *testing.T, url, body, name string) *http.Response {
	t.Helper()
	request, err := http.NewRequest("POST", url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("MCP-Protocol-Version", "2026-07-28")
	request.Header.Set("Mcp-Method", regexp.MustCompile(`"method":"([^"]*)"`).FindStringSubmatch(body)[1])
	if name != "" {
		request.Header.Set("Mcp-Name", name)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = response.Body.Close() })
	return response
}

const mcpProgressMeta = `"_meta":{"progressToken":7,"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`

// Progress is flushed while the handler still runs; the response ends the
// stream.
func TestMCPHTTPProgressStreamsAndFlushes(t *testing.T) {
	s := startMCPHTTP(t)
	release := filepath.Join(t.TempDir(), "release")
	call := mcpLine("1", "tools/call", `"name":"wait","arguments":{"until":`+strconv.Quote(release)+`}`, mcpProgressMeta)
	response := mcpStreamRequest(t, s.url, call, "wait")
	if got := response.Header.Get("Content-Type"); got != "text/event-stream" {
		t.Fatalf("content type = %q", got)
	}
	if event := readEvent(t, response.Body); !strings.Contains(event, `"method":"notifications/progress"`) {
		t.Fatalf("first event = %q", event)
	}
	if err := os.WriteFile(release, []byte("go"), 0o600); err != nil {
		t.Fatal(err)
	}
	if event := readEvent(t, response.Body); !strings.Contains(event, "released") {
		t.Fatalf("response event = %q", event)
	}
	if rest := readEvent(t, response.Body); rest != "EOF" {
		t.Fatalf("after the response: %q", rest)
	}
}

// Closing the response stream cancels the request.
func TestMCPHTTPDisconnectCancelsTheRequest(t *testing.T) {
	s := startMCPHTTP(t)
	mark := filepath.Join(t.TempDir(), "gone")
	call := mcpLine("1", "tools/call", `"name":"until-gone","arguments":{"mark":`+strconv.Quote(mark)+`}`, mcpProgressMeta)
	response := mcpStreamRequest(t, s.url, call, "until-gone")
	readEvent(t, response.Body)
	_ = response.Body.Close()
	acpWaitText(t, mark, "gone")
	wantReply(t, "next", mcpRequest(t, "POST", s.url, mcpLine("2", "tools/list", "", mcpBareMeta)), 200, `"tools"`)
}

// Subscriptions stay open while other requests are served, two clients may
// use one id, a dead one is dropped, and shutdown ends the rest gracefully.
func TestMCPHTTPSubscriptions(t *testing.T) {
	s := startMCPHTTP(t)
	listen := mcpLine("1", "subscriptions/listen", `"notifications":{"toolsListChanged":true}`, mcpBareMeta)
	first := mcpStreamRequest(t, s.url, listen, "")
	second := mcpStreamRequest(t, s.url, listen, "")
	leaver := mcpStreamRequest(t, s.url, listen, "")
	for _, response := range []*http.Response{first, second, leaver} {
		if event := readEvent(t, response.Body); !strings.Contains(event, "notifications/subscriptions/acknowledged") {
			t.Fatalf("ack = %q", event)
		}
	}
	_ = leaver.Body.Close()
	touch := mcpLine("2", "tools/call", `"name":"touch"`, mcpBareMeta)
	for range 2 {
		wantReply(t, "touch", mcpRequest(t, "POST", s.url, touch), 200, "touched")
		for _, response := range []*http.Response{first, second} {
			if event := readEvent(t, response.Body); !strings.Contains(event, "notifications/tools/list_changed") {
				t.Fatalf("event = %q", event)
			}
		}
	}
	s.stop(t)
	for _, response := range []*http.Response{first, second} {
		event := readEvent(t, response.Body)
		if !strings.Contains(event, `"resultType":"complete"`) || !strings.Contains(event, `"io.modelcontextprotocol/subscriptionId":1`) {
			t.Fatalf("closure = %q", event)
		}
		if event := readEvent(t, response.Body); !strings.Contains(event, "notifications/cancelled") || !strings.Contains(event, `"requestId":1`) {
			t.Fatalf("teardown = %q", event)
		}
	}
}

// The Zhex client gets the same results over HTTP, from JSON answers and from
// event streams, as over stdio.
func TestMCPHTTPClientDrivesZhexServer(t *testing.T) {
	for _, mode := range []struct{ name, stream string }{{"json", ""}, {"sse", "1"}} {
		t.Run(mode.name, func(t *testing.T) {
			s := startMCPHTTP(t, "MCP_STREAM", mode.stream)
			source := "use std/mcp\nlet client = mcp.connect-http(" + strconv.Quote(s.url) + ", mcp.ClientConfig(capabilities: mcp.capabilities(true, false, true))) try\ndefer mcp.close(client)\n" + mcpFixture(t, "mcp-client-body.zhex")
			run := acpStart(source)
			if err := run.wait(t); err != nil {
				t.Fatalf("run: %v\noutput:\n%s\nserver:\n%s", err, run.out.String(), s.out.String())
			}
			wantOutput(t, run.out.String(), mcpFixture(t, "mcp-client.out"))
		})
	}
}

func TestMCPHTTPClientDiscoversBearerFailure(t *testing.T) {
	s := startMCPHTTP(t, "MCP_TOKEN", "s3cret-token")
	for token, want := range map[string]string{"wrong": "mcp-auth\nthe server answered HTTP 401\n", "s3cret-token": "discovered 2026-07-28\n"} {
		source := "use std/mcp\nlet client = mcp.connect-http(" + strconv.Quote(s.url) + ", mcp.ClientConfig(bearer-token: " + strconv.Quote(token) + ")) try\n" + mcpShowError
		run := acpStart(source)
		if err := run.wait(t); err != nil {
			t.Fatal(err)
		}
		wantOutput(t, run.out.String(), want)
	}
}

// A signal that a subscription write consumes still stops the server.
func TestMCPHTTPSignalDuringNotificationStopsTheServer(t *testing.T) {
	s := startMCPHTTP(t)
	response := mcpStreamRequest(t, s.url, mcpLine("1", "subscriptions/listen", `"notifications":{"toolsListChanged":true}`, mcpBareMeta), "")
	readEvent(t, response.Body)
	dir := t.TempDir()
	started, release := filepath.Join(dir, "started"), filepath.Join(dir, "release")
	call := mcpLine("2", "tools/call", `"name":"touch","arguments":{"started":`+strconv.Quote(started)+`,"until":`+strconv.Quote(release)+`}`, mcpBareMeta)
	answered := make(chan struct{})
	go func() {
		defer close(answered)
		request, _ := http.NewRequest("POST", s.url, strings.NewReader(call))
		request.Header.Set("MCP-Protocol-Version", "2026-07-28")
		request.Header.Set("Mcp-Method", "tools/call")
		request.Header.Set("Mcp-Name", "touch")
		if reply, err := http.DefaultClient.Do(request); err == nil {
			_ = reply.Body.Close()
		}
	}()
	acpWaitText(t, started, "started")
	s.cancel.Signal()
	mustWrite(t, release)
	select {
	case err := <-s.done:
		s.done = nil
		if err != nil {
			t.Fatalf("server: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the signal was consumed and the server runs on")
	}
	<-answered
}
