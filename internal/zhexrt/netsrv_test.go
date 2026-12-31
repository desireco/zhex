package zhexrt

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Loopback-only tests for the net server seam (#341): the runtime under
// test is the server; these Go-test helpers are the clients. Every
// listener binds 127.0.0.1 port 0 — no fixed ports, no external network.
// Server-side sequencing runs in the main test goroutine; client
// goroutines only dial, write, and read with deadlines, reporting through
// channels or t.Error (never t.Fatal, which would strand the other side).

func mustListen(t *testing.T) *NetListener {
	t.Helper()
	lr := NetListen(At("t.zhex", 1, 1), "127.0.0.1", I64(0))
	if lr.Err != nil {
		t.Fatalf("net.listen failed: %v", lr.Err)
	}
	listener := lr.Value
	t.Cleanup(func() { NetCloseListener(listener) })
	return listener
}

// dialRaw sends the raw request text from a background goroutine context
// (no t.Fatal — the caller checks the error channel).
func dialRawQuiet(addr, request string) (net.Conn, error) {
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		return nil, err
	}
	if request != "" {
		_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
		if _, err := conn.Write([]byte(request)); err != nil {
			_ = conn.Close()
			return nil, err
		}
	}
	return conn, nil
}

// wholeReply sends one GET and delivers everything the server sends until it
// closes. A test that a refused response wrote nothing answers properly
// afterwards and checks that the reply is exactly that answer: stray bytes
// would come first, and no timeout has to pass to prove silence.
func wholeReply(l *NetListener) <-chan string {
	reply := make(chan string, 1)
	go func() {
		conn, err := dialRawQuiet(fmt.Sprintf("127.0.0.1:%d", l.port), "GET / HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n")
		if err != nil {
			reply <- "dial: " + err.Error()
			return
		}
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))
		data, err := io.ReadAll(conn)
		if err != nil {
			data = append(data, " read: "+err.Error()...)
		}
		reply <- string(data)
	}()
	return reply
}

func wantOnlyReply(t *testing.T, reply <-chan string, end string) {
	t.Helper()
	got := <-reply
	if !strings.HasPrefix(got, "HTTP/1.1 200 OK\r\n") || strings.Count(got, "HTTP/1.1 ") != 1 || !strings.HasSuffix(got, end) {
		t.Fatalf("client received %q, want only the 200 reply ending %q", got, end)
	}
}

func acceptOne(t *testing.T, l *NetListener) *NetRequest {
	t.Helper()
	ar := NetAccept(At("t.zhex", 2, 1), l, I64(0), nil)
	if ar.Err != nil {
		t.Fatalf("net.accept failed: %v", ar.Err)
	}
	request := ar.Value
	t.Cleanup(func() { NetCloseRequest(request) })
	return request
}

func TestNetListenBindsLoopbackAndEphemeralPort(t *testing.T) {
	l := mustListen(t)
	if l.port <= 0 || l.port > 65535 {
		t.Fatalf("ephemeral port not discovered: %d", l.port)
	}
	if got := NetPort(l); got.AsInt64() != int64(l.port) {
		t.Fatalf("net.port = %v, want %d", got, l.port)
	}
	if got := NetPort(l); got.AsInt64() != int64(l.port) {
		t.Fatalf("net.port unstable: %d then %v", l.port, got)
	}
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", l.port), 2*time.Second)
	if err != nil {
		t.Fatalf("dial failed: %v", err)
	}
	_ = conn.Close()
	// Idempotent close.
	NetCloseListener(l)
	NetCloseListener(l)
	// net.port survives close (cached at listen time).
	if got := NetPort(l); got.AsInt64() != int64(l.port) {
		t.Fatalf("net.port after close = %v", got)
	}
	// accept after close fails with the closed reason.
	ar := NetAccept(At("t.zhex", 3, 1), l, I64(0), nil)
	if ar.Err == nil || ar.Err.Code != "net-accept" {
		t.Fatalf("accept after close = %+v, want net-accept", ar.Err)
	}
	if ar.Err.Details["reason"] != "closed" {
		t.Fatalf("reason = %v, want closed", ar.Err.Details["reason"])
	}
}

func TestNetListenValidationAndBindErrors(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	for _, host := range []string{"", "http://x", "x/", "::1", "127.0.0.1 ", "bad host", "host\x01"} {
		lr := NetListen(pos, host, I64(0))
		if lr.Err == nil || lr.Err.Code != "net-listen" || lr.Err.Details["reason"] != "invalid-argument" {
			t.Fatalf("net.listen(%q) = %+v, want net-listen/invalid-argument", host, lr.Err)
		}
		if lr.Err.Message != "net.listen: invalid host" {
			t.Fatalf("message = %q, want the fixed invalid-host text", lr.Err.Message)
		}
	}
	for _, port := range []int64{-1, 65536, 70000} {
		lr := NetListen(pos, "127.0.0.1", I64(port))
		if lr.Err == nil || lr.Err.Code != "net-listen" || lr.Err.Details["reason"] != "invalid-argument" {
			t.Fatalf("net.listen port %d = %+v, want net-listen/invalid-argument", port, lr.Err)
		}
	}
	// Address already in use: bind the same host:port twice.
	first := mustListen(t)
	second := NetListen(pos, "127.0.0.1", I64(int64(first.port)))
	if second.Err == nil || second.Err.Details["reason"] != "address-in-use" {
		t.Fatalf("second bind = %+v, want address-in-use", second.Err)
	}
}

