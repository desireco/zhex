package native

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// The std/sse native gate (#344), one program and one build: the codec, the
// reader against a Go server that holds the second event back until the
// first one is in the program's hands, and the server words against a Go
// client that does the same in the other direction.
func TestNativeSSE(t *testing.T) {
	t.Parallel()
	requireGo(t)
	gate := make(chan struct{})
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gate":
			once.Do(func() { close(gate) })
		case "/framing":
			io.WriteString(w, "\ufeff: ping\r\n\r\nevent: c\r\nid: 4\r\nid: 5\x006\r\ndata: a\r\ndata\r\n\r\n"+
				"\ufeffdata: no\nevent: none\n\ndata: [DONE]\n\nid: 9\ndata:  last")
		default:
			io.WriteString(w, "data: one\n\n")
			w.(http.Flusher).Flush()
			select {
			case <-gate:
				io.WriteString(w, "data: two\n\n")
			case <-r.Context().Done():
			}
		}
	}))
	defer srv.Close()
	p, port := startNativeServer(t, "std-sse", fmt.Sprintf(`use std/http
use std/sse

word show(ev: sse.Event) -> Unit
    print(ev.event + "|" + text.replace(ev.data, "\n", "+") + "|" + ev.id)

word read(body: http.Body) -> Unit
    let got = sse.next(body, 20000) catch problem
        console.fail(error.message(problem))
    match got
        case Option.Some(ev)
            show(ev)
        case Option.None
            print("none")

word gate(l: NetListener) -> Result<Unit, Error>
    match http.accept(l, 20000) try
        case Option.None
            console.fail("the client never opened the gate")
        case Option.Some(second)
            ok(http.respond(second, http.Response(204)) try)

word main()
    let frame = sse.format(sse.Event("add", "a\r\nb\rc", "7"))
    print(text.replace(frame, "\n", "+"))
    for ev in sse.parse(text.split(frame, "\n"))
        show(ev)
    let live = http.fetch(http.Request("%[1]s/live")) try
    read(live.body)
    let opened = http.fetch(http.Request("%[1]s/gate")) try
    read(live.body)
    let framed = http.fetch(http.Request("%[1]s/framing")) try
    read(framed.body)
    read(framed.body)
    read(framed.body)
    read(framed.body)
    let l = http.listen("127.0.0.1", 0) try
    defer http.close(l)
    print("PORT " + int.to-string(http.port(l)))
    match http.accept(l, 20000) try
        case Option.None
            console.fail("no exchange")
        case Option.Some(exchange)
            let w = sse.start(exchange) try
            sse.write(w, sse.Event(data: "first")) try
            gate(l) try
            sse.write-comment(w, "beat") try
            sse.write(w, sse.Event("add", "second\nline", "2")) try
            sse.write(w, sse.Event("a\nb", "x")) catch problem
                console.write(error.code(problem) + "\n")
            http.finish-response(w) try
    print("served")
`, srv.URL))
	base := "http://127.0.0.1:" + port
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Get(base + "/events")
	if err != nil {
		t.Fatalf("get: %v\n%s\n%s", err, p.out.String(), p.diag.String())
	}
	defer resp.Body.Close()
	if got := resp.Header.Get("Content-Type"); got != "text/event-stream" {
		t.Fatalf("content type = %q", got)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("cache control = %q", got)
	}
	reader := bufio.NewReader(resp.Body)
	for _, want := range []string{"data: first\n", "\n"} {
		line, err := reader.ReadString('\n')
		if err != nil || line != want {
			t.Fatalf("line = %q, %v, want %q", line, err, want)
		}
	}
	// The first event is in hand and the server is waiting on the gate.
	release, err := client.Get(base + "/gate")
	if err != nil {
		t.Fatalf("gate: %v", err)
	}
	release.Body.Close()
	rest, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("tail: %v", err)
	}
	if want := ": beat\n\nevent: add\nid: 2\ndata: second\ndata: line\n\n"; string(rest) != want {
		t.Fatalf("tail = %q, want %q", rest, want)
	}
	if err := p.waitExit(10 * time.Second); err != nil {
		t.Fatalf("exit: %v\n%s", err, p.diag.String())
	}
	want := strings.Join([]string{
		"event: add+id: 7+data: a+data: b+data: c++",
		"add|a+b+c|7",
		"message|one|",
		"message|two|",
		"c|a+|4",
		"message|[DONE]|",
		"message| last|9",
		"none",
		"PORT " + port,
		"sse-event",
		"served",
	}, "\n") + "\n"
	if got := p.out.String(); got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}
