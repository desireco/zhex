package lang

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"zhex/internal/zhexrt"
)

// The #332 net streaming body reads through the language: the programs run
// under `Run` with httptest-local servers and pin the settled surface —
// incremental lines, sticky EOF, the stall-timeout retry, the max-bytes cap,
// the reader-kind lock, used transitions, error bodies, cancellation, and
// partial application with deferred defaults.

// runNetStreamProgram runs a streaming program against live server URLs.
func runNetStreamProgram(t *testing.T, source string) string {
	t.Helper()
	out := &safeBuffer{}
	if err := Run("net.zhex", source, strings.NewReader(""), out); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	return out.String()
}

// flushWriter writes bytes and flushes them to the wire immediately, so a
// read returns before the handler continues.
func flushWriter(t *testing.T, w http.ResponseWriter, text string) {
	t.Helper()
	if _, err := io.WriteString(w, text); err != nil {
		t.Errorf("handler write failed: %v", err)
	}
	w.(http.Flusher).Flush()
}

// TestNetStreamIncrementalLines pins the core law through the language: the
// first flushed line is readable before the body ends — SSE-style framing
// with blank separators included — and later lines arrive as the server
// flushes them.
func TestNetStreamIncrementalLines(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flushWriter(t, w, "data: alpha\n\n")
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		flushWriter(t, w, "data: beta\n\n")
	}))
	defer server.Close()
	source := fmt.Sprintf(`word drain(s: NetStream)
    var more = true
    while more
        match net.read-line(s) try
            case Option.None
                more = false
            case Option.Some(text)
                print(text)

let headers: Map<String, List<String>> = {}
let r = net.fetch("GET", %q, headers, bytes.empty()) try
let s = net.response-stream(r)
print(net.used(s))
drain(s) try
`, server.URL)
	out, done := startCancellableRun(t, source, strings.NewReader(""), zhexrt.NewCancel(), RunOptions{})
	// The first line, its blank separator, and the used flag are readable
	// while the handler is still stalled — before the body ends.
	waitForOutput(t, out, "false\ndata: alpha\n\n")
	close(release)
	if err := waitRun(t, done); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	want := "false\ndata: alpha\n\ndata: beta\n\n"
	if out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
}

// TestNetStreamEOFStickyAndTail pins sticky EOF through the language: reads
// after the body ends keep returning None, and a body ending without a
// newline delivers its remainder as the final line.
func TestNetStreamEOFStickyAndTail(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/clean":
			_, _ = w.Write([]byte("last\n"))
		default:
			_, _ = w.Write([]byte("one\ntail-without-newline"))
		}
	}))
	defer server.Close()
	source := fmt.Sprintf(`word drain(s: NetStream)
    var more = true
    while more
        match net.read-line(s) try
            case Option.None
                print("end")
                more = false
            case Option.Some(text)
                print(text)

let headers: Map<String, List<String>> = {}
let r = net.fetch("GET", %q, headers, bytes.empty()) try
drain(net.response-stream(r)) try
drain(net.response-stream(r)) try
let again = net.fetch("GET", %q, headers, bytes.empty()) try
drain(net.response-stream(again)) try
`, server.URL+"/clean", server.URL+"/tail")
	got := runNetStreamProgram(t, source)
	want := "last\nend\nend\none\ntail-without-newline\nend\n"
	if got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

// TestNetStreamTimeoutRetry pins the stall watchdog through the language: a
// stalled partial line fails net-read reason=timeout, leaves the stream open,
// and a retry completes the line once the server flushes the rest.
func TestNetStreamTimeoutRetry(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flushWriter(t, w, "par")
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		flushWriter(t, w, "tial\n")
	}))
	defer server.Close()
	source := fmt.Sprintf(`let headers: Map<String, List<String>> = {}
let r = net.fetch("GET", %q, headers, bytes.empty()) try
let s = net.response-stream(r)
let first = net.read-line(s, 120) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    print(error.message(problem))
    Option.None
print("waited")
match net.read-line(s) try
    case Option.None
        print("end")
    case Option.Some(text)
        print(text)
`, server.URL)
	out, done := startCancellableRun(t, source, strings.NewReader(""), zhexrt.NewCancel(), RunOptions{})
	waitForOutput(t, out, "net.read-line: timed out after 120 ms\nwaited")
	close(release)
	if err := waitRun(t, done); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	want := "net-read\ntimeout\nnet.read-line: timed out after 120 ms\nwaited\npartial\n"
	if out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
}

