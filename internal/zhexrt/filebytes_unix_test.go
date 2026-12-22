//go:build unix

package zhexrt

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// TestFileReadBytesFifoUsesLimitReader proves the bound comes from
// io.LimitReader(f, max+1) and never from Stat().Size(): a FIFO reports a
// zero size, yet content under the bound reads whole, the exact bound
// succeeds, and one byte over the bound fails too-large — with no hang.
func TestFileReadBytesFifoUsesLimitReader(t *testing.T) {
	pos := At("f.zhex", 1, 1)
	for _, tc := range []struct {
		name     string
		payload  []byte
		max      int64
		tooLarge bool
	}{
		{"under the bound", bytes.Repeat([]byte{0xFF, 0x00}, 1500), 4096, false},
		{"exact bound", bytes.Repeat([]byte("x"), 4096), 4096, false},
		{"one byte over the bound", bytes.Repeat([]byte("y"), 4097), 4096, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fifo := filepath.Join(t.TempDir(), "pipe")
			if err := unix.Mkfifo(fifo, 0o600); err != nil {
				t.Skipf("cannot create a FIFO: %v", err)
			}
			if info, err := os.Stat(fifo); err != nil || info.Size() != 0 {
				t.Fatalf("the premise is a zero-size FIFO: %v %v", info, err)
			}
			writerDone := make(chan error, 1)
			go func() {
				w, err := os.OpenFile(fifo, os.O_WRONLY, 0)
				if err != nil {
					writerDone <- err
					return
				}
				_, err = w.Write(tc.payload)
				if cerr := w.Close(); err == nil {
					err = cerr
				}
				writerDone <- err
			}()
			done := make(chan Result[Bytes], 1)
			go func() { done <- FileReadBytes(pos, fifo, I64(tc.max)) }()
			var res Result[Bytes]
			select {
			case res = <-done:
			case <-time.After(30 * time.Second):
				t.Fatal("file.read-bytes hung on the FIFO")
			}
			if res.Err != nil && res.Err.Details["reason"] != "too-large" {
				t.Fatalf("FIFO read: %v", res.Err) // never opened the FIFO: the writer stays blocked
			}
			if err := <-writerDone; err != nil {
				t.Fatalf("the FIFO writer failed: %v", err)
			}
			if tc.tooLarge {
				wantFileFailure(t, res.Err, "file-read", "too-large", `file "`+fifo+`" exceeds 4096 bytes`)
				return
			}
			if res.Err != nil || !bytes.Equal(res.Value.data, tc.payload) {
				t.Fatalf("FIFO read: %v len %d, want %d bytes", res.Err, len(res.Value.data), len(tc.payload))
			}
		})
	}
}

// TestFileReadChunkFifoReturnsAvailableBytes pins the "next available"
// contract on a pipe: a chunk may be shorter than max-bytes, and the
// reader never blocks to fill one.
func TestFileReadChunkFifoReturnsAvailableBytes(t *testing.T) {
	pos := At("f.zhex", 1, 1)
	fifo := filepath.Join(t.TempDir(), "pipe")
	if err := unix.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("cannot create a FIFO: %v", err)
	}
	// The writer starts first: opening a FIFO for reading blocks until a
	// writer opens it, and vice versa.
	writerDone := make(chan error, 1)
	go func() {
		w, err := os.OpenFile(fifo, os.O_WRONLY, 0)
		if err != nil {
			writerDone <- err
			return
		}
		_, err = w.Write([]byte("first"))
		if cerr := w.Close(); err == nil {
			err = cerr
		}
		writerDone <- err
	}()
	f := FileOpenBytes(pos, fifo)
	if f.Err != nil {
		t.Fatalf("open-bytes: %v", f.Err) // never opened the FIFO: the writer stays blocked
	}
	defer FileClose(f.Value)
	done := make(chan Result[Option[Bytes]], 1)
	go func() { done <- FileReadChunk(pos, f.Value, I64(65536)) }()
	var res Result[Option[Bytes]]
	select {
	case res = <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("file.read-chunk blocked to fill a chunk")
	}
	if err := <-writerDone; err != nil {
		t.Fatalf("the FIFO writer failed: %v", err)
	}
	if res.Err != nil || !res.Value.Some || !bytes.Equal(res.Value.Value.data, []byte("first")) {
		t.Fatalf("short chunk on a pipe: %+v %v", res.Value, res.Err)
	}
	// End of pipe is end of file: None, sticky.
	for i := 0; i < 2; i++ {
		if res := FileReadChunk(pos, f.Value, I64(65536)); res.Err != nil || res.Value.Some {
			t.Fatalf("closed pipe read #%d: %+v %v", i, res.Value, res.Err)
		}
	}
}
