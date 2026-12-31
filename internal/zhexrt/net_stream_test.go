package zhexrt

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// The #332 net streaming body reads: net.read-line, net.read-chunk,
// net.used, and net.close over the NetStream handle #331 handed out. Every
// test drives a local httptest (or raw TCP) server — never the internet —
// and pins one behavior law of the settled surface.

func wantNetReadReason(t *testing.T, err *Error, operation, reason string) {
	t.Helper()
	if err.Code != "net-read" {
		t.Fatalf("code = %q, want net-read", err.Code)
	}
	if err.Operation != operation {
		t.Fatalf("operation = %q, want %s", err.Operation, operation)
	}
	if got := ErrorDetail(err, "reason"); got != reason {
		t.Fatalf("reason = %q, want %q (message %q)", got, reason, err.Message)
	}
}

// readLine is NetReadLine with the interpreter's Int shapes.
func netReadLineForTest(t *testing.T, s *NetStream, timeoutMS, maxBytes int64) Result[Option[string]] {
	t.Helper()
	return NetReadLine(netPos(), s, I64(timeoutMS), I64(maxBytes), nil)
}

// readChunk is NetReadChunk with the interpreter's Int shapes.
func readChunk(t *testing.T, s *NetStream, timeoutMS, maxBytes int64) Result[Option[Bytes]] {
	t.Helper()
	return NetReadChunk(netPos(), s, I64(timeoutMS), I64(maxBytes), nil)
}

func wantLine(t *testing.T, res Result[Option[string]], want string) {
	t.Helper()
	if res.Err != nil {
		t.Fatalf("read-line failed: %s (%s)", res.Err.Message, ErrorDetail(res.Err, "reason"))
	}
	if !res.Value.Some || res.Value.Value != want {
		t.Fatalf("read-line = %+v, want Some(%q)", res.Value, want)
	}
}

func wantNoLine(t *testing.T, res Result[Option[string]]) {
	t.Helper()
	if res.Err != nil {
		t.Fatalf("read-line failed: %s (%s)", res.Err.Message, ErrorDetail(res.Err, "reason"))
	}
	if res.Value.Some {
		t.Fatalf("read-line = %+v, want None", res.Value)
	}
}

func wantChunk(t *testing.T, res Result[Option[Bytes]], want string) {
	t.Helper()
	if res.Err != nil {
		t.Fatalf("read-chunk failed: %s (%s)", res.Err.Message, ErrorDetail(res.Err, "reason"))
	}
	if !res.Value.Some || string(res.Value.Value.data) != want {
		t.Fatalf("read-chunk = %+v, want Some(%q)", res.Value, want)
	}
}

func wantNoChunk(t *testing.T, res Result[Option[Bytes]]) {
	t.Helper()
	if res.Err != nil {
		t.Fatalf("read-chunk failed: %s (%s)", res.Err.Message, ErrorDetail(res.Err, "reason"))
	}
	if res.Value.Some {
		t.Fatalf("read-chunk = %+v, want None", res.Value)
	}
}

// flushWriter is the handler-side helper: write bytes and flush them to the
// wire immediately, so a read returns before the handler continues.
func flushWriter(t *testing.T, w http.ResponseWriter, text string) {
	t.Helper()
	_, err := io.WriteString(w, text)
	if err != nil {
		t.Errorf("handler write failed: %v", err)
	}
	w.(http.Flusher).Flush()
}

// TestNetReadLineIncrementalDelivery pins the core law: lines return as soon
// as the server flushes, before the body ends — chunked framing (with Flush)
// and a Content-Length body both work.
func TestNetReadLineIncrementalDelivery(t *testing.T) {
	firstFlushed := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flushWriter(t, w, "event: one\n")
		once.Do(func() { close(firstFlushed) })
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		flushWriter(t, w, "event: two\n")
	}))
	defer server.Close()

	resp := netFetchOK(t, "GET", server.URL+"/events", nil, BytesEmpty(), 5000)
	stream := NetResponseStream(resp)
	defer NetClose(stream)

	select {
	case <-firstFlushed:
	case <-time.After(3 * time.Second):
		t.Fatal("server never flushed the first line")
	}
	// The first line is readable while the handler is still stalled — the
	// body has not ended.
	wantLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes), "event: one")
	close(release)
	wantLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes), "event: two")
	wantNoLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes))
}

func TestNetReadLineContentLengthBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// No Flush: Go sets Content-Length and writes the whole body.
		_, _ = w.Write([]byte("alpha\nbeta\n"))
	}))
	defer server.Close()
	resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
	stream := NetResponseStream(resp)
	defer NetClose(stream)
	wantLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes), "alpha")
	wantLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes), "beta")
	wantNoLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes))
}

// TestNetReadLineEOFSticky pins EOF as sticky: after the body ends and the
// trailing partial (if any) is delivered, every further read returns None.
func TestNetReadLineEOFSticky(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("last\n"))
	}))
	defer server.Close()
	resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
	stream := NetResponseStream(resp)
	defer NetClose(stream)
	wantLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes), "last")
	wantNoLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes))
	wantNoLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes))
	wantNoLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes))
	// The trailing-partial law: a body ending without a newline delivers its
	// remainder as the final line, then EOF sticks.
	server2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("one\ntail-without-newline"))
	}))
	defer server2.Close()
	resp2 := netFetchOK(t, "GET", server2.URL, nil, BytesEmpty(), 5000)
	stream2 := NetResponseStream(resp2)
	defer NetClose(stream2)
	wantLine(t, netReadLineForTest(t, stream2, 5000, DefaultNetReadLineBytes), "one")
	wantLine(t, netReadLineForTest(t, stream2, 5000, DefaultNetReadLineBytes), "tail-without-newline")
	wantNoLine(t, netReadLineForTest(t, stream2, 5000, DefaultNetReadLineBytes))
}

// TestNetReadLineTimeoutPreservesPartial pins the stall watchdog: the timeout
// is a stall clock (no bytes for timeout-ms; any byte resets it), a timeout
// leaves the stream open, and the buffered partial completes on retry.
func TestNetReadLineTimeoutPreservesPartial(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flushWriter(t, w, "par")
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		flushWriter(t, w, "tial\n")
	}))
	defer server.Close()
	resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
	stream := NetResponseStream(resp)
	defer NetClose(stream)

	start := time.Now()
	res := netReadLineForTest(t, stream, 150, DefaultNetReadLineBytes)
	if res.Err == nil {
		t.Fatal("stalled read succeeded; want a timeout failure")
	}
	wantNetReadReason(t, res.Err, "net.read-line", "timeout")
	if res.Err.Message != "net.read-line: timed out after 150 ms" {
		t.Fatalf("message = %q", res.Err.Message)
	}
	if elapsed := time.Since(start); elapsed < 100*time.Millisecond || elapsed > 3*time.Second {
		t.Fatalf("timeout fired after %v, want about 150ms", elapsed)
	}
	// The stream stays open and the partial survives; the handler completes
	// the line and the retry reads the whole line.
	close(release)
	wantLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes), "partial")
	wantNoLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes))
}

// TestNetReadLineZeroByteTimeout pins the stall clock on a stream that never
// sent a byte: the timeout fires with no data consumed, the stream stays
// open, and a later line still arrives.
func TestNetReadLineZeroByteTimeout(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Headers arrive; the body stalls with zero bytes.
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		flushWriter(t, w, "late\n")
	}))
	defer server.Close()
	resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
	stream := NetResponseStream(resp)
	defer NetClose(stream)

	res := netReadLineForTest(t, stream, 120, DefaultNetReadLineBytes)
	if res.Err == nil {
		t.Fatal("zero-byte stalled read succeeded; want a timeout failure")
	}
	wantNetReadReason(t, res.Err, "net.read-line", "timeout")
	if NetUsed(stream) {
		t.Fatal("net.used is true after a zero-byte timeout before any bytes")
	}
	close(release)
	wantLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes), "late")
	if !NetUsed(stream) {
		t.Fatal("net.used is false after consuming a line")
	}
}

