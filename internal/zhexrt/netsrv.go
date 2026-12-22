package zhexrt

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// The net server host seam (#341): net.listen / net.port / net.accept over
// the NetListener, NetRequest, NetResponseWriter, and NetStream resources.
// One request per exchange (Connection: close), whole-Bytes responses via
// NetRespond, flushed chunked streaming via NetRespondStream /
// NetWriteChunk / NetFinishResponse, and idempotent closes. All messages
// are built from safe fields only — the host/port/status/timeout numbers
// and fixed reason text — never header names or values, body bytes, the
// request URI, or raw error strings.

// Request-head limits (pinned v1 constants).
const (
	netMaxRequestLine = 16 << 10              // request line ≤ 16 KiB
	netMaxHeadBytes   = 1 << 20               // total head ≤ 1 MiB
	netAcceptSlice    = 50 * time.Millisecond // accept deadline polling slice
)

// netSrvErr builds a server-seam diagnostic carrying the reason detail.
func netSrvErr(pos Pos, code, operation, reason, format string, args ...any) *Error {
	return &Error{Pos: pos, Code: code, Operation: operation, Message: fmt.Sprintf(format, args...), Details: map[string]string{"reason": reason}}
}

// NetListener is Zhex NetListener: one bound TCP socket. The bound port is
// cached at listen time so NetPort stays total after close.
type NetListener struct {
	ln     *net.TCPListener
	host   string
	port   int
	mu     sync.Mutex
	closed bool
}

// NetRequest is Zhex NetRequest: one accepted connection with its parsed
// request head. Metadata is cached at accept time and survives close.
type NetRequest struct {
	conn       net.Conn
	method     string
	requestURI string
	headers    map[string][]string // lowercased keys, wire-order values
	host       string              // the incoming Host header value, "" when absent
	listenHost string
	listenPort int
	stream     *NetStream
	mu         sync.Mutex
	responded  bool
	closed     bool
}

// NetResponseWriter is Zhex NetResponseWriter: one open streaming response.
// It exists only between NetRespondStream and NetFinishResponse/close.
type NetResponseWriter struct {
	req      *NetRequest
	mu       sync.Mutex
	finished bool
}

// validHTTPHeaderName reports whether name is a non-empty RFC 7230 token.
func validHTTPHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		if !isTokenByte(name[i]) {
			return false
		}
	}
	return true
}

// isTokenByte reports whether c is an RFC 7230 tchar.
func isTokenByte(c byte) bool {
	switch c {
	case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
		return true
	}
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// validHTTPHeaderValue reports whether value is free of NUL/CR/LF/control
// bytes below 0x20 except HTAB, and of DEL; UTF-8 obs-text is allowed.
func validHTTPHeaderValue(value string) bool {
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c == '\t' || c >= 0x80 {
			continue
		}
		if c < 0x20 || c == 0x7f {
			return false
		}
	}
	return true
}

// validHTTPStatusText reports whether text is a usable RFC 7230
// reason-phrase: non-empty, ≤ 1024 bytes, only HTAB/SP/VCHAR and obs-text.
func validHTTPStatusText(text string) bool {
	if text == "" || len(text) > 1024 || !utf8.ValidString(text) {
		return false
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c == '\t' || c == ' ' || c >= 0x80 || c >= 0x21 && c != 0x7f {
			continue
		}
		return false
	}
	return true
}

// validListenHost validates the bind host per the pinned rule: an IPv4
// dotted literal, a bracketed IPv6 literal, or an RFC 3986 reg-name.
// Empty, schemes, paths, whitespace, control bytes, and colons outside
// brackets fail.
func validListenHost(host string) bool {
	if host == "" {
		return false
	}
	if strings.HasPrefix(host, "[") {
		if !strings.HasSuffix(host, "]") {
			return false
		}
		inner := host[1 : len(host)-1]
		if inner == "" || strings.ContainsAny(inner, "[]/") {
			return false
		}
		return validRegName(inner)
	}
	if strings.ContainsAny(host, ":/ \t\r\n") {
		return false
	}
	return validRegName(host)
}

