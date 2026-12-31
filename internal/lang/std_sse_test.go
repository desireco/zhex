package lang

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"zhex/internal/zhexrt"
)

// The std/sse spec tests (#344): WHATWG Server-Sent Events framing for
// sse.next and sse.parse, the sse.format wire frame, and the server words.
// Every server is on loopback; ordering is proved by gates the client opens
// itself, never by sleeps.

func runSSE(t *testing.T, source string, options ...func(*RunOptions)) string {
	t.Helper()
	var out bytes.Buffer
	opts := RunOptions{}
	for _, f := range options {
		f(&opts)
	}
	err := RunWithModulesOptions("test.zhex", "use std/http\nuse std/sse\n"+source, strings.NewReader(""), &out, opts, nil)
	if err != nil {
		t.Fatalf("run failed: %v\noutput so far: %q", err, out.String())
	}
	return out.String()
}

// sseShow renders one event as event|data|id on one line.
const sseShow = `word show(ev: sse.Event) -> Unit
    print(ev.event + "|" + text.replace(ev.data, "\n", "\\n") + "|" + ev.id)

`

// sseFraming is the one table both readers answer to, so sse.next and
// sse.parse cannot drift.
var sseFraming = []struct{ name, wire, want string }{
	{"single data", "data: hello\n\n", "message|hello|\n"},
	{"multi-line data", "data: a\ndata: b\ndata: c\n\n", "message|a\\nb\\nc|\n"},
	{"empty data line dispatches", "data:\n\n", "message||\n"},
	{"two empty data lines", "data\ndata\n\n", "message|\\n|\n"},
	{"trailing empty data line", "data: a\ndata:\n\n", "message|a\\n|\n"},
	{"comment keep-alive skipped", ": ping\n\n:\n\ndata: x\n\n", "message|x|\n"},
	{"comment inside an event", "data: a\n: ping\ndata: b\n\n", "message|a\\nb|\n"},
	{"event name and id", "event: add\nid: 7\ndata: x\n\n", "add|x|7\n"},
	{"last event name wins", "event: a\nevent: b\ndata: x\n\n", "b|x|\n"},
	{"empty event name is message", "event: a\nevent:\ndata: x\n\n", "message|x|\n"},
	{"event-only block resets", "event: add\nid: 1\n\ndata: x\n\n", "message|x|\n"},
	{"id does not carry over", "id: 1\ndata: a\n\ndata: b\n\n", "message|a|1\nmessage|b|\n"},
	{"NUL id ignored", "id: 4\nid: 5\x006\ndata: x\n\n", "message|x|4\n"},
	{"one leading space only", "data:  two\ndata:none\ndata:\ttab\n\n", "message| two\\nnone\\n\ttab|\n"},
	{"split on first colon", "data: a: b:c\n\n", "message|a: b:c|\n"},
	{"colon-less lines", "event\ndata\nid\nnonsense\n\n", "message||\n"},
	{"unknown fields and retry ignored", "retry: 10\nfoo: bar\nData: no\n data: no\ndata: x\n\n", "message|x|\n"},
	{"DONE is an ordinary event", "data: [DONE]\n\ndata: after\n\n", "message|[DONE]|\nmessage|after|\n"},
	{"CRLF", "event: c\r\ndata: a\r\ndata: b\r\n\r\ndata: z\r\n\r\n", "c|a\\nb|\nmessage|z|\n"},
	{"BOM on the first line only", "\ufeffdata: a\n\n\ufeffdata: no\ndata: c\n\n", "message|a|\nmessage|c|\n"},
	{"BOM before a comment", "\ufeff: hi\ndata: a\n\n", "message|a|\n"},
	{"extra blank lines", "\n\n\ndata: a\n\n\n\n", "message|a|\n"},
	{"EOF with pending data", "data: a\n\nevent: last\nid: 9\ndata: b\n", "message|a|\nlast|b|9\n"},
	{"EOF mid-line", "data: partial", "message|partial|\n"},
	{"EOF without data", "data: a\n\nevent: none\n: bye\n", "message|a|\n"},
	{"empty stream", "", ""},
}