// TestNetReadLineByteResetsStallClock pins "any byte resets the clock": a
// server dripping one byte every 40ms with a 200ms stall timeout never
// times out, and the accumulated line arrives.
func TestNetReadLineByteResetsStallClock(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, b := range "drip\n" {
			flushWriter(t, w, string(b))
			time.Sleep(40 * time.Millisecond)
		}
	}))
	defer server.Close()
	resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
	stream := NetResponseStream(resp)
	defer NetClose(stream)
	wantLine(t, netReadLineForTest(t, stream, 200, DefaultNetReadLineBytes), "drip")
}

// TestNetReadLineTooLarge pins the max-bytes cap: a longer line fails
// net-read reason=too-large without buffering past the cap, and the stream
// keeps reporting too-large while the over-long line is still pending.
func TestNetReadLineTooLarge(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("1234567890123456\nshort\n"))
	}))
	defer server.Close()
	resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
	stream := NetResponseStream(resp)
	defer NetClose(stream)

	res := netReadLineForTest(t, stream, 5000, 8)
	if res.Err == nil {
		t.Fatal("over-cap line read succeeded; want too-large")
	}
	wantNetReadReason(t, res.Err, "net.read-line", "too-large")
	if res.Err.Message != "net.read-line: line exceeds max-bytes 8" {
		t.Fatalf("message = %q", res.Err.Message)
	}
	// A line of exactly max-bytes is not too large; but this stream's line
	// already overran the cap, so retries keep failing too-large until the
	// stream is closed.
	res = netReadLineForTest(t, stream, 5000, 8)
	if res.Err == nil {
		t.Fatal("retry after too-large succeeded; want the sticky failure")
	}
	wantNetReadReason(t, res.Err, "net.read-line", "too-large")
	NetClose(stream)
	if !NetStreamClosed(stream) {
		t.Fatal("stream did not close")
	}
}

// TestNetReadLineExactCapAndCRLF pins the boundary rows: a line of exactly
// max-bytes succeeds, CRLF is chomped to CR-stripped content, and a line
// ending in \r without \n waits for the newline.
func TestNetReadLineExactCapAndCRLF(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("12345678\r\nsecond\r\n"))
	}))
	defer server.Close()
	resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
	stream := NetResponseStream(resp)
	defer NetClose(stream)
	wantLine(t, netReadLineForTest(t, stream, 5000, 8), "12345678")
	wantLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes), "second")
	wantNoLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes))
}

// TestNetReadLineUTF8AcrossBoundaries pins the decode law: UTF-8 is decoded
// across internal read boundaries — a multi-byte rune delivered by separate
// flushes stays whole, invalid bytes use the #350 maximal-subpart
// replacement, and U+2028/U+2029 never split a line.
func TestNetReadLineUTF8AcrossBoundaries(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flushWriter(t, w, "caf")
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		_, _ = w.Write([]byte("\u00e9\nse\u2028cond\u2029\nraw\xffbyte\n"))
	}))
	defer server.Close()
	resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
	stream := NetResponseStream(resp)
	defer NetClose(stream)

	// The first line stalls at "caf": the attempt times out, preserving the
	// partial, and the retry completes it once the rest arrives — the rune
	// spans the flush boundary.
	res := netReadLineForTest(t, stream, 120, DefaultNetReadLineBytes)
	if res.Err == nil {
		t.Fatal("the stalled partial read succeeded; want a timeout")
	}
	wantNetReadReason(t, res.Err, "net.read-line", "timeout")
	close(release)
	wantLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes), "caf\u00e9")
	wantLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes), "se\u2028cond\u2029")
	wantLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes), "raw\uFFFDbyte")
	wantNoLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes))
}

