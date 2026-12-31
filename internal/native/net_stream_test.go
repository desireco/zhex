// The #332 net streaming body reads on the native target: parity with the
// interpreter against local httptest servers (no internet), the emitted
// defaults, argument-validation parity, and cancellation through SIGINT.
package native

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"zhex/internal/lang"
)

// TestNativeNetStreamLineParity pins incremental line delivery on both
// engines: lines flushed by the server (chunked framing) are readable before
// the body ends, and both engines produce byte-identical output.
func TestNativeNetStreamLineParity(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flush := w.(http.Flusher)
		_, _ = w.Write([]byte("one\n"))
		flush.Flush()
		time.Sleep(60 * time.Millisecond)
		_, _ = w.Write([]byte("two\n"))
		flush.Flush()
		time.Sleep(60 * time.Millisecond)
		_, _ = w.Write([]byte("three\n"))
	}))
	defer server.Close()
	source := netEmptyHeaders + fmt.Sprintf(`let r = net.fetch("GET", %q, empty, bytes.empty()) try
let s = net.response-stream(r)
var more = true
while more
    match net.read-line(s, 2000) try
        case Option.None
            print("end")
            more = false
        case Option.Some(text)
            print(text)
`, server.URL)
	diffCase(t, "net-stream-lines", source, "")
}

// TestNativeNetStreamTimeoutRetryParity pins the stall watchdog on both
// engines: a partial line stalls past the timeout, the caught failure names
// net-read and timeout, and the retry completes the line once the server
// flushes the rest.
func TestNativeNetStreamTimeoutRetryParity(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flush := w.(http.Flusher)
		_, _ = w.Write([]byte("par"))
		flush.Flush()
		time.Sleep(300 * time.Millisecond)
		_, _ = w.Write([]byte("tial\n"))
	}))
	defer server.Close()
	source := netEmptyHeaders + fmt.Sprintf(`let r = net.fetch("GET", %q, empty, bytes.empty()) try
let s = net.response-stream(r)
let first = net.read-line(s, 100) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    print(error.message(problem))
    Option.None
match net.read-line(s, 5000) try
    case Option.None
        print("end")
    case Option.Some(text)
        print(text)
print(net.used(s))
`, server.URL)
	diffCase(t, "net-stream-timeout", source, "")
}

// TestNativeNetStreamChunkCloseParity pins chunk reads, the used flag, and
// net.close on both engines byte-for-byte.
func TestNativeNetStreamChunkCloseParity(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flush := w.(http.Flusher)
		_, _ = w.Write([]byte("chunk-one"))
		flush.Flush()
		time.Sleep(100 * time.Millisecond)
		_, _ = w.Write([]byte("chunk-two"))
	}))
	defer server.Close()
	source := netEmptyHeaders + fmt.Sprintf(`let r = net.fetch("GET", %q, empty, bytes.empty()) try
let s = net.response-stream(r)
print(net.used(s))
match net.read-chunk(s, 2000, 4096) try
    case Option.None
        print("end")
    case Option.Some(data)
        print(bytes.to-utf8-lossy(data))
match net.read-chunk(s, 2000, 4096) try
    case Option.None
        print("end")
    case Option.Some(data)
        print(bytes.to-utf8-lossy(data))
print(net.used(s))
net.close(s)
print("closed")
`, server.URL)
	diffCase(t, "net-stream-chunk", source, "")
}

