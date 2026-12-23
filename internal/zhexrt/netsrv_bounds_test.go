package zhexrt

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"runtime"
	"testing"
	"time"
)

func dialListener(t *testing.T, l *NetListener, request string) net.Conn {
	t.Helper()
	conn, err := dialRawQuiet(fmt.Sprintf("127.0.0.1:%d", l.port), request)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

// within fails the test when fn has not returned in limit: the guard against
// a hang, far above any expected duration.
func within(t *testing.T, limit time.Duration, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); fn() }()
	select {
	case <-done:
	case <-time.After(limit):
		t.Fatalf("%s did not return within %v", what, limit)
	}
}

const plainGet = "GET /ok HTTP/1.1\r\nHost: x\r\n\r\n"

func TestNetAcceptSilentClientDoesNotOutlastTimeout(t *testing.T) {
	l := mustListen(t)
	dialListener(t, l, "")
	var res Result[*NetRequest]
	within(t, 5*time.Second, "accept(100)", func() { res = NetAccept(Pos{}, l, I64(100), nil) })
	if res.Err != nil || res.Value != nil {
		t.Fatalf("accept = %v / %v, want the timeout", res.Value, res.Err)
	}
}

func TestNetAcceptSilentClientDoesNotStarveOthers(t *testing.T) {
	l := mustListen(t)
	dialListener(t, l, "")
	dialListener(t, l, plainGet)
	var res Result[*NetRequest]
	within(t, 5*time.Second, "accept(0)", func() { res = NetAccept(Pos{}, l, I64(0), nil) })
	if res.Err != nil || res.Value == nil || res.Value.requestURI != "/ok" {
		t.Fatalf("accept = %+v / %v, want the request behind the silent client", res.Value, res.Err)
	}
	NetCloseRequest(res.Value)
}

func TestNetAcceptDropsSilentClientAndKeepsAccepting(t *testing.T) {
	saved := netHeadTimeout
	netHeadTimeout = 50 * time.Millisecond
	defer func() { netHeadTimeout = saved }()
	l := mustListen(t)
	silent := dialListener(t, l, "")
	got := make(chan Result[*NetRequest], 1)
	go func() { got <- NetAccept(Pos{}, l, I64(0), nil) }()
	_ = silent.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := silent.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("silent client read = %v, want the server to drop it", err)
	}
	dialListener(t, l, plainGet)
	select {
	case res := <-got:
		if res.Err != nil || res.Value == nil {
			t.Fatalf("accept = %v, want the second client's request", res.Err)
		}
		NetCloseRequest(res.Value)
	case <-time.After(5 * time.Second):
		t.Fatal("accept stopped accepting")
	}
}

func TestNetCloseListenerUnblocksAcceptOnSilentClient(t *testing.T) {
	l := mustListen(t)
	dialListener(t, l, "")
	got := make(chan Result[*NetRequest], 1)
	go func() { got <- NetAccept(Pos{}, l, I64(0), nil) }()
	time.Sleep(50 * time.Millisecond) // lets accept reach the head read
	NetCloseListener(l)
	select {
	case res := <-got:
		if res.Err == nil || res.Err.Details["reason"] != "closed" {
			t.Fatalf("accept = %+v, want closed", res.Err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("close-listener did not unblock accept")
	}
}

func TestNetAcceptBoundsMemoryForAnEndlessRequestLine(t *testing.T) {
	l := mustListen(t)
	block := bytes.Repeat([]byte("a"), 1<<20)
	conn := dialListener(t, l, "")
	go func() {
		for i := 0; i < 64; i++ {
			if _, err := conn.Write(block); err != nil {
				return
			}
		}
		conn.Close()
	}()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	res := NetAccept(Pos{}, l, I64(5000), nil)
	runtime.ReadMemStats(&after)
	if res.Err == nil || res.Err.Details["reason"] != "other" {
		t.Fatalf("accept = %v / %v, want net-accept other", res.Value, res.Err)
	}
	if grew := (after.TotalAlloc - before.TotalAlloc) >> 20; grew > 8 {
		t.Fatalf("allocated %d MiB rejecting an over-long request line", grew)
	}
}

// postPartial sends a head declaring a large body and only a few bytes of it.
func postPartial(t *testing.T, l *NetListener) (net.Conn, *NetRequest) {
	t.Helper()
	conn := dialListener(t, l, "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 1000000\r\n\r\npartial")
	return conn, acceptOne(t, l)
}

func wantStatus(t *testing.T, conn net.Conn, status int) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("response: %v", err)
	}
	if resp.StatusCode != status {
		t.Fatalf("status = %d, want %d", resp.StatusCode, status)
	}
}

func TestNetRespondDoesNotWaitForAnUnsentBody(t *testing.T) {
	l := mustListen(t)
	conn, r := postPartial(t, l)
	within(t, 5*time.Second, "respond", func() {
		if res := NetRespond(Pos{}, r, I64(413), "Too Large", nil, BytesEmpty(), nil); res.Err != nil {
			t.Errorf("respond: %v", res.Err)
		}
	})
	wantStatus(t, conn, 413)
}

