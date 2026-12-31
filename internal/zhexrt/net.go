//go:build !js

package zhexrt

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The #331 net host seam: one HTTP client transport word, net.fetch, and the
// two resource types it hands out — NetResponse (metadata plus a body stream
// handle) and NetStream (the body-only handle shared with the server seam and
// the streaming readers). Everything here is stdlib only: net/http and
// crypto/tls, no external modules, no insecure mode, no automatic retries,
// cookies, or redirects.

// maxNetHeaderBytes caps request and response header bytes at 1 MiB. A
// request over it fails net-request reason=invalid-header before anything is
// sent; a response over it fails the fetch (reason=other) through the
// transport's MaxResponseHeaderBytes.
const maxNetHeaderBytes = 1 << 20

// maxNetTimeoutMS is the largest timeout-ms that fits time.Duration when
// multiplied by one millisecond (~292 years).
const maxNetTimeoutMS = int64(9_223_372_036_854)

// NetResponse is one completed HTTP response resource: the metadata cached
// when the response headers arrived, plus the body stream handle and the
// fetch context that closing releases. It is shared by reference — two names
// alias one response — and never reads the network from an accessor.
type NetResponse struct {
	status     int
	statusText string
	url        string
	headers    http.Header
	stream     *NetStream
	cancel     context.CancelFunc
	closeOnce  sync.Once
}

// NetStream is the shared body-only resource: the response's body reader,
// a closed flag, and the #332 streaming state — the lazily started pump
// goroutine, the locked reader kind, the pending raw bytes, and the sticky
// end-of-file, transport-error, and over-cap flags. net.response-stream
// returns the one handle a response owns, so repeated calls share read
// position; net.close and net.close-response close it.
type NetStream struct {
	mu     sync.Mutex
	body   io.ReadCloser
	closed bool

	readMu   sync.Mutex    // serializes streaming read attempts; close skips it
	kind     netStreamKind // locked on the first read attempt
	used     bool          // true once data was consumed or EOF reached
	started  bool          // the lazy pump goroutine exists
	overCap  bool          // a line exceeded the cap; line reads stay failing
	eof      bool          // the pump reached end of body
	pumpErr  error         // the pump hit a transport error (sticky)
	buf      []byte        // pending raw bytes (partial line, chunk remainder)
	scan     int           // prefix of buf already searched and holding no LF
	chunks   chan netPumpEvent
	closedCh chan struct{}
}

// netStreamKind is the reader family locked by the first read attempt:
// lines or chunks; switching fails net-read reason=used.
type netStreamKind int8

const (
	netKindNone netStreamKind = iota
	netKindLine
	netKindChunk
)

// netPumpEvent is one pump step: a block of body bytes, or the terminal
// event carrying the transport error (io.EOF ends the body).
type netPumpEvent struct {
	data []byte
	err  error
}

// errNetStreamClosed is processEvent's sentinel for a stream closed under an
// in-flight attempt; the callers translate it to the closed failure.
var errNetStreamClosed = errors.New("net stream closed")

// NetStreamClosed reports whether the stream has been closed.
func NetStreamClosed(s *NetStream) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// Close closes the underlying body once, marks the stream closed, and wakes
// the pump goroutine and any pending read.
func (s *NetStream) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	if s.body != nil {
		_ = s.body.Close()
	}
	if s.closedCh != nil {
		close(s.closedCh)
	}
}

// netTLSConfigForTest is nil in production: there is no Zhex-visible insecure
// mode and no environment variable that relaxes verification. Tests install
// it to add a root CA for an httptest TLS server certificate.
var netTLSConfigForTest func(*tls.Config)

// SetNetTLSConfigForTest installs the test-only TLS hook: when fn is non-nil,
// every fetch builds a fresh transport whose cloned TLS config is passed to
// fn; production binaries never call this.
func SetNetTLSConfigForTest(fn func(*tls.Config)) {
	netTLSConfigForTest = fn
}

// netShared is the one production transport, kept for connection reuse.
// net.fetch calls it directly rather than through http.Client, so a redirect
// is never followed or even parsed, and it has no timeout of its own (the
// fetch context's timer bounds the whole header wait).
var (
	netSharedOnce sync.Once
	netShared     *http.Transport
)

func newNetTransport() *http.Transport {
	dialer := &net.Dialer{KeepAlive: 30 * time.Second}
	return &http.Transport{
		Proxy:                  http.ProxyFromEnvironment,
		DialContext:            dialer.DialContext,
		ForceAttemptHTTP2:      true,
		DisableCompression:     true, // headers and body arrive as sent
		MaxIdleConns:           100,
		IdleConnTimeout:        90 * time.Second,
		TLSHandshakeTimeout:    0, // timeout-ms governs the whole header wait
		ResponseHeaderTimeout:  0,
		MaxResponseHeaderBytes: maxNetHeaderBytes,
	}
}

