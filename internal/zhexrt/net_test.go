package zhexrt

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func netPos() Pos { return At("net.zhex", 1, 1) }

func netHeaders(pairs ...any) *Map[string, *List[string]] {
	out := NewMap[string, *List[string]]()
	for i := 0; i < len(pairs); i += 2 {
		name := pairs[i].(string)
		values := pairs[i+1].([]string)
		MapPut(out, name, &List[string]{Items: values})
	}
	return out
}

func netFetchOK(t *testing.T, method, rawURL string, headers *Map[string, *List[string]], body Bytes, timeoutMS int64) *NetResponse {
	t.Helper()
	res := NetFetch(netPos(), method, rawURL, headers, body, I64(timeoutMS), nil)
	if res.Err != nil {
		t.Fatalf("fetch %s %s failed: %s (%s)", method, rawURL, res.Err.Message, ErrorDetail(res.Err, "reason"))
	}
	return res.Value
}

func netFetchErr(t *testing.T, method, rawURL string, headers *Map[string, *List[string]], body Bytes, timeoutMS int64, cancel *Cancel) *Error {
	t.Helper()
	res := NetFetch(netPos(), method, rawURL, headers, body, I64(timeoutMS), cancel)
	if res.Err == nil {
		t.Fatalf("fetch %s %s succeeded; want an error", method, rawURL)
	}
	return res.Err
}

func wantNetReason(t *testing.T, err *Error, reason string) {
	t.Helper()
	if err.Code != "net-request" {
		t.Fatalf("code = %q, want net-request", err.Code)
	}
	if err.Operation != "net.fetch" {
		t.Fatalf("operation = %q, want net.fetch", err.Operation)
	}
	if got := ErrorDetail(err, "reason"); got != reason {
		t.Fatalf("reason = %q, want %q (message %q)", got, reason, err.Message)
	}
}

// TestNetFetchStatusIsData2xx3xx4xx5xx pins status-as-data: every status is
// Ok(NetResponse) with its code and wire reason phrase, and the response
// body is readable through the stream handle.
func TestNetFetchStatusIsData2xx3xx4xx5xx(t *testing.T) {
	statuses := []struct {
		code int
		text string
	}{{200, "OK"}, {301, "Moved Permanently"}, {404, "Not Found"}, {418, "I'm a teapot"}, {503, "Service Unavailable"}}
	for _, tc := range statuses {
		t.Run(fmt.Sprintf("%d", tc.code), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Code", fmt.Sprint(tc.code))
				w.WriteHeader(tc.code)
				_, _ = w.Write([]byte("body-" + fmt.Sprint(tc.code)))
			}))
			defer server.Close()
			resp := netFetchOK(t, "GET", server.URL+"/path", nil, BytesEmpty(), 5000)
			if got := NetStatus(resp).AsInt64(); got != int64(tc.code) {
				t.Fatalf("status = %d, want %d", got, tc.code)
			}
			if got := NetStatusText(resp); got != tc.text {
				t.Fatalf("status-text = %q, want %q", got, tc.text)
			}
			if got := NetURL(resp); got != server.URL+"/path" {
				t.Fatalf("url = %q, want %q", got, server.URL+"/path")
			}
			stream := NetResponseStream(resp)
			data, err := io.ReadAll(stream.body)
			if err != nil || string(data) != "body-"+fmt.Sprint(tc.code) {
				t.Fatalf("body = %q, err = %v", data, err)
			}
			NetCloseResponse(resp)
		})
	}
}