// TestNetStreamTooLarge pins the max-bytes cap through the language: an
// over-long line fails net-read reason=too-large, retries keep failing until
// the stream is closed, and a line of exactly the cap succeeds.
func TestNetStreamTooLarge(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/over":
			_, _ = w.Write([]byte("1234567890123456\nshort\n"))
		default:
			_, _ = w.Write([]byte("12345678\n"))
		}
	}))
	defer server.Close()
	source := fmt.Sprintf(`let headers: Map<String, List<String>> = {}
let over = net.fetch("GET", %q, headers, bytes.empty()) try
let s = net.response-stream(over)
let first = net.read-line(s, 5000, 8) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    print(error.message(problem))
    Option.None
print("fail1")
let retry = net.read-line(s, 5000, 8) catch problem
    print(error.detail(problem, "reason"))
    Option.None
print("fail2")
net.close(s)
let exact = net.fetch("GET", %q, headers, bytes.empty()) try
let e = net.response-stream(exact)
match net.read-line(e, 5000, 8) try
    case Option.None
        print("end")
    case Option.Some(text)
        print(text)
`, server.URL+"/over", server.URL+"/exact")
	got := runNetStreamProgram(t, source)
	want := "net-read\ntoo-large\nnet.read-line: line exceeds max-bytes 8\nfail1\ntoo-large\nfail2\n12345678\n"
	if got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

// TestNetStreamMixedReadersReject pins the reader-kind lock through the
// language in both directions: a line attempt (timed-out or complete) locks
// the stream to lines, a chunk read locks it to chunks, and switching fails
// net-read reason=used.
func TestNetStreamMixedReadersReject(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/partial":
			// Flush a partial line and stall: the line attempt times out,
			// the body never ends before close aborts it.
			flushWriter(t, w, "par")
			select {
			case <-r.Context().Done():
			}
		case "/chunk":
			_, _ = w.Write([]byte("chunk-one"))
		}
	}))
	defer server.Close()
	source := fmt.Sprintf(`let headers: Map<String, List<String>> = {}
let partial = net.fetch("GET", %q, headers, bytes.empty()) try
let ps = net.response-stream(partial)
let stalled = net.read-line(ps, 120) catch problem
    print(error.detail(problem, "reason"))
    Option.None
let switched = net.read-chunk(ps) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    Option.None
net.close(ps)
let chunked = net.fetch("GET", %q, headers, bytes.empty()) try
let cs = net.response-stream(chunked)
match net.read-chunk(cs) try
    case Option.None
        print("end")
    case Option.Some(data)
        print(bytes.to-utf8-lossy(data))
let back = net.read-line(cs) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    Option.None
`, server.URL+"/partial", server.URL+"/chunk")
	got := runNetStreamProgram(t, source)
	want := "timeout\nnet-read\nused\nchunk-one\nnet-read\nused\n"
	if got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

// TestNetStreamUsedTransitions pins net.used through the language: false
// before any read, still false after a zero-byte timeout, true after
// consuming data and after end of file.
func TestNetStreamUsedTransitions(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Headers arrive; the body stalls with zero bytes.
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		flushWriter(t, w, "data\n")
	}))
	defer server.Close()
	source := fmt.Sprintf(`let headers: Map<String, List<String>> = {}
let r = net.fetch("GET", %q, headers, bytes.empty()) try
let s = net.response-stream(r)
print(net.used(s))
let timed-out = net.read-line(s, 100) catch (Option.None)
print(net.used(s))
`, server.URL)
	out, done := startCancellableRun(t, source, strings.NewReader(""), zhexrt.NewCancel(), RunOptions{})
	waitForOutput(t, out, "false\nfalse")
	close(release)
	// Extend the program's tail by reading after release through a second
	// source is not possible mid-run; the zhexrt-level matrix covers the
	// after-data transition. Here we close the run and assert the shape.
	if err := waitRun(t, done); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if out.String() != "false\nfalse\n" {
		t.Fatalf("output = %q", out.String())
	}
}

