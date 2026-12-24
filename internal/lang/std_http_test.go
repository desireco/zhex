package lang

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// The std/http unit and local-server tests (#343). Unit rows run programs
// importing the embedded module with no network at all; the stream and
// server rows use Go httptest servers or the module's own server words on
// loopback with port 0 and bounded waits everywhere, mirroring
// net_server_test.go's harness.

// runHTTP runs a program that imports std/http and returns its stdout.
func runHTTP(t *testing.T, source string) string {
	t.Helper()
	var out bytes.Buffer
	if err := Run("test.zhex", "use std/http\n"+source, strings.NewReader(""), &out); err != nil {
		t.Fatalf("run failed: %v\noutput so far: %q", err, out.String())
	}
	return out.String()
}

func TestHTTPHeadersCaseInsensitive(t *testing.T) {
	source := `let h = http.header-set(http.headers-new(), "X-Tag", " padded ")
print(http.header-has(h, "x-tag"))
print(http.header-has(h, "X-TAG"))
print(http.header-has(http.headers-new(), "x-tag"))
match http.header-get(h, "X-Tag")
    case Option.Some(value)
        print(value)
    case Option.None
        print("none")
match http.header-get(h, "x-missing")
    case Option.Some(_)
        print("some")
    case Option.None
        print("none")
print(text.join(http.header-names(h), ","))
let removed = http.header-delete(h, "X-TAG")
print(http.header-has(removed, "x-tag"))
print(http.header-has(h, "x-tag"))
print(list.length(http.header-names(removed)))
print(list.length(http.header-names(http.headers-new())))
`
	want := "true\ntrue\nfalse\npadded\nnone\nx-tag\nfalse\ntrue\n0\n0\n"
	if got := runHTTP(t, source); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestHTTPHeaderMultiValueAndJoin(t *testing.T) {
	source := `var h = http.headers-new()
h = http.header-append(h, "Set-Cookie", "a=1")
h = http.header-append(h, "SET-COOKIE", "b=2")
h = http.header-append(h, "Accept", "text/html")
h = http.header-set(h, "accept", "application/json")
print(text.join(http.header-values(h, "set-cookie"), "|"))
match http.header-get(h, "Set-Cookie")
    case Option.Some(value)
        print(value)
    case Option.None
        print("none")
print(text.join(http.header-values(h, "accept"), "|"))
print(text.join(http.header-values(h, "x-missing"), "|"))
print(list.length(http.header-names(h)))
`
	// append keeps every value (the Set-Cookie shape); get joins with ", ";
	// set replaces all values; a missing name has no values.
	want := "a=1|b=2\na=1, b=2\napplication/json\n\n2\n"
	if got := runHTTP(t, source); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestHTTPHeaderNamesSorted(t *testing.T) {
	source := `var h = http.headers-new()
h = http.header-set(h, "Z-Last", "1")
h = http.header-set(h, "a-first", "2")
h = http.header-set(h, "MIDDLE", "3")
print(text.join(http.header-names(h), "|"))
print(text.join(http.header-names(http.headers-new()), "|"))
`
	want := "a-first|middle|z-last\n\n"
	if got := runHTTP(t, source); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// header-values hands out its own list: the list words mutate their
// receiver, so a caller editing the result must not reach the Headers.
func TestHTTPHeaderValuesDoesNotAlias(t *testing.T) {
	source := `let h = http.header-set(http.headers-new(), "X-Tag", "a")
var values = http.header-values(h, "x-tag")
values = list.append(values, "b")
values[0] = "z"
print(text.join(values, "|"))
print(text.join(http.header-values(h, "x-tag"), "|"))
`
	want := "z|b\na\n"
	if got := runHTTP(t, source); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// Headers derived through set and delete keep the untouched names' values;
// editing values read from a derived Headers must not reach the source.
func TestHTTPDerivedHeadersDoNotShareValues(t *testing.T) {
	source := `let base = http.header-set(http.header-set(http.headers-new(), "X-Keep", "a"), "X-Drop", "d")
let added = http.header-set(base, "X-New", "n")
let removed = http.header-delete(base, "x-drop")
var from-added = http.header-values(added, "x-keep")
from-added = list.append(from-added, "b")
var from-removed = http.header-values(removed, "x-keep")
from-removed = list.append(from-removed, "c")
print(text.join(http.header-values(base, "x-keep"), "|"))
print(text.join(http.header-values(added, "x-keep"), "|"))
print(text.join(http.header-values(removed, "x-keep"), "|"))
`
	want := "a\na\na\n"
	if got := runHTTP(t, source); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestHTTPRequestResponseDefaults(t *testing.T) {
	source := `let a = http.Request("https://a.example/")
print(a.method)
print(a.url)
print(list.length(http.header-names(a.headers)))
match a.body
    case http.Body.Empty
        print("empty")
    case _
        print("other")
let post = http.Request("https://b.example/", "POST")
print(post.method)
let b = http.Request("https://b.example/")
print(list.length(http.header-names(b.headers)))
let attached = http.header-set(a.headers, "X-Solo", "1")
print(list.length(http.header-names(a.headers)))
print(text.join(http.header-names(attached), ","))
print(http.Response().status)
print(http.Response().status-text)
print(list.length(http.header-names(http.Response().headers)))
let notFound = http.Response(404)
print(notFound.status)
print(notFound.url)
match notFound.body
    case http.Body.Empty
        print("empty")
    case _
        print("other")
`
	// Defaults evaluate afresh per instance: a and b carry distinct empty
	// Headers, and attaching through a's headers leaves a untouched.
	want := "GET\nhttps://a.example/\n0\nempty\nPOST\n0\n0\nx-solo\n200\n\n0\n404\n\nempty\n"
	if got := runHTTP(t, source); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestHTTPIsOKBoundary(t *testing.T) {
	source := `print(http.is-ok(http.Response(199)))
print(http.is-ok(http.Response(200)))
print(http.is-ok(http.Response(204)))
print(http.is-ok(http.Response(299)))
print(http.is-ok(http.Response(300)))
print(http.is-ok(http.Response(404)))
print(http.is-ok(http.Response(503)))
`
	want := "false\ntrue\ntrue\ntrue\nfalse\nfalse\nfalse\n"
	if got := runHTTP(t, source); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestHTTPInMemoryBodiesRereadable(t *testing.T) {
	source := `let text = http.body-from-text("héllo")
print(http.body-text(text) try)
print(http.body-text(text) try)
print(http.body-used(text))
let data = http.body-bytes(text) try
print(bytes.length(data))
print(bytes.at(data, 0))
print(bytes.at(data, -1))
let round = http.body-from-bytes(data)
print(http.body-text(round) try)
print(http.body-bytes(round) try == data)
print(http.body-used(round))
print(bytes.length(http.body-bytes(http.body-empty()) try))
print(http.body-text(http.body-empty()) try == "")
let raw = http.body-from-bytes(bytes.from-list([97, 195, 40]) try)
print(http.body-text(raw) try)
`
	want := "héllo\nhéllo\nfalse\n6\n104\n111\nhéllo\ntrue\nfalse\n0\ntrue\na\uFFFD(\n"
	if got := runHTTP(t, source); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestHTTPBodyJSON(t *testing.T) {
	source := `let doc = http.body-json(http.body-from-text("{\"n\":7,\"tags\":[1,2]}")) try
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
        match fields["tags"]
            case Option.Some(value)
                match value
                    case Json.List(items)
                        print(list.length(items))
                    case _
                        print("wrong")
            case Option.None
                print("missing")
    case _
        print("wrong")
let bad = http.body-json(http.body-from-text("{")) catch problem
    print(error.code(problem))
    Json.Null
`
	want := "7\n2\njson-syntax\n"
	if got := runHTTP(t, source); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestHTTPBodyNegativeMaxBytes(t *testing.T) {
	// Every body kind rejects a negative max-bytes before reading, so the
	// stream stays unused; zero is valid and never caps in-memory bodies.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "data")
	}))
	defer srv.Close()
	out := fetchURL(t, srv.URL, `word probe(body: http.Body) -> Unit
    let a = http.body-bytes(body, 300, -1) catch problem
        print(error.code(problem) + " " + error.detail(problem, "reason") + " " + error.message(problem))
        bytes.empty()
    let b = http.body-text(body, 300, -2) catch problem
        print(error.code(problem) + " " + error.detail(problem, "reason") + " " + error.message(problem))
        ""
    let c = http.body-json(body, 300, -3) catch problem
        print(error.code(problem) + " " + error.detail(problem, "reason") + " " + error.message(problem))
        Json.Null

probe(http.body-empty())
probe(http.body-from-text("x"))
probe(http.body-from-bytes(bytes.from-utf8("x")))
let resp = http.fetch(http.Request("%s/neg")) try
probe(resp.body)
print(http.body-used(resp.body))
print(bytes.length(http.body-bytes(http.body-from-text("hi"), 300, 0) try))
print(http.body-text(http.body-from-bytes(bytes.from-utf8("hi")), 300, 0) try)
print(bytes.length(http.body-bytes(http.body-empty(), 300, 0) try))
`)
	rejected := "http-body invalid-argument http.body-bytes: max-bytes must not be negative, got -1\n" +
		"http-body invalid-argument http.body-text: max-bytes must not be negative, got -2\n" +
		"http-body invalid-argument http.body-json: max-bytes must not be negative, got -3\n"
	want := strings.Repeat(rejected, 4) + "false\n2\nhi\n0\n"
	if out != want {
		t.Fatalf("out = %q, want %q", out, want)
	}
}

func TestHTTPBodyStreamingWordsRejectInMemoryBodies(t *testing.T) {
	source := `let line = http.body-read-line(http.body-from-text("x")) catch problem
    print(error.code(problem))
    print(error.message(problem))
    print(error.detail(problem, "reason"))
    Option.None
let chunk = http.body-read-chunk(http.body-from-bytes(bytes.from-utf8("x"))) catch problem
    print(error.code(problem))
    print(error.message(problem))
    print(error.detail(problem, "reason"))
    Option.None
http.body-close(http.body-empty())
http.body-close(http.body-from-text("x"))
print("closed")
`
	want := "http-body\nhttp.body-read-line requires a Stream body; read whole in-memory bodies with body-text or body-bytes\nunsupported-body\n" +
		"http-body\nhttp.body-read-chunk requires a Stream body; read whole in-memory bodies with body-text or body-bytes\nunsupported-body\nclosed\n"
	if got := runHTTP(t, source); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// fetchURL runs a Zhex client program against a Go httptest server whose
// URL is embedded in the source, returning its stdout.
func fetchURL(t *testing.T, serverURL string, source string) string {
	t.Helper()
	return runHTTP(t, fmt.Sprintf(source, serverURL))
}

func TestHTTPFetchStatusIsData(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   string
	}{
		{200, "200\ntrue\n"},
		{204, "204\ntrue\n"},
		{302, "302\nfalse\n"},
		{404, "404\nfalse\n"},
		{500, "500\nfalse\n"},
	} {
		t.Run(fmt.Sprintf("%d", tc.status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
			}))
			defer srv.Close()
			out := fetchURL(t, srv.URL, `let resp = http.fetch(http.Request("%s")) try
print(resp.status)
print(http.is-ok(resp))
`)
			if out != tc.want {
				t.Fatalf("out = %q, want %q", out, tc.want)
			}
		})
	}
}

func TestHTTPFetchTextAndHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("method = %s", r.Method)
		}
		w.Header().Set("X-Multi", "v1")
		w.Header().Add("X-Multi", "v2")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprint(w, "served text")
	}))
	defer srv.Close()
	out := fetchURL(t, srv.URL, `let resp = http.fetch(http.Request("%s/text")) try
print(http.body-used(resp.body))
print(http.body-text(resp.body) try)
print(http.body-used(resp.body))
match http.header-get(resp.headers, "x-multi")
    case Option.Some(value)
        print(value)
    case Option.None
        print("none")
match http.header-get(resp.headers, "content-type")
    case Option.Some(value)
        print(value)
    case Option.None
        print("none")
print(text.join(http.header-names(resp.headers), ","))
print(resp.url)
print(resp.status-text)
print(http.body-used(resp.body))
`)
	want := "false\nserved text\ntrue\nv1, v2\ntext/plain; charset=utf-8\n"
	if !strings.HasPrefix(out, want) {
		t.Fatalf("out = %q, want prefix %q", out, want)
	}
	// The effective URL and the wire reason phrase ride on the response.
	if !strings.HasPrefix(respURL(t, out, srv.URL), srv.URL) {
		t.Fatalf("url line missing in %q", out)
	}
	if !strings.Contains(out, "OK\n") {
		t.Fatalf("status-text missing in %q", out)
	}
}