// TestNetFetchRedirectsAreNeverFollowed pins 3xx as data: one request reaches
// the server, the Location header survives, and the target is never hit.
func TestNetFetchRedirectsAreNeverFollowed(t *testing.T) {
	var hits atomic.Int32
	var targetHits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/target" {
			targetHits.Add(1)
			_, _ = w.Write([]byte("target"))
			return
		}
		hits.Add(1)
		http.Redirect(w, r, "/target", http.StatusFound)
	}))
	defer server.Close()
	resp := netFetchOK(t, "GET", server.URL+"/start", nil, BytesEmpty(), 5000)
	defer NetCloseResponse(resp)
	if got := NetStatus(resp).AsInt64(); got != 302 {
		t.Fatalf("status = %d, want 302", got)
	}
	if hits.Load() != 1 || targetHits.Load() != 0 {
		t.Fatalf("hits = %d, target hits = %d; want 1 and 0", hits.Load(), targetHits.Load())
	}
	headers := NetHeaders(resp)
	var location string
	for _, entry := range headers.Entries {
		if entry.Key == "location" {
			location = entry.Value.Items[0]
		}
	}
	if location != "/target" {
		t.Fatalf("location header = %q, want /target", location)
	}
}

// TestNetFetchRequestMethodHeadersAndBinaryBody pins the request side: the
// method is sent exactly as supplied, header values keep their order with
// case-variant names combined, a binary Bytes body arrives byte-for-byte with
// its Content-Length, and the query string reaches the server.
func TestNetFetchRequestMethodHeadersAndBinaryBody(t *testing.T) {
	type seen struct {
		method, path, query, host, ua string
		headers                       http.Header
		body                          []byte
	}
	got := make(chan seen, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got <- seen{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, host: r.Host, ua: r.Header.Get("User-Agent"), headers: r.Header.Clone(), body: body}
		w.WriteHeader(201)
	}))
	defer server.Close()
	binary := BytesFromBytes([]byte{0x00, 0xff, 0x10, 'z'})
	headers := netHeaders(
		"X-Multi", []string{"first", "second"},
		"accept", []string{"text/plain"},
		"Accept", []string{"application/json"},
		"Host", []string{"virtual.example"},
	)
	resp := netFetchOK(t, "post", server.URL+"/upload?q=1", headers, binary, 5000)
	NetCloseResponse(resp)
	select {
	case s := <-got:
		if s.method != "post" {
			t.Fatalf("method = %q, want post (no case normalization)", s.method)
		}
		if s.path != "/upload" || s.query != "q=1" {
			t.Fatalf("path = %q query = %q", s.path, s.query)
		}
		if s.host != "virtual.example" {
			t.Fatalf("host = %q, want virtual.example", s.host)
		}
		if s.ua != "Go-http-client/1.1" {
			t.Fatalf("user-agent = %q, want Go's default", s.ua)
		}
		if values := s.headers.Values("X-Multi"); len(values) != 2 || values[0] != "first" || values[1] != "second" {
			t.Fatalf("X-Multi = %v", values)
		}
		if values := s.headers.Values("Accept"); len(values) != 2 || values[0] != "text/plain" || values[1] != "application/json" {
			t.Fatalf("Accept = %v, want case-variant keys combined in insertion order", values)
		}
		if s.headers.Get("Content-Type") != "" {
			t.Fatalf("Content-Type = %q, want none (no automatic header)", s.headers.Get("Content-Type"))
		}
		if string(s.body) != string([]byte{0x00, 0xff, 0x10, 'z'}) {
			t.Fatalf("body = % x", s.body)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server never saw the request")
	}
}

