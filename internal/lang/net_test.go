package lang

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"zhex/internal/zhexrt"
)

// runNetProgram runs a program through the interpreter and returns stdout
// plus the rendered diagnostic, failing on any unexpected error.
func runNetProgram(t *testing.T, source string) string {
	t.Helper()
	out := &safeBuffer{}
	if err := Run("net.zhex", source, strings.NewReader(""), out); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	return out.String()
}

// TestNetFetchStatusIsData pins the #331 core on the interpreter: status,
// status-text, url, headers, and close through the Zhex surface, with every
// status 2xx/3xx/4xx/5xx coming back as Ok(NetResponse).
func TestNetFetchStatusIsData(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/created":
			w.Header().Set("X-Note", "one")
			w.WriteHeader(201)
		case "/moved":
			http.Redirect(w, r, "/created", http.StatusMovedPermanently)
		case "/missing":
			w.WriteHeader(404)
		case "/broken":
			w.WriteHeader(500)
		}
	}))
	defer server.Close()
	source := fmt.Sprintf(`let headers: Map<String, List<String>> = {}
let created = net.fetch("POST", %q, headers, bytes.from-utf8("body")) try
print(net.status(created))
print(net.status-text(created))
print(net.url(created))
print(net.status(net.fetch("GET", %q, headers, bytes.empty()) try))
print(net.status-text(net.fetch("GET", %q, headers, bytes.empty()) try))
print(net.status(net.fetch("GET", %q, headers, bytes.empty()) try))
print(net.status(net.fetch("GET", %q, headers, bytes.empty()) try))
print(net.status-text(net.fetch("GET", %q, headers, bytes.empty()) try))
net.close-response(created)
net.close-response(created)
print(net.status(created))
`, server.URL+"/created", server.URL+"/moved", server.URL+"/moved", server.URL+"/missing", server.URL+"/broken", server.URL+"/moved")
	got := runNetProgram(t, source)
	want := strings.Join([]string{
		"201", "Created", server.URL + "/created", "301", "Moved Permanently", "404", "500", "Moved Permanently", "201",
	}, "\n") + "\n"
	if got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

// TestNetFetchHeadersMapSurface pins net.headers through the Map vocabulary:
// lowercased keys in sorted order, multi-value lines kept as separate list
// elements, and a fresh snapshot per call.
func TestNetFetchHeadersMapSurface(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("X-Beta", "b1")
		w.Header().Add("X-Beta", "b2")
		w.Header().Set("X-Alpha", "a")
		w.WriteHeader(200)
	}))
	defer server.Close()
	source := fmt.Sprintf(`let empty: Map<String, List<String>> = {}
let r = net.fetch("GET", %q, empty, bytes.empty()) try
let headers = net.headers(r)
print(map.contains(headers, "x-beta"))
print(map.contains(headers, "X-Beta"))
let beta: List<String> = match headers["x-beta"]
    case Option.Some(values)
        values
    case Option.None
        []
print(text.join(beta, ","))
print(map.length(headers))
let first = net.headers(r)
map.put(first, "x-added", ["1"])
print(map.contains(first, "x-added"))
print(map.contains(net.headers(r), "x-added"))
net.close-response(r)
`, server.URL)
	got := runNetProgram(t, source)
	want := "true\nfalse\nb1,b2\n4\ntrue\nfalse\n"
	if got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