func netTransport() *http.Transport {
	if hook := netTLSConfigForTest; hook != nil {
		transport := newNetTransport()
		transport.TLSClientConfig = &tls.Config{}
		hook(transport.TLSClientConfig)
		return transport
	}
	netSharedOnce.Do(func() { netShared = newNetTransport() })
	return netShared
}

// netFailure builds one net-request failure: operation net.fetch, code
// net-request, reason detail, and a message built only from the safe fields
// the caller passed.
func netFailure(pos Pos, reason, message string) *Error {
	return &Error{
		Pos:       pos,
		Code:      "net-request",
		Operation: "net.fetch",
		Message:   message,
		Details:   map[string]string{"reason": reason},
	}
}

func netFail[T any](pos Pos, reason, message string) Result[T] {
	return Result[T]{Err: netFailure(pos, reason, message)}
}

// isHTTPToken reports whether s is a non-empty RFC 7230 token.
func isHTTPToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0:
		default:
			return false
		}
	}
	return true
}

// validHeaderValue accepts HTAB, visible ASCII, and opaque UTF-8 bytes, and
// rejects NUL, CR, LF, other control bytes, and DEL.
func validHeaderValue(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\t' {
			continue
		}
		if c < 0x20 || c == 0x7f {
			return false
		}
	}
	return true
}

// validNetURL validates a fetch URL and returns the parsed value with its
// fragment stripped and its scheme lowercased. It also returns the host token
// for messages: u.Host (no userinfo), empty when parsing failed so early
// there is no host to name.
func validNetURL(raw string) (u *url.URL, host string, ok bool) {
	for i := 0; i < len(raw); i++ {
		if raw[i] < 0x20 || raw[i] == 0x7f {
			return nil, "", false
		}
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, "", false
	}
	host = parsed.Host
	if !parsed.IsAbs() || parsed.User != nil {
		return nil, host, false
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
		parsed.Scheme = strings.ToLower(parsed.Scheme)
	default:
		return nil, host, false
	}
	if parsed.Hostname() == "" {
		return nil, host, false
	}
	if port := parsed.Port(); port != "" {
		n := 0
		for i := 0; i < len(port); i++ {
			if port[i] < '0' || port[i] > '9' {
				return nil, host, false
			}
			n = n*10 + int(port[i]-'0')
			if n > 65535 {
				return nil, host, false
			}
		}
		if n < 1 {
			return nil, host, false
		}
	} else if strings.HasSuffix(parsed.Host, ":") {
		return nil, host, false // an empty port after the colon
	}
	parsed.Fragment = ""
	return parsed, host, true
}

