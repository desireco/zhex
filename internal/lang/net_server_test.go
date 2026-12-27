package lang

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"zhex/internal/zhexrt"
)

// Loopback-only spec tests for the net server seam (#341): every program
// listens on 127.0.0.1 port 0, prints its bound port, and the test's Go
// client connects back. No fixed ports, no external network, bounded
// waits everywhere.

// runServerProgram runs a Zhex server program on a background goroutine
// with live output, waits for its printed `PORT <n>` line, hands the port
// to client together with the live line channel (PORT excluded), and
// joins the run. All t.Fatalf calls run in the test goroutine.
func runServerProgram(t *testing.T, source string, client func(t *testing.T, port string, lines <-chan string), options ...func(*RunOptions)) {
	t.Helper()
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		opts := RunOptions{}
		for _, f := range options {
			f(&opts)
		}
		err := RunWithModulesOptions("srv.zhex", source, strings.NewReader(""), pw, opts, nil)
		pw.Close() // unblock the line reader on every exit path
		done <- err
	}()
	lines := make(chan string, 64)
	portCh := make(chan string, 1)
	go func() {
		reader := bufio.NewReader(pr)
		for {
			line, err := reader.ReadString('\n')
			if line != "" {
				trimmed := strings.TrimRight(line, "\n")
				if strings.HasPrefix(trimmed, "PORT ") && len(portCh) == 0 {
					portCh <- strings.TrimSpace(strings.TrimPrefix(trimmed, "PORT "))
				} else {
					lines <- trimmed
				}
			}
			if err != nil {
				close(lines)
				close(portCh)
				return
			}
		}
	}()
	var port string
	select {
	case p, ok := <-portCh:
		if !ok || p == "" {
			err := <-done
			t.Fatalf("program printed no port: %v", err)
		}
		port = p
	case err := <-done:
		t.Fatalf("program exited before printing a port: %v", err)
	}
	client(t, port, lines)
	if err := <-done; err != nil {
		t.Fatalf("program failed: %v", err)
	}
}

// readLines collects n lines from the live output channel, with a short
// deadline that returns what arrived.
func readLines(t *testing.T, lines <-chan string, n int) []string {
	t.Helper()
	var got []string
	for len(got) < n {
		select {
		case line, ok := <-lines:
			if !ok {
				return got
			}
			got = append(got, line)
		case <-time.After(3 * time.Second):
			return got
		}
	}
	return got
}

func TestNetListenPortAndEphemeralDiscovery(t *testing.T) {
	runServerProgram(t, `let l = net.listen("127.0.0.1", 0) try
print("PORT " + net.port(l))
defer net.close-listener(l)
let r = net.accept(l, 5000) catch (Option.None)
match r
    case Option.None
        console.fail("timeout")
    case Option.Some(req)
        net.respond(req, 200, "OK", {}, bytes.from-utf8("port " + net.port(l))) try
`, func(t *testing.T, port string, lines <-chan string) {
		resp, err := http.Get("http://127.0.0.1:" + port + "/")
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if string(body) != "port "+port {
			t.Fatalf("body = %q, want port %s", body, port)
		}
	})
}

func TestNetAcceptGetRoundTripAndAccessors(t *testing.T) {
	runServerProgram(t, `let l = net.listen("127.0.0.1", 0) try
print("PORT " + net.port(l))
defer net.close-listener(l)
let r = net.accept(l, 5000) catch (Option.None)
match r
    case Option.None
        console.fail("timeout")
    case Option.Some(req)
        print("METHOD " + net.method(req))
        print("URL " + net.request-url(req))
        let headers = net.request-headers(req)
        for k in map.keys(headers)
            print("H " + k)
        net.respond(req, 200, "OK", {}, bytes.from-utf8("ok")) try
`, func(t *testing.T, port string, lines <-chan string) {
		req, err := http.NewRequest("GET", "http://127.0.0.1:"+port+"/hello?x=1", nil)
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		req.Header.Set("X-MiXeD", "one")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("do: %v", err)
		}
		defer resp.Body.Close()
		_, _ = io.ReadAll(resp.Body)
		got := readLines(t, lines, 6)
		want := map[string]bool{
			"METHOD GET": true,
			"URL http://127.0.0.1:" + port + "/hello?x=1": true,
		}
		for _, line := range got {
			if want[line] {
				delete(want, line)
			}
			if strings.HasPrefix(line, "H ") {
				key := strings.TrimPrefix(line, "H ")
				if key != strings.ToLower(key) {
					t.Fatalf("header key not lowercased: %q", key)
				}
			}
		}
		for missing := range want {
			t.Fatalf("missing printed line %q; got %v", missing, got)
		}
	})
}