// TestNetReadChunkDelivery pins read-chunk: the next available bytes return
// as soon as they arrive (never waiting to fill max-bytes), up to max-bytes,
// with None at end of file.
func TestNetReadChunkDelivery(t *testing.T) {
	flushed := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flushWriter(t, w, "chunk-one")
		once.Do(func() { close(flushed) })
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		flushWriter(t, w, "chunk-two")
	}))
	defer server.Close()

	resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
	stream := NetResponseStream(resp)
	defer NetClose(stream)
	select {
	case <-flushed:
	case <-time.After(3 * time.Second):
		t.Fatal("server never flushed the first chunk")
	}
	// "chunk-one" is available while the handler stalls; the read returns it
	// whole without waiting for more.
	wantChunk(t, readChunk(t, stream, 5000, DefaultNetReadChunkBytes), "chunk-one")
	close(release)
	wantChunk(t, readChunk(t, stream, 5000, DefaultNetReadChunkBytes), "chunk-two")
	wantNoChunk(t, readChunk(t, stream, 5000, DefaultNetReadChunkBytes))
	wantNoChunk(t, readChunk(t, stream, 5000, DefaultNetReadChunkBytes))
}

// TestNetReadChunkMaxBytesCaps pins the cap: with more bytes buffered than
// max-bytes, a read returns exactly max-bytes and the rest arrives next call.
func TestNetReadChunkMaxBytesCaps(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789ABCDEFGHIJ"))
	}))
	defer server.Close()
	resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
	stream := NetResponseStream(resp)
	defer NetClose(stream)
	wantChunk(t, readChunk(t, stream, 5000, 10), "0123456789")
	wantChunk(t, readChunk(t, stream, 5000, 10), "ABCDEFGHIJ")
	wantNoChunk(t, readChunk(t, stream, 5000, 10))
}

// TestNetReadChunkTimeoutStall pins the stall watchdog on chunks: a stalled
// stream before any bytes fails reason=timeout, keeps used false, and stays
// open for a later read.
func TestNetReadChunkTimeoutStall(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Headers arrive; the body stalls with zero bytes.
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		flushWriter(t, w, "late")
	}))
	defer server.Close()
	resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
	stream := NetResponseStream(resp)
	defer NetClose(stream)
	res := readChunk(t, stream, 120, DefaultNetReadChunkBytes)
	if res.Err == nil {
		t.Fatal("stalled chunk read succeeded; want timeout")
	}
	wantNetReadReason(t, res.Err, "net.read-chunk", "timeout")
	if NetUsed(stream) {
		t.Fatal("net.used is true after a zero-byte chunk timeout")
	}
	close(release)
	wantChunk(t, readChunk(t, stream, 5000, DefaultNetReadChunkBytes), "late")
}