// NetFetch is net.fetch: one HTTP request over http:// or https://, returning
// the response as soon as its headers arrive — the body is never buffered or
// read here. timeoutMS bounds DNS + connect + TLS + send + wait-for-headers in
// one deadline and stops when the headers arrive; cancellation ends the wait
// promptly with the cataloged cancelled error, consuming the pending flag.
func NetFetch(pos Pos, method, rawURL string, headers *Map[string, *List[string]], body Bytes, timeoutMS Int, cancel *Cancel) Result[*NetResponse] {
	if !isHTTPToken(method) {
		return netFail[*NetResponse](pos, "invalid-argument", "net.fetch: invalid HTTP method")
	}
	u, host, ok := validNetURL(rawURL)
	if !ok {
		if host == "" {
			return netFail[*NetResponse](pos, "invalid-url", fmt.Sprintf("net.fetch %s: invalid URL", method))
		}
		return netFail[*NetResponse](pos, "invalid-url", fmt.Sprintf("net.fetch %s %s: invalid URL", method, host))
	}
	prefix := fmt.Sprintf("net.fetch %s %s", method, host)
	if !timeoutMS.Fits64() || timeoutMS.AsInt64() <= 0 || timeoutMS.AsInt64() > maxNetTimeoutMS {
		return netFail[*NetResponse](pos, "invalid-argument", fmt.Sprintf("%s: invalid timeout-ms %s", prefix, Str(timeoutMS)))
	}
	timeout := time.Duration(timeoutMS.AsInt64()) * time.Millisecond
	reqHost, reqHeaders, reason, message := buildNetRequestHeaders(headers)
	if reason != "" {
		return netFail[*NetResponse](pos, reason, prefix+": "+message)
	}

	// A cancellation already pending is consumed before anything is sent: the
	// server must see zero requests.
	if cancel.Pending() {
		cancel.Consume()
		return CancelledResult[*NetResponse](pos, "net.fetch")
	}

	ctx, cancelCtx := context.WithCancel(context.Background())
	var timedOut atomic.Bool
	timer := time.AfterFunc(timeout, func() {
		timedOut.Store(true)
		cancelCtx()
	})
	defer timer.Stop()

	// The watcher cancels the request context while the fetch is in flight —
	// before the response headers arrive — and stops acting once they have.
	// The headers-arrived flag is the ordering point: a signal processed
	// before it is an in-flight cancellation (the fetch returns cancelled);
	// a signal processed after it is a post-headers signal, which never
	// cancels a completed response and stays pending for the next
	// interruptible call.
	var netState struct {
		mu         sync.Mutex
		inFlight   bool
		signalWoke bool
	}
	netState.inFlight = true
	watcherDone := make(chan struct{})
	watcherExited := make(chan struct{})
	if cancel != nil {
		wait := cancel.Wait()
		done := watcherDone
		go func() {
			defer close(watcherExited)
			select {
			case <-wait:
				netState.mu.Lock()
				if netState.inFlight {
					netState.signalWoke = true
					cancelCtx()
				}
				netState.mu.Unlock()
			case <-done:
			}
		}()
	} else {
		close(watcherDone)
		close(watcherExited)
		watcherDone = nil
	}
	stopWatcher := func() {
		if watcherDone != nil {
			close(watcherDone)
			watcherDone = nil
			<-watcherExited
		}
	}
	headersArrived := func() {
		netState.mu.Lock()
		netState.inFlight = false
		netState.mu.Unlock()
	}
	woke := func() bool {
		netState.mu.Lock()
		defer netState.mu.Unlock()
		return netState.signalWoke
	}

	var bodyReader io.Reader
	if data := BytesData(body); len(data) > 0 {
		bodyReader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bodyReader)
	if err != nil {
		stopWatcher()
		cancelCtx()
		return netFail[*NetResponse](pos, "invalid-url", fmt.Sprintf("net.fetch %s: invalid URL", method))
	}
	if reqHost != "" {
		req.Host = reqHost
	}
	for _, name := range reqHeaders.order {
		for _, value := range reqHeaders.values[name] {
			req.Header.Add(name, value)
		}
	}
	resp, err := netTransport().RoundTrip(req)
	headersArrived()
	stopWatcher()
	timer.Stop()
	if err != nil {
		if woke() && cancel.Consume() {
			cancelCtx()
			return CancelledResult[*NetResponse](pos, "net.fetch")
		}
		if timedOut.Load() {
			cancelCtx()
			return netFail[*NetResponse](pos, "timeout", fmt.Sprintf("%s: timed out after %s ms", prefix, Str(timeoutMS)))
		}
		cancelCtx()
		reason, text := classifyNetError(err)
		return netFail[*NetResponse](pos, reason, prefix+": "+text)
	}
	// A signal that raced the headers while the fetch was still in flight
	// wins that race: consume it and abort the response before returning. A
	// signal processed after the headers arrived is post-headers — it never
	// cancels the completed response, and because nothing consumes it, it
	// stays pending for the next interruptible call.
	if woke() && cancel.Consume() {
		_ = resp.Body.Close()
		cancelCtx()
		return CancelledResult[*NetResponse](pos, "net.fetch")
	}
	// HTTP/2 has no reason phrase; Go synthesizes one in resp.Status.
	statusText := ""
	if resp.ProtoMajor < 2 {
		statusText = netStatusText(resp.Status)
	}
	stream := &NetStream{body: resp.Body, closedCh: make(chan struct{})}
	return Ok(&NetResponse{
		status:     resp.StatusCode,
		statusText: statusText,
		url:        u.String(),
		headers:    resp.Header,
		stream:     stream,
		cancel:     cancelCtx,
	})
}

// NetFetchActive is net.fetch in a compiled native program: the active
// cancellation installed by Run, nil in library embedders.
func NetFetchActive(pos Pos, method, rawURL string, headers *Map[string, *List[string]], body Bytes, timeoutMS Int) Result[*NetResponse] {
	return NetFetch(pos, method, rawURL, headers, body, timeoutMS, activeCancel)
}

type netRequestHeaders struct {
	order  []string
	values map[string][]string
}