func TestHTTPFetchStreamUsedFlag(t *testing.T) {
	// A fetched body's stream is consume-once: fresh reports false, and any
	// whole read flips it to true.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "small")
	}))
	defer srv.Close()
	out := fetchURL(t, srv.URL, `let resp = http.fetch(http.Request("%s/used")) try
print(http.body-used(resp.body))
let data = http.body-bytes(resp.body) try
print(bytes.length(data))
print(http.body-used(resp.body))
`)
	want := "false\n5\ntrue\n"
	if out != want {
		t.Fatalf("out = %q, want %q", out, want)
	}
}

// respURL pulls the echoed resp.url line out of a fetch test's output.
func respURL(t *testing.T, out, serverURL string) string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, serverURL) {
			return line
		}
	}
	return ""
}

func TestHTTPFetchBinaryBytes(t *testing.T) {
	const size = 1_572_864
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload := make([]byte, size)
		for i := range payload {
			payload[i] = byte(0x20 + i%90)
		}
		w.Write(payload)
	}))
	defer srv.Close()
	out := fetchURL(t, srv.URL, `let resp = http.fetch(http.Request("%s/bin")) try
print(http.body-used(resp.body))
let data = http.body-bytes(resp.body) try
print(bytes.length(data))
print(bytes.at(data, 0))
print(bytes.at(data, 1_000_000))
print(bytes.at(data, -1))
`)
	// byte(0x20 + i%90): positions 0, 1_000_000, and size-1.
	want := fmt.Sprintf("false\n%d\n%d\n%d\n%d\n", size, 0x20, 0x20+1_000_000%90, 0x20+(size-1)%90)
	if got := out; got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestHTTPFetchLossyText(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte{0x61, 0xC3, 0x28, 0xE2, 0x82, 0xFF})
	}))
	defer srv.Close()
	out := fetchURL(t, srv.URL, `let resp = http.fetch(http.Request("%s/lossy")) try
print(http.body-text(resp.body) try)
`)
	// The pinned maximal-subpart rule: one U+FFFD per truncated lead byte
	// and per invalid byte.
	want := "a\uFFFD(\uFFFD\uFFFD\n"
	if out != want {
		t.Fatalf("out = %q, want %q", out, want)
	}
}

func TestHTTPFetchPostTextBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if string(body) != "pitch: 42\n" {
			t.Errorf("server body = %q", body)
		}
		if got := r.Header.Get("X-Token"); got != "secret-9" {
			t.Errorf("server token header = %q", got)
		}
		if got := r.Header.Get("Content-Type"); got != "text/plain" {
			t.Errorf("server content-type = %q", got)
		}
		fmt.Fprint(w, "ack")
	}))
	defer srv.Close()
	out := fetchURL(t, srv.URL, `let req = http.Request("%s/echo", "POST", http.header-set(http.header-set(http.headers-new(), "X-Token", "secret-9"), "Content-Type", "text/plain"), http.body-from-text("pitch: 42\n"))
let resp = http.fetch(req) try
print(resp.status)
print(http.body-text(resp.body) try)
`)
	want := "200\nack\n"
	if out != want {
		t.Fatalf("out = %q, want %q", out, want)
	}
}

func TestHTTPFetchJSONBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"name":"ada","active":true,"tags":[1,2]}`)
	}))
	defer srv.Close()
	out := fetchURL(t, srv.URL, `let resp = http.fetch(http.Request("%s/json")) try
let doc = http.body-json(resp.body) try
match doc
    case Json.Object(fields)
        match fields["name"]
            case Option.Some(value)
                match value
                    case Json.Text(text)
                        print(text)
                    case _
                        print("wrong")
            case Option.None
                print("missing")
    case _
        print("wrong")