// validRegName accepts letters, digits, hyphen, dot, and non-ASCII
// (RFC 3986 reg-name, no IDNA); control bytes fail.
func validRegName(host string) bool {
	for i := 0; i < len(host); i++ {
		c := host[i]
		if c <= ' ' || c == 0x7f {
			return false
		}
		if c < 0x80 && !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

// NetListen is net.listen: validate host and port, bind the TCP socket,
// and cache the bound port (port 0 binds an ephemeral port).
func NetListen(pos Pos, host string, port Int) Result[*NetListener] {
	if !validListenHost(host) {
		return Result[*NetListener]{Err: netSrvErr(pos, "net-listen", "net.listen", "invalid-argument", "net.listen: invalid host")}
	}
	if !port.Fits64() || !validListenPort(port.AsInt64()) {
		return Result[*NetListener]{Err: netSrvErr(pos, "net-listen", "net.listen", "invalid-argument", "net.listen: port %s is outside 0..65535", port.String())}
	}
	addr := net.JoinHostPort(unbracketHost(host), strconv.FormatInt(port.AsInt64(), 10))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		switch {
		case isAddrInUseErr(err):
			return Result[*NetListener]{Err: netSrvErr(pos, "net-listen", "net.listen", "address-in-use", "net.listen %s:%s: address already in use", host, port.String())}
		case isPermissionErr(err):
			return Result[*NetListener]{Err: netSrvErr(pos, "net-listen", "net.listen", "permission-denied", "net.listen %s:%s: permission denied", host, port.String())}
		default:
			return Result[*NetListener]{Err: netSrvErr(pos, "net-listen", "net.listen", "other", "net.listen %s:%s: listen failed", host, port.String())}
		}
	}
	tcp, ok := ln.(*net.TCPListener)
	if !ok {
		_ = ln.Close()
		return Result[*NetListener]{Err: netSrvErr(pos, "net-listen", "net.listen", "other", "net.listen %s:%s: listen failed", host, port.String())}
	}
	bound := tcp.Addr().(*net.TCPAddr).Port
	return Ok(&NetListener{ln: tcp, host: host, port: bound})
}

// validListenPort reports whether port fits 0..65535.
func validListenPort(port int64) bool {
	return port >= 0 && port <= 65535
}

// unbracketHost strips the brackets from a bracketed IPv6 literal for
// net.JoinHostPort (which re-adds them).
func unbracketHost(host string) string {
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		return host[1 : len(host)-1]
	}
	return host
}

// NetPort is net.port: the bound port cached at listen time. Total — it
// works after close.
func NetPort(l *NetListener) Int {
	return I64(int64(l.port))
}

// NetCloseListener is net.close-listener: idempotent; unblocks a blocked
// accept with the closed reason.
func NetCloseListener(l *NetListener) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	l.closed = true
	_ = l.ln.Close()
}

func (l *NetListener) isClosed() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.closed
}