// buildNetRequestHeaders validates every header name and value before
// anything is sent, combines case-variant names into one canonical header in
// insertion order, and rejects the host-owned framing headers. Messages never
// echo a header name or value.
func buildNetRequestHeaders(headers *Map[string, *List[string]]) (host string, out netRequestHeaders, reason, message string) {
	out.values = map[string][]string{}
	total := 0
	if headers == nil {
		return "", out, "", ""
	}
	for _, entry := range headers.Rows() {
		name, list := entry.Key, entry.Value
		if !isHTTPToken(name) {
			return "", out, "invalid-header", "invalid header name"
		}
		var items []string
		if list != nil {
			items = list.Items
		}
		for _, value := range items {
			if !validHeaderValue(value) {
				return "", out, "invalid-header", "invalid header value"
			}
			total += len(name) + len(value) + 4 // ": " + CRLF
			if total > maxNetHeaderBytes {
				return "", out, "invalid-header", "header limit exceeded"
			}
		}
		canonical := textproto.CanonicalMIMEHeaderKey(name)
		switch canonical {
		case "Content-Length", "Transfer-Encoding":
			return "", out, "invalid-header", "invalid header name"
		case "Host":
			if len(items) > 1 || (len(items) == 1 && items[0] == "") {
				return "", out, "invalid-header", "invalid header value"
			}
			if len(items) == 1 {
				host = items[0]
			}
			continue
		}
		if len(items) == 0 {
			continue
		}
		if _, seen := out.values[canonical]; !seen {
			out.order = append(out.order, canonical)
		}
		out.values[canonical] = append(out.values[canonical], items...)
	}
	return host, out, "", ""
}

// netStatusText extracts the wire reason phrase from Go's "<code> <text>"
// status, without the numeric code; "" when the server sent none. It is never
// synthesized for unknown codes.
func netStatusText(status string) string {
	if len(status) > 3 && status[3] == ' ' {
		return status[4:]
	}
	return ""
}

// classifyNetError maps a transport failure to the cataloged reason and the
// fixed, safe message text — never the raw error, which can carry the URL.
func classifyNetError(err error) (reason, text string) {
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "timeout", "timed out"
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "dns", "DNS lookup failed"
	}
	var recordErr tls.RecordHeaderError
	var authErr x509.UnknownAuthorityError
	var certErr *x509.CertificateInvalidError
	var hostErr x509.HostnameError
	if errors.As(err, &recordErr) || errors.As(err, &authErr) || errors.As(err, &certErr) || errors.As(err, &hostErr) {
		return "tls", "TLS handshake failed"
	}
	if connRefused(err) {
		return "refused", "connection refused"
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return "connect", "connection failed"
	}
	if strings.Contains(err.Error(), "tls:") || strings.Contains(err.Error(), "x509:") {
		return "tls", "TLS handshake failed"
	}
	return "other", "request failed"
}

// NetStatus is net.status: the cached HTTP status code.
func NetStatus(r *NetResponse) Int { return I64(int64(r.status)) }

// NetStatusText is net.status-text: the wire reason phrase, without the code.
func NetStatusText(r *NetResponse) string { return r.statusText }

// NetURL is net.url: the effective request URL (absolute, lowercase scheme,
// no fragment, no userinfo).
func NetURL(r *NetResponse) string { return r.url }

// NetHeaders is net.headers: a fresh Map<String, List<String>> snapshot with
// lowercased keys in sorted order and wire-order values; mutating it never
// affects the response or a later call.
func NetHeaders(r *NetResponse) *Map[string, *List[string]] {
	keys := make([]string, 0, len(r.headers))
	lowered := make(map[string][]string, len(r.headers))
	for name, values := range r.headers {
		lower := strings.ToLower(name)
		if _, seen := lowered[lower]; !seen {
			keys = append(keys, lower)
		}
		lowered[lower] = append(lowered[lower], values...)
	}
	sort.Strings(keys)
	out := NewMap[string, *List[string]]()
	for _, key := range keys {
		items := append([]string(nil), lowered[key]...)
		MapPut(out, key, &List[string]{Items: items})
	}
	return out
}

// NetResponseStream is net.response-stream: the response's one body stream
// handle, the same handle on repeated calls.
func NetResponseStream(r *NetResponse) *NetStream { return r.stream }

// NetCloseResponse is net.close-response: idempotent; aborts the underlying
// response body, marks its stream closed, and cancels the fetch context. It
// does not drain an unread body, and the cached metadata stays readable.
func NetCloseResponse(r *NetResponse) Unit {
	r.closeOnce.Do(func() {
		if r.stream != nil {
			r.stream.Close()
		}
		if r.cancel != nil {
			r.cancel()
		}
	})
	return Unit{}
}