`)
	want := "ada\n"
	if out != want {
		t.Fatalf("out = %q, want %q", out, want)
	}
}

func TestHTTPFetchTimeoutPassesThrough(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(1500 * time.Millisecond)
	}))
	defer srv.Close()
	out := fetchURL(t, srv.URL, `let resp = http.fetch(http.Request("%s/slow"), 300) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
    http.Response(0)
`)
	want := "net-request\nnet.fetch\ntimeout\n"
	if out != want {
		t.Fatalf("out = %q, want %q", out, want)
	}
}

func TestHTTPFetchStreamBodyRoundTrip(t *testing.T) {
	// body-read-line streams chomped lines and settles at sticky None.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "line-one\nline-two\n")
	}))
	defer srv.Close()
	out := fetchURL(t, srv.URL, `let resp = http.fetch(http.Request("%s/lines")) try
let first = http.body-read-line(resp.body) try
match first
    case Option.Some(line)
        print(line)
    case Option.None
        print("eof")
let second = http.body-read-line(resp.body) try
match second
    case Option.Some(line)
        print(line)
    case Option.None
        print("eof")
let third = http.body-read-line(resp.body) try
match third
    case Option.Some(_)
        print("extra")
    case Option.None
        print("eof")
print(http.body-used(resp.body))
`)
	want := "line-one\nline-two\neof\ntrue\n"
	if out != want {
		t.Fatalf("out = %q, want %q", out, want)
	}
}

func TestHTTPBodyStreamChunks(t *testing.T) {
	const size = 7000
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload := make([]byte, size)
		for i := range payload {
			payload[i] = byte(0x40 + i%26)
		}
		w.Write(payload)
	}))
	defer srv.Close()
	out := fetchURL(t, srv.URL, `let resp = http.fetch(http.Request("%s/chunks")) try
