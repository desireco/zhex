package native

import (
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// Loopback-only native tests for the net server seam (#341): the compiled
// binary serves on 127.0.0.1 port 0; the test's Go client connects back.
// The interpreter side of every behavior is pinned by internal/lang's
// net_server_test.go; these rows prove the compiled target matches the
// same laws with the same runtime code.

// startNativeServer builds the binary, starts it, waits for its PORT
// line, and registers cleanup. Uses the cancel-proc harness (in-memory
// captured output, kill cleanup, optional signals).
func startNativeServer(t *testing.T, name, source string) (*nativeCancelProc, string) {
	t.Helper()
	binary := compileAndBuild(t, name, source)
	p := startNativeCancelProc(t, binary)
	waitForNativeOutput(t, p.out, "PORT ")
	port := ""
	for _, l := range strings.Split(p.out.String(), "\n") {
		if strings.HasPrefix(l, "PORT ") {
			port = strings.TrimSpace(strings.TrimPrefix(l, "PORT "))
		}
	}
	return p, port
}

func TestNativeNetServerGetRespondParity(t *testing.T) {
	t.Parallel()
	requireGo(t)
	p, port := startNativeServer(t, "netparity", `let l = net.listen("127.0.0.1", 0) try
print("PORT " + net.port(l))
defer net.close-listener(l)
let r = net.accept(l, 10000) catch (Option.None)
match r
    case Option.None
        console.fail("timeout")
    case Option.Some(req)
        print("METHOD " + net.method(req))
        print("URL " + net.request-url(req))
        net.respond(req, 200, "OK", {}, bytes.from-utf8("parity")) try
`)
	resp, err := http.Get("http://127.0.0.1:" + port + "/x?y=2")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "parity" {
		t.Fatalf("body %q", body)
	}
	_ = p.cmd.Process.Kill()
	<-p.waitDone
	masked := strings.ReplaceAll(p.out.String(), port, "<port>")
	want := "PORT <port>\nMETHOD GET\nURL http://127.0.0.1:<port>/x?y=2\n"
	if masked != want {
		t.Fatalf("output = %q, want %q", masked, want)
	}
}

func TestNativeNetServerStreamingIncremental(t *testing.T) {
	t.Parallel()
	requireGo(t)
	p, port := startNativeServer(t, "netstream", `let l = net.listen("127.0.0.1", 0) try
print("PORT " + net.port(l))
defer net.close-listener(l)
let r = net.accept(l, 20000) catch (Option.None)
match r
    case Option.None
        console.fail("timeout")
    case Option.Some(req)
        let w = net.respond-stream(req, 200, "OK", {}) try
        net.write-chunk(w, bytes.from-utf8("chunk-one")) try
        print("CHUNK1")
        let line = read-line("") catch ""
        net.write-chunk(w, bytes.from-utf8("chunk-two")) try
        net.finish-response(w) try
`)
	conn, err := net.Dial("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	_, _ = conn.Write([]byte("GET /s HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n"))
	buf := make([]byte, 256)
	var got []byte
	for !strings.Contains(string(got), "chunk-one") {
		n, rerr := conn.Read(buf)
		got = append(got, buf[:n]...)
		if rerr != nil {
			t.Fatalf("read before chunk 1: %v (%q)", rerr, got)
		}
	}
	// Chunk 1 is in hand before chunk 2 was written; let the program
	// proceed past its read-line gate.
	_, _ = p.stdin.Write([]byte("go\n"))
	waitForNativeOutput(t, p.out, "CHUNK1")
	rest, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("tail read: %v", err)
	}
	if !strings.Contains(string(rest), "chunk-two") || !strings.Contains(string(rest), "0\r\n\r\n") {
		t.Fatalf("tail = %q", rest)
	}
	_ = p.cmd.Process.Kill()
	<-p.waitDone
}

func TestNativeNetServerValidationAndReasons(t *testing.T) {
	t.Parallel()
	requireGo(t)
	source := `let l = net.listen("127.0.0.1", 0) try
print("PORT " + net.port(l))
defer net.close-listener(l)
let r = net.accept(l, 10000) catch (Option.None)
match r
    case Option.None
        console.fail("timeout")
    case Option.Some(req)
        net.respond(req, 99, "OK", {}, bytes.empty()) catch e
            print(error.code(e) + " " + error.detail(e, "reason"))
        net.respond(req, 200, "OK", {}, bytes.empty()) try
        net.respond(req, 200, "OK", {}, bytes.empty()) catch e
            print(error.code(e) + " " + error.detail(e, "reason"))
`
	p, port := startNativeServer(t, "netreasons", source)
	resp, err := http.Get("http://127.0.0.1:" + port + "/")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	_, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	// The client has its response before the program prints the last line.
	waitForNativeOutput(t, p.out, "already-responded")
	_ = p.cmd.Process.Kill()
	<-p.waitDone
	out := p.out.String()
	for _, want := range []string{"net-respond invalid-argument", "net-respond already-responded"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q: %s", want, out)
		}
	}
	if !strings.Contains(out, "PORT") {
		t.Fatalf("no port line: %s", out)
	}
}

