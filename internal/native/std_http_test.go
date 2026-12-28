package native

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The std/http differential gate (#343): the embedded pure-Zhex HTTP model
// runs byte-for-byte identically compiled to Go native and interpreted.
// The pure rows diffCase in-memory vectors; the live rows drive Go
// httptest servers and the module's own native server on loopback, with
// bounded waits everywhere.

func TestNativeHTTPHeadersAndDefaults(t *testing.T) {
	t.Parallel()
	diffCase(t, "std-http-headers", `use std/http
var h = http.headers-new()
h = http.header-append(h, "Set-Cookie", "a=1")
h = http.header-append(h, "SET-COOKIE", "b=2")
h = http.header-set(h, "accept", " application/json ")
h = http.header-set(h, "Z-Last", "1")
h = http.header-set(h, "a-first", "2")
print(text.join(http.header-values(h, "set-cookie"), "|"))
match http.header-get(h, "Set-Cookie")
    case Option.Some(value)
        print(value)
    case Option.None
        print("none")
print(http.header-has(h, "ACCEPT"))
print(text.join(http.header-names(h), ","))
let removed = http.header-delete(h, "set-cookie")
print(http.header-has(removed, "SET-COOKIE"))
print(text.join(http.header-names(removed), ","))
let req = http.Request("https://example.com/x", "POST")
print(req.method)
print(list.length(http.header-names(req.headers)))
let attached = http.header-set(req.headers, "X-Solo", "1")
print(text.join(http.header-names(attached), ","))
print(list.length(http.header-names(req.headers)))
print(http.Response().status)
print(http.is-ok(http.Response(204)))
print(http.is-ok(http.Response(299)))
print(http.is-ok(http.Response(300)))
print(http.is-ok(http.Response()))
`, "")
}

func TestNativeHTTPInMemoryBodies(t *testing.T) {
	t.Parallel()
	diffCase(t, "std-http-bodies", `use std/http
let text = http.body-from-text("héllo")
print(http.body-text(text) try)
print(http.body-text(text) try)
print(http.body-used(text))
let data = http.body-bytes(text) try
print(bytes.length(data))
print(bytes.at(data, 0))
print(bytes.at(data, -1))
print(http.body-text(http.body-from-bytes(data)) try)
print(bytes.length(http.body-bytes(http.body-empty()) try))
let raw = http.body-from-bytes(bytes.from-list([97, 195, 40, 226, 130]) try)
print(http.body-text(raw) try)
let doc = http.body-json(http.body-from-text("{\"n\":7}")) try
match doc
    case Json.Object(fields)
        match fields["n"]
            case Option.Some(value)
                match value
                    case Json.Number(text)
                        print(text)
                    case _
                        print("wrong")
            case Option.None
                print("missing")
    case _
        print("wrong")
let line = http.body-read-line(http.body-from-text("x")) catch problem
    print(error.code(problem))
    print(error.message(problem))
    Option.None
let chunk = http.body-read-chunk(http.body-from-text("x")) catch problem
    print(error.code(problem))
    print(error.message(problem))
    Option.None
`, "")
}

func TestNativeHTTPFetchVectors(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if string(body) != "req-body" {
			t.Errorf("server body = %q", body)
		}
		if got := r.Header.Get("X-Token"); got != "t9" {
			t.Errorf("server token = %q", got)
		}
		w.Header().Add("X-Multi", "v1")
		w.Header().Add("X-Multi", "v2")
		w.WriteHeader(201)
		fmt.Fprint(w, "ok-body")
	}))
	defer srv.Close()
	diffCase(t, "std-http-fetch", fmt.Sprintf(`use std/http
let resp = http.fetch(http.Request("%s/x", "POST", http.header-set(http.headers-new(), "X-Token", "t9"), http.body-from-text("req-body"))) try
print(resp.status)
print(resp.status-text)
print(http.is-ok(resp))
print(http.body-text(resp.body) try)
match http.header-get(resp.headers, "x-multi")
    case Option.Some(value)
        print(value)
    case Option.None
        print("none")
print(http.body-used(resp.body))
`, srv.URL), "")
}