// netAcceptTimeoutError reports whether err is the listener deadline
// expiry (a poll slice, not a failure).
func netAcceptTimeoutError(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// NetAccept is net.accept: wait for one connection (timeoutMS = 0 waits
// forever, > 0 returns Ok(nil) — the interpreter's Option.None — on
// timeout), read and parse its request head, and return the request. The
// head is fully read before returning; the body streams via the request's
// NetStream. Cancel (nil in library-embedded builds) interrupts a blocked
// wait or head read with the cataloged cancelled error.
func NetAccept(pos Pos, l *NetListener, timeoutMS Int, cancel *Cancel) Result[*NetRequest] {
	if timeoutMS.Negative() {
		return Result[*NetRequest]{Err: netSrvErr(pos, "net-accept", "net.accept", "invalid-argument", "net.accept: timeout must be non-negative, found %s", timeoutMS.String())}
	}
	var timeout int64
	if timeoutMS.IsZero() {
		timeout = 0
	} else if timeoutMS.Fits64() {
		timeout = timeoutMS.AsInt64()
	} else {
		timeout = -1 // an enormous positive timeout still waits; clamp to the forever path is wrong — treat as bounded but effectively unbounded
		timeout = 0
	}
	if timeout < 0 {
		return Result[*NetRequest]{Err: netSrvErr(pos, "net-accept", "net.accept", "invalid-argument", "net.accept: timeout must be non-negative, found %s", timeoutMS.String())}
	}
	if l.isClosed() {
		return Result[*NetRequest]{Err: netSrvErr(pos, "net-accept", "net.accept", "closed", "net.accept: listener is closed")}
	}
	if cancel != nil && cancel.Pending() {
		cancel.Consume()
		return CancelledResult[*NetRequest](pos, "net.accept")
	}
	var deadline time.Time
	if timeout > 0 {
		deadline = time.Now().Add(time.Duration(timeout) * time.Millisecond)
	}
	for {
		slice := netAcceptSlice
		if timeout > 0 {
			remaining := time.Until(deadline)
			if remaining <= 0 {
				return Ok[*NetRequest](nil) // Ok(Option.None): the timeout elapsed
			}
			if remaining < slice {
				slice = remaining
			}
		}
		_ = l.ln.SetDeadline(time.Now().Add(slice))
		conn, err := l.ln.Accept()
		if err == nil {
			head, note := netReadHead(conn, cancel)
			if note != "" {
				_ = conn.Close()
				if note == "cancelled" {
					return CancelledResult[*NetRequest](pos, "net.accept")
				}
				return Result[*NetRequest]{Err: netSrvErr(pos, "net-accept", "net.accept", "other", "net.accept: request read failed")}
			}
			return Ok(netNewRequest(conn, head, l))
		}
		if netAcceptTimeoutError(err) {
			if cancel != nil && cancel.Pending() {
				cancel.Consume()
				return CancelledResult[*NetRequest](pos, "net.accept")
			}
			continue
		}
		// Listener closed while blocked (or another accept failure).
		if l.isClosed() || errors.Is(err, net.ErrClosed) {
			return Result[*NetRequest]{Err: netSrvErr(pos, "net-accept", "net.accept", "closed", "net.accept: listener is closed")}
		}
		return Result[*NetRequest]{Err: netSrvErr(pos, "net-accept", "net.accept", "other", "net.accept: request read failed")}
	}
}

// NetAcceptActive is NetAccept over the cancellation state installed by
// Run; library embedders call NetAccept directly.
func NetAcceptActive(pos Pos, l *NetListener, timeoutMS Int) Result[*NetRequest] {
	return NetAccept(pos, l, timeoutMS, activeCancel)
}

// NetAcceptActiveOption is the native target's accept: the same wait with
// the timeout's Ok(nil) mapped to Option.None, matching Zhex's
// Result<Option<NetRequest>, Error> shape.
func NetAcceptActiveOption(pos Pos, l *NetListener, timeoutMS Int) Result[Option[*NetRequest]] {
	res := NetAcceptActive(pos, l, timeoutMS)
	return MapResult(res, func(r *NetRequest) Option[*NetRequest] {
		if r == nil {
			return None[*NetRequest]()
		}
		return Some(r)
	})
}

// netHead is one accepted connection's parsed request head.
type netHead struct {
	req *http.Request
}

// netReadHead reads the bounded head (request line ≤ 16 KiB, total ≤
// 1 MiB) and parses it with http.ReadRequest. The returned note is "" on
// success, "cancelled" when the installed cancellation fired, or the
// failure marker otherwise. With a cancel installed the read runs on a
// short-lived goroutine unblocked by closing the conn.
func netReadHead(conn net.Conn, cancel *Cancel) (netHead, string) {
	type outcome struct {
		head netHead
		note string
	}
	done := make(chan outcome, 1)
	run := func() {
		head, note := netReadHeadSync(conn)
		done <- outcome{head, note}
	}
	if cancel == nil {
		run()
		o := <-done
		return o.head, o.note
	}
	go run()
	select {
	case <-cancel.Wait():
		_ = conn.Close() // unblocks the reader
		<-done           // join: no leaked goroutine
		cancel.Consume()
		return netHead{}, "cancelled"
	case o := <-done:
		return o.head, o.note
	}
}

// netReadHeadSync performs the bounded head read inline, then hands the
// head bytes plus the SAME buffered reader to http.ReadRequest so the
// body streams unbounded from the connection — bytes bufio over-read past
// the blank line stay buffered for the body instead of being abandoned.
func netReadHeadSync(conn net.Conn) (netHead, string) {
	var head bytes.Buffer
	br := bufio.NewReader(conn)
	first := true
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return netHead{}, "failed"
		}
		if head.Len()+len(line) > netMaxHeadBytes {
			return netHead{}, "failed"
		}
		head.WriteString(line)
		if first {
			if head.Len() > netMaxRequestLine {
				return netHead{}, "failed" // request line ≤ 16 KiB
			}
			first = false
		}
		if line == "\r\n" || line == "\n" {
			break
		}
	}
	req, err := http.ReadRequest(bufio.NewReader(io.MultiReader(bytes.NewReader(head.Bytes()), br)))
	if err != nil {
		return netHead{}, "failed"
	}
	return netHead{req: req}, ""
}