func sseFramingServer(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i, err := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/"))
		if err != nil {
			t.Errorf("path %q", r.URL.Path)
			return
		}
		io.WriteString(w, sseFraming[i].wire)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestSSEFramingNext(t *testing.T) {
	srv := sseFramingServer(t)
	for i, row := range sseFraming {
		t.Run(row.name, func(t *testing.T) {
			// Two further reads after the end pin the sticky Option.None.
			got := runSSE(t, sseShow+fmt.Sprintf(`let resp = http.fetch(http.Request("%s/%d")) try
var nones = 0
while nones < 2
    match sse.next(resp.body) try
        case Option.Some(ev)
            show(ev)
        case Option.None
            nones = nones + 1
`, srv.URL, i))
			if got != row.want {
				t.Fatalf("wire %q\ngot  %q\nwant %q", row.wire, got, row.want)
			}
		})
	}
}

func TestSSEFramingParse(t *testing.T) {
	srv := sseFramingServer(t)
	for i, row := range sseFraming {
		t.Run(row.name, func(t *testing.T) {
			got := runSSE(t, sseShow+fmt.Sprintf(`let resp = http.fetch(http.Request("%s/%d")) try
let raw = http.body-text(resp.body) try
for ev in sse.parse(text.split(raw, "\n"))
    show(ev)
`, srv.URL, i))
			if got != row.want {
				t.Fatalf("wire %q\ngot  %q\nwant %q", row.wire, got, row.want)
			}
		})
	}
}

func TestSSEParseLeavesLinesAlone(t *testing.T) {
	got := runSSE(t, `let lines = [text.from-code-points([65279]) + "data: a\r", "\r"]
print(list.length(sse.parse(lines)))
print(list.length(lines))
print(text.length(lines[0]))
let none: List<String> = []
print(list.length(sse.parse(none)))
`)
	if want := "1\n2\n9\n0\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSSEFormatFrames(t *testing.T) {
	got := runSSE(t, `word show(ev: sse.Event) -> Unit
    print(text.replace(text.replace(sse.format(ev), "\r", "\\r"), "\n", "\\n"))

show(sse.Event(data: "hi"))
show(sse.Event("message", "hi", ""))
show(sse.Event("", "hi"))
show(sse.Event("add", "a\nb", "7"))
show(sse.Event(data: ""))
show(sse.Event(data: "a\n"))
show(sse.Event(data: "a\r\nb\rc\r\r\nd"))
show(sse.Event(" lead", " d: e", " 1"))
show(sse.Event("a\r\ndata: injected", "x", "1\n2"))
show(sse.Event("mess\nage", "x"))
show(sse.Event("e", "x", "a" + text.from-code-points([0]) + "b"))
`)
	want := `data: hi\n\n
data: hi\n\n
data: hi\n\n
event: add\nid: 7\ndata: a\ndata: b\n\n
data: \n\n
data: a\ndata: \n\n
data: a\ndata: b\ndata: c\ndata: \ndata: d\n\n
event:  lead\nid:  1\ndata:  d: e\n\n
event: adata: injected\nid: 12\ndata: x\n\n
data: x\n\n
event: e\ndata: x\n\n
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestSSERoundTrip(t *testing.T) {
	got := runSSE(t, `let cases = [
    sse.Event(data: "one"),
    sse.Event(data: ""),
    sse.Event(data: "\n"),
    sse.Event(data: "a\n\nb\n"),
    sse.Event("add", "  padded  \nid: not-a-field\n: not a comment", "42"),
    sse.Event(" spaced ", "héllo ✓ [DONE]", " x:y "),
    sse.Event("message", text.from-code-points([65279]) + "bom in data", ""),
]
for ev in cases
    let back = sse.parse(text.split(sse.format(ev), "\n"))
    print(list.length(back) == 1 and back[0].event == ev.event and back[0].data == ev.data and back[0].id == ev.id)
let both = sse.parse(text.split(sse.format(cases[0]) + sse.format(cases[4]), "\n"))
print(list.length(both))
`)
	if want := strings.Repeat("true\n", 7) + "2\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// sseCatch describes one sse.next outcome: the event, the end, or the error.
const sseCatch = `word attempt(body: http.Body, timeout-ms: Int, cap: Int) -> Result<String, Error>
    let got = sse.next(body, timeout-ms, cap) catch problem
        return ok(error.code(problem) + " " + error.operation(problem) + " " + error.detail(problem, "reason"))
    match got
        case Option.Some(ev)
            ok("event " + text.replace(ev.data, "\n", "\\n") + " " + ev.event)
        case Option.None
            ok("none")

`

func TestSSENextHostErrorsPassThrough(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "data: "+strings.Repeat("x", 200)+"\n\n")
	}))
	defer srv.Close()
	got := runSSE(t, sseCatch+fmt.Sprintf(`let long = http.fetch(http.Request("%[1]s/long")) try
print(attempt(long.body, 20000, 64) try)
print(attempt(long.body, 20000, 64) try)
let chunked = http.fetch(http.Request("%[1]s/used")) try
let first = http.body-read-chunk(chunked.body) try
print(attempt(chunked.body, 20000, 1024) try)
let closed = http.fetch(http.Request("%[1]s/closed")) try
http.body-close(closed.body)
print(attempt(closed.body, 20000, 1024) try)
let bad = http.fetch(http.Request("%[1]s/bad")) try
print(attempt(bad.body, 0, 1024) try)
let fine = sse.next(http.body-from-text("data: x\n\n")) catch problem
    print(error.code(problem))
    Option.None
`, srv.URL))
	want := "net-read net.read-line too-large\n" +
		"net-read net.read-line too-large\n" +
		"net-read net.read-line used\n" +
		"net-read net.read-line closed\n" +
		"net-read net.read-line invalid-argument\n" +
		"http-body\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A timeout between events leaves the stream open, so a retry loses
// nothing. One that interrupts an event closes it: the lines already read
// are gone, and a retry must fail rather than yield a truncated event.
func TestSSENextTimeout(t *testing.T) {
	gate := make(chan struct{})
	done := make(chan struct{})
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flush := w.(http.Flusher).Flush
		switch r.URL.Path {
		case "/idle":
			io.WriteString(w, ": hello\n\n")
			flush()
			select {
			case <-gate:
				io.WriteString(w, "data: after\n\n")
			case <-r.Context().Done():
			}
		case "/gate":
			once.Do(func() { close(gate) })
		default:
			io.WriteString(w, strings.TrimPrefix(r.URL.Query().Get("head"), "/"))
			flush()
			select {
			case <-done:
			case <-r.Context().Done():
			}
		}
	}))
	defer srv.Close()
	defer close(done)
	got := runSSE(t, sseCatch+fmt.Sprintf(`let idle = http.fetch(http.Request("%[1]s/idle")) try
print(attempt(idle.body, 200, 1024) try)
let opened = http.fetch(http.Request("%[1]s/gate")) try
print(attempt(idle.body, 20000, 1024) try)
let data = http.fetch(http.Request("%[1]s/mid?head=data:%%20a%%0A")) try
print(attempt(data.body, 3000, 1024) try)
print(attempt(data.body, 3000, 1024) try)
let named = http.fetch(http.Request("%[1]s/mid?head=event:%%20e%%0A")) try
print(attempt(named.body, 3000, 1024) try)
print(attempt(named.body, 3000, 1024) try)
let tagged = http.fetch(http.Request("%[1]s/mid?head=id:%%207%%0A")) try
print(attempt(tagged.body, 3000, 1024) try)
print(attempt(tagged.body, 3000, 1024) try)
`, srv.URL))
	want := "net-read net.read-line timeout\n" +
		"event after message\n" +
		"net-read net.read-line timeout\n" +
		"net-read net.read-line closed\n" +
		"net-read net.read-line timeout\n" +
		"net-read net.read-line closed\n" +
		"net-read net.read-line timeout\n" +
		"net-read net.read-line closed\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// signalWriter signals cancel once the program has printed "reading", so
// the response is already in hand and the signal meets sse.next.
type signalWriter struct {
	out    bytes.Buffer
	cancel *zhexrt.Cancel
	once   sync.Once
}

func (w *signalWriter) Write(p []byte) (int, error) {
	n, err := w.out.Write(p)
	if strings.Contains(w.out.String(), "reading\n") {
		w.once.Do(func() { w.cancel.Signal() })
	}
	return n, err
}

func TestSSENextCancelled(t *testing.T) {
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		select {
		case <-done:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(done)
	out := &signalWriter{cancel: zhexrt.NewCancel()}
	err := RunWithModulesOptions("test.zhex", "use std/http\nuse std/sse\n"+fmt.Sprintf(`let resp = http.fetch(http.Request("%s/q")) try
print("reading")
let got = sse.next(resp.body, 20000) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    Option.None
`, srv.URL), strings.NewReader(""), out, RunOptions{Cancel: out.cancel}, nil)
	if err != nil && !errors.Is(err, io.EOF) {
		t.Fatalf("run failed: %v", err)
	}
	if want := "reading\ncancelled\nnet.read-line\n"; out.out.String() != want {
		t.Fatalf("got %q, want %q", out.out.String(), want)
	}
}

// The trace reports sse.next applying its first field line, so the signal
// lands with a data line already read and no timing to guess.
type applySignal struct {
	seen   strings.Builder
	cancel *zhexrt.Cancel
	once   sync.Once
}

func (w *applySignal) Write(p []byte) (int, error) {
	w.seen.Write(p)
	if strings.Contains(w.seen.String(), "_apply") {
		w.once.Do(func() { w.cancel.Signal() })
	}
	return len(p), nil
}

func TestSSENextCancelledInsideEvent(t *testing.T) {
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "data: a\n")
		w.(http.Flusher).Flush()
		select {
		case <-done:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(done)
	trace := &applySignal{cancel: zhexrt.NewCancel()}
	got := runSSE(t, sseCatch+fmt.Sprintf(`let resp = http.fetch(http.Request("%s/c")) try
print(attempt(resp.body, 20000, 1024) try)
print(attempt(resp.body, 20000, 1024) try)
`, srv.URL), func(o *RunOptions) { o.Cancel, o.Trace = trace.cancel, trace })
	want := "cancelled net.read-line \nnet-read net.read-line closed\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// Only the data field counts toward the event cap: a long unknown field
// whose name merely starts with "data" is ignored however near the cap is.
func TestSSENextCapCountsOnlyData(t *testing.T) {
	line := "data: " + strings.Repeat("x", 1<<20-16) + "\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i < 63; i++ {
			io.WriteString(w, line)
		}
		io.WriteString(w, "database: "+strings.Repeat("y", 2<<20)+"\n\n")
	}))
	defer srv.Close()
	got := runSSE(t, fmt.Sprintf(`let resp = http.fetch(http.Request("%s/near")) try
let got = sse.next(resp.body, 60000, 4194304) catch problem
    print(error.code(problem))
    Option.None
match got
    case Option.Some(ev)
        print(text.length(ev.data))
    case Option.None
        print("none")
`, srv.URL))
	if want := strconv.Itoa(63*(1<<20-16)+62) + "\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// A relay: what sse.next accepts, sse.write must send or refuse inside its
// Result, never stop the program. The second event has 1,000,002 data lines,
// past the list element limit, with a frame well under the byte cap; it is
// built in the program, since reading that many lines is slow and proves
// nothing more.
func TestSSERelayManyDataLines(t *testing.T) {
	const count = 1_000_002
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, strings.Repeat("data:\n", 3)+"\n")
	}))
	defer upstream.Close()
	runServerProgram(t, fmt.Sprintf(`use std/http
use std/sse

word send(w: NetResponseWriter, ev: sse.Event) -> Unit
    sse.write(w, ev) catch problem
        print(error.code(problem))

let big = sse.Event(data: text.repeat("\n", %d))
print(text.length(sse.format(big)))
let feed = http.fetch(http.Request("%s/few")) try
let l = http.listen("127.0.0.1", 0) try
defer http.close(l)
print("PORT " + int.to-string(http.port(l)))
match http.accept(l, 20000) try
    case Option.None
        console.fail("no exchange")
    case Option.Some(exchange)
        let w = sse.start(exchange) try
        match sse.next(feed.body, 60000) try
            case Option.Some(ev)
                send(w, ev)
            case Option.None
                print("none")
        send(w, big)
        http.finish-response(w) try
`, count-1, upstream.URL), func(t *testing.T, port string, lines <-chan string) {
		got := readLines(t, lines, 1)
		// Seven bytes for each data line, then the blank line.
		if want := strconv.Itoa(7*count + 1); len(got) != 1 || got[0] != want {
			t.Errorf("format length = %q, want %s", got, want)
		}
		// Bounded: a server program that stops must fail the test, not hang it.
		client := &http.Client{Timeout: 2 * time.Minute}
		resp, err := client.Get("http://127.0.0.1:" + port + "/relay")
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if want := strings.Repeat("data: \n", 3) + "\n" + strings.Repeat("data: \n", count) + "\n"; string(body) != want {
			t.Errorf("relayed %d bytes, want %d", len(body), len(want))
		}
	})
}

// A frame over 64 MiB cannot be sent: sse.write and sse.write-comment say
// so inside their Results, and the stream stays usable. The second case is
// short in characters and long in bytes.
func TestSSEWriteFrameCap(t *testing.T) {
	runServerProgram(t, `use std/http
use std/sse

word refused(w: NetResponseWriter, data: String) -> Unit
    sse.write(w, sse.Event(data: data)) catch problem
        print(error.code(problem) + " " + error.message(problem))

let l = http.listen("127.0.0.1", 0) try
defer http.close(l)
print("PORT " + int.to-string(http.port(l)))
match http.accept(l, 20000) try
    case Option.None
        console.fail("no exchange")
    case Option.Some(exchange)
        let w = sse.start(exchange) try
        refused(w, text.repeat("x", 67_108_860))
        refused(w, text.repeat("é", 33_554_432))
        sse.write-comment(w, text.repeat("x", 67_108_862)) catch problem
            print(error.code(problem) + " " + error.message(problem))
        refused(w, text.repeat("é", 9_000_000))
        sse.write(w, sse.Event(data: "after")) try
        http.finish-response(w) try
`, func(t *testing.T, port string, lines <-chan string) {
		// Bounded: a server program that stops must fail the test, not hang it.
		client := &http.Client{Timeout: 2 * time.Minute}
		resp, err := client.Get("http://127.0.0.1:" + port + "/cap")
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if want := "data: " + strings.Repeat("é", 9_000_000) + "\n\ndata: after\n\n"; string(body) != want {
			t.Errorf("body is %d bytes, want %d", len(body), len(want))
		}
		got := readLines(t, lines, 3)
		want := []string{
			"sse-too-large sse.write: event frame exceeds 64 MiB",
			"sse-too-large sse.write: event frame exceeds 64 MiB",
			"sse-too-large sse.write-comment: comment frame exceeds 64 MiB",
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("server lines = %q", got)
		}
	})
}

// Many small data lines must not run the program into the Buffer's hard
// bytes-limit diagnostic: next fails catchably and closes the stream.
func TestSSENextEventSizeCap(t *testing.T) {
	line := "data: " + strings.Repeat("x", 1<<20-16) + "\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i < 70; i++ {
			if _, err := io.WriteString(w, line); err != nil {
				return
			}
		}
	}))
	defer srv.Close()
	got := runSSE(t, sseCatch+fmt.Sprintf(`let resp = http.fetch(http.Request("%s/big")) try
let got = sse.next(resp.body, 60000) catch problem
    print(error.code(problem))
    print(error.message(problem))
    Option.None
print(attempt(resp.body, 20000, 1024) try)
`, srv.URL))
	want := "sse-too-large\nsse.next: event data exceeds 64 MiB\nnet-read net.read-line closed\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A single data line of exactly 64 MiB fits (no separator newline is added);
// one byte more fails sse-too-large.
func TestSSENextExactSingleLineCap(t *testing.T) {
	const limit = 67_108_864
	payload := strings.Repeat("x", limit)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/exact":
			_, _ = io.WriteString(w, "data: ")
			_, _ = io.WriteString(w, payload)
			_, _ = io.WriteString(w, "\n\n")
		case "/over":
			_, _ = io.WriteString(w, "data: ")
			_, _ = io.WriteString(w, payload)
			_, _ = io.WriteString(w, "x\n\n")
		}
	}))
	defer srv.Close()
	got := runSSE(t, fmt.Sprintf(`let exact = http.fetch(http.Request("%[1]s/exact")) try
match sse.next(exact.body, 60000, 67_108_900) try
    case Option.Some(ev)
        print(text.length(ev.data))
    case Option.None
        print("none")
let over = http.fetch(http.Request("%[1]s/over")) try
let _ = sse.next(over.body, 60000, 67_108_900) catch problem
    print(error.code(problem))
    Option.None
`, srv.URL))
	want := "67108864\nsse-too-large\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// The client opens the gate only after it holds the first event, so both
// events arriving proves delivery before the stream closed.
func TestSSENextIncrementalFromGoServer(t *testing.T) {
	gate := make(chan struct{})
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gate" {
			once.Do(func() { close(gate) })
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: one\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-gate:
			io.WriteString(w, "data: two\n\n")
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	got := runSSE(t, sseCatch+fmt.Sprintf(`let resp = http.fetch(http.Request("%[1]s/events")) try
print(attempt(resp.body, 20000, 1024) try)
let opened = http.fetch(http.Request("%[1]s/gate")) try
print(attempt(resp.body, 20000, 1024) try)
print(attempt(resp.body, 20000, 1024) try)
`, srv.URL))
	if want := "event one message\nevent two message\nnone\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// The module's server words against its own client. The server holds each
// later event back until the client, having read the one before, sends a
// second request.
func TestSSEZhexServerToZhexClient(t *testing.T) {
	runServerProgram(t, `use std/http
use std/sse

word gate(l: NetListener) -> Result<Unit, Error>
    match http.accept(l, 20000) try
        case Option.None
            console.fail("the client never opened the gate")
        case Option.Some(second)
            ok(http.respond(second, http.Response(204)) try)

let l = http.listen("127.0.0.1", 0) try
defer http.close(l)
print("PORT " + int.to-string(http.port(l)))
match http.accept(l, 20000) try
    case Option.None
        console.fail("no exchange")
    case Option.Some(exchange)
        let w = sse.start(exchange) try
        defer http.finish-response(w) catch problem
            console.err(error.message(problem))
        sse.write(w, sse.Event(data: "one")) try
        gate(l) try
        sse.write-comment(w, "keep\nalive") try
        sse.write(w, sse.Event("add", "two\nlines", "2")) try
        gate(l) try
        sse.write(w, sse.Event(data: "[DONE]")) try
`, func(t *testing.T, port string, lines <-chan string) {
		base := "http://127.0.0.1:" + port
		got := runSSE(t, sseShow+fmt.Sprintf(`word read(body: http.Body) -> Unit
    let got = sse.next(body, 20000) catch problem
        console.fail(error.message(problem))
    match got
        case Option.Some(ev)
            show(ev)
        case Option.None
            print("none")

let resp = http.fetch(http.Request("%[1]s/events")) try
read(resp.body)
let first = http.fetch(http.Request("%[1]s/gate")) try
read(resp.body)
let second = http.fetch(http.Request("%[1]s/gate")) try
read(resp.body)
read(resp.body)
`, base))
		want := "message|one|\nadd|two\\nlines|2\nmessage|[DONE]|\nnone\n"
		if got != want {
			t.Errorf("client got %q, want %q", got, want)
		}
	})
}

// What a non-Zhex client sees: the two SSE headers (set over the caller's
// own), the caller's extra header, the exact frames, and the write errors.
func TestSSEServerWireAndWriteErrors(t *testing.T) {
	runServerProgram(t, `use std/http
use std/sse

word refused(w: NetResponseWriter, ev: sse.Event) -> Unit
    sse.write(w, ev) catch problem
        print(error.code(problem) + " " + error.message(problem))

let l = http.listen("127.0.0.1", 0) try
defer http.close(l)
print("PORT " + int.to-string(http.port(l)))
match http.accept(l, 20000) try
    case Option.None
        console.fail("no exchange")
    case Option.Some(exchange)
        let mine = http.header-set(http.header-set(http.headers-new(), "X-Extra", "yes"), "cache-control", "max-age=60")
        let w = sse.start(exchange, mine) try
        print(text.join(http.header-names(mine), ","))
        print(text.join(http.header-values(mine, "cache-control"), ","))
        refused(w, sse.Event("a\nb", "x"))
        refused(w, sse.Event("e", "x", "1\r2"))
        refused(w, sse.Event("e", "x", text.from-code-points([0])))
        sse.write-comment(w, "ping") try
        sse.write-comment(w, "a\r\n\r\ndata: no") try
        sse.write(w, sse.Event("add", "x", "1")) try
        http.finish-response(w) try
        refused(w, sse.Event(data: "late"))
        sse.write-comment(w, "late") catch problem
            print(error.code(problem))
`, func(t *testing.T, port string, lines <-chan string) {
		resp, err := http.Get("http://127.0.0.1:" + port + "/e")
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		want := ": ping\n\n: a\n: \n: data: no\n\nevent: add\nid: 1\ndata: x\n\n"
		if string(body) != want {
			t.Errorf("body = %q, want %q", body, want)
		}
		if resp.StatusCode != 200 {
			t.Errorf("status = %d", resp.StatusCode)
		}
		for name, value := range map[string]string{"Content-Type": "text/event-stream", "Cache-Control": "no-cache", "X-Extra": "yes"} {
			if got := strings.Join(resp.Header.Values(name), ","); got != value {
				t.Errorf("%s = %q, want %q", name, got, value)
			}
		}
		got := readLines(t, lines, 7)
		wantLines := []string{
			"cache-control,x-extra",
			"max-age=60",
			"sse-event sse.write: event name must not contain a line break",
			"sse-event sse.write: id must not contain a line break or NUL",
			"sse-event sse.write: id must not contain a line break or NUL",
		}
		if len(got) != 7 || strings.Join(got[:5], "\n") != strings.Join(wantLines, "\n") ||
			!strings.HasPrefix(got[5], "net-respond ") || got[6] != "net-respond" {
			t.Errorf("server lines = %q", got)
		}
	})
}