func TestNetAcceptParsesRequestHeadAndAccessors(t *testing.T) {
	l := mustListen(t)
	dialErr := make(chan error, 1)
	go func() {
		conn, err := dialRawQuiet(fmt.Sprintf("127.0.0.1:%d", l.port), "GET /path?q=1 HTTP/1.1\r\nHost: 127.0.0.1\r\nX-MiXeD: one\r\nX-mixed: two\r\nAccept: text/plain\r\n\r\n")
		if err == nil {
			_ = conn.Close()
		}
		dialErr <- err
	}()
	r := acceptOne(t, l)
	if err := <-dialErr; err != nil {
		t.Fatalf("dial: %v", err)
	}
	if NetMethod(r) != "GET" {
		t.Fatalf("method = %q", NetMethod(r))
	}
	if want := "http://127.0.0.1/path?q=1"; NetRequestURL(r) != want {
		t.Fatalf("url = %q, want %q", NetRequestURL(r), want)
	}
	headers := NetRequestHeaders(r)
	var keys []string
	for _, e := range headers.Entries {
		keys = append(keys, e.Key)
	}
	if got := strings.Join(keys, ","); got != "accept,host,x-mixed" {
		t.Fatalf("keys = %q, want lowercased sorted", got)
	}
	mixed := headers.Entries[2].Value
	if len(mixed.Items) != 2 || mixed.Items[0] != "one" || mixed.Items[1] != "two" {
		t.Fatalf("multi-value header = %v", mixed.Items)
	}
	// Fresh containers on each call.
	headers.Entries[2].Value.Items[0] = "mutated"
	again := NetRequestHeaders(r)
	if again.Entries[2].Value.Items[0] != "one" {
		t.Fatalf("headers map not fresh per call")
	}
}

func TestNetAcceptURLFallbackWithoutHostHeader(t *testing.T) {
	l := mustListen(t)
	dialErr := make(chan error, 1)
	go func() {
		conn, err := dialRawQuiet(fmt.Sprintf("127.0.0.1:%d", l.port), "GET /x HTTP/1.0\r\n\r\n")
		if err == nil {
			_ = conn.Close()
		}
		dialErr <- err
	}()
	r := acceptOne(t, l)
	if err := <-dialErr; err != nil {
		t.Fatalf("dial: %v", err)
	}
	if want := fmt.Sprintf("http://127.0.0.1:%d/x", l.port); NetRequestURL(r) != want {
		t.Fatalf("url = %q, want fallback %q", NetRequestURL(r), want)
	}
}

func TestNetAcceptTimeoutAndNegative(t *testing.T) {
	l := mustListen(t)
	start := time.Now()
	ar := NetAccept(At("t.zhex", 1, 1), l, I64(150), nil)
	if ar.Err != nil {
		t.Fatalf("timed accept failed: %v", ar.Err)
	}
	if ar.Value != nil {
		t.Fatalf("timed accept returned a request, want Option.None")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("timeout waited %v, want ~150ms", elapsed)
	}
	neg := NetAccept(At("t.zhex", 1, 1), l, I64(-1), nil)
	if neg.Err == nil || neg.Err.Code != "net-accept" || neg.Err.Details["reason"] != "invalid-argument" {
		t.Fatalf("negative timeout = %+v", neg.Err)
	}
	if !strings.Contains(neg.Err.Message, "-1") {
		t.Fatalf("message = %q, want it to name the value", neg.Err.Message)
	}
	// An enormous timeout clamps to the longest representable wait: with a
	// client already connecting, accept must return the request — an
	// instantly returned Ok(nil) would mean the timeout overflowed
	// time.Duration negative (wait-forever semantics, not an instant
	// expiry). Both a value too big for time.Duration and one too big for
	// int64 pin the clamp.
	for _, huge := range []Int{I64(10_000_000_000_000), {Lo: 0, Hi: 1}} {
		dialErr := make(chan error, 1)
		go func() {
			conn, err := dialRawQuiet(fmt.Sprintf("127.0.0.1:%d", l.port), "GET / HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n")
			if err == nil {
				_ = conn.Close()
			}
			dialErr <- err
		}()
		ar := NetAccept(At("t.zhex", 1, 1), l, huge, nil)
		if err := <-dialErr; err != nil {
			t.Fatalf("dial: %v", err)
		}
		if ar.Err != nil {
			t.Fatalf("huge timeout %s accept failed: %v", huge, ar.Err)
		}
		if ar.Value == nil {
			t.Fatalf("huge timeout %s returned Ok(nil) instantly, want the accepted request", huge)
		}
		NetCloseRequest(ar.Value)
	}
}