// TestNetFetchValidationReasons pins the caught error shape through the
// language: code, operation, reason detail, and the safe messages.
func TestNetFetchValidationReasons(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer server.Close()
	host := strings.TrimPrefix(server.URL, "http://")
	source := fmt.Sprintf(`let empty: Map<String, List<String>> = {}
let bad-name-headers: Map<String, List<String>> = {"X Bad": ["v"]}
let bad-value-headers: Map<String, List<String>> = {"X-Test": ["bad\nvalue"]}
word show(problem: Error)
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
    print(error.message(problem))
word probe(method: String, url: String, headers: Map<String, List<String>>, timeout: Int) -> Int
    let r = net.fetch(method, url, headers, bytes.empty(), timeout) try
    let status = net.status(r)
    net.close-response(r)
    status
let ok = probe("GET", "http://%s/x", empty, 1000) try
print("ok")
let bad-method = probe("BAD METHOD", "http://%s/x?secret=1", empty, 1000) catch problem
    show(problem)
    -1
let relative = probe("GET", "/relative?secret=1", empty, 1000) catch problem
    show(problem)
    -1
let ftp = probe("GET", "ftp://example.com/x", empty, 1000) catch problem
    show(problem)
    -1
let userinfo = probe("GET", "http://user:pw@example.com/x", empty, 1000) catch problem
    show(problem)
    -1
let timeout = probe("GET", "http://%s/x", empty, 0) catch problem
    show(problem)
    -1
let bad-name = probe("POST", "http://%s/x", bad-name-headers, 1000) catch problem
    show(problem)
    -1
let bad-value = probe("POST", "http://%s/x", bad-value-headers, 1000) catch problem
    show(problem)
    -1
print(bad-method)
print(relative)
print(ftp)
print(userinfo)
print(timeout)
print(bad-name)
print(bad-value)
`, host, host, host, host, host)
	got := runNetProgram(t, source)
	want := strings.Join([]string{
		"ok",
		"net-request", "net.fetch", "invalid-argument", "net.fetch: invalid HTTP method",
		"net-request", "net.fetch", "invalid-url", "net.fetch GET: invalid URL",
		"net-request", "net.fetch", "invalid-url", "net.fetch GET example.com: invalid URL",
		"net-request", "net.fetch", "invalid-url", "net.fetch GET example.com: invalid URL",
		"net-request", "net.fetch", "invalid-argument", "net.fetch GET " + host + ": invalid timeout-ms 0",
		"net-request", "net.fetch", "invalid-header", "net.fetch POST " + host + ": invalid header name",
		"net-request", "net.fetch", "invalid-header", "net.fetch POST " + host + ": invalid header value",
		"-1", "-1", "-1", "-1", "-1", "-1", "-1",
	}, "\n") + "\n"
	if got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

// TestNetFetchRequestHeadersAndBinaryBody pins the request body as Bytes, the
// multi-value header map, and the Host header override through the language.
func TestNetFetchRequestHeadersAndBinaryBody(t *testing.T) {
	type seen struct {
		method string
		body   []byte
		multi  []string
		host   string
	}
	got := make(chan seen, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := make([]byte, 3)
		n, _ := r.Body.Read(body)
		got <- seen{method: r.Method, body: body[:n], multi: r.Header.Values("X-Multi"), host: r.Host}
		w.WriteHeader(204)
	}))
	defer server.Close()
	source := fmt.Sprintf(`let headers: Map<String, List<String>> = {}
map.put(headers, "X-Multi", ["one", "two"])
map.put(headers, "Host", ["virtual.example"])
let r = net.fetch("PUT", %q, headers, bytes.from-list([0, 255, 65]) try) try
print(net.status(r))
print(net.status-text(r))
net.close-response(r)
`, server.URL+"/put")
	output := runNetProgram(t, source)
	if output != "204\nNo Content\n" {
		t.Fatalf("output = %q", output)
	}
	select {
	case s := <-got:
		if s.method != "PUT" || string(s.body) != string([]byte{0, 255, 65}) {
			t.Fatalf("request = %+v", s)
		}
		if strings.Join(s.multi, ",") != "one,two" || s.host != "virtual.example" {
			t.Fatalf("headers = %v host = %q", s.multi, s.host)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server never saw the request")
	}
}

// TestNetFetchTimeoutAndConnectionErrors pins the timeout, refused, and TLS
// failure reasons through the language.
func TestNetFetchTimeoutAndConnectionErrors(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-block:
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	tlsServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer tlsServer.Close()
	listener, err := listenLocal()
	if err != nil {
		t.Fatal(err)
	}
	closedAddr := listener
	source := fmt.Sprintf(`word probe(url: String, timeout: Int) -> Int
    let empty: Map<String, List<String>> = {}
    let r = net.fetch("GET", url, empty, bytes.empty(), timeout) try
    net.close-response(r)
    net.status(r)
let timed-out = probe(%q, 100) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    print(error.message(problem))
    -1
let refused = probe("http://%s/secret?token=1", 2000) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    print(error.message(problem))
    -1
let tls-failed = probe(%q, 2000) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    print(error.message(problem))
    -1
print(timed-out)
print(refused)
print(tls-failed)
`, slow.URL, closedAddr, tlsServer.URL)
	got := runNetProgram(t, source)
	slowHost := strings.TrimPrefix(slow.URL, "http://")
	tlsHost := strings.TrimPrefix(tlsServer.URL, "https://")
	want := strings.Join([]string{
		"net-request", "timeout", "net.fetch GET " + slowHost + ": timed out after 100 ms",
		"net-request", "refused", "net.fetch GET " + closedAddr + ": connection refused",
		"net-request", "tls", "net.fetch GET " + tlsHost + ": TLS handshake failed",
		"-1", "-1", "-1",
	}, "\n") + "\n"
	if got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
	if strings.Contains(got, "secret") || strings.Contains(got, "token") {
		t.Fatalf("message leaked the URL: %q", got)
	}
}

