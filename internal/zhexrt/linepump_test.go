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

func TestLinePumpCallerFastPathAndCancellation(t *testing.T) {
	// Buffered lines serve directly on the caller goroutine without starting
	// the worker goroutine or allocating channels/requests (only 1 alloc for
	// the returned string copy of a non-empty line, 0 when pre-buffered).
	p := newLinePump(strings.NewReader(""), -1)
	defer p.Close()
	p.buf = []byte("first\nsecond\n")

	line, err, cancelled := p.ReadLine(nil)
	if err != nil || cancelled || line != "first\n" {
		t.Fatalf("first = (%q, %v, %v)", line, err, cancelled)
	}
	// Cancellation pending still wins over buffered input.
	cancel := NewCancel()
	cancel.Signal()
	line, err, cancelled = p.ReadLine(cancel)
	if !cancelled || err != nil || line != "" {
		t.Fatalf("pending cancel = (%q, %v, %v), want cancelled", line, err, cancelled)
	}
	cancel.Consume()
	line, err, cancelled = p.ReadLine(cancel)
	if err != nil || cancelled || line != "second\n" {
		t.Fatalf("second = (%q, %v, %v)", line, err, cancelled)
	}

	// Verify blocking Ctrl-C cancellation still preserves stream order on a
	// pollable pipe and reuses the persistent 32 KiB scratch buffer.
	if !stdinPollSupported() {
		return
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	pipePump := newLinePump(r, int(r.Fd()))
	defer pipePump.Close()

	c := NewCancel()
	go func() {
		time.Sleep(15 * time.Millisecond)
		c.Signal()
	}()
	_, _, cancelled = pipePump.ReadLine(c)
	if !cancelled {
		t.Fatalf("expected cancellation while waiting on empty pipe")
	}
	c.Consume()

	// Write many lines in one batch so the worker fills p.buf once and the
	// caller drains the rest via the fast path.
	var sb strings.Builder
	for i := 0; i < 1000; i++ {
		sb.WriteString("line-payload-for-fast-path\n")
	}
	go func() {
		_, _ = w.WriteString(sb.String())
		_ = w.Close()
	}()
	for i := 0; i < 1000; i++ {
		got, err, cancelled := pipePump.ReadLine(c)
		if err != nil || cancelled || got != "line-payload-for-fast-path\n" {
			t.Fatalf("line %d = (%q, %v, %v)", i, got, err, cancelled)
		}
	}
	got, err, cancelled := pipePump.ReadLine(c)
	if cancelled || got != "" || err == nil {
		t.Fatalf("eof = (%q, %v, %v), want io.EOF", got, err, cancelled)
	}
	if len(pipePump.scratch) != pumpReadChunk {
		t.Fatalf("scratch len = %d, want %d", len(pipePump.scratch), pumpReadChunk)
	}
}