// netNewRequest wraps an accepted connection and its parsed head into the
// NetRequest resource: cached metadata, the body NetStream, no response
// yet.
func netNewRequest(conn net.Conn, head netHead, l *NetListener) *NetRequest {
	req := head.req
	headers := make(map[string][]string, len(req.Header))
	for name, values := range req.Header {
		lower := strings.ToLower(name)
		headers[lower] = append(headers[lower], values...)
	}
	// http.ReadRequest promotes the Host header to req.Host and removes it
	// from the header map; re-add it so the caller sees every header sent.
	if req.Host != "" {
		headers["host"] = []string{req.Host}
	}
	return &NetRequest{
		conn:       conn,
		method:     req.Method,
		requestURI: req.RequestURI,
		headers:    headers,
		host:       req.Host,
		listenHost: l.host,
		listenPort: l.port,
		stream:     &NetStream{body: netServerBody{ReadCloser: req.Body, conn: conn}},
	}
}

// netServerBody is the request-body ReadCloser for the stream handle:
// closing it releases the body and the connection (the pinned v1
// Connection: close policy discards any unread bytes).
type netServerBody struct {
	io.ReadCloser
	conn net.Conn
}

func (b netServerBody) Close() error {
	bodyErr := b.ReadCloser.Close()
	connErr := b.conn.Close()
	if bodyErr != nil {
		return bodyErr
	}
	return connErr
}

// NetMethod is net.method: the method exactly as received.
func NetMethod(r *NetRequest) string { return r.method }

// NetRequestURL is net.request-url: http://<host><request-uri> where
// <host> is the incoming Host header when present and non-empty, else the
// listener's bound host:port. Cached at accept time; safe after close.
func NetRequestURL(r *NetRequest) string {
	host := r.host
	if host == "" {
		host = net.JoinHostPort(unbracketHost(r.listenHost), strconv.Itoa(r.listenPort))
	}
	return "http://" + host + r.requestURI
}

// NetRequestHeaders is net.request-headers: a fresh map with lowercased
// keys in sorted order and wire-order values. Each call returns fresh
// containers; mutation never affects the request.
func NetRequestHeaders(r *NetRequest) *Map[string, *List[string]] {
	keys := make([]string, 0, len(r.headers))
	for k := range r.headers {
		keys = append(keys, k)
	}
	sortStrings(keys)
	out := NewMap[string, *List[string]]()
	for _, k := range keys {
		list := &List[string]{}
		for _, v := range r.headers[k] {
			list.Items = append(list.Items, v)
		}
		out.put(k, list)
	}
	return out
}

// sortStrings is an in-place ascending string sort (insertion; header
// counts are small and this keeps the seam stdlib-light here).
func sortStrings(items []string) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j] < items[j-1]; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

// NetRequestStream is net.request-stream: the request's one body stream
// handle (same handle on repeated calls). After close or response
// completion it returns the closed handle.
func NetRequestStream(r *NetRequest) *NetStream { return r.stream }

// NetWriterState renders the writer's open/closed state for trace output;
// no I/O, no socket touch.
func NetWriterState(w *NetResponseWriter) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.finished {
		return "closed"
	}
	return "open"
}

// NetCloseRequest is net.close-request: idempotent; closes the
// connection without responding, discarding any unread body.
func NetCloseRequest(r *NetRequest) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	r.closed = true
	r.stream.Close()
	_ = r.conn.Close()
}

// respondable reports whether the request still accepts a response.
func (r *NetRequest) respondable() (open, unresponded bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return !r.closed, !r.responded
}

// netFinishRequest marks the request responded and closes the connection
// (the pinned v1 Connection: close policy).
func (r *NetRequest) netFinishRequest() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.responded = true
	if !r.closed {
		r.closed = true
		r.stream.Close()
		_ = r.conn.Close()
	}
}

// netRespondCancelledError is the cancelled diagnostic for the response
// path; it consumes the pending flag.
func netRespondCancelledError(pos Pos, operation string) *Error {
	if activeCancel != nil {
		activeCancel.Consume()
	}
	return CancelledError(pos, operation)
}