// TestNetFetchHeaderValidationAndLimits pins header validation before send:
// invalid names and values, managed framing headers, Host multiplicity, the
// empty-value no-op, and the 1 MiB request header limit — with no header name
// or value in the message.
func TestNetFetchHeaderValidationAndLimits(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer server.Close()
	secret := "s3cr3t-header-value"
	for _, tc := range []struct {
		name    string
		headers *Map[string, *List[string]]
		want    string
	}{
		{"empty name", netHeaders("", []string{"v"}), "invalid header name"},
		{"space in name", netHeaders("X Bad", []string{"v"}), "invalid header name"},
		{"colon in name", netHeaders("X:Bad", []string{"v"}), "invalid header name"},
		{"newline in value", netHeaders("X-Test", []string{"bad\r\ninjected: 1"}), "invalid header value"},
		{"nul in value", netHeaders("X-Test", []string{"a\x00b"}), "invalid header value"},
		{"del in value", netHeaders("X-Test", []string{"a\x7fb"}), "invalid header value"},
		{"content-length rejected", netHeaders("Content-Length", []string{"5"}), "invalid header name"},
		{"transfer-encoding rejected", netHeaders("Transfer-Encoding", []string{"chunked"}), "invalid header name"},
		{"host multiple", netHeaders("Host", []string{"a", "b"}), "invalid header value"},
		{"host empty", netHeaders("Host", []string{""}), "invalid header value"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := netFetchErr(t, "POST", server.URL+"/x", tc.headers, BytesEmpty(), 5000, nil)
			wantNetReason(t, err, "invalid-header")
			if err.Message != "net.fetch POST "+strings.TrimPrefix(server.URL, "http://")+": "+tc.want {
				t.Fatalf("message = %q", err.Message)
			}
			if strings.Contains(err.Message, secret) || strings.Contains(err.Message, "X-Test") {
				t.Fatalf("message leaks a header: %q", err.Message)
			}
		})
	}
	t.Run("empty value list is a no-op", func(t *testing.T) {
		resp := netFetchOK(t, "GET", server.URL, netHeaders("X-Empty", []string{}), BytesEmpty(), 5000)
		NetCloseResponse(resp)
	})
	t.Run("tab and UTF-8 values are accepted", func(t *testing.T) {
		resp := netFetchOK(t, "GET", server.URL, netHeaders("X-Test", []string{"a\tb", "café"}), BytesEmpty(), 5000)
		NetCloseResponse(resp)
	})
	t.Run("request header limit", func(t *testing.T) {
		huge := strings.Repeat("a", maxNetHeaderBytes)
		err := netFetchErr(t, "GET", server.URL, netHeaders("X-Huge", []string{huge}), BytesEmpty(), 5000, nil)
		wantNetReason(t, err, "invalid-header")
		if !strings.HasSuffix(err.Message, ": header limit exceeded") {
			t.Fatalf("message = %q", err.Message)
		}
	})
	if hits.Load() != 2 {
		t.Fatalf("server hits = %d, want 2 (only the valid requests)", hits.Load())
	}
}