func TestNetAcceptHeadLimitsAndMalformedRequests(t *testing.T) {
	l := mustListen(t)
	cases := []struct {
		name  string
		write func(conn net.Conn)
	}{
		{"oversized-request-line", func(conn net.Conn) {
			_, _ = conn.Write([]byte("GET /" + strings.Repeat("a", netMaxRequestLine+16) + " HTTP/1.1\r\nHost: x\r\n\r\n"))
		}},
		{"oversized-head", func(conn net.Conn) {
			conn.Write([]byte("GET / HTTP/1.1\r\nHost: x\r\n"))
			for i := 0; i < netMaxHeadBytes/64+16; i++ {
				if _, err := conn.Write([]byte("X-Pad: " + strings.Repeat("p", 56) + "\r\n")); err != nil {
					return
				}
			}
		}},
		{"closed-before-head", func(conn net.Conn) {}},
		{"garbage-bytes", func(conn net.Conn) {
			_, _ = conn.Write([]byte("\x00\x01\x02 garbage \r\n\r\n"))
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dialErr := make(chan error, 1)
			go func() {
				conn, err := dialRawQuiet(fmt.Sprintf("127.0.0.1:%d", l.port), "")
				if err != nil {
					dialErr <- err
					return
				}
				tc.write(conn)
				_ = conn.Close()
				dialErr <- nil
			}()
			ar := NetAccept(At("t.zhex", 1, 1), l, I64(5000), nil)
			if ar.Err == nil || ar.Err.Code != "net-accept" || ar.Err.Details["reason"] != "other" {
				t.Fatalf("accept = %+v, want net-accept/other", ar.Err)
			}
			if ar.Err.Message != "net.accept: request read failed" {
				t.Fatalf("message = %q", ar.Err.Message)
			}
			if err := <-dialErr; err != nil {
				t.Fatalf("client side: %v", err)
			}
		})
	}
}

func TestNetRespondWholeBytesRoundTrip(t *testing.T) {
	l := mustListen(t)
	type clientView struct {
		status string
		body   []byte
		cookie string
		all    []string
		length string
	}
	view := make(chan clientView, 1)
	clientErr := make(chan error, 1)
	go func() {
		resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/", l.port))
		if err != nil {
			clientErr <- err
			return
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		var cookies []string
		for _, c := range resp.Cookies() {
			cookies = append(cookies, c.Name+"="+c.Value)
		}
		view <- clientView{resp.Status, body, resp.Header.Get("Set-Cookie"), cookies, resp.Header.Get("Content-Length")}
	}()
	r := acceptOne(t, l)
	headers := NewMap[string, *List[string]]()
	h1 := &List[string]{}
	h1.Items = append(h1.Items, "text/plain")
	headers.put("Content-Type", h1)
	h2 := &List[string]{}
	h2.Items = append(h2.Items, "a=1", "b=2")
	headers.put("Set-Cookie", h2)
	rr := NetRespond(At("t.zhex", 3, 1), r, I64(200), "OK", headers, BytesFromBytes([]byte{0x00, 0xFF, 0x41, 0x0A}), nil)
	if rr.Err != nil {
		t.Fatalf("respond failed: %v", rr.Err)
	}
	select {
	case err := <-clientErr:
		t.Fatalf("client: %v", err)
	case v := <-view:
		if v.status != "200 OK" {
			t.Fatalf("status = %s", v.status)
		}
		if want := []byte{0x00, 0xFF, 0x41, 0x0A}; !bytes.Equal(v.body, want) {
			t.Fatalf("body = %x, want %x", v.body, want)
		}
		if v.cookie != "a=1" {
			t.Fatalf("first cookie = %q", v.cookie)
		}
		if len(v.all) != 2 || v.all[0] != "a=1" || v.all[1] != "b=2" {
			t.Fatalf("cookies = %v", v.all)
		}
		if v.length != "4" {
			t.Fatalf("content-length = %q", v.length)
		}
	}
}

func TestNetRespondValidationBeforeAnyBytes(t *testing.T) {
	l := mustListen(t)
	for _, tc := range []struct {
		name   string
		status int64
		text   string
		header string
		reason string
	}{
		{"status-low", 99, "OK", "", "invalid-argument"},
		{"status-high", 600, "OK", "", "invalid-argument"},
		{"empty-text", 200, "", "", "invalid-argument"},
		{"cr-text", 200, "OK\rX", "", "invalid-argument"},
		{"control-text", 200, "OK\x01", "", "invalid-argument"},
		{"bad-name", 200, "OK", "Content-Length: 5", "invalid-header"},
		{"framing-connection", 200, "OK", "Connection: keep-alive", "invalid-header"},
		{"framing-te", 200, "OK", "Transfer-Encoding: chunked", "invalid-header"},
		{"bad-value", 200, "OK", "X-Bad: no\x02pe", "invalid-header"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reply := wholeReply(l)
			r := acceptOne(t, l)
			headers := NewMap[string, *List[string]]()
			if tc.header != "" {
				parts := strings.SplitN(tc.header, ": ", 2)
				h := &List[string]{}
				h.Items = append(h.Items, parts[1])
				headers.put(parts[0], h)
			}
			rr := NetRespond(At("t.zhex", 3, 1), r, I64(tc.status), tc.text, headers, BytesEmpty(), nil)
			if rr.Err == nil || rr.Err.Code != "net-respond" || rr.Err.Details["reason"] != tc.reason {
				t.Fatalf("respond = %+v, want net-respond/%s", rr.Err, tc.reason)
			}
			// A validation failure leaves the request respondable.
			fixed := NewMap[string, *List[string]]()
			if retry := NetRespond(At("t.zhex", 3, 1), r, I64(200), "OK", fixed, BytesFromUTF8(At("t.zhex", 0, 0), "hi"), nil); retry.Err != nil {
				t.Fatalf("retry after validation failure = %+v, want success", retry.Err)
			}
			wantOnlyReply(t, reply, "\r\n\r\nhi")
		})
	}
}