func TestNetAcceptTimeoutReturnsOptionNone(t *testing.T) {
	var out bytes.Buffer
	start := time.Now()
	err := Run("t.zhex", `let l = net.listen("127.0.0.1", 0) try
defer net.close-listener(l)
let r = net.accept(l, 150) catch (Option.None)
match r
    case Option.None
        print("timeout")
    case Option.Some(req)
        print("got one")
`, strings.NewReader(""), &out)
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != "timeout\n" {
		t.Fatalf("output %q", out.String())
	}
	if time.Since(start) > time.Second {
		t.Fatalf("accept timeout waited %v", time.Since(start))
	}
}

func TestNetAcceptNegativeTimeoutInvalidArgument(t *testing.T) {
	var out bytes.Buffer
	err := Run("t.zhex", `let l = net.listen("127.0.0.1", 0) try
let r = net.accept(l, -1) catch e
    print(error.code(e))
    print(error.operation(e))
    print(error.detail(e, "reason"))
    print(error.message(e))
    Option.None
match r
    case Option.None
        print("caught")
    case Option.Some(unexpected)
        print("unexpected request " + net.method(unexpected))
`, strings.NewReader(""), &out)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"net-accept", "net.accept", "invalid-argument", "-1", "caught"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("output missing %q: %s", want, out.String())
		}
	}
}

func TestNetRespondBytesStatusHeadersAndCookies(t *testing.T) {
	runServerProgram(t, `let l = net.listen("127.0.0.1", 0) try
print("PORT " + net.port(l))
defer net.close-listener(l)
let r = net.accept(l, 5000) catch (Option.None)
match r
    case Option.None
        console.fail("timeout")
    case Option.Some(req)
        var headers: Map<String, List<String>> = {}
        headers = map.put(headers, "Set-Cookie", ["a=1", "b=2"])
        headers = map.put(headers, "Content-Type", ["text/plain"])
        net.respond(req, 404, "Not Found", headers, bytes.from-list([0, 255, 65, 10]) try) try
`, func(t *testing.T, port string, lines <-chan string) {
		resp, err := http.Get("http://127.0.0.1:" + port + "/")
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.Status != "404 Not Found" {
			t.Fatalf("status %q", resp.Status)
		}
		if !bytes.Equal(body, []byte{0, 255, 65, 10}) {
			t.Fatalf("body %x", body)
		}
		var cookies []string
		for _, c := range resp.Cookies() {
			cookies = append(cookies, c.Name+"="+c.Value)
		}
		if strings.Join(cookies, ",") != "a=1,b=2" {
			t.Fatalf("cookies %v", cookies)
		}
	})
}