// TestNetStreamUsedAfterDataAndEOF pins the used transitions after data and
// EOF through the language (companion to the zero-byte rows above).
func TestNetStreamUsedAfterDataAndEOF(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("data\n"))
	}))
	defer server.Close()
	source := fmt.Sprintf(`let headers: Map<String, List<String>> = {}
let r = net.fetch("GET", %q, headers, bytes.empty()) try
let s = net.response-stream(r)
print(net.used(s))
match net.read-line(s) try
    case Option.None
        print("end")
    case Option.Some(text)
        print(text)
print(net.used(s))
match net.read-line(s) try
    case Option.None
        print("end")
    case Option.Some(text)
        print(text)
print(net.used(s))
`, server.URL)
	got := runNetStreamProgram(t, source)
	want := "false\ndata\ntrue\nend\ntrue\n"
	if got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

// TestNetStreamErrorBody pins reading a streamed 4xx body: the status is
// data, the body streams as lines, and the failed status changes nothing
// about the read surface.
func TestNetStreamErrorBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(404)
		flushWriter(t, w, "not\nfound\n")
	}))
	defer server.Close()
	source := fmt.Sprintf(`let headers: Map<String, List<String>> = {}
let r = net.fetch("GET", %q, headers, bytes.empty()) try
print(net.status(r))
let s = net.response-stream(r)
var more = true
while more
    match net.read-line(s) try
        case Option.None
            more = false
        case Option.Some(text)
            print(text)
`, server.URL+"/missing")
	got := runNetStreamProgram(t, source)
	want := "404\nnot\nfound\n"
	if got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

// TestNetStreamCancellationWakesRead pins cancellation (#337) through the
// language: a signal during a blocked read-line ends it promptly with the
// cancelled shape (operation net.read-line), the stream survives, and the
// retry after the handler completes reads the line.
func TestNetStreamCancellationWakesRead(t *testing.T) {
	release := make(chan struct{})
	requestSeen := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Headers arrive; the body stalls with zero bytes so the signal
		// lands in the blocked read, not in the fetch.
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		close(requestSeen)
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		flushWriter(t, w, "after\n")
	}))
	defer server.Close()
	source := fmt.Sprintf(`let headers: Map<String, List<String>> = {}
let r = net.fetch("GET", %q, headers, bytes.empty()) try
let s = net.response-stream(r)
print("reading")
let first = net.read-line(s) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.message(problem))
    Option.None
match net.read-line(s) try
    case Option.None
        print("end")
    case Option.Some(text)
        print(text)
`, server.URL)
	cancel := zhexrt.NewCancel()
	out, done := startCancellableRun(t, source, strings.NewReader(""), cancel, RunOptions{})
	select {
	case <-requestSeen:
	case <-time.After(3 * time.Second):
		t.Fatal("server never saw the request")
	}
	// The signal must arrive after the program entered the read: the marker
	// proves the fetch returned, a short wait lets the read block, and both
	// the in-flight and the at-entry paths surface the same cancelled shape.
	waitForOutput(t, out, "reading")
	time.Sleep(50 * time.Millisecond)
	cancel.Signal()
	waitForOutput(t, out, "net.read-line was cancelled")
	close(release)
	if err := waitRun(t, done); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	want := "reading\ncancelled\nnet.read-line\nnet.read-line was cancelled\nafter\n"
	if out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
}

// TestNetStreamPartialsAndDefaults pins partial application through the
// language: net.read-line and net.read-chunk partials keep their trailing
// defaults deferred, net.used and net.close partial like the other net words.
func TestNetStreamPartialsAndDefaults(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("one\ntwo\n"))
	}))
	defer server.Close()
	source := fmt.Sprintf(`let headers: Map<String, List<String>> = {}
let r = net.fetch("GET", %q, headers, bytes.empty()) try
let s = net.response-stream(r)
let next = net.read-line _
match next(s) try
    case Option.None
        print("end")
    case Option.Some(text)
        print(text)
match next(s) try
    case Option.None
        print("end")
    case Option.Some(text)
        print(text)
print(net.used(s))
let closer = net.close _
closer(s)
let second = net.fetch("GET", %q, headers, bytes.empty()) try
let cs = net.response-stream(second)
let take = net.read-chunk _
match take(cs) try
    case Option.None
        print("end")
    case Option.Some(data)
        print(bytes.to-utf8-lossy(data))
`, server.URL, server.URL)
	got := runNetStreamProgram(t, source)
	want := "one\ntwo\ntrue\none\ntwo\n\n"
	if got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