func TestNativeNetServerTimeoutAndSequential(t *testing.T) {
	t.Parallel()
	requireGo(t)
	var source strings.Builder
	source.WriteString("let l = net.listen(\"127.0.0.1\", 0) try\nprint(\"PORT \" + net.port(l))\ndefer net.close-listener(l)\nlet r = net.accept(l, 150) catch (Option.None)\nmatch r\n    case Option.None\n        print(\"timeout\")\n    case Option.Some(x)\n        console.fail(\"unexpected\")\n")
	source.WriteString("var i = 0\nwhile i < 3\n    let r = net.accept(l, 10000) catch (Option.None)\n    match r\n        case Option.None\n            console.fail(\"timeout\")\n        case Option.Some(req)\n            net.respond(req, 200, \"OK\", {}, bytes.from-utf8(\"reply \" + i)) try\n    i = i + 1\n")
	p, port := startNativeServer(t, "netseq", source.String())
	waitForNativeOutput(t, p.out, "timeout") // the 150ms accept timeout elapses untouched
	client := &http.Client{}
	for i := 0; i < 3; i++ {
		resp, err := client.Get("http://127.0.0.1:" + port + "/")
		if err != nil {
			t.Fatalf("get %d: %v", i, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(body) != "reply "+itoa(i) {
			t.Fatalf("reply %d = %q", i, body)
		}
	}
	_ = p.cmd.Process.Kill()
	<-p.waitDone
	if !strings.Contains(p.out.String(), "timeout") {
		t.Fatalf("timeout leg missing: %s", p.out.String())
	}
}

func itoa(i int) string {
	digits := ""
	if i == 0 {
		return "0"
	}
	for i > 0 {
		digits = string(rune('0'+i%10)) + digits
		i /= 10
	}
	return digits
}

func TestNativeNetServerDeferCloseAndFinish(t *testing.T) {
	t.Parallel()
	requireGo(t)
	p, port := startNativeServer(t, "netdefer", `word finishQuietly(w: NetResponseWriter) -> Unit
    net.finish-response(w) catch e
        print("finish failed " + error.code(e))

let l = net.listen("127.0.0.1", 0) try
print("PORT " + net.port(l))
defer net.close-listener(l)
let r = net.accept(l, 10000) catch (Option.None)
match r
    case Option.None
        console.fail("timeout")
    case Option.Some(req)
        let w = net.respond-stream(req, 200, "OK", {}) try
        defer finishQuietly(w)
        net.write-chunk(w, bytes.from-utf8("one")) try
`)
	conn, err := net.Dial("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	_, _ = conn.Write([]byte("GET / HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n"))
	buf := make([]byte, 256)
	var got []byte
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(string(got), "0\r\n\r\n") && time.Now().Before(deadline) {
		n, rerr := conn.Read(buf)
		got = append(got, buf[:n]...)
		if rerr != nil {
			break
		}
	}
	if !strings.Contains(string(got), "one") || !strings.Contains(string(got), "0\r\n\r\n") {
		t.Fatalf("body = %q, want the chunk and the deferred terminal chunk", got)
	}
	_ = p.cmd.Process.Kill()
	<-p.waitDone
}

func TestNativeNetServerEmittedGoModHasNoExternalRequires(t *testing.T) {
	t.Parallel()
	requireGo(t)
	dir := t.TempDir()
	outDir := dir + "/netmod"
	if err := Compile("netmod.zhex", "let l = net.listen(\"127.0.0.1\", 0) try\nnet.close-listener(l)\n", outDir, nil); err != nil {
		t.Fatalf("compile: %v", err)
	}
	mod, err := os.ReadFile(outDir + "/go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(mod), "require") {
		t.Fatalf("go.mod has requires:\n%s", mod)
	}
}