func TestNetRespondStreamIncrementalClientReceivesChunksInOrder(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "marker")
	runServerProgram(t, `let l = net.listen("127.0.0.1", 0) try
print("PORT " + net.port(l))
defer net.close-listener(l)
let r = net.accept(l, 10000) catch (Option.None)
match r
    case Option.None
        console.fail("timeout")
    case Option.Some(req)
        var headers: Map<String, List<String>> = {}
        headers = map.put(headers, "Content-Type", ["text/event-stream"])
        let w = net.respond-stream(req, 200, "OK", headers) try
        net.write-chunk(w, bytes.from-utf8("data: one\n\n")) try
        while not file.exists("`+marker+`")
            let tick = 0
        net.write-chunk(w, bytes.from-utf8("data: two\n\n")) try
        net.finish-response(w) catch e
            print("finish failed " + error.code(e))
        print("done")
`, func(t *testing.T, port string, lines <-chan string) {
		conn, err := net.DialTimeout("tcp", "127.0.0.1:"+port, 3*time.Second)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer conn.Close()
		_, err = conn.Write([]byte("GET /stream HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n"))
		if err != nil {
			t.Fatalf("write: %v", err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		buf := make([]byte, 256)
		// Read until chunk 1 is fully received — this must happen while
		// the program is still waiting on the marker file.
		var got []byte
		for !bytes.Contains(got, []byte("data: one\n\n")) {
			n, err := conn.Read(buf)
			got = append(got, buf[:n]...)
			if err != nil {
				t.Fatalf("read before chunk 1: %v (got %q)", err, got)
			}
		}
		if !bytes.Contains(got, []byte("Transfer-Encoding: chunked")) {
			t.Fatalf("head = %q", got)
		}
		if err := os.WriteFile(marker, []byte("go"), 0o644); err != nil {
			t.Fatal(err)
		}
		// Only now does the program write chunk 2; read to clean EOF.
		rest, err := io.ReadAll(conn)
		if err != nil {
			t.Fatalf("tail read: %v", err)
		}
		if !bytes.Contains(rest, []byte("data: two\n\n")) || !bytes.Contains(rest, []byte("0\r\n\r\n")) {
			t.Fatalf("tail = %q", rest)
		}
	})
}

func TestNetWriteChunkPeerDisconnectCaught(t *testing.T) {
	var out netOutBuffer
	errCh := make(chan error, 1)
	go func() {
		// 1000 chunks of 64 KiB overrun every socket buffer, so a write must
		// meet the closed connection.
		errCh <- Run("t.zhex", `let chunk = bytes.from-utf8(text.repeat("x", 65536))
word push(w: NetResponseWriter, data: Bytes) -> Result<Unit, Error>
    ok(net.write-chunk(w, data) try)

let l = net.listen("127.0.0.1", 0) try
print("PORT " + net.port(l))
let r = net.accept(l, 5000) catch (Option.None)
match r
    case Option.None
        console.fail("timeout")
    case Option.Some(req)
        let w = net.respond-stream(req, 200, "OK", {}) try
        var i = 0
        while i < 1000
            push(w, chunk) catch e
                print(error.code(e))
                print(error.detail(e, "reason"))
                print("stopped")
                i = 1000
            i = i + 1
        net.finish-response(w) catch e
            print(error.code(e))
`, strings.NewReader(""), &out)
	}()
	port := readPrintedPort(t, &out, errCh)
	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+port, 3*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	_, _ = conn.Write([]byte("GET / HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n"))
	_ = conn.Close() // never reads
	if err := <-errCh; err != nil {
		t.Fatalf("run: %v", err)
	}
	for _, want := range []string{"net-respond", "write-failed"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("output missing %q: %s", want, out.String())
		}
	}
}

// syncBuffer is a bytes.Buffer safe for one writer goroutine and the
// test's readers.
type netOutBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *netOutBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *netOutBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// readPrintedPort scans a buffered run's output for its PORT line while
// the run is still going.
func readPrintedPort(t *testing.T, out *netOutBuffer, errCh chan error) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		for _, line := range strings.Split(out.String(), "\n") {
			if strings.HasPrefix(line, "PORT ") {
				return strings.TrimSpace(strings.TrimPrefix(line, "PORT "))
			}
		}
		select {
		case err := <-errCh:
			t.Fatalf("run exited before printing a port: %v (out %q)", err, out.String())
		case <-time.After(50 * time.Millisecond):
		}
	}
	t.Fatalf("no port line in %q", out.String())
	return ""
}

func TestNetRespondTwiceAlreadyResponded(t *testing.T) {
	runServerProgram(t, `word respondAgain(req: NetRequest) -> Result<Unit, Error>
    ok(net.respond(req, 200, "OK", {}, bytes.empty()) try)

word tryStream(req: NetRequest)
    net.respond-stream(req, 200, "OK", {}) try
    print("")

let l = net.listen("127.0.0.1", 0) try
print("PORT " + net.port(l))
defer net.close-listener(l)
let r = net.accept(l, 5000) catch (Option.None)
match r
    case Option.None
        console.fail("timeout")
    case Option.Some(req)
        net.respond(req, 200, "OK", {}, bytes.empty()) try
        respondAgain(req) catch e
            print(error.code(e))
            print(error.detail(e, "reason"))
        tryStream(req) catch e
            print(error.code(e))
            print(error.detail(e, "reason"))
`, func(t *testing.T, port string, lines <-chan string) {
		resp, err := http.Get("http://127.0.0.1:" + port + "/")
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		defer resp.Body.Close()
		_, _ = io.ReadAll(resp.Body)
		got := readLines(t, lines, 4)
		joined := strings.Join(got, "\n")
		if strings.Count(joined, "net-respond") < 2 || strings.Count(joined, "already-responded") < 2 {
			t.Fatalf("want two already-responded reports, got %v", got)
		}
	})
}