// TestNetReadChunkParameterOrder pins #399's order, timeout-ms before
// max-bytes as on net.read-line. Both are Int, so only behavior can tell a
// swapped call: each rejected argument must name the parameter it landed in,
// through direct calls, a one-argument call, and a two-hole partial.
func TestNetReadChunkParameterOrder(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("abcdef"))
	}))
	defer server.Close()
	source := fmt.Sprintf(`let headers: Map<String, List<String>> = {}
let r = net.fetch("GET", %q, headers, bytes.empty()) try
let s = net.response-stream(r)
let a = net.read-chunk(s, 0) catch problem
    print(error.message(problem))
    Option.None
let b = net.read-chunk(s, 1000, 0) catch problem
    print(error.message(problem))
    Option.None
let take = net.read-chunk s, _, _
match take(5000, 4) try
    case Option.None
        print("end")
    case Option.Some(data)
        print(bytes.length(data) <= 4)
`, server.URL)
	got := runNetStreamProgram(t, source)
	want := "net.read-chunk: invalid timeout-ms 0\nnet.read-chunk: invalid max-bytes 0\ntrue\n"
	if got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

// TestNetStreamDeferClose pins the cleanup idiom: defer net.close(s) runs at
// word exit.
func TestNetStreamDeferClose(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("line\n"))
	}))
	defer server.Close()
	source := fmt.Sprintf(`word first-line(url: String) -> String
    let headers: Map<String, List<String>> = {}
    let r = net.fetch("GET", url, headers, bytes.empty()) try
    let s = net.response-stream(r)
    defer net.close(s)
    match net.read-line(s) try
        case Option.None
            ""
        case Option.Some(text)
            text

print(first-line(%q) try)
`, server.URL)
	if got := runNetStreamProgram(t, source); got != "line\n" {
		t.Fatalf("output = %q", got)
	}
}

// TestNetStreamValidationRows pins argument validation through the language:
// the reason and message surface through catch, and a rejected call leaves
// the stream untouched.
func TestNetStreamValidationRows(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok\n"))
	}))
	defer server.Close()
	source := fmt.Sprintf(`let headers: Map<String, List<String>> = {}
let r = net.fetch("GET", %q, headers, bytes.empty()) try
let s = net.response-stream(r)
let bad-cap = net.read-chunk(s, 300_000, 16_777_217) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
    print(error.message(problem))
    Option.None
let bad-timeout = net.read-line(s, 0) catch problem
    print(error.detail(problem, "reason"))
    print(error.message(problem))
    Option.None
match net.read-line(s) try
    case Option.None
        print("end")
    case Option.Some(text)
        print(text)
`, server.URL)
	got := runNetStreamProgram(t, source)
	want := "net-read\nnet.read-chunk\ninvalid-argument\nnet.read-chunk: invalid max-bytes 16777217\ninvalid-argument\nnet.read-line: invalid timeout-ms 0\nok\n"
	if got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

// TestNetStreamLineTerminators pins the line law through the language: CR is
// chomped, U+2028 and U+2029 never split a line, and invalid UTF-8 decodes
// with the #350 maximal-subpart replacement.
func TestNetStreamLineTerminators(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("win\r\nse\u2028cond\u2029third\nraw\xffbyte\n"))
	}))
	defer server.Close()
	source := fmt.Sprintf(`let headers: Map<String, List<String>> = {}
let r = net.fetch("GET", %q, headers, bytes.empty()) try
let s = net.response-stream(r)
var more = true
while more
    match net.read-line(s) try
        case Option.None
            more = false
        case Option.Some(text)
            print(text)
`, server.URL)
	got := runNetStreamProgram(t, source)
	want := "win\nse\u2028cond\u2029third\nraw\uFFFDbyte\n"
	if got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

