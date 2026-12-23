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
					err = NetReadChunk(Pos{}, s, I64(2), I64(5000), nil).Err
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
