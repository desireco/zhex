package zhexrt

import (
	"os"
	"strings"
	"testing"
	"time"
)

// The polling pump searches each byte of a long line once, and starts over
// when the front of its buffer moves.
func TestLinePumpLongLines(t *testing.T) {
	if !stdinPollSupported() {
		t.Skip("no descriptor polling")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	pump := newLinePump(r, int(r.Fd()))
	defer pump.Close()

	// 8 MiB took 2.9 seconds when every read searched the whole line.
	long := strings.Repeat("x", 32<<20)
	go func() {
		defer w.Close()
		_, _ = w.WriteString("a\n" + long + "\nb\n\ntail")
	}()
	started := time.Now()
	for i, want := range []string{"a\n", long + "\n", "b\n", "\n", "tail"} {
		line, _, cancelled := pump.ReadLine(nil)
		if cancelled || line != want {
			t.Fatalf("line %d: got %d bytes, want %d", i, len(line), len(want))
		}
	}
	if took := time.Since(started); took > 20*time.Second {
		t.Fatalf("a long line took %v", took)
	}
}

// Bytes taken one at a time, and a line put back by an abandoned read, both
// move the buffer's front, so the next search starts from the beginning.
func TestLinePumpSearchRestartsWhenTheFrontMoves(t *testing.T) {
	p := newLinePump(strings.NewReader(""), -1)
	line := func() (pumpResult, bool) { return p.serveLocked(&pumpRequest{}) }
	p.buf = []byte("abc")
	if _, done := line(); done || p.scanned != 3 {
		t.Fatalf("partial line: scanned = %d", p.scanned)
	}
	if res, done := p.serveLocked(&pumpRequest{isByte: true}); !done || res.b != 'a' {
		t.Fatalf("byte read = %+v", res)
	}
	p.buf = append(p.buf, '\n')
	if res, done := line(); !done || res.line != "bc\n" {
		t.Fatalf("after a byte read: %+v", res)
	}
	p.buf = []byte("tail")
	line()
	p.requeueLocked(&pumpRequest{}, pumpResult{line: "back\n"})
	if res, done := line(); !done || res.line != "back\n" {
		t.Fatalf("after a put-back: %+v", res)
	}
}

func TestLinePumpBlockingReaderPrependsBufferedPrefix(t *testing.T) {
	p := newLinePump(strings.NewReader("world\nnext\n"), -1)
	defer p.Close()
	p.buf = []byte("hello ")
	line, err, cancelled := p.ReadLine(nil)
	if err != nil || cancelled || line != "hello world\n" {
		t.Fatalf("first line = %q err=%v cancelled=%v, want %q", line, err, cancelled, "hello world\n")
	}
	line, err, cancelled = p.ReadLine(nil)
	if err != nil || cancelled || line != "next\n" {
		t.Fatalf("second line = %q err=%v cancelled=%v, want %q", line, err, cancelled, "next\n")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.buf != nil {
		t.Fatalf("expected nil p.buf after drain, cap=%d", cap(p.buf))
	}
	if p.queue != nil {
		t.Fatalf("expected nil p.queue after drain, cap=%d", cap(p.queue))
	}
}