// TestNetFetchTLSSuccessThroughTestCertSeam pins the HTTPS success path on
// the interpreter: the test-only root-CA hook lets the fetch verify against
// the httptest certificate.
func TestNetFetchTLSSuccessThroughTestCertSeam(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("secure"))
	}))
	defer server.Close()
	pool := x509.NewCertPool()
	pool.AddCert(server.Certificate())
	zhexrt.SetNetTLSConfigForTest(func(cfg *tls.Config) { cfg.RootCAs = pool })
	t.Cleanup(func() { zhexrt.SetNetTLSConfigForTest(nil) })
	source := fmt.Sprintf(`let empty: Map<String, List<String>> = {}
let r = net.fetch("GET", %q, empty, bytes.empty()) try
print(net.status(r))
net.close-response(r)
`, server.URL)
	if got := runNetProgram(t, source); got != "200\n" {
		t.Fatalf("output = %q", got)
	}
}

// TestNetFetchCancellation pins cancellation (#337) through the language: a
// pending signal is consumed before sending and a catch handler continues.
func TestNetFetchCancellation(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer server.Close()
	cancel := zhexrt.NewCancel()
	cancel.Signal()
	source := fmt.Sprintf(`word probe(url: String) -> Int
    let empty: Map<String, List<String>> = {}
    let r = net.fetch("GET", url, empty, bytes.empty()) try
    net.close-response(r)
    net.status(r)
let result = probe(%q) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.message(problem))
    print(error.detail(problem, "reason"))
    -1
print(result)
print("after")
`, server.URL)
	out, done := startCancellableRun(t, source, strings.NewReader(""), cancel, RunOptions{})
	if err := waitRun(t, done); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	want := "cancelled\nnet.fetch\nnet.fetch was cancelled\n\n-1\nafter\n"
	if out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
	if hits.Load() != 0 {
		t.Fatalf("server hits = %d after pending cancellation, want 0", hits.Load())
	}
}

// TestNetFetchCancellationInFlight pins an in-flight cancellation through the
// language: the blocking server never answers headers, the signal ends the
// fetch with the cancelled shape, and a later fetch succeeds.
func TestNetFetchCancellationInFlight(t *testing.T) {
	started := make(chan struct{})
	block := make(chan struct{})
	defer close(block)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/block" {
			close(started)
			select {
			case <-block:
			case <-r.Context().Done():
			}
			return
		}
		w.WriteHeader(200)
	}))
	defer server.Close()
	cancel := zhexrt.NewCancel()
	source := fmt.Sprintf(`word probe(url: String, timeout: Int) -> Int
    let empty: Map<String, List<String>> = {}
    let r = net.fetch("GET", url, empty, bytes.empty(), timeout) try
    net.close-response(r)
    net.status(r)
let cancelled = probe(%q, 30000) catch problem
    print(error.code(problem))
    print(error.message(problem))
    -1
print(cancelled)
let ok = probe(%q, 5000) try
print(ok)
`, server.URL+"/block", server.URL+"/ok")
	out, done := startCancellableRun(t, source, strings.NewReader(""), cancel, RunOptions{})
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("server never saw the request")
	}
	cancel.Signal()
	if err := waitRun(t, done); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	want := "cancelled\nnet.fetch was cancelled\n-1\n200\n"
	if out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
}