var total: Int = 0
var chunks: Int = 0
while true
    let got = http.body-read-chunk(resp.body) try
    match got
        case Option.None
            break
        case Option.Some(data)
            total = total + bytes.length(data)
            chunks = chunks + 1
print(total)
print(chunks > 0)
print(http.body-used(resp.body))
`)
	want := fmt.Sprintf("%d\ntrue\ntrue\n", size)
	if out != want {
		t.Fatalf("out = %q, want %q", out, want)
	}
}

func TestHTTPBodyStreamConsumeOnceAndOverCap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "0123456789abcdef0123456789abcdef")
	}))
	defer srv.Close()
	out := fetchURL(t, srv.URL, `let resp = http.fetch(http.Request("%s/cap")) try
let over = http.body-bytes(resp.body, 300000, 16) catch problem
    print(error.code(problem))
    print(error.message(problem))
    print(error.detail(problem, "reason"))
    bytes.empty()
print(bytes.length(over))
let again = http.body-bytes(resp.body) catch problem
    print(error.code(problem))
    print(error.message(problem))
    print(error.detail(problem, "reason"))
    bytes.empty()
print(bytes.length(again))
`)
	// The cap fails before any append (the body is 32 bytes), and the
	// consumed stream then refuses a whole-body read with the used reason.
	want := "http-body\nhttp.body-bytes: body exceeds max-bytes 16\ntoo-large\n0\n" +
		"http-body\nhttp.body-bytes: stream body was already used\nused\n0\n"
	if out != want {
		t.Fatalf("out = %q, want %q", out, want)
	}
}

func TestHTTPBodyStreamMixedReaderKindLocks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "alpha\nbeta\n")
	}))
	defer srv.Close()
	out := fetchURL(t, srv.URL, `let resp = http.fetch(http.Request("%s/mixed")) try
