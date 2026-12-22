package lang

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// syncBuffer is a concurrency-safe writer that reports whether Flush ran.
type syncBuffer struct {
	mu       sync.Mutex
	buf      bytes.Buffer
	flushes  int
	shortErr bool
}

func (w *syncBuffer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.shortErr {
		return 0, errors.New("output disconnected")
	}
	return w.buf.Write(p)
}

func (w *syncBuffer) Flush() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.flushes++
	return nil
}

func (w *syncBuffer) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

// TestConsoleWriteNoNewlineAndPrintMix pins console.write's raw text: no
// newline appended, exact UTF-8 bytes, mixing with print.
func TestConsoleWriteNoNewlineAndPrintMix(t *testing.T) {
	out, err := runFile(t, "console.write(\"a\")\nconsole.write(\"b\")\nprint(\"c\")\nconsole.write(\"é𝄞\")\n")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out != "abc\né𝄞" {
		t.Fatalf("stdout = %q, want %q", out, "abc\né𝄞")
	}
}

// TestConsoleWriteFlushesBeforeReadLine pins the flush contract: the prompt
// written with console.write reaches the output writer (through its Flush)
// before read-line reads its input.
func TestConsoleWriteFlushesBeforeReadLine(t *testing.T) {
	out := &syncBuffer{}
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer inR.Close()
	defer inW.Close()
	source := "console.write(\"name> \")\nlet name = read-line(\"\") try\nprint(name)\n"
	done := make(chan error, 1)
	go func() {
		done <- Run("f.zhex", source, inR, out)
	}()
	deadline := time.After(5 * time.Second)
	for out.String() != "name> " {
		select {
		case <-deadline:
			t.Fatalf("prompt never flushed before read-line (output %q, flushes %d)", out.String(), out.flushes)
		default:
			time.Sleep(time.Millisecond)
		}
	}
	if out.flushes == 0 {
		t.Fatal("console.write did not flush the output writer")
	}
	if _, err := inW.WriteString("Ada\n"); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if got := out.String(); got != "name> Ada\n" {
		t.Fatalf("output = %q, want %q", got, "name> Ada\n")
	}
}

// TestConsoleErrWriteNoNewlineFlushesAndUsesDiagnostics pins
// console.err-write: the diagnostics stream, no newline, flushed through a
// buffered diagnostics writer, separate from stdout.
func TestConsoleErrWriteNoNewlineFlushesAndUsesDiagnostics(t *testing.T) {
	var out, diag bytes.Buffer
	buffered := bufio.NewWriter(&diag)
	err := RunWithModulesOptions("f.zhex", "console.err-write(\"warn\")\nconsole.err-write(\" now\")\nprint(\"out\")\n", strings.NewReader(""), &out, RunOptions{Diagnostics: buffered}, nil)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	// No explicit flush: the word itself must have flushed its writes.
	if got := diag.String(); got != "warn now" {
		t.Fatalf("diagnostics = %q, want %q", got, "warn now")
	}
	if got := out.String(); got != "out\n" {
		t.Fatalf("stdout = %q, want %q", got, "out\n")
	}
}

// TestConsoleWriteFailureConsoleOutput pins the hard diagnostic for a
// failed stdout write: code console-output, operation console.write, and
// the same message shape print uses.
func TestConsoleWriteFailureConsoleOutput(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source string
		op     string
	}{
		{"console.write", "console.write(\"x\")\n", "console.write"},
		{"print", "print(\"x\")\n", "print"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := &syncBuffer{shortErr: true}
			err := Run("f.zhex", tc.source, strings.NewReader(""), out)
			if err == nil {
				t.Fatal("write to a failing output succeeded")
			}
			d, ok := err.(*diagnostic)
			if !ok {
				t.Fatalf("error is %T, want *diagnostic", err)
			}
			if d.code != CodeConsoleOutput || d.operation != tc.op {
				t.Fatalf("error = %s/%s, want console-output/%s", d.code, d.operation, tc.op)
			}
			if want := "console output failed: output disconnected"; d.message != want {
				t.Fatalf("message = %q, want %q", d.message, want)
			}
		})
	}
}

// TestConsoleWriteErrWriteSignaturesAndRejections pins the typed surface:
// one String argument, Unit result, partials work, wrong types fail.
func TestConsoleWriteErrWriteSignaturesAndRejections(t *testing.T) {
	out, err := runFile(t, "let w = console.write _\nlet e = console.err-write _\nw(\"a\")\ne(\"b\")\nlet u: Unit = console.write(\"c\")\n")
	if err != nil {
		t.Fatalf("partials failed: %v", err)
	}
	if out != "ac" {
		t.Fatalf("stdout = %q, want %q", out, "ac")
	}
	for _, tc := range []struct{ name, source, want string }{
		{"wrong arg type", "console.write(1)\n", "argument 1 of console.write requires type String, found Int"},
		{"missing arg", "console.write()\n", "console.write requires 1 argument, found 0"},
		{"err-write wrong type", "console.err-write(true)\n", "argument 1 of console.err-write requires type String, found Bool"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := runFile(t, tc.source)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}
