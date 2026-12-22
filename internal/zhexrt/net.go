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

// NetStream is the shared body-only resource: the response's body reader and
// a closed flag. net.response-stream returns the one handle a response owns,
// so repeated calls share read position; net.close-response closes it.
type NetStream struct {
	mu     sync.Mutex
	body   io.ReadCloser
	closed bool
}

// NetStreamClosed reports whether the stream has been closed.
func NetStreamClosed(s *NetStream) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// Close closes the underlying body once and marks the stream closed.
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

// netClient is the shared production client: one transport for connection
// reuse, redirects never followed, and no client-side timeout (the fetch
// context's timer bounds the whole header wait).
var (
	netClientOnce sync.Once
	netClientProd *http.Client
)

func newNetTransport() *http.Transport {
	dialer := &net.Dialer{KeepAlive: 30 * time.Second}
	return &http.Transport{
		Proxy:                  http.ProxyFromEnvironment,
		DialContext:            dialer.DialContext,
		ForceAttemptHTTP2:      true,
		MaxIdleConns:           100,
		IdleConnTimeout:        90 * time.Second,
		TLSHandshakeTimeout:    0, // timeout-ms governs the whole header wait
		ResponseHeaderTimeout:  0,
		MaxResponseHeaderBytes: maxNetHeaderBytes,
	}
}

func errUseLastResponse(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func netClient() *http.Client {
	if hook := netTLSConfigForTest; hook != nil {
		transport := newNetTransport()
		transport.TLSClientConfig = &tls.Config{}
		hook(transport.TLSClientConfig)
		return &http.Client{Transport: transport, CheckRedirect: errUseLastResponse}
	}
	netClientOnce.Do(func() {
		netClientProd = &http.Client{Transport: newNetTransport(), CheckRedirect: errUseLastResponse}
	})
	return netClientProd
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
		mu       sync.Mutex
		inFlight bool
	}
	netState.inFlight = true
	var signalWoke atomic.Bool
	watcherDone := make(chan struct{})
	if cancel != nil {
		wait := cancel.Wait()
		done := watcherDone
		go func() {
			select {
			case <-wait:
				netState.mu.Lock()
				inFlight := netState.inFlight
				netState.mu.Unlock()
				if inFlight {
					signalWoke.Store(true)
					cancelCtx()
				}
			case <-done:
			}
		}()
	} else {
		close(watcherDone)
		watcherDone = nil
	}
	stopWatcher := func() {
		if watcherDone != nil {
			close(watcherDone)
			watcherDone = nil
		}
	}
	headersArrived := func() {
		netState.mu.Lock()
		netState.inFlight = false
		netState.mu.Unlock()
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
	resp, err := netClient().Do(req)
	headersArrived()
	stopWatcher()
	timer.Stop()
	if err != nil {
		if signalWoke.Load() && cancel.Consume() {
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
	if signalWoke.Load() && cancel.Consume() {
		_ = resp.Body.Close()
		cancelCtx()
		return CancelledResult[*NetResponse](pos, "net.fetch")
	}
	stream := &NetStream{body: resp.Body}
	return Ok(&NetResponse{
		status:     resp.StatusCode,
		statusText: netStatusText(resp.Status),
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
	for _, entry := range headers.Entries {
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