let first = http.body-read-line(resp.body) try
match first
    case Option.Some(line)
        print(line)
    case Option.None
        print("eof")
let chunk = http.body-read-chunk(resp.body) catch problem
    print(error.code(problem))
    print(error.message(problem))
    Option.None
`)
	// Reading as lines locks the reader kind; the chunk read is the host's
	// net-read failure, passed through unchanged.
	want := "alpha\nnet-read\nnet.read-chunk: stream already read as lines\n"
	if out != want {
		t.Fatalf("out = %q, want %q", out, want)
	}
}

func TestHTTPBodyStreamReadLineOverCap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, strings.Repeat("x", 200)+"\nshort\n")
	}))
	defer srv.Close()
	out := fetchURL(t, srv.URL, `let resp = http.fetch(http.Request("%s/longline")) try
let line = http.body-read-line(resp.body, 300000, 64) catch problem
    print(error.code(problem))
    print(error.message(problem))
    Option.None
`)
	want := "net-read\nnet.read-line: line exceeds max-bytes 64\n"
	if out != want {
		t.Fatalf("out = %q, want %q", out, want)
	}
}

func TestHTTPBodyCloseStopsStreamReads(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "unread\n")
	}))
	defer srv.Close()
	// Closing is idempotent, and a later read is the host's net-read failure.
	out := fetchURL(t, srv.URL, `let resp = http.fetch(http.Request("%s/close")) try
http.body-close(resp.body)
http.body-close(resp.body)
let line = http.body-read-line(resp.body) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    Option.None
`)
	want := "net-read\nclosed\n"
	if out != want {
		t.Fatalf("out = %q, want %q", out, want)
	}
}

func TestHTTPFetchRejectsStreamUpload(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "first")
	}))
	defer srv.Close()
	out := fetchURL(t, srv.URL, `let first = http.fetch(http.Request("%s/first")) try
let rejected = http.fetch(http.Request("%s/second", "POST", http.headers-new(), first.body)) catch problem
    print(error.code(problem))
    print(error.message(problem))
    print(error.detail(problem, "reason"))
    http.Response(0)
print("still here")
`)
	want := "http-body\nhttp.fetch: a Stream request body is not supported; send Text or Bytes\nunsupported-body\nstill here\n"
	if out != want {
		t.Fatalf("out = %q, want %q", out, want)
	}
}

func TestHTTPServerRespondText(t *testing.T) {
	runServerProgram(t, `use std/http
let l = http.listen("127.0.0.1", 0) try
print("PORT " + int.to-string(http.port(l)))
defer http.close(l)
let picked = http.accept(l, 20000) try
match picked
    case Option.None
        console.fail("no exchange")
    case Option.Some(exchange)
        print(exchange.request.method)
        match http.header-get(exchange.request.headers, "x-probe")
            case Option.Some(value)
                print(value)
            case Option.None
                print("missing")
        let resp = http.Response(201, "Made", http.header-set(http.headers-new(), "X-Served-By", "zhex"), http.body-from-text("served text"), "")
        http.respond(exchange, resp) try
`, func(t *testing.T, port string, lines <-chan string) {
		client := &http.Client{}
		req, _ := http.NewRequest("GET", "http://127.0.0.1:"+port+"/thing", nil)
		req.Header.Set("X-Probe", "probe-7")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(body) != "served text" {
			t.Fatalf("body = %q", body)
		}
		if resp.StatusCode != 201 {
			t.Fatalf("status = %d", resp.StatusCode)
		}
		if got := resp.Header.Get("X-Served-By"); got != "zhex" {
			t.Fatalf("x-served-by = %q", got)
		}
		got := readLines(t, lines, 2)
		want := []string{"GET", "probe-7"}
		if len(got) < 2 || got[0] != want[0] || got[1] != want[1] {
			t.Fatalf("server lines = %q, want %q", got, want)
		}
	})
}

func TestHTTPServerRespondBytes(t *testing.T) {
	runServerProgram(t, `use std/http