// NetResponseSummary renders a response for traces: the cached status only,
// never the URL, headers, or body.
func NetResponseSummary(r *NetResponse) string {
	return fmt.Sprintf("net-response(%d)", r.status)
}

// NetStreamSummary renders a stream for traces: open or closed.
func NetStreamSummary(s *NetStream) string {
	if NetStreamClosed(s) {
		return "net-stream(closed)"
	}
	return "net-stream(open)"
}

// ------------------------------------------------------------ body reads
// The #332 streaming body readers: net.read-line, net.read-chunk,
// net.used, and net.close. The lazy pump goroutine starts on the first read
// attempt and reads the body in blocks; the stall watchdog (any byte resets
// the clock), the sticky EOF, the reader-kind lock, and the cancellation
// wake live in the attempt loop below.

const (
	// DefaultNetReadTimeoutMS is the streaming readers' stall-watchdog
	// default: five minutes with no bytes.
	DefaultNetReadTimeoutMS int64 = 300_000
	// DefaultNetReadLineBytes is net.read-line's default line cap: 1 MiB.
	DefaultNetReadLineBytes int64 = 1_048_576
	// DefaultNetReadChunkBytes is net.read-chunk's default chunk: 64 KiB.
	DefaultNetReadChunkBytes int64 = 65_536
	// MaxNetReadChunkBytes caps one net.read-chunk call at 16 MiB.
	MaxNetReadChunkBytes int64 = 16_777_216

	netPumpBlockSize = 32 * 1024
	netPumpQueue     = 16
)

// netReadFailure builds one streaming-reader failure: code net-read, the
// reader's operation, reason detail, and a message built only from safe
// fields — the operation, the rejected argument number, and fixed reason
// text, never a URL, header, or body byte.
func netReadFailure(pos Pos, operation, reason, message string) *Error {
	return &Error{
		Pos:       pos,
		Code:      "net-read",
		Operation: operation,
		Message:   message,
		Details:   map[string]string{"reason": reason},
	}
}

func netReadFail[T any](pos Pos, operation, reason, message string) Result[T] {
	return Result[T]{Err: netReadFailure(pos, operation, reason, message)}
}

// startPumpLocked launches the lazy reader goroutine on the first read
// attempt; unconsumed streams never start one.
func (s *NetStream) startPumpLocked() {
	if s.started || s.closed {
		return
	}
	s.started = true
	chunks := make(chan netPumpEvent, netPumpQueue)
	s.chunks = chunks
	closedCh := s.closedCh
	body := s.body
	if body == nil {
		// Defensive: a stream without a body is already at end of file.
		s.eof = true
		close(chunks)
		return
	}
	go s.netPump(body, chunks, closedCh)
}

// netPump is the lazy reader goroutine: it reads the body in blocks and
// queues one event per block, then the terminal event. It exits cleanly when
// the stream closes, at end of body, or on a transport error.
func (s *NetStream) netPump(body io.ReadCloser, chunks chan<- netPumpEvent, closedCh <-chan struct{}) {
	defer close(chunks)
	for {
		block := make([]byte, netPumpBlockSize)
		n, err := body.Read(block)
		if n > 0 {
			select {
			case chunks <- netPumpEvent{data: block[:n]}:
			case <-closedCh:
				return
			}
		}
		if err != nil {
			select {
			case chunks <- netPumpEvent{err: err}:
			case <-closedCh:
			}
			return
		}
	}
}

// processEvent commits one pump event under the state lock. A non-nil error
// is the attempt's failure (the stream was closed under the read).
func (s *NetStream) processEvent(ev netPumpEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errNetStreamClosed
	}
	if len(ev.data) > 0 {
		s.buf = append(s.buf, ev.data...)
		s.used = true
	}
	if ev.err != nil {
		if errors.Is(ev.err, io.EOF) {
			s.eof = true
			s.used = true
		} else {
			s.pumpErr = ev.err
		}
	}
	return nil
}