func TestNetRespondValidationDiagnostics(t *testing.T) {
	runServerProgram(t, `let l = net.listen("127.0.0.1", 0) try
print("PORT " + net.port(l))
defer net.close-listener(l)
let r = net.accept(l, 5000) catch (Option.None)
match r
    case Option.None
        console.fail("timeout")
    case Option.Some(req)
        net.respond(req, 99, "OK", {}, bytes.empty()) catch e
            print("A " + error.code(e) + " " + error.detail(e, "reason"))
        net.respond(req, 200, "", {}, bytes.empty()) catch e
            print("B " + error.code(e) + " " + error.detail(e, "reason"))
        var bad: Map<String, List<String>> = {}
        bad = map.put(bad, "Content-Length", ["5"])
        net.respond(req, 200, "OK", bad, bytes.empty()) catch e
            print("C " + error.code(e) + " " + error.detail(e, "reason"))
        var value: Map<String, List<String>> = {}
        value = map.put(value, "X-Nope", ["bad\x02value"])
        net.respond(req, 200, "OK", value, bytes.empty()) catch e
            print("D " + error.code(e) + " " + error.detail(e, "reason"))
        net.respond(req, 200, "OK", {}, bytes.from-utf8("fine")) try
        print("E ok")
`, func(t *testing.T, port string, lines <-chan string) {
		conn, err := net.DialTimeout("tcp", "127.0.0.1:"+port, 3*time.Second)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("GET / HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n"))
		// Give the server a moment: every validation failure must write
		// zero bytes; the final valid respond is the first.
		time.Sleep(500 * time.Millisecond)
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		buf := make([]byte, 256)
		n, _ := conn.Read(buf)
		if !bytes.HasPrefix(buf[:n], []byte("HTTP/1.1 200 OK")) {
			t.Fatalf("first response bytes = %q, want the final valid respond", buf[:n])
		}
		got := readLines(t, lines, 5)
		joined := strings.Join(got, "\n")
		for _, want := range []string{"A net-respond invalid-argument", "B net-respond invalid-argument", "C net-respond invalid-header", "D net-respond invalid-header", "E ok"} {
			if !strings.Contains(joined, want) {
				t.Fatalf("missing %q in %v", want, got)
			}
		}
	})
}

func TestNetRequestHeadersLowercaseSortedFresh(t *testing.T) {
	runServerProgram(t, `let l = net.listen("127.0.0.1", 0) try
print("PORT " + net.port(l))
defer net.close-listener(l)
let r = net.accept(l, 5000) catch (Option.None)
match r
    case Option.None
        console.fail("timeout")
    case Option.Some(req)
        let headers = net.request-headers(req)
        for k in map.keys(headers)
            print("H " + k)
        map.put(headers, "Injected", ["no"])
        let again = net.request-headers(req)
        if map.contains(again, "Injected")
            print("LEAKED")
        else
            print("FRESH")
        net.respond(req, 200, "OK", {}, bytes.empty()) try
`, func(t *testing.T, port string, lines <-chan string) {
		req, err := http.NewRequest("GET", "http://127.0.0.1:"+port+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Z-Last", "1")
		req.Header.Set("X-MiXeD", "one")
		req.Header.Add("X-MiXeD", "two")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("do: %v", err)
		}
		defer resp.Body.Close()
		_, _ = io.ReadAll(resp.Body)
		got := readLines(t, lines, 8)
		var hostKeys []string
		fresh := false
		for _, line := range got {
			if strings.HasPrefix(line, "H ") {
				hostKeys = append(hostKeys, strings.TrimPrefix(line, "H "))
			}
			if line == "FRESH" {
				fresh = true
			}
			if line == "LEAKED" {
				t.Fatal("request-headers map mutation leaked into the request")
			}
		}
		joined := strings.Join(hostKeys, ",")
		if !strings.Contains(joined, "x-mixed") || !strings.Contains(joined, "z-last") {
			t.Fatalf("keys = %q", joined)
		}
		if strings.Contains(joined, "X-MiXeD") || strings.Contains(joined, "Z-Last") {
			t.Fatalf("keys not lowercased: %q", joined)
		}
		if !fresh {
			t.Fatalf("freshness flag missing in %v", got)
		}
	})
}