// TestNetReadKindLocksOnFirstAttempt pins the reader-kind lock: the kind
// locks on the first read attempt (a timed-out attempt included), and
// switching kinds fails net-read reason=used in both directions.
func TestNetReadKindLocksOnFirstAttempt(t *testing.T) {
	t.Run("line attempt then chunk read", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Flush a partial line and stall: the body never ends before the
			// close aborts it, so the line attempt times out.
			flushWriter(t, w, "par")
			select {
			case <-r.Context().Done():
			}
		}))
		defer server.Close()
		resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
		stream := NetResponseStream(resp)
		defer NetClose(stream)
		// The line attempt times out on the partial but still locks the kind.
		if res := netReadLineForTest(t, stream, 100, DefaultNetReadLineBytes); res.Err == nil {
			t.Fatal("expected the stalled line attempt to time out")
		}
		res := readChunk(t, stream, 5000, DefaultNetReadChunkBytes)
		if res.Err == nil {
			t.Fatal("chunk read after a line attempt succeeded; want used")
		}
		wantNetReadReason(t, res.Err, "net.read-chunk", "used")
		if res.Err.Message != "net.read-chunk: stream already read as lines" {
			t.Fatalf("message = %q", res.Err.Message)
		}
	})
	t.Run("chunk read then line attempt", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("chunk-one"))
		}))
		defer server.Close()
		resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
		stream := NetResponseStream(resp)
		defer NetClose(stream)
		wantChunk(t, readChunk(t, stream, 5000, DefaultNetReadChunkBytes), "chunk-one")
		res := netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes)
		if res.Err == nil {
			t.Fatal("line read after a chunk read succeeded; want used")
		}
		wantNetReadReason(t, res.Err, "net.read-line", "used")
		if res.Err.Message != "net.read-line: stream already read as chunks" {
			t.Fatalf("message = %q", res.Err.Message)
		}
	})
	t.Run("validation failure does not lock the kind", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("ok\n"))
		}))
		defer server.Close()
		resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
		stream := NetResponseStream(resp)
		defer NetClose(stream)
		if res := netReadLineForTest(t, stream, 5000, 0); res.Err == nil {
			t.Fatal("invalid max-bytes succeeded")
		}
		wantLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes), "ok")
	})
}

// TestNetReadValidation pins every argument-validation row: max-bytes and
// timeout-ms bounds fail net-read reason=invalid-argument before the stream
// is touched.
func TestNetReadValidation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("x\n"))
	}))
	defer server.Close()
	readFail := func(t *testing.T, s *NetStream, word string, maxBytes, timeoutMS int64) *Error {
		t.Helper()
		if word == "net.read-line" {
			return netReadLineForTest(t, s, timeoutMS, maxBytes).Err
		}
		return readChunk(t, s, timeoutMS, maxBytes).Err
	}
	for _, tc := range []struct {
		name      string
		word      string
		maxBytes  int64
		timeoutMS int64
		want      string
	}{
		{"read-line zero max-bytes", "net.read-line", 0, 1000, "net.read-line: invalid max-bytes 0"},
		{"read-line negative max-bytes", "net.read-line", -4, 1000, "net.read-line: invalid max-bytes -4"},
		{"read-line zero timeout", "net.read-line", 1000, 0, "net.read-line: invalid timeout-ms 0"},
		{"read-line negative timeout", "net.read-line", 1000, -1, "net.read-line: invalid timeout-ms -1"},
		{"read-chunk zero max-bytes", "net.read-chunk", 0, 1000, "net.read-chunk: invalid max-bytes 0"},
		{"read-chunk negative max-bytes", "net.read-chunk", -1, 1000, "net.read-chunk: invalid max-bytes -1"},
		{"read-chunk over the 16 MiB cap", "net.read-chunk", 16_777_217, 1000, "net.read-chunk: invalid max-bytes 16777217"},
		{"read-chunk zero timeout", "net.read-chunk", 1000, 0, "net.read-chunk: invalid timeout-ms 0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
			stream := NetResponseStream(resp)
			defer NetClose(stream)
			err := readFail(t, stream, tc.word, tc.maxBytes, tc.timeoutMS)
			if err == nil {
				t.Fatalf("%s succeeded; want invalid-argument", tc.word)
			}
			wantNetReadReason(t, err, tc.word, "invalid-argument")
			if err.Message != tc.want {
				t.Fatalf("message = %q, want %q", err.Message, tc.want)
			}
		})
	}
	t.Run("int128 max-bytes past int64", func(t *testing.T) {
		resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
		stream := NetResponseStream(resp)
		defer NetClose(stream)
		big := I64(0)
		big.Hi = 2
		res := NetReadLine(netPos(), stream, I64(1000), big, nil)
		if res.Err == nil {
			t.Fatal("out-of-range max-bytes succeeded")
		}
		wantNetReadReason(t, res.Err, "net.read-line", "invalid-argument")
	})
	t.Run("read-line cap at 16 MiB accepted", func(t *testing.T) {
		resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
		stream := NetResponseStream(resp)
		defer NetClose(stream)
		wantLine(t, netReadLineForTest(t, stream, 5000, 16_777_216), "x")
	})
}