func TestNetCloseRequestDoesNotWaitForAnUnsentBody(t *testing.T) {
	l := mustListen(t)
	_, r := postPartial(t, l)
	within(t, 5*time.Second, "close-request", func() { NetCloseRequest(r) })
}

// A body the program did not read is still discarded before the close, so the
// client gets the response rather than a connection reset.
func TestNetRespondDeliversDespiteAnUnreadBody(t *testing.T) {
	l := mustListen(t)
	body := bytes.Repeat([]byte("b"), 100_000)
	conn := dialListener(t, l, fmt.Sprintf("POST / HTTP/1.1\r\nHost: x\r\nContent-Length: %d\r\n\r\n%s", len(body), body))
	r := acceptOne(t, l)
	if res := NetRespond(Pos{}, r, I64(200), "OK", nil, BytesFromBytes([]byte("yes")), nil); res.Err != nil {
		t.Fatalf("respond: %v", res.Err)
	}
	wantStatus(t, conn, 200)
}

func TestNetCloseRequestEndsItsBodyReader(t *testing.T) {
	l := mustListen(t)
	body := bytes.Repeat([]byte("line\n"), 1<<20)
	before := runtime.NumGoroutine()
	for i := 0; i < 3; i++ {
		conn := dialListener(t, l, "")
		go fmt.Fprintf(conn, "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
		r := acceptOne(t, l)
		if res := NetReadLine(Pos{}, NetRequestStream(r), I64(5000), I64(100), nil); res.Err != nil {
			t.Fatalf("read-line: %v", res.Err)
		}
		time.Sleep(50 * time.Millisecond) // lets the body reader fill its queue
		NetCloseRequest(r)
		conn.Close()
	}
	// The listener's own accept goroutine may remain.
	waitFor(t, func() bool { return runtime.NumGoroutine() <= before+1 }, "body readers to end")
}

// A signal wakes a write blocked on a client that does not read.
func TestNetBlockedWritesAreCancellable(t *testing.T) {
	payload := BytesFromBytes(make([]byte, 64<<20))
	for _, word := range []string{"net.respond", "net.write-chunk"} {
		t.Run(word, func(t *testing.T) {
			l := mustListen(t)
			dialListener(t, l, plainGet)
			r := acceptOne(t, l)
			cancel := NewCancel()
			call := func() Result[Unit] { return NetRespond(Pos{}, r, I64(200), "OK", nil, payload, cancel) }
			if word == "net.write-chunk" {
				stream := NetRespondStream(Pos{}, r, I64(200), "OK", nil, nil)
				if stream.Err != nil {
					t.Fatalf("respond-stream: %v", stream.Err)
				}
				call = func() Result[Unit] { return NetWriteChunk(Pos{}, stream.Value, payload, cancel) }
			}
			got := make(chan Result[Unit], 1)
			go func() { got <- call() }()
			time.Sleep(100 * time.Millisecond) // lets the write block
			cancel.Signal()
			select {
			case res := <-got:
				if res.Err == nil || res.Err.Code != "cancelled" || res.Err.Operation != word {
					t.Fatalf("got %+v, want cancelled %s", res.Err, word)
				}
				if cancel.Pending() {
					t.Fatal("cancellation must be consumed")
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("%s ignored the cancellation", word)
			}
		})
	}
}

// A client that stops reading fails the write instead of holding the program.
func TestNetWriteToStalledClientFails(t *testing.T) {
	saved := netWriteStall
	netWriteStall = 200 * time.Millisecond
	defer func() { netWriteStall = saved }()
	payload := BytesFromBytes(make([]byte, 64<<20))
	for _, cancel := range []*Cancel{nil, NewCancel()} {
		l := mustListen(t)
		dialListener(t, l, plainGet)
		r := acceptOne(t, l)
		got := make(chan Result[Unit], 1)
		go func() { got <- NetRespond(Pos{}, r, I64(200), "OK", nil, payload, cancel) }()
		select {
		case res := <-got:
			if res.Err == nil || res.Err.Code != "net-respond" || res.Err.Details["reason"] != "write-failed" {
				t.Fatalf("got %+v, want net-respond write-failed", res.Err)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("a stalled client held net.respond")
		}
	}
}

// The limit is on a stall, not on the whole response: a slow client that keeps
// reading gets every byte.
func TestNetWriteToSlowReaderCompletes(t *testing.T) {
	saved := netWriteStall
	netWriteStall = 2 * time.Second
	defer func() { netWriteStall = saved }()
	l := mustListen(t)
	conn := dialListener(t, l, plainGet)
	r := acceptOne(t, l)
	const size = 24 << 20
	got := make(chan Result[Unit], 1)
	go func() { got <- NetRespond(Pos{}, r, I64(200), "OK", nil, BytesFromBytes(make([]byte, size)), nil) }()
	started := time.Now()
	total := 0
	buf := make([]byte, 1<<20)
	for {
		n, err := conn.Read(buf)
		total += n
		if err != nil {
			break
		}
		if time.Since(started) < 3*time.Second {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if res := <-got; res.Err != nil {
		t.Fatalf("respond: %v", res.Err)
	}
	if total < size {
		t.Fatalf("read %d bytes, want at least %d", total, size)
	}
}