func TestNetRequestURLWithAndWithoutHost(t *testing.T) {
	runServerProgram(t, `let l = net.listen("127.0.0.1", 0) try
print("PORT " + net.port(l))
defer net.close-listener(l)
let first = net.accept(l, 10000) catch (Option.None)
match first
    case Option.None
        console.fail("timeout")
    case Option.Some(req)
        print("URL1 " + net.request-url(req))
        net.respond(req, 200, "OK", {}, bytes.empty()) try
let second = net.accept(l, 10000) catch (Option.None)
match second
    case Option.None
        console.fail("timeout")
    case Option.Some(req)
        print("URL2 " + net.request-url(req))
        net.respond(req, 200, "OK", {}, bytes.empty()) try
`, func(t *testing.T, port string, lines <-chan string) {
		req, err := http.NewRequest("GET", "http://127.0.0.1:"+port+"/path", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "example.test"
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("do: %v", err)
		}
		_, _ = io.ReadAll(resp.Body)
		resp.Body.Close()
		// Second request: raw TCP with no Host header.
		conn, err := net.DialTimeout("tcp", "127.0.0.1:"+port, 3*time.Second)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("GET /x HTTP/1.0\r\n\r\n"))
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		head, _ := bufio.NewReader(conn).ReadString('\n') // the second response completes before the client returns
		if !strings.HasPrefix(head, "HTTP/1.1 200") {
			t.Fatalf("second response head = %q", head)
		}
		got := readLines(t, lines, 2)
		if len(got) < 2 || got[0] != "URL1 http://example.test/path" || got[1] != "URL2 http://127.0.0.1:"+port+"/x" {
			t.Fatalf("urls = %v", got)
		}
	})
}

func TestNetSequentialRequestsConnectionClose(t *testing.T) {
	runServerProgram(t, `let l = net.listen("127.0.0.1", 0) try
print("PORT " + net.port(l))
defer net.close-listener(l)
var i = 0
while i < 3
    let r = net.accept(l, 10000) catch (Option.None)
    match r
        case Option.None
            console.fail("timeout")
        case Option.Some(req)
            net.respond(req, 200, "OK", {}, bytes.from-utf8("reply " + i)) try
    i = i + 1
`, func(t *testing.T, port string, lines <-chan string) {
		client := &http.Client{}
		for i := 0; i < 3; i++ {
			resp, err := client.Get("http://127.0.0.1:" + port + "/")
			if err != nil {
				t.Fatalf("get %d: %v", i, err)
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if string(body) != fmt.Sprintf("reply %d", i) {
				t.Fatalf("reply %d = %q", i, body)
			}
		}
	})
}

func TestNetCloseListenerIdempotentAndDefer(t *testing.T) {
	var out bytes.Buffer
	err := Run("t.zhex", `let l = net.listen("127.0.0.1", 0) try
print("PORT " + net.port(l))
net.close-listener(l)
net.close-listener(l)
let r = net.accept(l, 0) catch e
    print(error.code(e))
    print(error.detail(e, "reason"))
    Option.None
match r
    case Option.None
        print("closed ok")
    case Option.Some(unexpected)
        print("unexpected request")
print("PORT2 " + net.port(l))
`, strings.NewReader(""), &out)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"net-accept", "closed", "closed ok"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("output missing %q: %s", want, out.String())
		}
	}
}

func TestNetCloseRequestAbandonsWithoutResponding(t *testing.T) {
	runServerProgram(t, `let l = net.listen("127.0.0.1", 0) try
print("PORT " + net.port(l))
let r = net.accept(l, 10000) catch (Option.None)
match r
    case Option.None
        console.fail("timeout")
    case Option.Some(req)
        print("METHOD " + net.method(req))
        net.close-request(req)
        net.close-request(req)
        print("AFTER " + net.method(req) + " " + net.request-url(req))
`, func(t *testing.T, port string, lines <-chan string) {
		conn, err := net.DialTimeout("tcp", "127.0.0.1:"+port, 3*time.Second)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("GET /gone HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n"))
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		buf := make([]byte, 64)
		n, err := conn.Read(buf)
		if err == nil && n > 0 {
			t.Fatalf("client observed %d bytes after close-request, want EOF", n)
		}
		got := readLines(t, lines, 2)
		if len(got) < 2 || got[0] != "METHOD GET" || !strings.Contains(got[1], "AFTER GET http://127.0.0.1/gone") {
			t.Fatalf("lines = %v", got)
		}
	})
}