// netReadGate is the shared entry of the streaming readers: argument
// validation, a pending cancellation (consumed before anything else — the
// stream is untouched and the reader kind stays unlocked), the closed check,
// the reader-kind lock, the sticky too-large and transport-error states, and
// the lazy pump. The bool reports end of file already reached; the caller's
// wait loop settles it with its own payload shape.
func (s *NetStream) netReadGate(pos Pos, operation string, maxBytes, timeoutMS Int, maxHi int64, want netStreamKind, cancel *Cancel) (*Error, bool) {
	if !timeoutMS.Fits64() || timeoutMS.AsInt64() <= 0 || timeoutMS.AsInt64() > maxNetTimeoutMS {
		return netReadFailure(pos, operation, "invalid-argument",
			fmt.Sprintf("%s: invalid timeout-ms %s", operation, Str(timeoutMS))), false
	}
	if !maxBytes.Fits64() || maxBytes.AsInt64() <= 0 || (maxHi > 0 && maxBytes.AsInt64() > maxHi) {
		return netReadFailure(pos, operation, "invalid-argument",
			fmt.Sprintf("%s: invalid max-bytes %s", operation, Str(maxBytes))), false
	}
	if cancel != nil && cancel.Pending() {
		cancel.Consume()
		return CancelledError(pos, operation), false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return netReadFailure(pos, operation, "closed", operation+": stream is closed"), false
	}
	if s.kind != netKindNone && s.kind != want {
		lockedAs := "lines"
		if s.kind == netKindChunk {
			lockedAs = "chunks"
		}
		return netReadFailure(pos, operation, "used",
			fmt.Sprintf("%s: stream already read as %s", operation, lockedAs)), false
	}
	s.kind = want
	if want == netKindLine && s.overCap {
		return netReadFailure(pos, operation, "too-large",
			fmt.Sprintf("%s: line exceeds max-bytes %s", operation, Str(maxBytes))), false
	}
	if s.pumpErr != nil {
		return netReadFailure(pos, operation, "other", operation+": body read failed"), false
	}
	s.startPumpLocked()
	return nil, s.eof
}

// netWaitAction is what the blocking wait observed.
type netWaitAction int

const (
	netWaitEvent netWaitAction = iota
	netWaitTimeout
	netWaitCancel
	netWaitClosed
	netWaitPumpGone
)

// netWaitOnce blocks for the next wait-relevant fact, bytes first: a pump
// event queued before the stall deadline beats the timer that raced it.
func netWaitOnce(chunks <-chan netPumpEvent, closedCh <-chan struct{}, cancelWait <-chan struct{}, timer *time.Timer) (netWaitAction, netPumpEvent) {
	select {
	case ev, ok := <-chunks:
		if !ok {
			return netWaitPumpGone, netPumpEvent{}
		}
		return netWaitEvent, ev
	case <-closedCh:
		return netWaitClosed, netPumpEvent{}
	case <-cancelWait:
		return netWaitCancel, netPumpEvent{}
	case <-timer.C:
		select {
		case ev, ok := <-chunks:
			if ok {
				return netWaitEvent, ev
			}
			return netWaitPumpGone, netPumpEvent{}
		default:
			return netWaitTimeout, netPumpEvent{}
		}
	}
}

// chompCRLF strips one trailing CR from a line split before its LF.
func chompCRLF(line []byte) []byte {
	if n := len(line); n > 0 && line[n-1] == '\r' {
		return line[:n-1]
	}
	return line
}

// overCapBytes is a partial line's counted length: a single trailing CR may
// still be the carriage return of a CRLF pair, so it does not count.
func overCapBytes(buf []byte) int {
	n := len(buf)
	if n > 0 && buf[n-1] == '\r' {
		return n - 1
	}
	return n
}

// lineReady reports whether the buffered bytes already answer a line read.
func (s *NetStream) lineReady(max int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.newlineLocked() >= 0 || int64(overCapBytes(s.buf)) > max
}

// newlineLocked is the index of the first LF in buf, or -1, searching only
// the bytes not already searched. The caller holds mu.
func (s *NetStream) newlineLocked() int {
	if i := bytes.IndexByte(s.buf[s.scan:], '\n'); i >= 0 {
		s.scan += i
		return s.scan
	}
	s.scan = len(s.buf)
	return -1
}

// chunkReady reports whether the buffered bytes fill a chunk read.
func (s *NetStream) chunkReady(max int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return int64(len(s.buf)) >= max
}