let l = http.listen("127.0.0.1", 0) try
print("PORT " + int.to-string(http.port(l)))
defer http.close(l)
let picked = http.accept(l, 20000) try
match picked
    case Option.None
        console.fail("no exchange")
    case Option.Some(exchange)
        let resp = http.Response(200, "OK", http.headers-new(), http.body-from-bytes(bytes.from-list([0, 255, 1, 254, 128]) try), "")
        http.respond(exchange, resp) try
`, func(t *testing.T, port string, lines <-chan string) {
		resp, err := http.Get("http://127.0.0.1:" + port + "/bin")
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		want := []byte{0, 255, 1, 254, 128}
		if string(body) != string(want) {
			t.Fatalf("body = %v, want %v", body, want)
		}
	})
}

func TestHTTPServerStreamingIncremental(t *testing.T) {
	runServerProgram(t, `use std/http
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
        let gate = http.accept(l, 20000) try
        match gate
            case Option.None
                console.fail("no gate")
            case Option.Some(second)
                http.respond(second, http.Response(204, "Gate")) try
                http.write-chunk(w, bytes.from-utf8("chunk-two")) try
                http.finish-response(w) try
`, func(t *testing.T, port string, lines <-chan string) {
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
		// Chunk 1 is in hand before chunk 2 was written: delivery is
		// incremental, not one buffered whole-body write.
		if strings.Contains(string(got), "chunk-two") {
			t.Fatalf("chunk two arrived with chunk one: %q", got)
		}
		// A second connection releases the accept gate, so chunk 2 and the
		// terminal chunk land while conn 1 stays open.
		gate, err := net.Dial("tcp", "127.0.0.1:"+port)
		if err != nil {
			t.Fatalf("gate dial: %v", err)
		}
		_, _ = gate.Write([]byte("GET /gate HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n"))
		gateBuf, _ := io.ReadAll(gate)
		gate.Close()
		if !strings.Contains(string(gateBuf), "204 Gate") {
			t.Fatalf("gate response = %q, want the default reason-phrase substitution", gateBuf)
		}
		deadline := time.Now().Add(20 * time.Second)
		for !strings.Contains(string(got), "chunk-two") || !strings.Contains(string(got), "0\r\n\r\n") {
			_ = conn.SetReadDeadline(deadline)
			n, rerr := conn.Read(buf)
			got = append(got, buf[:n]...)
			if rerr != nil {
				t.Fatalf("read before end: %v (%q)", rerr, got)
			}
		}
		if !strings.Contains(string(got), "Transfer-Encoding: chunked") {
			t.Fatalf("streamed response head = %q", got)
		}
	})
}

func TestHTTPServerStreamingDeferFinishIdempotent(t *testing.T) {
	// The writer is held in a record, like any other resource.
	// The deferred finish runs after the explicit one: finishing twice is
	// Ok, and the Go client sees the complete chunked body.
	runServerProgram(t, `use std/http
type Held = record
    writer: NetResponseWriter

let l = http.listen("127.0.0.1", 0) try
print("PORT " + int.to-string(http.port(l)))
defer http.close(l)
let picked = http.accept(l, 20000) try
match picked
    case Option.None
        console.fail("timeout")
    case Option.Some(exchange)
        let held = Held(http.respond-stream(exchange, 200, "OK") try)
        defer http.finish-response(held.writer) catch problem
            console.err(error.message(problem))
        http.write-text(held.writer, "deferred") try
        http.finish-response(held.writer) try
`, func(t *testing.T, port string, lines <-chan string) {
		resp, err := http.Get("http://127.0.0.1:" + port + "/d")
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(body) != "deferred" {
			t.Fatalf("body = %q", body)
		}
	})
}

func TestHTTPServerRespondRejectsStreamBody(t *testing.T) {
	// A Zhex client fetches a stream, then the same program's server path
	// must reject it as a respond body — via a second Go-driven exchange.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "feed")
	}))
	defer srv.Close()
	runServerProgram(t, fmt.Sprintf(`use std/http