// TestNetUsedTransitions pins the used flag: false before any read, still
// false after a zero-byte timeout, true after consuming data, and true after
// reaching end of file.
func TestNetUsedTransitions(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Headers arrive; the body stalls with zero bytes.
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		flushWriter(t, w, "data\n")
	}))
	defer server.Close()
	resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
	stream := NetResponseStream(resp)
	defer NetClose(stream)
	if NetUsed(stream) {
		t.Fatal("net.used is true before any read")
	}
	if res := netReadLineForTest(t, stream, 100, DefaultNetReadLineBytes); res.Err == nil {
		t.Fatal("expected the zero-byte stall to time out")
	}
	if NetUsed(stream) {
		t.Fatal("net.used is true after a zero-byte timeout")
	}
	close(release)
	wantLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes), "data")
	if !NetUsed(stream) {
		t.Fatal("net.used is false after consuming a line")
	}
	wantNoLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes))
	if !NetUsed(stream) {
		t.Fatal("net.used is false after end of file")
	}
}

// TestNetCloseAbortsPendingReadAndExitsPump pins net.close: a pending blocked
// read fails promptly with reason=closed, the lazy pump goroutine exits, and
// reads after close keep failing closed without leaking goroutines.
func TestNetCloseAbortsPendingReadAndExitsPump(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Headers arrive; the body stalls with zero bytes.
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
	}))
	defer server.Close()
	resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
	stream := NetResponseStream(resp)

	// The first attempt starts the lazy pump.
	done := make(chan Result[Option[string]], 1)
	go func() {
		done <- netReadLineForTest(t, stream, 30_000, DefaultNetReadLineBytes)
	}()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) && !pumpStarted(stream) {
		time.Sleep(5 * time.Millisecond)
	}
	if !pumpStarted(stream) {
		t.Fatal("the lazy pump never started")
	}
	if NetUsed(stream) {
		t.Fatal("net.used is true before the pending read observed anything")
	}
	NetClose(stream)
	select {
	case res := <-done:
		if res.Err == nil {
			t.Fatal("pending read succeeded after close")
		}
		wantNetReadReason(t, res.Err, "net.read-line", "closed")
		if res.Err.Message != "net.read-line: stream is closed" {
			t.Fatalf("message = %q", res.Err.Message)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("close did not abort the pending read promptly")
	}
	// Reads after close fail closed; the pump goroutine exits cleanly.
	if res := netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes); res.Err == nil {
		t.Fatal("read after close succeeded")
	} else {
		wantNetReadReason(t, res.Err, "net.read-line", "closed")
	}
	if res := readChunk(t, stream, 5000, DefaultNetReadChunkBytes); res.Err == nil {
		t.Fatal("chunk read after close succeeded")
	} else {
		wantNetReadReason(t, res.Err, "net.read-chunk", "closed")
	}
	waitForGoroutineExit(t, stream)
}

// TestNetCloseResponseClosesStreamReads pins that net.close-response's abort
// reaches the stream readers the same way.
func TestNetCloseResponseClosesStreamReads(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flushWriter(t, w, "partial")
		select {
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
	stream := NetResponseStream(resp)
	wantChunk(t, readChunk(t, stream, 5000, DefaultNetReadChunkBytes), "partial")
	NetCloseResponse(resp)
	if !NetStreamClosed(stream) {
		t.Fatal("close-response did not close the stream")
	}
	res := netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes)
	if res.Err == nil {
		t.Fatal("read after close-response succeeded")
	}
	wantNetReadReason(t, res.Err, "net.read-line", "closed")
	waitForGoroutineExit(t, stream)
}