// netValidateResponseHead runs the shared validation order for both
// response words: open request, not already responded, status 100..599,
// valid status text, valid headers (Content-Length, Transfer-Encoding,
// and Connection rejected; total header bytes ≤ 1 MiB). The returned
// Error is nil when everything passes.
func netValidateResponseHead(pos Pos, operation string, r *NetRequest, status Int, statusText string, headers *Map[string, *List[string]]) *Error {
	open, unresponded := r.respondable()
	// A responded request is always closed here (Connection: close), so the
	// already-responded reason must win over closed for respond-twice.
	if !unresponded {
		return netSrvErr(pos, "net-respond", operation, "already-responded", "%s: request already responded", operation)
	}
	if !open {
		return netSrvErr(pos, "net-respond", operation, "closed", "%s: request is closed", operation)
	}
	if !status.Fits64() || status.AsInt64() < 100 || status.AsInt64() > 599 {
		return netSrvErr(pos, "net-respond", operation, "invalid-argument", "%s: status %s is outside 100..599", operation, status.String())
	}
	if !validHTTPStatusText(statusText) {
		return netSrvErr(pos, "net-respond", operation, "invalid-argument", "%s: invalid status text", operation)
	}
	if headers != nil {
		total := 0
		for _, entry := range headers.Entries {
			if !validHTTPHeaderName(entry.Key) {
				return netSrvErr(pos, "net-respond", operation, "invalid-header", "%s: invalid header name", operation)
			}
			normalized := strings.ToLower(entry.Key)
			if normalized == "content-length" || normalized == "transfer-encoding" || normalized == "connection" {
				return netSrvErr(pos, "net-respond", operation, "invalid-header", "%s: invalid header name", operation)
			}
			total += len(entry.Key) + len(normalized)
			for _, v := range entry.Value.Items {
				total += len(v)
				if !validHTTPHeaderValue(v) {
					return netSrvErr(pos, "net-respond", operation, "invalid-header", "%s: invalid header value", operation)
				}
			}
		}
		if total > netMaxHeadBytes {
			return netSrvErr(pos, "net-respond", operation, "invalid-header", "%s: header limit exceeded", operation)
		}
	}
	return nil
}

// netWriteHead writes the response head: status line, caller headers in
// map order with MIME-canonical names (multi-value lines in value order),
// then the host framing block, then the blank line. One write.
func netWriteHead(conn net.Conn, status Int, statusText string, headers *Map[string, *List[string]], framing []byte) error {
	var head bytes.Buffer
	head.WriteString("HTTP/1.1 " + strconv.FormatInt(status.AsInt64(), 10) + " " + statusText + "\r\n")
	if headers != nil {
		for _, entry := range headers.Entries {
			name := textproto.CanonicalMIMEHeaderKey(entry.Key)
			for _, v := range entry.Value.Items {
				head.WriteString(name + ": " + v + "\r\n")
			}
		}
	}
	head.Write(framing)
	head.WriteString("\r\n")
	_, err := conn.Write(head.Bytes())
	return err
}

// netWriteAll writes the whole slice, reporting whether the failure is a
// cancellation rather than a broken pipe (the caller decides the reason).
func netWriteAll(conn net.Conn, data []byte) error {
	_, err := conn.Write(data)
	return err
}

// NetRespond is net.respond: validate everything, then write the whole
// response — status line, headers, Content-Length, Connection: close,
// body — and close the exchange. Cancellation consumes before anything is
// written, or closes the conn mid-write with the cancelled error.
func NetRespond(pos Pos, r *NetRequest, status Int, statusText string, headers *Map[string, *List[string]], body Bytes, cancel *Cancel) Result[Unit] {
	if err := netValidateResponseHead(pos, "net.respond", r, status, statusText, headers); err != nil {
		return Result[Unit]{Err: err}
	}
	if cancel != nil && cancel.Pending() {
		cancel.Consume()
		return CancelledResult[Unit](pos, "net.respond")
	}
	framing := []byte("Content-Length: " + strconv.Itoa(len(BytesData(body))) + "\r\nConnection: close\r\n")
	if err := netWriteHead(r.conn, status, statusText, headers, framing); err != nil {
		r.netFinishRequest()
		return Result[Unit]{Err: netSrvErr(pos, "net-respond", "net.respond", "write-failed", "net.respond: write failed")}
	}
	if err := netWriteAll(r.conn, BytesData(body)); err != nil {
		r.netFinishRequest()
		if cancel != nil && cancel.Pending() {
			return Result[Unit]{Err: netRespondCancelledError(pos, "net.respond")}
		}
		return Result[Unit]{Err: netSrvErr(pos, "net-respond", "net.respond", "write-failed", "net.respond: write failed")}
	}
	r.netFinishRequest()
	return Ok(Unit{})
}

// NetRespondActive is NetRespond over the cancellation state installed by
// Run.
func NetRespondActive(pos Pos, r *NetRequest, status Int, statusText string, headers *Map[string, *List[string]], body Bytes) Result[Unit] {
	return NetRespond(pos, r, status, statusText, headers, body, activeCancel)
}

