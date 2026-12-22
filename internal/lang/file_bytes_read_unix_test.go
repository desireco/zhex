//go:build unix

package lang

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// TestFileReadBytesPipeBoundary proves the bound is io.LimitReader's, not
// Stat().Size(): a FIFO reports a zero size, yet content under the bound
// reads whole and one byte over the bound fails too-large, with no hang.
func TestFileReadBytesPipeBoundary(t *testing.T) {
	for _, tc := range []struct {
		name    string
		payload []byte
		want    string
	}{
		{"under the bound", bytes.Repeat([]byte{0xFF, 0x00}, 1500), "3000\n"},
		{"the exact bound", bytes.Repeat([]byte("x"), 4096), "4096\n"},
		{"one byte over the bound", bytes.Repeat([]byte("y"), 4097), "file-read\ntoo-large\n0\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fifo := filepath.Join(t.TempDir(), "pipe")
			if err := unix.Mkfifo(fifo, 0o600); err != nil {
				t.Skipf("cannot create a FIFO: %v", err)
			}
			if info, err := os.Stat(fifo); err != nil || info.Size() != 0 {
				t.Fatalf("the premise is a zero-size FIFO: %v %v", info, err)
			}
			// The writer starts first: opening a FIFO for reading blocks
			// until a writer opens it, and vice versa.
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
			source := "let b = file.read-bytes(" + zhexString(fifo) + ", 4096) catch problem\n" +
				"    print(error.code(problem))\n" +
				"    print(error.detail(problem, \"reason\"))\n" +
				"    bytes.empty()\n" +
				"print(bytes.length(b))\n"
			type outcome struct {
				out string
				err error
			}
			done := make(chan outcome, 1)
			go func() {
				var out strings.Builder
				err := Run("pipe.zhex", source, strings.NewReader(""), &out)
				done <- outcome{out.String(), err}
			}()
			var got outcome
			select {
			case got = <-done:
			case <-time.After(30 * time.Second):
				t.Fatal("file.read-bytes hung on the FIFO")
			}
			// The run's own error comes first: a program that never opened
			// the FIFO leaves the writer blocked in its open.
			if got.err != nil {
				t.Fatal(got.err)
			}
			if err := <-writerDone; err != nil {
				t.Fatalf("the FIFO writer failed: %v", err)
			}
			if got.out != tc.want {
				t.Fatalf("got %q, want %q", got.out, tc.want)
			}
		})
	}
}

// TestFileReadChunkPipeReturnsAvailableBytes pins the "next available"
// contract on a pipe: a chunk may be shorter than max-bytes, and the
// reader never blocks to fill one; the closed pipe is a sticky None.
func TestFileReadChunkPipeReturnsAvailableBytes(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "pipe")
	if err := unix.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("cannot create a FIFO: %v", err)
	}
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
	source := "word is-none(c: Option<Bytes>) -> Bool\n" +
		"    match c\n" +
		"        case Option.Some(chunk)\n" +
		"            false\n" +
		"        case Option.None\n" +
		"            true\n" +
		"\n" +
		"let f = file.open-bytes(" + zhexString(fifo) + ") try\n" +
		"match file.read-chunk(f, 65536) try\n" +
		"    case Option.Some(chunk)\n" +
		"        print(bytes.to-utf8(chunk) try)\n" +
		"    case Option.None\n" +
		"        print(\"none\")\n" +
		"print(is-none(file.read-chunk(f, 65536) try))\n" +
		"print(is-none(file.read-chunk(f, 65536) try))\n" +
		"file.close(f)\n"
	type outcome struct {
		out string
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		var out strings.Builder
		err := Run("pipe.zhex", source, strings.NewReader(""), &out)
		done <- outcome{out.String(), err}
	}()
	var got outcome
	select {
	case got = <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("file.read-chunk blocked to fill a chunk")
	}
	if got.err != nil {
		t.Fatal(got.err)
	}
	if err := <-writerDone; err != nil {
		t.Fatalf("the FIFO writer failed: %v", err)
	}
	if got.err != nil {
		t.Fatal(got.err)
	}
	if want := "first\ntrue\ntrue\n"; got.out != want {
		t.Fatalf("got %q, want %q", got.out, want)
	}
}