func TestNativeHTTPFetchBytesAndErrors(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bin" {
			w.Write([]byte{0, 255, 1, 254, 128, 97, 195, 40})
			return
		}
		fmt.Fprint(w, "0123456789abcdef")
	}))
	defer srv.Close()
	diffCase(t, "std-http-fetch-bytes", fmt.Sprintf(`use std/http
let resp = http.fetch(http.Request("%s/bin")) try
let data = http.body-bytes(resp.body) try
print(bytes.length(data))
print(bytes.at(data, 1))
print(bytes.at(data, -1))
let text = http.body-text(resp.body) catch problem
    print("unreachable")
    ""
let lossy = http.fetch(http.Request("%s/bin")) try
print(http.body-text(lossy.body) try)
let capped = http.fetch(http.Request("%s/plain")) try
let over = http.body-bytes(capped.body, 300000, 8) catch problem
    print(error.code(problem))
    print(error.message(problem))
    bytes.empty()
let again = http.body-bytes(capped.body) catch problem
    print(error.code(problem))
    print(error.message(problem))
    bytes.empty()
`, srv.URL, srv.URL, srv.URL), "")
}

func TestNativeHTTPFetchStreamUploadRejected(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "first")
	}))
	defer srv.Close()
	diffCase(t, "std-http-stream-upload", fmt.Sprintf(`use std/http
let first = http.fetch(http.Request("%s/first")) try
let rejected = http.fetch(http.Request("%s/second", "POST", http.headers-new(), first.body)) catch problem
    print(error.code(problem))
    print(error.message(problem))
    http.Response(0)
print("still here")
let line = http.body-read-line(first.body) try
match line
    case Option.Some(value)
        print(value)
    case Option.None
        print("eof")
let chunk = http.body-read-chunk(first.body) catch problem
    print(error.code(problem))
    print(error.message(problem))
    Option.None
`, srv.URL, srv.URL), "")
}

func TestNativeHTTPFetchTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	diffCase(t, "std-http-timeout", fmt.Sprintf(`use std/http
let resp = http.fetch(http.Request("%s/slow"), 300) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
    http.Response(0)
`, srv.URL), "")
}

func TestNativeHTTPServerParity(t *testing.T) {
	requireGo(t)
	p, port := startNativeServer(t, "std-http-parity", `use std/http
let l = http.listen("127.0.0.1", 0) try
print("PORT " + int.to-string(http.port(l)))
defer http.close(l)
let picked = http.accept(l, 10000) try
match picked
    case Option.None
        console.fail("timeout")
    case Option.Some(exchange)
        print(exchange.request.method)
        print(http.body-text(exchange.request.body) try)
        http.respond(exchange, http.Response(200, "OK", http.header-set(http.headers-new(), "X-P", "v"), http.body-from-text("parity"), "")) try
`)
	client := &http.Client{}
	req, _ := http.NewRequest("POST", "http://127.0.0.1:"+port+"/p", strings.NewReader("parity-req"))
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "parity" {
		t.Fatalf("body %q", body)
	}
	if got := resp.Header.Get("X-P"); got != "v" {
		t.Fatalf("x-p = %q", got)
	}
	_ = p.cmd.Process.Kill()
	<-p.waitDone
	masked := strings.ReplaceAll(p.out.String(), port, "<port>")
	want := "PORT <port>\nPOST\nparity-req\n"
	if masked != want {
		t.Fatalf("output = %q, want %q", masked, want)
	}
}