// NetRespondStream is net.respond-stream: the same validation order, then
// the status line + caller headers + Transfer-Encoding: chunked +
// Connection: close written and flushed immediately, returning the
// NetResponseWriter. A second response on the request is
// already-responded.
func NetRespondStream(pos Pos, r *NetRequest, status Int, statusText string, headers *Map[string, *List[string]], cancel *Cancel) Result[*NetResponseWriter] {
	if err := netValidateResponseHead(pos, "net.respond-stream", r, status, statusText, headers); err != nil {
		return Result[*NetResponseWriter]{Err: err}
	}
	if cancel != nil && cancel.Pending() {
		cancel.Consume()
		return CancelledResult[*NetResponseWriter](pos, "net.respond-stream")
	}
	framing := []byte("Transfer-Encoding: chunked\r\nConnection: close\r\n")
	if err := netWriteHead(r.conn, status, statusText, headers, framing); err != nil {
		r.netFinishRequest()
		return Result[*NetResponseWriter]{Err: netSrvErr(pos, "net-respond", "net.respond-stream", "write-failed", "net.respond-stream: write failed")}
	}
	r.mu.Lock()
	r.responded = true
	r.mu.Unlock()
	return Ok(&NetResponseWriter{req: r})
}

// NetRespondStreamActive is NetRespondStream over the cancellation state
// installed by Run.
func NetRespondStreamActive(pos Pos, r *NetRequest, status Int, statusText string, headers *Map[string, *List[string]]) Result[*NetResponseWriter] {
	return NetRespondStream(pos, r, status, statusText, headers, activeCancel)
}

// netCloseWriter marks the writer finished and closes the connection.
func netCloseWriter(w *NetResponseWriter) {
	w.mu.Lock()
	w.finished = true
	w.mu.Unlock()
	w.req.netFinishRequest()
}

// NetWriteChunk is net.write-chunk: write one non-empty chunk frame
// (hex-length CRLF data CRLF) directly to the conn and flush immediately.
// Empty Bytes is a no-op. A failed write or an in-flight cancellation
// closes the writer.
func NetWriteChunk(pos Pos, w *NetResponseWriter, data Bytes, cancel *Cancel) Result[Unit] {
	w.mu.Lock()
	finished := w.finished
	w.mu.Unlock()
	if finished {
		return Result[Unit]{Err: netSrvErr(pos, "net-respond", "net.write-chunk", "closed", "net.write-chunk: writer is closed")}
	}
	if len(BytesData(data)) == 0 {
		return Ok(Unit{})
	}
	if cancel != nil && cancel.Pending() {
		cancel.Consume()
		netCloseWriter(w)
		return CancelledResult[Unit](pos, "net.write-chunk")
	}
	payload := BytesData(data)
	frame := make([]byte, 0, len(payload)+32)
	frame = append(frame, strconv.FormatInt(int64(len(payload)), 16)...)
	frame = append(frame, '\r', '\n')
	frame = append(frame, payload...)
	frame = append(frame, '\r', '\n')
	if _, err := w.req.conn.Write(frame); err != nil {
		netCloseWriter(w)
		if cancel != nil && cancel.Pending() {
			return Result[Unit]{Err: netRespondCancelledError(pos, "net.write-chunk")}
		}
		return Result[Unit]{Err: netSrvErr(pos, "net-respond", "net.write-chunk", "write-failed", "net.write-chunk: write failed")}
	}
	return Ok(Unit{})
}

// NetWriteChunkActive is NetWriteChunk over the cancellation state
// installed by Run.
func NetWriteChunkActive(pos Pos, w *NetResponseWriter, data Bytes) Result[Unit] {
	return NetWriteChunk(pos, w, data, activeCancel)
}

// NetFinishResponse is net.finish-response: write the terminal zero-length
// chunk, flush, close the connection, and mark the writer finished.
// Idempotent: a finished writer returns Ok without writing.
func NetFinishResponse(pos Pos, w *NetResponseWriter) Result[Unit] {
	w.mu.Lock()
	finished := w.finished
	w.mu.Unlock()
	if finished {
		return Ok(Unit{})
	}
	if _, err := w.req.conn.Write([]byte("0\r\n\r\n")); err != nil {
		netCloseWriter(w)
		return Result[Unit]{Err: netSrvErr(pos, "net-respond", "net.finish-response", "write-failed", "%s: write failed", "net.finish-response")}
	}
	netCloseWriter(w)
	return Ok(Unit{})
}