// TestNetFetchURLAndArgumentValidation pins the validation order (method,
// URL, timeout, headers) and the safe message templates: never the raw URL,
// query string, fragment, userinfo, or body.
func TestNetFetchURLAndArgumentValidation(t *testing.T) {
	const host = "127.0.0.1:1234"
	base := "http://" + host
	for _, tc := range []struct {
		name, method, url string
		timeout           int64
		reason, message   string
	}{
		{"empty method", "", base + "/secret?q=token#frag", 1000, "invalid-argument", "net.fetch: invalid HTTP method"},
		{"method with space", "GET POST", base + "/x", 1000, "invalid-argument", "net.fetch: invalid HTTP method"},
		{"relative url", "GET", "/secret?q=token", 1000, "invalid-url", "net.fetch GET: invalid URL"},
		{"missing scheme", "GET", "example.com/secret", 1000, "invalid-url", "net.fetch GET: invalid URL"},
		{"ftp scheme", "GET", "ftp://example.com/secret", 1000, "invalid-url", "net.fetch GET example.com: invalid URL"},
		{"file scheme", "GET", "file:///etc/passwd", 1000, "invalid-url", "net.fetch GET: invalid URL"},
		{"ws scheme", "GET", "ws://example.com/socket", 1000, "invalid-url", "net.fetch GET example.com: invalid URL"},
		{"no host", "GET", "http:///path", 1000, "invalid-url", "net.fetch GET: invalid URL"},
		{"userinfo rejected", "GET", "http://user:pass@example.com/secret?q=token", 1000, "invalid-url", "net.fetch GET example.com: invalid URL"},
		{"port out of range", "GET", "http://example.com:70000/x", 1000, "invalid-url", "net.fetch GET example.com:70000: invalid URL"},
		{"empty port", "GET", "http://example.com:/x", 1000, "invalid-url", "net.fetch GET example.com:: invalid URL"},
		{"non-numeric port", "GET", "http://example.com:http/x", 1000, "invalid-url", "net.fetch GET: invalid URL"},
		{"unbracketed ipv6", "GET", "http://::1:8080/x", 1000, "invalid-url", ""},
		{"control character", "GET", "http://example.com/\x01secret", 1000, "invalid-url", "net.fetch GET: invalid URL"},
		{"whitespace in host", "GET", "http://exa mple.com/x", 1000, "invalid-url", ""},
		{"zero timeout", "GET", base + "/x", 0, "invalid-argument", "net.fetch GET " + host + ": invalid timeout-ms 0"},
		{"negative timeout", "GET", base + "/x", -5, "invalid-argument", "net.fetch GET " + host + ": invalid timeout-ms -5"},
		{"oversized timeout", "GET", base + "/x", 9_223_372_036_855, "invalid-argument", "net.fetch GET " + host + ": invalid timeout-ms 9223372036855"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := netFetchErr(t, tc.method, tc.url, nil, BytesEmpty(), tc.timeout, nil)
			wantNetReason(t, err, tc.reason)
			if tc.message != "" && err.Message != tc.message {
				t.Fatalf("message = %q, want %q", err.Message, tc.message)
			}
			for _, secret := range []string{"secret", "token", "pass", "frag", "/etc/passwd"} {
				if strings.Contains(err.Message, secret) {
					t.Fatalf("message %q leaks %q", err.Message, secret)
				}
			}
		})
	}
	t.Run("int128 timeout past int64", func(t *testing.T) {
		big := I64(0)
		big.Hi = 2
		res := NetFetch(netPos(), "GET", base+"/x", nil, BytesEmpty(), big, nil)
		if res.Err == nil {
			t.Fatal("fetch with an out-of-range timeout succeeded")
		}
		wantNetReason(t, res.Err, "invalid-argument")
	})
	t.Run("fragment stripped and scheme lowered", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		defer server.Close()
		resp := netFetchOK(t, "GET", "HTTP://"+strings.TrimPrefix(server.URL, "http://")+"/p?q=1#section", nil, BytesEmpty(), 5000)
		defer NetCloseResponse(resp)
		if got := NetURL(resp); got != server.URL+"/p?q=1" {
			t.Fatalf("url = %q, want %q", got, server.URL+"/p?q=1")
		}
	})
	t.Run("bracketed ipv6 parses", func(t *testing.T) {
		u, host, ok := validNetURL("http://[::1]:8080/x")
		if !ok || u == nil || host != "[::1]:8080" || u.String() != "http://[::1]:8080/x" {
			t.Fatalf("validNetURL = %v %q %v", u, host, ok)
		}
	})
}

// TestNetFetchTimeoutCoversHeadersOnly pins timeout-ms: a server that never
// sends headers fails reason=timeout with the safe message, while a server
// that sends headers and then stalls returns Ok promptly — body reads are not
// covered by timeout-ms.
func TestNetFetchTimeoutCoversHeadersOnly(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	stall := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-block:
		case <-r.Context().Done():
		}
	}))
	defer stall.Close()
	start := time.Now()
	err := netFetchErr(t, "GET", stall.URL, nil, BytesEmpty(), 100, nil)
	elapsed := time.Since(start)
	wantNetReason(t, err, "timeout")
	if err.Message != "net.fetch GET "+strings.TrimPrefix(stall.URL, "http://")+": timed out after 100 ms" {
		t.Fatalf("message = %q", err.Message)
	}
	if elapsed < 80*time.Millisecond || elapsed > 3*time.Second {
		t.Fatalf("timeout fired after %v, want about 100ms", elapsed)
	}

	headersSent := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	headersThenStall := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		close(headersSent)
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer headersThenStall.Close()
	done := make(chan Result[*NetResponse], 1)
	go func() {
		done <- NetFetch(netPos(), "GET", headersThenStall.URL, nil, BytesEmpty(), I64(100), nil)
	}()
	select {
	case res := <-done:
		if res.Err != nil {
			t.Fatalf("headers-then-stall failed: %s", res.Err.Message)
		}
		<-headersSent
		NetCloseResponse(res.Value)
	case <-time.After(3 * time.Second):
		t.Fatal("headers-then-stall did not return after headers arrived")
	}
}