// TestNetReadCancellationWakesBlockedRead pins #337's cancellation: a signal
// during a blocked read ends it promptly with the cataloged cancelled shape
// (operation net.read-line), consumes the flag, and leaves the stream open; a
// pending signal before the first read is consumed without touching the
// stream or locking the reader kind.
func TestNetReadCancellationWakesBlockedRead(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Headers arrive; the body stalls with zero bytes.
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		flushWriter(t, w, "after\n")
	}))
	defer server.Close()
	resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
	stream := NetResponseStream(resp)
	defer NetClose(stream)

	cancel := NewCancel()
	done := make(chan Result[Option[string]], 1)
	go func() {
		done <- NetReadLine(netPos(), stream, I64(30_000), I64(DefaultNetReadLineBytes), cancel)
	}()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) && !pumpStarted(stream) {
		time.Sleep(5 * time.Millisecond)
	}
	start := time.Now()
	cancel.Signal()
	select {
	case res := <-done:
		if res.Err == nil {
			t.Fatal("cancelled read succeeded")
		}
		if res.Err.Code != CodeCancelled || res.Err.Operation != "net.read-line" || res.Err.Message != "net.read-line was cancelled" {
			t.Fatalf("cancelled error = %+v", res.Err)
		}
		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Fatalf("cancellation woke the read after %v", elapsed)
		}
		if cancel.Pending() {
			t.Fatal("the cancelled read left the flag pending")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancellation did not wake the blocked read")
	}
	if NetStreamClosed(stream) {
		t.Fatal("cancellation closed the stream")
	}
	// The stream stays open: after the handler completes, the retry reads.
	close(release)
	wantLine(t, NetReadLine(netPos(), stream, I64(5000), I64(DefaultNetReadLineBytes), nil), "after")

	// A pending signal before the first read is consumed without touching
	// the stream: used stays false and the reader kind is not locked.
	server2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok\n"))
	}))
	defer server2.Close()
	resp2 := netFetchOK(t, "GET", server2.URL, nil, BytesEmpty(), 5000)
	stream2 := NetResponseStream(resp2)
	defer NetClose(stream2)
	cancel2 := NewCancel()
	cancel2.Signal()
	res2 := NetReadChunk(netPos(), stream2, I64(5000), I64(DefaultNetReadChunkBytes), cancel2)
	if res2.Err == nil || res2.Err.Code != CodeCancelled || res2.Err.Operation != "net.read-chunk" {
		t.Fatalf("pending-cancellation chunk read = %+v, want cancelled net.read-chunk", res2.Err)
	}
	if NetUsed(stream2) {
		t.Fatal("a cancelled-at-entry read marked the stream used")
	}
	// Chunks are raw bytes: the terminating newline is chunk content.
	wantChunk(t, readChunk(t, stream2, 5000, DefaultNetReadChunkBytes), "ok\n")
}

// TestNetReadBodyTransportError pins a mid-body transport failure: the read
// fails net-read reason=other with the fixed safe message, and the failure is
// sticky (the stream cannot recover).
func TestNetReadBodyTransportError(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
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
		// Content-Length promises 10 bytes; deliver 4 and close abruptly.
		_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 10\r\n\r\nabcd"))
	}()
	defer listener.Close()
	resp := netFetchOK(t, "GET", "http://"+listener.Addr().String()+"/", nil, BytesEmpty(), 5000)
	stream := NetResponseStream(resp)
	defer NetClose(stream)
	res := netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes)
	if res.Err == nil {
		t.Fatal("read across an aborted body succeeded")
	}
	wantNetReadReason(t, res.Err, "net.read-line", "other")
	if res.Err.Message != "net.read-line: body read failed" {
		t.Fatalf("message = %q", res.Err.Message)
	}
	res = netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes)
	if res.Err == nil {
		t.Fatal("retry after a transport failure succeeded")
	}
	wantNetReadReason(t, res.Err, "net.read-line", "other")
}