func TestNetFinishResponseIdempotentAndDefer(t *testing.T) {
	runServerProgram(t, `word finishQuietly(w: NetResponseWriter) -> Unit
    net.finish-response(w) catch e
        print("finish failed " + error.code(e))

word serve(l: NetListener) -> Unit
    let r = net.accept(l, 5000) catch (Option.None)
    match r
        case Option.None
            console.fail("timeout")
        case Option.Some(req)
            let w = net.respond-stream(req, 200, "OK", {}) try
            defer finishQuietly(w)
            net.write-chunk(w, bytes.from-utf8("one")) try

let l = net.listen("127.0.0.1", 0) try
print("PORT " + net.port(l))
defer net.close-listener(l)
serve(l) catch e
    print("serve failed " + error.code(e))
print("served")
`, func(t *testing.T, port string, lines <-chan string) {
		conn, err := net.DialTimeout("tcp", "127.0.0.1:"+port, 3*time.Second)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("GET / HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n"))
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		rest, err := io.ReadAll(conn)
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if !bytes.Contains(rest, []byte("one")) || !bytes.Contains(rest, []byte("0\r\n\r\n")) {
			t.Fatalf("body = %q, want the chunk and the deferred terminal chunk", rest)
		}
		got := readLines(t, lines, 1)
		if len(got) == 0 || got[0] != "served" {
			t.Fatalf("lines = %v", got)
		}
	})
}

func TestNetServerCancellation(t *testing.T) {
	cancel := zhexrt.NewCancel()
	done := make(chan error, 1)
	var out netOutBuffer
	go func() {
		opts := RunOptions{Cancel: cancel}
		done <- RunWithModulesOptions("cancel.zhex", `let l = net.listen("127.0.0.1", 0) try
print("READY")
let r = net.accept(l, 0) catch e
    print(error.code(e))
    print(error.operation(e))
    print(error.message(e))
    Option.None
match r
    case Option.None
        print("done")
    case Option.Some(unexpected)
        print("unexpected request")
`, strings.NewReader(""), &out, opts, nil)
	}()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(out.String(), "READY") {
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(out.String(), "READY") {
		t.Fatalf("no ready line; out=%q err=%v", out.String(), <-done)
	}
	time.Sleep(100 * time.Millisecond)
	cancel.Signal()
	if err := <-done; err != nil {
		t.Fatalf("run: %v", err)
	}
	for _, want := range []string{"cancelled", "net.accept", "net.accept was cancelled"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("output missing %q: %s", want, out.String())
		}
	}
}