// TestNetFetchRefusedConnection pins reason=refused against a closed local
// port and the safe message naming method and host.
func TestNetFetchRefusedConnection(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	listener.Close()
	failure := netFetchErr(t, "GET", "http://"+addr+"/secret?token=1", nil, BytesEmpty(), 5000, nil)
	wantNetReason(t, failure, "refused")
	if failure.Message != "net.fetch GET "+addr+": connection refused" {
		t.Fatalf("message = %q", failure.Message)
	}
}

// TestNetFetchTLSRejectsSelfSignedAndSucceedsWithTestCertSeam pins HTTPS:
// production verification rejects an httptest self-signed server with
// reason=tls, and the test-only root-CA seam makes the same fetch succeed.
func TestNetFetchTLSRejectsSelfSignedAndSucceedsWithTestCertSeam(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("secure"))
	}))
	defer server.Close()
	failure := netFetchErr(t, "GET", server.URL+"/x", nil, BytesEmpty(), 5000, nil)
	wantNetReason(t, failure, "tls")
	if failure.Message != "net.fetch GET "+strings.TrimPrefix(server.URL, "https://")+": TLS handshake failed" {
		t.Fatalf("message = %q", failure.Message)
	}

	pool := x509.NewCertPool()
	pool.AddCert(server.Certificate())
	SetNetTLSConfigForTest(func(cfg *tls.Config) { cfg.RootCAs = pool })
	defer SetNetTLSConfigForTest(nil)
	resp := netFetchOK(t, "GET", server.URL+"/x", nil, BytesEmpty(), 5000)
	defer NetCloseResponse(resp)
	if got := NetStatus(resp).AsInt64(); got != 200 {
		t.Fatalf("status = %d, want 200", got)
	}
	data, _ := io.ReadAll(NetResponseStream(resp).body)
	if string(data) != "secure" {
		t.Fatalf("body = %q, want secure", data)
	}
}

// TestNetFetchResponseHeadersSnapshotSortedLowercased pins net.headers: keys
// lowercased and sorted ascending, multi-value lines kept separate in wire
// order, and a fresh map per call that mutating never affects.
func TestNetFetchResponseHeadersSnapshotSortedLowercased(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("X-Zeta", "z1")
		w.Header().Add("X-Alpha", "a1")
		w.Header().Add("X-Alpha", "a2")
		w.Header().Set("X-Mixed-Case", "m")
		w.WriteHeader(200)
	}))
	defer server.Close()
	resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
	defer NetCloseResponse(resp)
	headers := NetHeaders(resp)
	var keys []string
	var alpha []string
	for _, entry := range headers.Entries {
		keys = append(keys, entry.Key)
		if entry.Key == "x-alpha" {
			alpha = entry.Value.Items
		}
	}
	want := "content-length date x-alpha x-mixed-case x-zeta"
	if got := strings.Join(keys, " "); got != want {
		t.Fatalf("keys = %q, want %q", got, want)
	}
	if strings.Join(alpha, ",") != "a1,a2" {
		t.Fatalf("x-alpha = %v, want [a1 a2]", alpha)
	}
	// A second call returns a fresh snapshot: mutating the first does not
	// affect the response or the next call.
	alphaList := headers.Entries[2].Value
	alphaList.Items[0] = "mutated"
	MapPut(headers, "x-injected", &List[string]{Items: []string{"x"}})
	fresh := NetHeaders(resp)
	if len(fresh.Entries) != len(keys) {
		t.Fatalf("fresh headers have %d entries, want %d", len(fresh.Entries), len(keys))
	}
	for _, entry := range fresh.Entries {
		if entry.Key == "x-alpha" && entry.Value.Items[0] != "a1" {
			t.Fatalf("response header mutated through a snapshot: %v", entry.Value.Items)
		}
	}
}