// NetReadLine is net.read-line: one chomped line (split on \n, one trailing
// \r stripped), UTF-8 decoded across internal read boundaries with the #350
// maximal-subpart rule, or Option.None at end of file — sticky. timeout-ms
// is the stall watchdog (any byte resets the clock; the default is 300_000);
// max-bytes caps the line at 1_048_576 by default and a longer line fails
// net-read reason=too-large without buffering past the cap. A timeout leaves
// the stream open with the partial bytes buffered for a retry; the reader
// kind locks on the first read attempt.
func NetReadLine(pos Pos, s *NetStream, timeoutMS, maxBytes Int, cancel *Cancel) Result[Option[string]] {
	const op = "net.read-line"
	s.readMu.Lock()
	defer s.readMu.Unlock()
	gateErr, _ := s.netReadGate(pos, op, maxBytes, timeoutMS, 0, netKindLine, cancel)
	if gateErr != nil {
		return Result[Option[string]]{Err: gateErr}
	}
	max64 := maxBytes.AsInt64()
	s.mu.Lock()
	chunks := s.chunks
	closedCh := s.closedCh
	s.mu.Unlock()
	// End of file already reached settles in the loop below: the buffer may
	// still hold a complete line or a trailing partial.

	var cancelWait <-chan struct{}
	if cancel != nil {
		cancelWait = cancel.Wait()
	}
	stall := time.Duration(timeoutMS.AsInt64()) * time.Millisecond
	timer := time.NewTimer(stall)
	defer timer.Stop()
	for {
		// Take queued blocks only until the call can be answered, so the
		// sender is held back instead of the body piling up here.
		draining := true
		for draining && !s.lineReady(max64) {
			select {
			case ev, ok := <-chunks:
				if !ok {
					draining = false
					break
				}
				if perr := s.processEvent(ev); perr != nil {
					return netReadFail[Option[string]](pos, op, "closed", op+": stream is closed")
				}
				timer.Reset(stall)
			default:
				draining = false
			}
		}
		s.mu.Lock()
		if i := s.newlineLocked(); i >= 0 {
			line := chompCRLF(s.buf[:i])
			if int64(len(line)) > max64 {
				s.overCap = true
				if int64(len(s.buf)) > max64 {
					s.buf, s.scan = s.buf[:max64], 0
				}
				s.mu.Unlock()
				return netReadFail[Option[string]](pos, op, "too-large",
					fmt.Sprintf("%s: line exceeds max-bytes %s", op, Str(maxBytes)))
			}
			if i+1 == len(s.buf) {
				s.buf, s.scan = nil, 0
			} else {
				s.buf, s.scan = s.buf[i+1:], 0
			}
			s.mu.Unlock()
			return Ok(Some(UTF8DecodeLossy(line)))
		}
		if int64(overCapBytes(s.buf)) > max64 {
			s.overCap = true
			if int64(len(s.buf)) > max64 {
				s.buf, s.scan = s.buf[:max64], 0
			}
			s.mu.Unlock()
			return netReadFail[Option[string]](pos, op, "too-large",
				fmt.Sprintf("%s: line exceeds max-bytes %s", op, Str(maxBytes)))
		}
		eof := s.eof
		perr := s.pumpErr
		closedNow := s.closed
		bufEmpty := len(s.buf) == 0
		s.mu.Unlock()
		switch {
		case closedNow:
			return netReadFail[Option[string]](pos, op, "closed", op+": stream is closed")
		case perr != nil:
			return netReadFail[Option[string]](pos, op, "other", op+": body read failed")
		case eof && bufEmpty:
			s.mu.Lock()
			s.used = true
			s.mu.Unlock()
			return Ok(None[string]())
		case eof:
			s.mu.Lock()
			buf := s.buf
			s.buf, s.scan = nil, 0
			s.used = true
			s.mu.Unlock()
			return Ok(Some(UTF8DecodeLossy(chompCRLF(buf))))
		}
		// Nothing settleable: block for the next fact.
		switch act, ev := netWaitOnce(chunks, closedCh, cancelWait, timer); act {
		case netWaitEvent:
			if perr := s.processEvent(ev); perr != nil {
				return netReadFail[Option[string]](pos, op, "closed", op+": stream is closed")
			}
			timer.Reset(stall)
		case netWaitTimeout:
			return netReadFail[Option[string]](pos, op, "timeout",
				fmt.Sprintf("%s: timed out after %s ms", op, Str(timeoutMS)))
		case netWaitCancel:
			if cancel.Consume() {
				return CancelledResult[Option[string]](pos, op)
			}
			cancelWait = cancel.Wait() // the flag was taken elsewhere; re-arm
		case netWaitClosed:
			return netReadFail[Option[string]](pos, op, "closed", op+": stream is closed")
		case netWaitPumpGone:
			// The pump exited without a processed terminal event; the next
			// round settles from the sticky state or reports the close.
		}
	}
}