func TestNetRespondStreamFlushedChunkedIncremental(t *testing.T) {
	l := mustListen(t)
	type step struct{}
	steps := make(chan step, 4)
	clientErr := make(chan error, 1)
	tail := make(chan []byte, 1)
	dialDone := make(chan error, 1)
	go func() {
		conn, err := dialRawQuiet(fmt.Sprintf("127.0.0.1:%d", l.port), "GET /stream HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n")
		dialDone <- err
		if err != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		br := bufio.NewReader(conn)
		head := ""
		for {
			line, rerr := br.ReadString('\n')
			if rerr != nil {
				clientErr <- fmt.Errorf("head read: %w", rerr)
				return
			}
			head += line
			if line == "\r\n" {
				break
			}
		}
		if !strings.Contains(head, "Transfer-Encoding: chunked") || !strings.Contains(head, "text/event-stream") {
			clientErr <- fmt.Errorf("head = %q", head)
			return
		}
		steps <- step{} // head received: server may write chunk 1
		// Exactly one chunk-1 frame: "b" + CRLF + data + CRLF.
		frame := make([]byte, len("b\r\n")+len("data: one\n\n")+len("\r\n"))
		if _, err := io.ReadFull(br, frame); err != nil {
			clientErr <- fmt.Errorf("chunk 1 read: %w", err)
			return
		}
		if !bytes.Contains(frame, []byte("data: one\n\n")) {
			clientErr <- fmt.Errorf("chunk 1 frame = %q", frame)
			return
		}
		steps <- step{} // chunk 1 received: server may write chunk 2
		rest, err := io.ReadAll(br)
		if err != nil {
			clientErr <- fmt.Errorf("tail read: %w", err)
			return
		}
		tail <- rest
	}()
	if err := <-dialDone; err != nil {
		t.Fatalf("dial: %v", err)
	}
	r := acceptOne(t, l)
	headers := NewMap[string, *List[string]]()
	h := &List[string]{}
	h.Items = append(h.Items, "text/event-stream")
	headers.put("Content-Type", h)
	wr := NetRespondStream(At("t.zhex", 3, 1), r, I64(200), "OK", headers, nil)
	if wr.Err != nil {
		t.Fatalf("respond-stream failed: %v", wr.Err)
	}
	w := wr.Value
	<-steps // the client has the flushed head before any chunk
	if c := NetWriteChunk(At("t.zhex", 4, 1), w, BytesFromUTF8(At("t.zhex", 0, 0), "data: one\n\n"), nil); c.Err != nil {
		t.Fatalf("chunk 1 failed: %v", c.Err)
	}
	<-steps // the client has chunk 1 in hand before chunk 2 is written
	if c := NetWriteChunk(At("t.zhex", 4, 1), w, BytesFromUTF8(At("t.zhex", 0, 0), "data: two\n\n"), nil); c.Err != nil {
		t.Fatalf("chunk 2 failed: %v", c.Err)
	}
	if f := NetFinishResponse(At("t.zhex", 5, 1), w); f.Err != nil {
		t.Fatalf("finish failed: %v", f.Err)
	}
	select {
	case err := <-clientErr:
		t.Fatalf("client: %v", err)
	case rest := <-tail:
		if !bytes.Contains(rest, []byte("data: two\n\n")) {
			t.Fatalf("tail = %q", rest)
		}
		if !bytes.Contains(rest, []byte("0\r\n\r\n")) {
			t.Fatalf("tail lacks terminal chunk: %q", rest)
		}
	}
}