// TestNetFetchCloseIdempotentAndMetadataSurvives pins net.close-response:
// idempotent, marks the shared stream closed, aborts an unread body, and
// leaves the cached metadata readable.
func TestNetFetchCloseIdempotentAndMetadataSurvives(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(202)
		_, _ = w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	resp := netFetchOK(t, "POST", server.URL+"/close", nil, BytesFromUTF8(netPos(), "x"), 5000)
	stream := NetResponseStream(resp)
	if NetResponseStream(resp) != stream {
		t.Fatal("response-stream returned a different handle on the second call")
	}
	if NetStreamClosed(stream) {
		t.Fatal("stream is closed before close-response")
	}
	NetCloseResponse(resp)
	if !NetStreamClosed(stream) {
		t.Fatal("stream is open after close-response")
	}
	NetCloseResponse(resp) // idempotent
	if got := NetStatus(resp).AsInt64(); got != 202 {
		t.Fatalf("status after close = %d, want 202", got)
	}
	if got := NetStatusText(resp); got != "Accepted" {
		t.Fatalf("status-text after close = %q", got)
	}
	if got := NetURL(resp); got != server.URL+"/close" {
		t.Fatalf("url after close = %q", got)
	}
	if len(NetHeaders(resp).Entries) == 0 {
		t.Fatal("headers after close are empty")
	}
}

// TestNetFetchCancellationPendingAndInflight pins #337's cancellation: a
// pending cancellation is consumed before anything is sent (zero server
// hits), and an in-flight cancellation ends the header wait promptly with
// the cataloged cancelled shape, consuming the flag so a later fetch works.
func TestNetFetchCancellationPendingAndInflight(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/block" {
			hits.Add(1)
			<-r.Context().Done()
			return
		}
		hits.Add(1)
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	cancel := NewCancel()
	cancel.Signal()
	res := NetFetch(netPos(), "GET", server.URL+"/x", nil, BytesEmpty(), I64(5000), cancel)
	if res.Err == nil || res.Err.Code != CodeCancelled || res.Err.Operation != "net.fetch" || res.Err.Message != "net.fetch was cancelled" {
		t.Fatalf("pending cancellation = %+v, want cancelled net.fetch", res.Err)
	}
	if hits.Load() != 0 {
		t.Fatalf("server hits = %d after a pending cancellation, want 0", hits.Load())
	}

	started := make(chan struct{})
	block := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer block.Close()
	done := make(chan Result[*NetResponse], 1)
	go func() {
		done <- NetFetch(netPos(), "GET", block.URL, nil, BytesEmpty(), I64(30_000), cancel)
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("server never saw the request")
	}
	cancel.Signal()
	select {
	case res := <-done:
		if res.Err == nil || res.Err.Code != CodeCancelled || res.Err.Operation != "net.fetch" || res.Err.Message != "net.fetch was cancelled" {
			t.Fatalf("in-flight cancellation = %+v, want cancelled net.fetch", res.Err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("in-flight cancellation did not end the fetch promptly")
	}
	if cancel.Pending() {
		t.Fatal("cancellation flag stayed pending after the cancelled fetch")
	}
	// The next turn is not cancelled and succeeds.
	after := NetFetch(netPos(), "GET", server.URL+"/x", nil, BytesEmpty(), I64(5000), cancel)
	if after.Err != nil {
		t.Fatalf("fetch after cancellation failed: %s", after.Err.Message)
	}
	NetCloseResponse(after.Value)
}

// TestNetFetchStatusTextKeepsWirePhrase pins status-text against a raw
// listener: the wire reason phrase without the numeric code, "" when the
// server sent none, and the exact phrase for an unknown code.
func TestNetFetchStatusTextKeepsWirePhrase(t *testing.T) {
	for _, tc := range []struct {
		statusLine string
		want       string
	}{
		{"HTTP/1.1 200 OK\r\n", "OK"},
		{"HTTP/1.1 599 \r\n", ""},
		{"HTTP/1.1 599\r\n", ""},
		{"HTTP/1.1 418 I'm a teapot\r\n", "I'm a teapot"},
	} {
		t.Run(strings.TrimSpace(tc.statusLine), func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			go func() {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				defer conn.Close()
				reader := bufio.NewReader(conn)
				for {
					line, err := reader.ReadString('\n')
					if err != nil || line == "\r\n" {
						break
					}
				}
				_, _ = conn.Write([]byte(tc.statusLine + "Content-Length: 0\r\n\r\n"))
			}()
			resp := netFetchOK(t, "GET", "http://"+listener.Addr().String()+"/", nil, BytesEmpty(), 5000)
			defer NetCloseResponse(resp)
			if got := NetStatusText(resp); got != tc.want {
				t.Fatalf("status-text = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestNetFetchErrorClassifierSynthetic pins the transport error classifier
// without touching the network: DNS, connect, TLS, and other.
func TestNetFetchErrorClassifierSynthetic(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		reason string
		text   string
	}{
		{"dns", &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "x.invalid"}}, "dns", "DNS lookup failed"},
		{"connect", &net.OpError{Op: "dial", Err: errors.New("network unreachable")}, "connect", "connection failed"},
		{"tls record", tls.RecordHeaderError{Msg: "first record does not look like a TLS handshake"}, "tls", "TLS handshake failed"},
		{"other", errors.New("malformed HTTP response"), "other", "request failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reason, text := classifyNetError(tc.err)
			if reason != tc.reason || text != tc.text {
				t.Fatalf("classify = (%q, %q), want (%q, %q)", reason, text, tc.reason, tc.text)
			}
		})
	}
}

// TestNetFetchResponseHeaderLimit pins the 1 MiB response header cap: a
// response with a larger header fails the fetch instead of buffering it.
func TestNetFetchResponseHeaderLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Huge", strings.Repeat("b", maxNetHeaderBytes+1))
		w.WriteHeader(200)
	}))
	defer server.Close()
	failure := netFetchErr(t, "GET", server.URL, nil, BytesEmpty(), 5000, nil)
	if failure.Code != "net-request" || ErrorDetail(failure, "reason") == "" {
		t.Fatalf("response header limit error = %+v", failure)
	}
	if failure.Message != "net.fetch GET "+strings.TrimPrefix(server.URL, "http://")+": request failed" {
		t.Fatalf("message = %q", failure.Message)
	}
}