let upstream = http.fetch(http.Request("%s/up")) try
let l = http.listen("127.0.0.1", 0) try
print("PORT " + int.to-string(http.port(l)))
defer http.close(l)
let picked = http.accept(l, 20000) try
match picked
    case Option.None
        console.fail("no exchange")
    case Option.Some(exchange)
        let resp = http.Response(200, "OK", http.headers-new(), upstream.body, "")
        let done = http.respond(exchange, resp) catch problem
            print(error.code(problem))
            print(error.message(problem))
            print(error.detail(problem, "reason"))
            http.respond(exchange, http.Response(200, "OK", http.headers-new(), http.body-from-text("fallback"))) try
`, srv.URL), func(t *testing.T, port string, lines <-chan string) {
		resp, err := http.Get("http://127.0.0.1:" + port + "/x")
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(body) != "fallback" {
			t.Fatalf("body = %q", body)
		}
		got := readLines(t, lines, 3)
		want := []string{"http-body", "http.respond: a Stream response body is not supported; stream with http.respond-stream", "unsupported-body"}
		if !slices.Equal(got, want) {
			t.Fatalf("server lines = %q, want %q", got, want)
		}
	})
}

func TestHTTPServerAcceptTimeoutNone(t *testing.T) {
	runServerProgram(t, `use std/http
let l = http.listen("127.0.0.1", 0) try
print("PORT " + int.to-string(http.port(l)))
defer http.close(l)
let picked = http.accept(l, 300) try
match picked
    case Option.None
        print("none")
    case Option.Some(_)
        print("some")
print("done")
`, func(t *testing.T, port string, lines <-chan string) {
		got := readLines(t, lines, 2)
		if len(got) < 2 || got[0] != "none" || got[1] != "done" {
			t.Fatalf("lines = %q, want [none done]", got)
		}
	})
}

func TestHTTPServerAcceptAfterClose(t *testing.T) {
	out := runHTTP(t, `let l = http.listen("127.0.0.1", 0) try
http.close(l)
http.close(l)
let picked = http.accept(l, 300) catch problem
    print(error.code(problem))
    Option.None
`)
	if want := "net-accept\n"; out != want {
		t.Fatalf("out = %q, want %q", out, want)
	}
}

func TestHTTPFetchAgainstOwnServer(t *testing.T) {
	// The module's client against the module's server: the Zhex server
	// program serves one exchange; a second Zhex program fetches it.
	runServerProgram(t, `use std/http
let l = http.listen("127.0.0.1", 0) try
print("PORT " + int.to-string(http.port(l)))
defer http.close(l)
let picked = http.accept(l, 20000) try
match picked
    case Option.None
        console.fail("no exchange")
    case Option.Some(exchange)
        print(exchange.request.method)
        print(http.body-text(exchange.request.body) try)
        let resp = http.Response(200, "OK", http.header-set(http.headers-new(), "X-Self", "yes"), http.body-from-text("self-served"), "")
        http.respond(exchange, resp) try
`, func(t *testing.T, port string, lines <-chan string) {
		client := fmt.Sprintf(`use std/http
let req = http.Request("http://127.0.0.1:%s/self", "POST", http.header-set(http.headers-new(), "X-Probe", "p1"), http.body-from-text("client body"))
let resp = http.fetch(req) try
print(resp.status)
print(http.is-ok(resp))
print(http.body-text(resp.body) try)
match http.header-get(resp.headers, "x-self")
    case Option.Some(value)
        print(value)
    case Option.None
        print("missing")
`, port)
		var out bytes.Buffer
		if err := Run("client.zhex", client, strings.NewReader(""), &out); err != nil {
			t.Fatalf("client run failed: %v\noutput: %q", err, out.String())
		}
		want := "200\ntrue\nself-served\nyes\n"
		if out.String() != want {
			t.Fatalf("client out = %q, want %q", out.String(), want)
		}
		got := readLines(t, lines, 2)
		if len(got) < 2 || got[0] != "POST" || got[1] != "client body" {
			t.Fatalf("server lines = %q", got)
		}
	})
}