// TestNetResourceRules pins the static resource rules: NetResponse and
// NetStream are distinct types with no cross-direction calls, rejected by
// equality, print, check.equal, const, and iteration, and allowed in records,
// options, lists, and Result.
func TestNetResourceRules(t *testing.T) {
	for _, tc := range []struct {
		name, source, code, want string
	}{
		{"status on stream", "word f(s: NetStream) -> Int\n    net.status(s)\n", "argument-type", "argument 1 of net.status requires type NetResponse, found NetStream"},
		{"url on stream", "word f(s: NetStream) -> String\n    net.url(s)\n", "argument-type", "argument 1 of net.url requires type NetResponse, found NetStream"},
		{"headers on stream", "word f(s: NetStream) -> Map<String, List<String>>\n    net.headers(s)\n", "argument-type", "argument 1 of net.headers requires type NetResponse, found NetStream"},
		{"close on stream", "word f(s: NetStream)\n    net.close-response(s)\n", "argument-type", "argument 1 of net.close-response requires type NetResponse, found NetStream"},
		{"fetch result where stream expected", "word f(r: NetResponse) -> NetStream\n    r\n", "word-result", "declared NetStream"},
		{"equality", "word f(a: NetResponse, b: NetResponse) -> Bool\n    a == b\n", "compare-type", "cannot compare type NetResponse"},
		{"stream equality", "word f(a: NetStream, b: NetStream) -> Bool\n    a == b\n", "compare-type", "cannot compare type NetStream"},
		{"print", "word f(r: NetResponse)\n    print(r)\n", "print-type", "print does not support type NetResponse"},
		{"print stream", "word f(s: NetStream)\n    print(s)\n", "print-type", "print does not support type NetStream"},
		{"check.equal", "word f(a: NetResponse, b: NetResponse)\n    check.equal(a, b)\n", "argument-type", "check.equal does not support type NetResponse"},
		{"check.equal stream", "word f(a: NetStream, b: NetStream)\n    check.not-equal(a, b)\n", "argument-type", "check.not-equal does not support type NetStream"},
		{"const", "const r = net.fetch(\"GET\", \"http://127.0.0.1:1/\", {}, bytes.empty()) try\n", "const-expr", ""},
		{"iteration", "word f(r: NetResponse) -> Unit\n    for value in r\n        print(value)\n", "range-type", "collection loop requires a List, Array, or Map"},
		{"json encode", "word f(r: NetResponse) -> String\n    json.encode(r) try\n", "argument-type", "json.encode does not support type NetResponse"},
		{"type name reserved", "type NetResponse = record\n    status: Int\n", "duplicate-name", ""},
		{"type name stream reserved", "type NetStream = record\n    open: Bool\n", "duplicate-name", ""},
		{"fetch bad headers map", "let r = net.fetch(\"GET\", \"http://127.0.0.1:1/\", {\"a\": [1]}, bytes.empty()) try\n", "argument-type", "argument 3 of net.fetch requires type Map<String, List<String>>"},
		{"fetch wrong body type", "let headers: Map<String, List<String>> = {}\nlet r = net.fetch(\"GET\", \"http://127.0.0.1:1/\", headers, \"text\") try\n", "argument-type", "argument 4 of net.fetch requires type Bytes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Compile("net.zhex", tc.source)
			if err == nil {
				t.Fatalf("compiled; want %s", tc.code)
			}
			code, _ := codeOf(t, err)
			if code != tc.code {
				t.Fatalf("code = %s, want %s (%v)", code, tc.code, err)
			}
			if tc.want != "" && !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.want)
			}
		})
	}
	// Allowed positions: records, Option, List, Map, Result, aliases, word params.
	allowed := `type Resp = NetResponse
type Wrapper = record
    response: NetResponse
    stream: NetStream
word first(responses: List<NetResponse>) -> Result<NetResponse, Error>
    return ok(list.first(responses) try)
word pick(maybe: Option<NetStream>) -> Option<NetStream>
    maybe
let none: Option<NetResponse> = Option.None
let headers: Map<String, List<NetResponse>> = {}
print("ok")
`
	if _, err := Compile("net.zhex", allowed); err != nil {
		t.Fatalf("allowed resource positions rejected: %v", err)
	}
}

// listenLocal opens and closes a local port and returns its address, a
// deterministic refused connection for tests.
func listenLocal() (string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	addr := listener.Addr().String()
	listener.Close()
	return addr, nil
}