func TestNetWriteChunkEmptyIsNoOpAndWriterLaws(t *testing.T) {
	l := mustListen(t)
	got := make(chan []byte, 1)
	clientErr := make(chan error, 1)
	go func() {
		conn, err := dialRawQuiet(fmt.Sprintf("127.0.0.1:%d", l.port), "GET / HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n")
		if err != nil {
			clientErr <- err
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		br := bufio.NewReader(conn)
		if _, err := br.ReadString('\n'); err != nil { // status line
			clientErr <- err
			return
		}
		for {
			line, err := br.ReadString('\n')
			if err != nil || line == "\r\n" { // headers
				break
			}
		}
		time.Sleep(150 * time.Millisecond) // the empty no-op must not have framed anything
		if br.Buffered() != 0 {
			clientErr <- fmt.Errorf("empty chunk wrote %d buffered bytes, want none", br.Buffered())
			return
		}
		tail, err := io.ReadAll(br)
		if err != nil {
			clientErr <- err
			return
		}
		got <- tail
	}()
	r := acceptOne(t, l)
	wr := NetRespondStream(At("t.zhex", 3, 1), r, I64(200), "OK", nil, nil)
	if wr.Err != nil {
		t.Fatalf("respond-stream failed: %v", wr.Err)
	}
	w := wr.Value
	if c := NetWriteChunk(At("t.zhex", 4, 1), w, BytesEmpty(), nil); c.Err != nil {
		t.Fatalf("empty chunk = %+v, want Ok", c.Err)
	}
	time.Sleep(100 * time.Millisecond) // let the client observe the empty no-op
	if c := NetWriteChunk(At("t.zhex", 4, 1), w, BytesFromUTF8(At("t.zhex", 0, 0), "hello"), nil); c.Err != nil {
		t.Fatalf("chunk failed: %v", c.Err)
	}
	if f := NetFinishResponse(At("t.zhex", 5, 1), w); f.Err != nil {
		t.Fatalf("finish failed: %v", f.Err)
	}
	if f := NetFinishResponse(At("t.zhex", 5, 1), w); f.Err != nil {
		t.Fatalf("second finish = %+v, want Ok (idempotent)", f.Err)
	}
	if c := NetWriteChunk(At("t.zhex", 4, 1), w, BytesFromUTF8(At("t.zhex", 0, 0), "x"), nil); c.Err == nil || c.Err.Details["reason"] != "closed" {
		t.Fatalf("write after finish = %+v, want closed", c.Err)
	}
	select {
	case err := <-clientErr:
		t.Fatalf("client: %v", err)
	case tail := <-got:
		if !bytes.Contains(tail, []byte("hello")) || !bytes.Contains(tail, []byte("0\r\n\r\n")) {
			t.Fatalf("tail = %q", tail)
		}
	}
}

func TestNetWriteChunkPeerDisconnect(t *testing.T) {
	l := mustListen(t)
	clientErr := make(chan error, 1)
	go func() {
		conn, err := dialRawQuiet(fmt.Sprintf("127.0.0.1:%d", l.port), "GET / HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n")
		if err == nil {
			_ = conn.Close() // never reads
		}
		clientErr <- err
	}()
	r := acceptOne(t, l)
	if err := <-clientErr; err != nil {
		t.Fatalf("dial: %v", err)
	}
	wr := NetRespondStream(At("t.zhex", 3, 1), r, I64(200), "OK", nil, nil)
	if wr.Err != nil {
		t.Fatalf("respond-stream failed: %v", wr.Err)
	}
	w := wr.Value
	var last *Error
	for i := 0; i < 256; i++ {
		c := NetWriteChunk(At("t.zhex", 4, 1), w, BytesFromUTF8(At("t.zhex", 0, 0), strings.Repeat("x", 4096)), nil)
		if c.Err != nil {
			last = c.Err
			break
		}
	}
	if last == nil || last.Details["reason"] != "write-failed" {
		t.Fatalf("peer disconnect = %+v, want write-failed", last)
	}
	if c := NetWriteChunk(At("t.zhex", 4, 1), w, BytesFromUTF8(At("t.zhex", 0, 0), "x"), nil); c.Err == nil || c.Err.Details["reason"] != "closed" {
		t.Fatalf("later write = %+v, want closed", c.Err)
	}
}

func TestNetRespondTwiceRejectedBothDirections(t *testing.T) {
	l := mustListen(t)
	for _, tc := range []struct {
		name   string
		first  string // "respond" | "stream"
		second string
	}{
		{"respond-respond", "respond", "respond"},
		{"respond-stream", "respond", "stream"},
		{"stream-respond", "stream", "respond"},
		{"stream-stream", "stream", "stream"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clientErr := make(chan error, 1)
			dialDone := make(chan error, 1)
			go func() {
				conn, err := dialRawQuiet(fmt.Sprintf("127.0.0.1:%d", l.port), "GET / HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n")
				dialDone <- err
				if err == nil {
					_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
					buf := make([]byte, 256)
					_, _ = conn.Read(buf) // hold the conn open; absorb whatever arrives
					_ = conn.Close()
				}
				clientErr <- err
			}()
			r := acceptOne(t, l)
			if err := <-dialDone; err != nil {
				t.Fatalf("dial: %v", err)
			}
			var respond1 Result[Unit]
			var stream1 Result[*NetResponseWriter]
			if tc.first == "respond" {
				respond1 = NetRespond(At("t.zhex", 3, 1), r, I64(200), "OK", nil, BytesEmpty(), nil)
				if respond1.Err != nil {
					t.Fatalf("first respond failed: %v", respond1.Err)
				}
			} else {
				stream1 = NetRespondStream(At("t.zhex", 3, 1), r, I64(200), "OK", nil, nil)
				if stream1.Err != nil {
					t.Fatalf("first stream failed: %v", stream1.Err)
				}
			}
			respond2 := NetRespond(At("t.zhex", 4, 1), r, I64(200), "OK", nil, BytesEmpty(), nil)
			stream2 := NetRespondStream(At("t.zhex", 4, 1), r, I64(200), "OK", nil, nil)
			for _, rr := range []Result[Unit]{respond2, Result[Unit]{Err: stream2.Err}} {
				if rr.Err == nil || rr.Err.Code != "net-respond" || rr.Err.Details["reason"] != "already-responded" {
					t.Fatalf("second response = %+v, want already-responded", rr.Err)
				}
			}
		})
	}
}