func TestNetServerTypesDistinctAndResourceRules(t *testing.T) {
	for _, tc := range []struct {
		name, source, want string
	}{
		{"listener-into-request", "let l = net.listen(\"127.0.0.1\", 0) try\nnet.method(l)\n", "argument-type"},
		{"respond-into-writer", "let l = net.listen(\"127.0.0.1\", 0) try\nlet r = net.accept(l, 100) catch (Option.None)\nmatch r\n    case Option.None\n        console.fail(\"x\")\n    case Option.Some(req)\n        let w = net.respond-stream(req, 200, \"OK\", {}) try\n        net.respond(w, 200, \"OK\", {}, bytes.empty()) try\n", "argument-type"},
		{"write-chunk-into-request", "let l = net.listen(\"127.0.0.1\", 0) try\nlet r = net.accept(l, 100) catch (Option.None)\nmatch r\n    case Option.None\n        console.fail(\"x\")\n    case Option.Some(req)\n        net.write-chunk(req, bytes.empty()) try\n", "argument-type"},
		{"port-into-request", "let l = net.listen(\"127.0.0.1\", 0) try\nlet r = net.accept(l, 100) catch (Option.None)\nmatch r\n    case Option.None\n        console.fail(\"x\")\n    case Option.Some(req)\n        net.port(req)\n", "argument-type"},
		{"compare", "let l = net.listen(\"127.0.0.1\", 0) try\nlet a = l == l\n", "compare-type"},
		{"print", "let l = net.listen(\"127.0.0.1\", 0) try\nprint(l)\n", "print-type"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			err := Run("t.zhex", tc.source, strings.NewReader(""), &out)
			if err == nil {
				t.Fatalf("source checked: %s", tc.source)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %v, want %s", err, tc.want)
			}
		})
	}
	// The types work in the ordinary value positions: aliases, records,
	// Option, parameters, and inferred returns.
	var out bytes.Buffer
	err := Run("t.zhex", `type Listener = NetListener
type Held = record
    l: NetListener
word grab(l: Listener) -> NetListener
    l
let l = net.listen("127.0.0.1", 0) try
let h = Held(l)
let got = grab(h.l)
print("held " + net.port(got))
`, strings.NewReader(""), &out)
	if err != nil {
		t.Fatalf("value positions: %v", err)
	}
	if !strings.Contains(out.String(), "held ") {
		t.Fatalf("output %q", out.String())
	}
	// A reserved built-in type name cannot be declared.
	if err := Run("t.zhex", "type NetRequest = Int\n", strings.NewReader(""), &bytes.Buffer{}); err == nil {
		t.Fatal("reserved type name declared")
	}
}

func TestNetServerWordsPartialsInferenceAndFlow(t *testing.T) {
	var out bytes.Buffer
	err := Run("t.zhex", `word first(l: NetListener) -> Result<Option<NetRequest>, Error>
    ok(net.accept(l, 250) try)

let l = net.listen("127.0.0.1", 0) try
let r = net.accept(l, 250) catch (Option.None)
match r
    case Option.None
        print("none")
    case Option.Some(req)
        print("some " + net.method(req))
let port = l |> net.port
print("port " + port)
`, strings.NewReader(""), &out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "none") || !strings.Contains(out.String(), "port ") {
		t.Fatalf("output %q", out.String())
	}
	// Wrong arity on the partial form reports argument-count.
	err = Run("t.zhex", "let l = net.listen(\"127.0.0.1\", 0) try\nlet p = net.accept(l, _, _)\n", strings.NewReader(""), &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "argument-count") {
		t.Fatalf("bad partial arity: %v", err)
	}
}

func TestNetServerUnhandledErrorDiagnosticAndCatalog(t *testing.T) {
	var out bytes.Buffer
	err := Run("t.zhex", "net.listen(\"\", 0) try\n", strings.NewReader(""), &out)
	if err == nil {
		t.Fatal("expected failure")
	}
	text := err.Error()
	if !strings.HasPrefix(text, "t.zhex:1:") || !strings.Contains(text, "net-listen") || !strings.Contains(text, "learn: https://desireco.github.io/zhex/errors.html#net-listen") {
		t.Fatalf("diagnostic %q", text)
	}
	found := map[string]bool{}
	for _, code := range DiagnosticCodes() {
		found[string(code)] = true
	}
	for _, code := range []string{"net-listen", "net-accept", "net-respond"} {
		if !found[code] {
			t.Fatalf("code %s missing from DiagnosticCodes", code)
		}
	}
}

func TestNetServerTraceResourceRenderings(t *testing.T) {
	var out, trace bytes.Buffer
	src := `let l = net.listen("127.0.0.1", 0) try
let r = net.accept(l, 50) catch (Option.None)
print("ok")
`
	if err := RunWithTrace("res.zhex", src, strings.NewReader(""), &out, &trace); err != nil {
		t.Fatal(err)
	}
	stripped := stripTraceTimestamps(t, trace.String())
	if !strings.Contains(stripped, `"net-listener(`) {
		t.Fatalf("trace missing net-listener rendering:\n%s", stripped)
	}
}