// TestNetFetchPartialsAndDefaults pins partial application and the trailing
// timeout-ms default: net.fetch("GET", url, {}, bytes.empty()) sends the
// 300_000 ms default, and a partial defers it.
func TestNetFetchPartialsAndDefaults(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer server.Close()
	source := fmt.Sprintf(`let empty: Map<String, List<String>> = {}
let get = net.fetch("GET", %q, empty, bytes.empty(), _)
let r1 = get(5000) try
print(net.status(r1))
net.close-response(r1)
let r2 = net.fetch("GET", %q, empty, bytes.empty()) try
print(net.status(r2))
net.close-response(r2)
let headers = net.headers _
let stream = net.response-stream _
let status = net.status _
let closer = net.close-response _
closer(r2)
print("done")
`, server.URL, server.URL)
	if got := runNetProgram(t, source); got != "200\n200\ndone\n" {
		t.Fatalf("output = %q", got)
	}
}

// TestNetFetchDeferClose pins the #348 idiom: defer net.close-response(r)
// runs at word exit, normal or caught-failure.
func TestNetFetchDeferClose(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer server.Close()
	source := fmt.Sprintf(`word fetch-and-close(url: String) -> Int
    let empty: Map<String, List<String>> = {}
    let r = net.fetch("GET", url, empty, bytes.empty()) try
    defer net.close-response(r)
    net.status(r)

print(fetch-and-close(%q) try)
`, server.URL)
	if got := runNetProgram(t, source); got != "200\n" {
		t.Fatalf("output = %q", got)
	}
}

// TestNetFetchUnhandledFailureDiagnostic pins the top-level unhandled
// net-request diagnostic: code, learn URL, and exit status through Run.
func TestNetFetchUnhandledFailureDiagnostic(t *testing.T) {
	out := &safeBuffer{}
	err := Run("net.zhex", "let headers: Map<String, List<String>> = {}\nlet r = net.fetch(\"GET\", \"/relative\", headers, bytes.empty()) try\n", strings.NewReader(""), out)
	if err == nil {
		t.Fatal("run succeeded; want an unhandled net-request diagnostic")
	}
	text := err.Error()
	if !strings.Contains(text, "net.fetch GET: invalid URL") {
		t.Fatalf("diagnostic %q does not contain the safe message", text)
	}
	report, ok := Report(err)
	if !ok {
		t.Fatalf("net-request error does not report: %v", err)
	}
	var parsed struct {
		Code    string
		URL     string
		Message string
	}
	if err := json.Unmarshal([]byte(report), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.Code != "net-request" || parsed.URL != "https://desireco.github.io/zhex/errors.html#net-request" {
		t.Fatalf("report = %+v", parsed)
	}
}

// TestNetReservedModuleName pins net as a reserved module namespace: both
// use net and use std/net fail use-reserved.
func TestNetReservedModuleName(t *testing.T) {
	for _, source := range []string{"use net\n", "use std/net\n"} {
		_, err := CompileModules("net.zhex", source, nil)
		if err == nil {
			t.Fatalf("compiled %q; want use-reserved", source)
		}
		code, _ := codeOf(t, err)
		if code != "use-reserved" {
			t.Fatalf("%q code = %s, want use-reserved (%v)", source, code, err)
		}
	}
}

// TestNetTraceResourceRenderings pins the agent-facing trace renderings for
// the net resources: net-response(<status>) and net-stream(open|closed),
// never reading the network or leaking URL, headers, or body.
func TestNetTraceResourceRenderings(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Secret", "hush")
		w.WriteHeader(204)
		_, _ = w.Write([]byte("hush-body"))
	}))
	defer server.Close()
	source := fmt.Sprintf(`word probe() -> Int
    let empty: Map<String, List<String>> = {}
    let r = net.fetch("GET", %q, empty, bytes.empty()) try
    let s = net.response-stream(r)
    net.close-response(r)
    let closed = net.response-stream(r)
    net.status(r)

print(probe() try)
`, server.URL+"/private?token=zzz")
	var trace strings.Builder
	out := &safeBuffer{}
	if err := RunWithTrace("net.zhex", source, strings.NewReader(""), out, &trace); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	events := trace.String()
	for _, want := range []string{
		`"value":"net-response(204)"`,
		`"value":"net-stream(open)"`,
		`"value":"net-stream(closed)"`,
	} {
		if !strings.Contains(events, want) {
			t.Fatalf("trace %q does not contain %s", events, want)
		}
	}
	// The resource renderings stay summaries: no header values or body
	// bytes appear, only the status the response cached.
	for _, secret := range []string{"hush", "secret-body"} {
		if strings.Contains(events, secret) {
			t.Fatalf("trace leaks %q: %s", secret, events)
		}
	}
}