// TestNetStreamResourceRules pins the static rules for the read words:
// wrong-direction resource calls and wrong argument types are compile-time
// argument-type errors, and the ordinary positions accept them.
func TestNetStreamResourceRules(t *testing.T) {
	for _, tc := range []struct{ name, source, want string }{
		{"used on response", "word f(r: NetResponse) -> Bool\n    net.used(r)\n", "argument 1 of net.used requires type NetStream, found NetResponse"},
		{"close on response", "word f(r: NetResponse)\n    net.close(r)\n", "argument 1 of net.close requires type NetStream, found NetResponse"},
		{"read-line on response", "word f(r: NetResponse) -> Bool\n    net.read-line(r) try\n    true\n", "argument 1 of net.read-line requires type NetStream, found NetResponse"},
		{"read-chunk on response", "word f(r: NetResponse) -> Bool\n    net.read-chunk(r) try\n    true\n", "argument 1 of net.read-chunk requires type NetStream, found NetResponse"},
		{"read-line string timeout", "word f(s: NetStream) -> Bool\n    net.read-line(s, \"x\") try\n    true\n", "argument 2 of net.read-line requires type Int, found String"},
		{"read-chunk bytes timeout-ms", "word f(s: NetStream) -> Bool\n    net.read-chunk(s, bytes.empty()) try\n    true\n", "argument 2 of net.read-chunk requires type Int, found Bytes"},
		{"read-line on wrong stream", "word f(b: Buffer) -> Bool\n    true\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := tc.source
			if tc.name == "read-line on wrong stream" {
				source = "word f(b: Buffer) -> Bool\n    net.read-line(b) try\n    true\n"
			}
			_, err := Compile("net.zhex", source)
			if err == nil {
				t.Fatalf("compiled; want a diagnostic (%s)", tc.name)
			}
			code, _ := codeOf(t, err)
			if code != "argument-type" {
				t.Fatalf("code = %s, want argument-type (%v)", code, err)
			}
			if tc.want != "" && !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.want)
			}
		})
	}
	// Allowed positions: word parameters, the loop/match vocabulary, defer
	// cleanup, and explicit full-arity calls.
	allowed := `word read-all(s: NetStream) -> Int
    defer net.close(s)
    var count = 0
    var more = true
    while more
        match net.read-line(s, 1000, 4096) try
            case Option.None
                more = false
            case Option.Some(text)
                count = count + text.length(text)
    count
`
	if _, err := Compile("net.zhex", allowed); err != nil {
		t.Fatalf("allowed positions rejected: %v", err)
	}
}

// TestNetStreamUnhandledFailureDiagnostic pins the top-level unhandled
// net-read diagnostic: code, learn URL, and exit status through Run.
func TestNetStreamUnhandledFailureDiagnostic(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Headers arrive, the body never does: the read stalls past its
		// one-millisecond timeout. The stall is bounded so the failed run's
		// unclosed stream never pins the test server's shutdown.
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer server.Close()
	source := fmt.Sprintf(`let headers: Map<String, List<String>> = {}
let r = net.fetch("GET", %q, headers, bytes.empty()) try
let s = net.response-stream(r)
let line = net.read-line(s, 1) try
`, server.URL)
	out := &safeBuffer{}
	err := Run("net.zhex", source, strings.NewReader(""), out)
	if err == nil {
		t.Fatal("run succeeded; want an unhandled net-read diagnostic")
	}
	text := err.Error()
	if !strings.Contains(text, "net.read-line: timed out after 1 ms") {
		t.Fatalf("diagnostic %q does not contain the safe message", text)
	}
	report, ok := Report(err)
	if !ok {
		t.Fatalf("net-read error does not report: %v", err)
	}
	var parsed struct {
		Code string
		URL  string
	}
	if err := json.Unmarshal([]byte(report), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.Code != "net-read" || parsed.URL != "https://desireco.github.io/zhex/errors.html#net-read" {
		t.Fatalf("report = %+v", parsed)
	}
}