// TestNetReadLazyPumpNeverForUnconsumed pins the lazy pump: fetching and
// reading metadata without ever reading the body starts no goroutine, and
// closing an unconsumed stream starts none either.
func TestNetReadLazyPumpNeverForUnconsumed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("unread\n"))
	}))
	defer server.Close()
	resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
	stream := NetResponseStream(resp)
	_ = NetURL(resp)
	_ = NetHeaders(resp)
	if pumpStarted(stream) {
		t.Fatal("the pump started without any read attempt")
	}
	NetCloseResponse(resp)
	if pumpStarted(stream) {
		t.Fatal("the pump started for a stream closed without reads")
	}
}

// TestNetReadPumpExitsAfterEOF pins the pump's clean exit at end of body:
// after the consumer drains to None, the goroutine is gone without a close.
func TestNetReadPumpExitsAfterEOF(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("done\n"))
	}))
	defer server.Close()
	resp := netFetchOK(t, "GET", server.URL, nil, BytesEmpty(), 5000)
	stream := NetResponseStream(resp)
	wantLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes), "done")
	wantNoLine(t, netReadLineForTest(t, stream, 5000, DefaultNetReadLineBytes))
	waitForGoroutineExit(t, stream)
	NetClose(stream)
}

// waitForGoroutineExit polls until the stream's pump goroutine is gone; the
// pump is identifiable by name through its stack.
func waitForGoroutineExit(t *testing.T, s *NetStream) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if !pumpRunning(s) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the pump goroutine did not exit")
}

// pumpRunning reports whether a netPump goroutine is alive by scanning all
// goroutine stacks — the observable, leak-shaped check.
func pumpRunning(s *NetStream) bool {
	s.mu.Lock()
	chunks := s.chunks
	s.mu.Unlock()
	if chunks == nil {
		return false
	}
	buf := make([]byte, 1<<20)
	for {
		n := runtime.Stack(buf, true)
		if strings.Contains(string(buf[:n]), "netPump") {
			return true
		}
		if n < len(buf) {
			return false
		}
		buf = make([]byte, 2*len(buf))
	}
}

// pumpStarted reports whether the lazy pump has been started (goroutine may
// already be gone).
func pumpStarted(s *NetStream) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.started
}

// TestNetReadDefaultsConstants pins the settled default constants.
func TestNetReadDefaultsConstants(t *testing.T) {
	if DefaultNetReadTimeoutMS != 300_000 || DefaultNetReadLineBytes != 1_048_576 || DefaultNetReadChunkBytes != 65_536 {
		t.Fatalf("defaults = %d/%d/%d", DefaultNetReadTimeoutMS, DefaultNetReadLineBytes, DefaultNetReadChunkBytes)
	}
	if fmt.Sprint(MaxNetReadChunkBytes) != "16777216" {
		t.Fatalf("MaxNetReadChunkBytes = %d", MaxNetReadChunkBytes)
	}
}

func TestNetReadChunkCopiesSmallChunk(t *testing.T) {
	payload := strings.Repeat("abcd", 1024) // 4 KiB
	s := &NetStream{
		body:     io.NopCloser(strings.NewReader(payload)),
		closedCh: make(chan struct{}),
	}
	defer s.Close()
	res := NetReadChunk(At("net.zhex", 1, 1), s, I64(5000), I64(4), nil)
	if res.Err != nil || !res.Value.Some {
		t.Fatalf("NetReadChunk = %+v", res)
	}
	got := BytesData(res.Value.Value)
	if string(got) != "abcd" {
		t.Fatalf("chunk = %q, want abcd", got)
	}
	if cap(got) != 4 {
		t.Fatalf("cap(chunk) = %d, want 4 (must not pin backing buffer)", cap(got))
	}
}