func TestNetRespondStreamValidationLeavesRespondable(t *testing.T) {
	l := mustListen(t)
	reply := wholeReply(l)
	r := acceptOne(t, l)
	bad := NetRespondStream(At("t.zhex", 3, 1), r, I64(99), "OK", nil, nil)
	if bad.Err == nil || bad.Err.Details["reason"] != "invalid-argument" {
		t.Fatalf("bad stream = %+v", bad.Err)
	}
	if _, unresponded := r.respondable(); !unresponded {
		t.Fatal("validation failure must leave the request respondable")
	}
	if good := NetRespond(At("t.zhex", 4, 1), r, I64(200), "OK", nil, BytesEmpty(), nil); good.Err != nil {
		t.Fatalf("corrected respond = %+v, want success", good.Err)
	}
	wantOnlyReply(t, reply, "\r\n\r\n")
}

// TestNetAcceptBodyInSameWriteAsHead pins the buffered-over-read law: a
// client that sends head and body in one TCP write must still deliver the
// whole body — the head reader's bufio may have pulled body bytes into its
// buffer past the blank line, and those bytes belong to the request's
// stream, not to an abandoned reader.
func TestNetAcceptBodyInSameWriteAsHead(t *testing.T) {
	l := mustListen(t)
	clientErr := make(chan error, 1)
	go func() {
		conn, err := dialRawQuiet(fmt.Sprintf("127.0.0.1:%d", l.port), "POST / HTTP/1.1\r\nHost: 127.0.0.1\r\nContent-Length: 5\r\n\r\nhello")
		if err == nil {
			time.Sleep(250 * time.Millisecond) // the server must have read by now
			_ = conn.Close()                   // unblocks a server stuck on a lost body
		}
		clientErr <- err
	}()
	r := acceptOne(t, l)
	got, err := io.ReadAll(r.stream.body)
	if err := <-clientErr; err != nil {
		t.Fatalf("dial: %v", err)
	}
	if err != nil {
		t.Fatalf("body read failed: %v", err)
	}
	if string(got) != "hello" {
		t.Fatalf("body = %q, want hello", got)
	}
}

func TestNetRequestStreamSharesHandleAndCloses(t *testing.T) {
	l := mustListen(t)
	clientErr := make(chan error, 1)
	go func() {
		conn, err := dialRawQuiet(fmt.Sprintf("127.0.0.1:%d", l.port), "POST / HTTP/1.1\r\nHost: 127.0.0.1\r\nContent-Length: 5\r\n\r\nhello")
		if err == nil {
			time.Sleep(150 * time.Millisecond)
			_ = conn.Close()
		}
		clientErr <- err
	}()
	r := acceptOne(t, l)
	if err := <-clientErr; err != nil {
		t.Fatalf("dial: %v", err)
	}
	s1 := NetRequestStream(r)
	s2 := NetRequestStream(r)
	if s1 != s2 {
		t.Fatal("net.request-stream must return the same handle")
	}
	NetCloseRequest(r)
	if !NetStreamClosed(s1) {
		t.Fatal("close-request must close the stream")
	}
	if s := NetRequestStream(r); s != s1 || !NetStreamClosed(s) {
		t.Fatal("stream handle after close must stay the closed handle")
	}
	// Idempotent close.
	NetCloseRequest(r)
	NetCloseRequest(r)
}

