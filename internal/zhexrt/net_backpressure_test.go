package zhexrt

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A read takes from the queue only what it needs, so a slow consumer holds
// the sender back instead of buffering the whole body.
func TestNetReadsBufferOnlyWhatTheCallNeeds(t *testing.T) {
	block := bytes.Repeat([]byte("x\n"), 32<<10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i < 256; i++ {
			if _, err := w.Write(block); err != nil {
				return
			}
		}
	}))
	defer server.Close()
	for _, mode := range []string{"chunk", "line"} {
		t.Run(mode, func(t *testing.T) {
			fetch := NetFetch(Pos{}, "GET", server.URL, nil, BytesEmpty(), I64(10_000), nil)
			if fetch.Err != nil {
				t.Fatal(fetch.Err)
			}
			defer NetCloseResponse(fetch.Value)
			s := NetResponseStream(fetch.Value)
			read := func() {
				var err *Error
				if mode == "chunk" {
					err = NetReadChunk(Pos{}, s, I64(5000), I64(2), nil).Err
				} else {
					err = NetReadLine(Pos{}, s, I64(5000), I64(100), nil).Err
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			read()
			for i := 0; i < 20; i++ {
				waitFor(t, func() bool { return len(s.chunks) == cap(s.chunks) }, "a full queue")
				read()
				if len(s.buf) > 2*netPumpBlockSize {
					t.Fatalf("call %d left %d bytes buffered", i, len(s.buf))
				}
			}
		})
	}
}

// A line read remembers how far it has searched, so a long line arriving in
// many blocks is scanned once rather than once per block.
func TestNetReadLineSearchesEachByteOnce(t *testing.T) {
	rest := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("part"))
		w.(http.Flusher).Flush()
		<-rest
		_, _ = w.Write([]byte("ial\ntwo\nthree\n"))
	}))
	defer server.Close()
	fetch := NetFetch(Pos{}, "GET", server.URL, nil, BytesEmpty(), I64(10_000), nil)
	if fetch.Err != nil {
		t.Fatal(fetch.Err)
	}
	defer NetCloseResponse(fetch.Value)
	s := NetResponseStream(fetch.Value)
	// The partial line is in the first block; the read then stalls on the rest.
	res := NetReadLine(Pos{}, s, I64(500), I64(100), nil)
	close(rest)
	if res.Err == nil || res.Err.Details["reason"] != "timeout" {
		t.Fatalf("got %q / %v, want a timeout", res.Value.Value, res.Err)
	}
	if s.scan != len(s.buf) || s.scan != 4 {
		t.Fatalf("searched %d of %d buffered bytes, want all 4", s.scan, len(s.buf))
	}
	for _, want := range []string{"partial", "two", "three"} {
		res := NetReadLine(Pos{}, s, I64(5000), I64(100), nil)
		if res.Err != nil || res.Value.Value != want {
			t.Fatalf("got %q / %v, want %q", res.Value.Value, res.Err, want)
		}
		if s.scan != 0 {
			t.Fatalf("scan offset %d left after consuming a line", s.scan)
		}
	}
}