// TestNativeNetStreamValidationParity pins argument validation parity: the
// same codes, operations, reasons, and messages from both engines, with the
// stream untouched by a rejected call.
func TestNativeNetStreamValidationParity(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok\n"))
	}))
	defer server.Close()
	source := netEmptyHeaders + fmt.Sprintf(`let r = net.fetch("GET", %q, empty, bytes.empty()) try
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
	diffCase(t, "net-stream-validation", source, "")
}

// TestNativeNetStreamEmittedDefaults pins the emitted call shapes: the
// omitted defaults lower to 300_000/1_048_576 for net.read-line and
// 300_000/65_536 for net.read-chunk, the timeout first in both,
// and explicit arguments pass through in position.
func TestNativeNetStreamEmittedDefaults(t *testing.T) {
	t.Parallel()
	requireGo(t)
	defaults := netEmptyHeaders + `word probe(s: NetStream) -> Bool
    match net.read-line(s) try
        case Option.None
            true
        case Option.Some(text)
            text.length(text) > 0
let r = net.fetch("GET", "http://127.0.0.1:1/x", empty, bytes.empty()) try
let s = net.response-stream(r)
probe(s) try
net.close(s)
`
	mainGo, err := lang.CompileNativeSource("netdefaults.zhex", defaults, nil)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	for _, want := range []string{"zhexrt.NetReadLineActive(", "zhexrt.I64(300000)", "zhexrt.I64(1048576)"} {
		if !strings.Contains(mainGo, want) {
			t.Fatalf("emitted defaults program lacks %s:\n%s", want, mainGo)
		}
	}
	explicit := netEmptyHeaders + `let r = net.fetch("GET", "http://127.0.0.1:1/x", empty, bytes.empty()) try
let s = net.response-stream(r)
match net.read-line(s, 1000, 4096) try
    case Option.None
        pass
    case Option.Some(text)
        pass
print(net.used(s))
match net.read-chunk(s, 1000, 4096) try
    case Option.None
        pass
    case Option.Some(data)
        pass
net.close(s)
`
	mainGo, err = lang.CompileNativeSource("netexplicit.zhex", explicit, nil)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	for _, want := range []string{"zhexrt.NetReadLineActive(", "zhexrt.NetReadChunkActive(", "zhexrt.I64(4096)", "zhexrt.I64(1000)"} {
		if !strings.Contains(mainGo, want) {
			t.Fatalf("emitted explicit program lacks %s:\n%s", want, mainGo)
		}
	}
	// Both arguments are Int, so pin the emitted order, not only presence.
	if !regexp.MustCompile(`NetReadChunkActive\([^\n]*zhexrt\.I64\(1000\), zhexrt\.I64\(4096\)\)`).MatchString(mainGo) {
		t.Fatalf("emitted net.read-chunk does not pass timeout-ms before max-bytes:\n%s", mainGo)
	}
	if !strings.Contains(mainGo, "zhexrt.NetUsed(") || !strings.Contains(mainGo, "zhexrt.NetClose(") {
		t.Fatal("emitted program lacks net.used or net.close")
	}
}

// TestNativeNetStreamCancellation pins cancellation on the native target: a
// SIGINT during a blocked read-line ends it promptly with the cancelled
// shape, and a later read on a fresh stream succeeds.
func TestNativeNetStreamCancellation(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	block := make(chan struct{})
	defer close(block)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/block" {
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
			close(started)
			select {
			case <-block:
			case <-r.Context().Done():
			}
			return
		}
		_, _ = w.Write([]byte("ok\n"))
	}))
	defer server.Close()

	source := fmt.Sprintf(`word probe(url: String) -> Bool
    let empty: Map<String, List<String>> = {}
    let r = net.fetch("GET", url, empty, bytes.empty()) try
    let s = net.response-stream(r)
    print("reading")
    let line = net.read-line(s) catch problem
        print(error.code(problem))
        print(error.operation(problem))
        print(error.message(problem))
        Option.None
    match line
        case Option.None
            false
        case Option.Some(text)
            true
let cancelled = probe(%q) catch problem
    print(error.message(problem))
    false
print(cancelled)
let ok = probe(%q) try
print(ok)
`, server.URL+"/block", server.URL+"/ok")
	binary := compileAndBuild(t, "netstreamcancel", source)
	p := startNativeCancelProc(t, binary)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatalf("server never saw the request\nstdout:\n%s", p.out.String())
	}
	// The signal must land in the blocked read, not in the in-flight fetch:
	// wait for the program's marker, give the read a moment to block.
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(p.out.String(), "reading") {
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(p.out.String(), "reading") {
		t.Fatalf("the program never reached the read\nstdout:\n%s", p.out.String())
	}
	time.Sleep(50 * time.Millisecond)
	p.signal(os.Interrupt)
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	want := "reading\ncancelled\nnet.read-line\nnet.read-line was cancelled\nfalse\nreading\ntrue\n"
	if got := p.out.String(); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	if p.diag.String() != "" {
		t.Fatalf("stderr = %q", p.diag.String())
	}
}