func TestNetServerCancellation(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	l := mustListen(t)

	// Pending before accept consumes with zero connections touched.
	cancel := NewCancel()
	cancel.Signal()
	ar := NetAccept(pos, l, I64(0), cancel)
	if ar.Err == nil || ar.Err.Code != "cancelled" || ar.Err.Operation != "net.accept" {
		t.Fatalf("pending-cancel accept = %+v", ar.Err)
	}
	if cancel.Pending() {
		t.Fatal("cancellation must be consumed")
	}

	// Blocked accept cancelled mid-wait; a later accept works.
	cancel2 := NewCancel()
	blocked := make(chan *Error, 1)
	go func() {
		blocked <- NetAccept(pos, l, I64(0), cancel2).Err
	}()
	time.Sleep(100 * time.Millisecond)
	cancel2.Signal()
	select {
	case e := <-blocked:
		if e == nil || e.Code != "cancelled" || e.Operation != "net.accept" {
			t.Fatalf("blocked accept cancel = %+v", e)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled accept did not return")
	}
	if cancel2.Pending() {
		t.Fatal("cancellation must reset after consume")
	}

	// A blocked head read (client connects, sends nothing) cancels and
	// closes the conn; bounded return.
	cancel3 := NewCancel()
	dialErr := make(chan error, 1)
	go func() {
		conn, err := dialRawQuiet(fmt.Sprintf("127.0.0.1:%d", l.port), "")
		dialErr <- err
		if err == nil {
			time.Sleep(2 * time.Second) // sends nothing; conn held open
			_ = conn.Close()
		}
	}()
	if err := <-dialErr; err != nil {
		t.Fatalf("dial: %v", err)
	}
	hr := make(chan *Error, 1)
	go func() {
		hr <- NetAccept(pos, l, I64(0), cancel3).Err
	}()
	time.Sleep(100 * time.Millisecond)
	cancel3.Signal()
	select {
	case e := <-hr:
		if e == nil || e.Code != "cancelled" {
			t.Fatalf("head-read cancel = %+v", e)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled head read did not return")
	}
}

// TestNetWriteCancellationPendingBeforeWrite pins the write-path
// cancellation law with the established pending-before-call idiom: a signal
// armed before the call is consumed and the word returns the cataloged
// cancelled error without a byte reaching the client. respond and
// respond-stream leave the request respondable; write-chunk closes its
// writer. (A loopback write cannot be made to block deterministically, so
// the pre-write consumption path is the testable half of the contract,
// matching how the client seam pins fetch cancellation.)
func TestNetWriteCancellationPendingBeforeWrite(t *testing.T) {
	pos := At("t.zhex", 1, 1)

	t.Run("respond", func(t *testing.T) {
		l := mustListen(t)
		reply := wholeReply(l)
		r := acceptOne(t, l)
		cancel := NewCancel()
		cancel.Signal()
		rr := NetRespond(pos, r, I64(200), "OK", nil, BytesEmpty(), cancel)
		if rr.Err == nil || rr.Err.Code != "cancelled" || rr.Err.Operation != "net.respond" {
			t.Fatalf("pending-cancel respond = %+v, want cancelled net.respond", rr.Err)
		}
		if cancel.Pending() {
			t.Fatal("cancellation must be consumed")
		}
		// Nothing was written, so the request is still respondable.
		if good := NetRespond(pos, r, I64(200), "OK", nil, BytesEmpty(), nil); good.Err != nil {
			t.Fatalf("respond after the cancelled attempt = %+v, want success", good.Err)
		}
		wantOnlyReply(t, reply, "\r\n\r\n")
	})

	t.Run("respond-stream", func(t *testing.T) {
		l := mustListen(t)
		reply := wholeReply(l)
		r := acceptOne(t, l)
		cancel := NewCancel()
		cancel.Signal()
		wr := NetRespondStream(pos, r, I64(200), "OK", nil, cancel)
		if wr.Err == nil || wr.Err.Code != "cancelled" || wr.Err.Operation != "net.respond-stream" {
			t.Fatalf("pending-cancel respond-stream = %+v, want cancelled net.respond-stream", wr.Err)
		}
		if cancel.Pending() {
			t.Fatal("cancellation must be consumed")
		}
		// The cancelled attempt wrote nothing and left the request respondable.
		good := NetRespondStream(pos, r, I64(200), "OK", nil, nil)
		if good.Err != nil {
			t.Fatalf("respond-stream after the cancelled attempt = %+v, want success", good.Err)
		}
		if done := NetFinishResponse(pos, good.Value); done.Err != nil {
			t.Fatalf("finish = %+v", done.Err)
		}
		wantOnlyReply(t, reply, "\r\n\r\n0\r\n\r\n")
	})

	t.Run("write-chunk", func(t *testing.T) {
		l := mustListen(t)
		reply := wholeReply(l)
		r := acceptOne(t, l)
		wr := NetRespondStream(pos, r, I64(200), "OK", nil, nil)
		if wr.Err != nil {
			t.Fatalf("respond-stream failed: %v", wr.Err)
		}
		cancel := NewCancel()
		cancel.Signal()
		c := NetWriteChunk(pos, wr.Value, BytesFromUTF8(pos, "x"), cancel)
		if c.Err == nil || c.Err.Code != "cancelled" || c.Err.Operation != "net.write-chunk" {
			t.Fatalf("pending-cancel write-chunk = %+v, want cancelled net.write-chunk", c.Err)
		}
		if cancel.Pending() {
			t.Fatal("cancellation must be consumed")
		}
		// The cancelled write closes the writer.
		if later := NetWriteChunk(pos, wr.Value, BytesFromUTF8(pos, "x"), nil); later.Err == nil || later.Err.Details["reason"] != "closed" {
			t.Fatalf("chunk after the cancelled write = %+v, want closed", later.Err)
		}
		// The client got the head and no chunk.
		wantOnlyReply(t, reply, "\r\n\r\n")
	})
}

func TestNetServerCloseListenerUnblocksAccept(t *testing.T) {
	l := mustListen(t)
	done := make(chan *Error, 1)
	go func() {
		done <- NetAccept(At("t.zhex", 1, 1), l, I64(0), nil).Err
	}()
	time.Sleep(100 * time.Millisecond)
	NetCloseListener(l)
	select {
	case e := <-done:
		if e == nil || e.Code != "net-accept" || e.Details["reason"] != "closed" {
			t.Fatalf("accept after listener close = %+v", e)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("accept was not unblocked by close-listener")
	}
}

func TestNetServerMessageSafety(t *testing.T) {
	l := mustListen(t)
	silence := make(chan int, 1)
	go func() {
		conn, err := dialRawQuiet(fmt.Sprintf("127.0.0.1:%d", l.port), "GET /?secret=token HTTP/1.1\r\nHost: 127.0.0.1\r\nAuthorization: Bearer s3cret\r\n\r\n")
		if err != nil {
			silence <- 2
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		buf := make([]byte, 32)
		n, _ := conn.Read(buf)
		_ = conn.Close()
		silence <- n
	}()
	r := acceptOne(t, l)
	headers := NewMap[string, *List[string]]()
	h := &List[string]{}
	h.Items = append(h.Items, "no\x02pe")
	headers.put("X-Value", h)
	rr := NetRespond(At("t.zhex", 3, 1), r, I64(200), "OK", headers, BytesEmpty(), nil)
	if rr.Err == nil {
		t.Fatal("bad header value must fail")
	}
	for _, secret := range []string{"secret", "token", "Authorization", "Bearer", "s3cret", "no\x02pe"} {
		if strings.Contains(rr.Err.Message, secret) {
			t.Fatalf("message %q leaks %q", rr.Err.Message, secret)
		}
	}
	if seen := <-silence; seen > 0 {
		t.Fatalf("client observed %d bytes, want zero", seen)
	}
}

func TestNetListenIPv6Bracketed(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	for _, valid := range []string{"[::1]", "[::]", "[2001:db8::1]"} {
		if !validListenHost(valid) {
			t.Fatalf("validListenHost(%q) = false, want true", valid)
		}
	}
	for _, invalid := range []string{"[]", "[127.0.0.1]", "[not-an-ip]", "[::1", "::1]", "[::1]/64"} {
		if validListenHost(invalid) {
			t.Fatalf("validListenHost(%q) = true, want false", invalid)
		}
		lr := NetListen(pos, invalid, I64(0))
		if lr.Err == nil || lr.Err.Details["reason"] != "invalid-argument" {
			t.Fatalf("NetListen(%q) = %+v, want invalid-argument", invalid, lr.Err)
		}
	}
	lr := NetListen(pos, "[::1]", I64(0))
	if lr.Err != nil {
		if lr.Err.Details["reason"] == "invalid-argument" {
			t.Fatalf("NetListen([::1], 0) rejected as invalid-argument: %+v", lr.Err)
		}
		t.Skipf("IPv6 loopback unavailable in this environment: %v", lr.Err)
	}
	defer NetCloseListener(lr.Value)
	if NetPort(lr.Value).AsInt64() <= 0 {
		t.Fatalf("bound IPv6 port = %s, want > 0", NetPort(lr.Value))
	}
}

func TestNetRespondHeaderLimitCountsPerValue(t *testing.T) {
	l := mustListen(t)
	dialListener(t, l, "GET / HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n")
	r := acceptOne(t, l)
	defer NetCloseRequest(r)

	// One 500-byte key repeated 2500 times with empty values exceeds 1 MiB
	// on the wire ("<key>: \r\n" per line) even though the value bytes are 0.
	key := "X-" + strings.Repeat("a", 500)
	vals := &List[string]{Items: make([]string, 2500)}
	headers := NewMap[string, *List[string]]()
	headers.put(key, vals)

	rr := NetRespond(At("t.zhex", 1, 1), r, I64(200), "OK", headers, BytesEmpty(), nil)
	if rr.Err == nil || rr.Err.Code != "net-respond" || rr.Err.Details["reason"] != "invalid-header" {
		t.Fatalf("oversized repeated header = %+v, want net-respond/invalid-header", rr.Err)
	}
}

func TestNetWriteHeadNilHeaderListSkipped(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()
	got := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(c2)
		got <- string(data)
	}()
	headers := NewMap[string, *List[string]]()
	headers.put("X-Nil", nil)
	headers.put("X-Ok", &List[string]{Items: []string{"1"}})
	cancelled, err := netWriteHead(c1, I64(200), "OK", headers, []byte("Content-Length: 0\r\nConnection: close\r\n"), nil)
	_ = c1.Close()
	if cancelled || err != nil {
		t.Fatalf("netWriteHead = cancelled:%v err:%v", cancelled, err)
	}
	wire := <-got
	if !strings.Contains(wire, "X-Ok: 1\r\n") || strings.Contains(wire, "X-Nil") {
		t.Fatalf("unexpected head wire: %q", wire)
	}
}

type failingWriteConn struct {
	net.Conn
	onWrite func()
}

func (c *failingWriteConn) Write(p []byte) (int, error) {
	if c.onWrite != nil {
		c.onWrite()
	}
	return 0, io.ErrClosedPipe
}

func (c *failingWriteConn) SetWriteDeadline(time.Time) error { return nil }

func TestNetWriteErrorDoesNotMisreportLateCancel(t *testing.T) {
	cancel := NewCancel()
	conn := &failingWriteConn{}
	cancelled, err := netWrite(conn, []byte("hello"), cancel)
	if cancelled || !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("netWrite = cancelled:%v err:%v, want false / ErrClosedPipe", cancelled, err)
	}
	// A write error without watcher interruption must leave a pending signal unconsumed.
	c1, c2 := net.Pipe()
	_ = c2.Close()
	defer c1.Close()
	cancel2 := NewCancel()
	// Close stops watcher before any signal; ensure write error reports !cancelled.
	cancelled, err = netWrite(c1, []byte("hello"), cancel2)
	if cancelled || err == nil {
		t.Fatalf("closed-pipe netWrite = cancelled:%v err:%v, want false / error", cancelled, err)
	}
}