func TestNetServerNativeEmission(t *testing.T) {
	// Native emission pins the zhexrt server calls and no fence.
	var src strings.Builder
	src.WriteString("let l = net.listen(\"127.0.0.1\", 0) try\n")
	src.WriteString("print(net.port(l))\n")
	src.WriteString("let r = net.accept(l, 100) catch (Option.None)\n")
	src.WriteString("match r\n    case Option.None\n        console.fail(\"x\")\n    case Option.Some(req)\n        net.respond(req, 200, \"OK\", {}, bytes.empty()) try\n        let w = net.respond-stream(req, 200, \"OK\", {}) try\n        net.write-chunk(w, bytes.empty()) try\n        net.finish-response(w) try\n        net.close-request(req)\n")
	src.WriteString("net.close-listener(l)\n")
	goSource, err := CompileNativeSource("t.zhex", src.String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"zhexrt.NetListen(", "zhexrt.NetPort(", "zhexrt.NetAcceptActiveOption(", "zhexrt.NetRespondActive(",
		"zhexrt.NetRespondStreamActive(", "zhexrt.NetWriteChunkActive(", "zhexrt.NetFinishResponse(",
		"zhexrt.NetCloseRequest(", "zhexrt.NetCloseListener(", "zhexrt.I64(100)",
	} {
		if !strings.Contains(goSource, want) {
			t.Fatalf("emission missing %s", want)
		}
	}
}

func TestNetServerJSONAndConstRejections(t *testing.T) {
	for _, tc := range []struct{ name, source string }{
		{"json-encode", "let l = net.listen(\"127.0.0.1\", 0) try\njson.encode(l) try\n"},
		{"const", "const c = net.listen(\"127.0.0.1\", 0)\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := Run("t.zhex", tc.source, strings.NewReader(""), &out); err == nil {
				t.Fatalf("source accepted: %s", tc.source)
			}
		})
	}
}

func TestNetServerWordsListedInInspect(t *testing.T) {
	words := HostWords()
	for _, want := range []string{"net.listen", "net.port", "net.accept", "net.method", "net.request-url", "net.request-headers", "net.request-stream", "net.respond", "net.respond-stream", "net.write-chunk", "net.finish-response", "net.close-request", "net.close-listener"} {
		found := false
		for _, w := range words {
			if w == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("HostWords missing %s", want)
		}
	}
}

func TestWatFencesNetServerWords(t *testing.T) {
	for _, tc := range []struct {
		name, source string
	}{
		{"listen", "net.listen(\"127.0.0.1\", 0) try\n"},
		{"accept-partial", "let p = net.accept _\n"},
		{"respond", "let p = net.respond _, 200, \"OK\", {}, bytes.empty()\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := CompileWat("repl", tc.source, nil, WatSkinBrowser)
			if err == nil {
				t.Fatalf("wat accepted: %s", tc.source)
			}
			if !strings.Contains(err.Error(), "not-available-in-build") {
				t.Fatalf("error %v, want not-available-in-build", err)
			}
		})
	}
}

func TestWatValueTypeFencesNetTypes(t *testing.T) {
	// A bare NetListener annotation validates (the repr shares the File
	// ref type; nothing constructs one); reaching the word fences by name.
	if _, err := CompileWat("repl", "word peek(l: NetListener) -> Unit\n    let n = 1\n", nil, WatSkinBrowser); err != nil {
		t.Fatalf("NetListener annotation did not validate: %v", err)
	}
	_, err := CompileWat("repl", "word f(l: NetListener) -> Int\n    net.port(l)\n", nil, WatSkinBrowser)
	if err == nil {
		t.Fatal("net.port accepted in wasm")
	}
	if !strings.Contains(err.Error(), "net.port is not available in this build") {
		t.Fatalf("error %v, want the word named", err)
	}
}

func TestNetServerUnusedValueDiscardAndResponseCompleteness(t *testing.T) {
	// An if standing as an ordinary line drops its value; respond's Unit
	// completes the exchange (the client sees Content-Length and close).
	runServerProgram(t, `let l = net.listen("127.0.0.1", 0) try
print("PORT " + net.port(l))
defer net.close-listener(l)
let r = net.accept(l, 5000) catch (Option.None)
match r
    case Option.None
        console.fail("timeout")
    case Option.Some(req)
        let stream = net.request-stream(req)
        net.respond(req, 204, "No Content", {}, bytes.empty()) try
`, func(t *testing.T, port string, lines <-chan string) {
		resp, err := http.Get("http://127.0.0.1:" + port + "/")
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		defer resp.Body.Close()
		if resp.ContentLength != 0 {
			t.Fatalf("content-length %d", resp.ContentLength)
		}
	})
}