// NetReadChunk is net.read-chunk: the next available Bytes, up to max-bytes
// (1..16_777_216, 65_536 by default) — what has arrived returns without
// waiting to fill, and Option.None at end of file is sticky. timeout-ms, the
// first parameter as on net.read-line, is the stall watchdog with the same
// 300_000 default; the reader kind locks on the first read attempt.
func NetReadChunk(pos Pos, s *NetStream, timeoutMS, maxBytes Int, cancel *Cancel) Result[Option[Bytes]] {
	const op = "net.read-chunk"
	s.readMu.Lock()
	defer s.readMu.Unlock()
	gateErr, _ := s.netReadGate(pos, op, maxBytes, timeoutMS, MaxNetReadChunkBytes, netKindChunk, cancel)
	if gateErr != nil {
		return Result[Option[Bytes]]{Err: gateErr}
	}
	max64 := maxBytes.AsInt64()
	s.mu.Lock()
	chunks := s.chunks
	closedCh := s.closedCh
	s.mu.Unlock()
	// End of file already reached settles in the loop below.

	var cancelWait <-chan struct{}
	if cancel != nil {
		cancelWait = cancel.Wait()
	}
	stall := time.Duration(timeoutMS.AsInt64()) * time.Millisecond
	timer := time.NewTimer(stall)
	defer timer.Stop()
	for {
		draining := true
		for draining && !s.chunkReady(max64) {
			select {
			case ev, ok := <-chunks:
				if !ok {
					draining = false
					break
				}
				if perr := s.processEvent(ev); perr != nil {
					return netReadFail[Option[Bytes]](pos, op, "closed", op+": stream is closed")
				}
				timer.Reset(stall)
			default:
				draining = false
			}
		}
		s.mu.Lock()
		buf := s.buf
		eof := s.eof
		perr := s.pumpErr
		closedNow := s.closed
		s.mu.Unlock()
		switch {
		case closedNow:
			return netReadFail[Option[Bytes]](pos, op, "closed", op+": stream is closed")
		case len(buf) > 0:
			// Everything that has arrived returns now, up to max-bytes; the
			// remainder stays buffered for the next call. Copy into an
			// exact-sized slice so a small chunk never pins an oversized
			// backing buffer.
			n := len(buf)
			if int64(n) > max64 {
				n = int(max64)
			}
			out := make([]byte, n)
			copy(out, buf[:n])
			s.mu.Lock()
			if n == len(buf) {
				s.buf, s.scan = nil, 0
			} else {
				s.buf, s.scan = buf[n:], 0
			}
			s.mu.Unlock()
			return Ok(Some(BytesFromBytes(out)))
		case perr != nil:
			return netReadFail[Option[Bytes]](pos, op, "other", op+": body read failed")
		case eof:
			s.mu.Lock()
			s.used = true
			s.mu.Unlock()
			return Ok(None[Bytes]())
		}
		switch act, ev := netWaitOnce(chunks, closedCh, cancelWait, timer); act {
		case netWaitEvent:
			if perr := s.processEvent(ev); perr != nil {
				return netReadFail[Option[Bytes]](pos, op, "closed", op+": stream is closed")
			}
			timer.Reset(stall)
		case netWaitTimeout:
			return netReadFail[Option[Bytes]](pos, op, "timeout",
				fmt.Sprintf("%s: timed out after %s ms", op, Str(timeoutMS)))
		case netWaitCancel:
			if cancel.Consume() {
				return CancelledResult[Option[Bytes]](pos, op)
			}
			cancelWait = cancel.Wait()
		case netWaitClosed:
			return netReadFail[Option[Bytes]](pos, op, "closed", op+": stream is closed")
		case netWaitPumpGone:
			// The next round settles from the sticky state or the close.
		}
	}
}

// NetUsed is net.used: true once a read attempt consumed data or reached end
// of file — never after a zero-byte timeout before any bytes.
func NetUsed(s *NetStream) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.used
}

// NetClose is net.close: idempotent; closes the body, wakes the pump
// goroutine, and fails any pending read with the closed reason.
func NetClose(s *NetStream) Unit {
	s.Close()
	return Unit{}
}

// NetReadLineActive is net.read-line in a compiled native program: the
// active cancellation installed by Run, nil in library embedders.
func NetReadLineActive(pos Pos, s *NetStream, timeoutMS, maxBytes Int) Result[Option[string]] {
	return NetReadLine(pos, s, timeoutMS, maxBytes, activeCancel)
}

// NetReadChunkActive is net.read-chunk in a compiled native program.
func NetReadChunkActive(pos Pos, s *NetStream, timeoutMS, maxBytes Int) Result[Option[Bytes]] {
	return NetReadChunk(pos, s, timeoutMS, maxBytes, activeCancel)
}