// TestNetFetchPostHeadersSignalStaysPending pins the post-headers rule: a
// signal arriving after the response headers were received never cancels the
// returned response and is not consumed by the fetch — it stays pending for
// the next interruptible call.
func TestNetFetchPostHeadersSignalStaysPending(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte("still-readable"))
	}))
	defer server.Close()
	cancel := NewCancel()
	res := NetFetch(netPos(), "GET", server.URL, nil, BytesEmpty(), I64(5000), cancel)
	if res.Err != nil {
		t.Fatalf("fetch failed: %s", res.Err.Message)
	}
	resp := res.Value
	cancel.Signal()
	if !cancel.Pending() {
		t.Fatal("a signal after the headers was consumed by the fetch")
	}
	stream := NetResponseStream(resp)
	if NetStreamClosed(stream) {
		t.Fatal("post-headers signal closed the returned response's stream")
	}
	data, err := io.ReadAll(stream.body)
	if err != nil || string(data) != "still-readable" {
		t.Fatalf("body after a post-headers signal = %q, err = %v", data, err)
	}
	NetCloseResponse(resp)
	// The pending signal is still there for the next interruptible call.
	slept := DurationSleep(netPos(), Duration(0), cancel)
	if slept.Err == nil || slept.Err.Code != CodeCancelled || slept.Err.Operation != "duration.sleep" {
		t.Fatalf("next interruptible call = %+v, want cancelled duration.sleep", slept.Err)
	}
	if cancel.Pending() {
		t.Fatal("the pending flag survived the next interruptible call")
	}
}