func TestNativeHTTPServerStreamingParity(t *testing.T) {
	requireGo(t)
	p, port := startNativeServer(t, "std-http-stream", `use std/http
let l = http.listen("127.0.0.1", 0) try
print("PORT " + int.to-string(http.port(l)))
defer http.close(l)
let picked = http.accept(l, 20000) try
match picked
    case Option.None
        console.fail("timeout")
    case Option.Some(exchange)
        let w = http.respond-stream(exchange) try
        http.write-text(w, "chunk-one") try
        print("CHUNK1")
        let gate = read-line("") catch ""
        http.write-chunk(w, bytes.from-utf8("chunk-two")) try
        http.finish-response(w) try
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
	// The default status-text sent the standard reason phrase.
	if !strings.Contains(string(got), "HTTP/1.1 200 OK\r\n") {
		t.Fatalf("head = %q, want the substituted reason phrase", got)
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

// One program, one build: the server and stream paths the parity rows above
// leave out. The writer lives in a record, and its deferred finish runs when
// the serving word returns, while the program is still alive at read-line.
func TestNativeHTTPStreamsAndDeferredFinish(t *testing.T) {
	requireGo(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/json" {
			fmt.Fprint(w, `{"n":7}`)
			return
		}
		fmt.Fprint(w, "chunk")
	}))
	defer srv.Close()
	p, port := startNativeServer(t, "std-http-streams", fmt.Sprintf(`use std/http
type Held = record
    writer: NetResponseWriter

word stream-reply(exchange: http.ServerExchange) -> Result<Unit, Error>
    let held = Held(http.respond-stream(exchange) try)
    defer http.finish-response(held.writer) catch problem
        console.err(error.message(problem))
    ok(http.write-text(held.writer, "deferred") try)

word main()
    let doc = http.fetch(http.Request("%[1]s/json")) try
    match http.body-json(doc.body) try
        case Json.Object(fields)
            print(map.keys(fields)[0])
        case _
            print("wrong")
    let chunked = http.fetch(http.Request("%[1]s/chunk")) try
    match http.body-read-chunk(chunked.body) try
        case Option.Some(data)
            print(bytes.to-utf8-lossy(data))
        case Option.None
            print("eof")
    let closed = http.fetch(http.Request("%[1]s/close")) try
    http.body-close(closed.body)
    let late = http.body-read-chunk(closed.body) catch problem
        print(error.code(problem) + " " + error.detail(problem, "reason"))
        Option.None
    let l = http.listen("127.0.0.1", 0) try
    defer http.close(l)
    match http.accept(l, 50) try
        case Option.None
            print("accept-none")
        case Option.Some(_)
            print("accept-some")
    print("PORT " + int.to-string(http.port(l)))
    match http.accept(l, 20000) try
        case Option.None
            console.fail("no binary exchange")
        case Option.Some(exchange)
            http.respond(exchange, http.Response(200, "OK", http.headers-new(), http.body-from-bytes(bytes.from-list([0, 255, 128]) try))) try
    match http.accept(l, 20000) try
        case Option.None
            console.fail("no stream exchange")
        case Option.Some(exchange)
            stream-reply(exchange) try
    print("served")
    let gate = read-line("") catch ""
`, srv.URL))
	get := func(path string) []byte {
		client := &http.Client{Timeout: 10 * time.Second}
		resp, err := client.Get("http://127.0.0.1:" + port + path)
		if err != nil {
			t.Fatalf("get %s: %v\n%s\n%s", path, err, p.out.String(), p.diag.String())
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read %s: %v (%q)", path, err, body)
		}
		return body
	}
	if got := get("/bin"); string(got) != "\x00\xff\x80" {
		t.Fatalf("binary body = %v", got)
	}
	// A complete read needs the terminal chunk, and the program is still
	// blocked at read-line: only the deferred finish can have sent it.
	if got := get("/stream"); string(got) != "deferred" {
		t.Fatalf("stream body = %q", got)
	}
	waitForNativeOutput(t, p.out, "served")
	_, _ = p.stdin.Write([]byte("go\n"))
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("exit: %v\n%s", err, p.diag.String())
	}
	want := "n\nchunk\nnet-read closed\naccept-none\nPORT " + port + "\nserved\n"
	if got := p.out.String(); got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}
