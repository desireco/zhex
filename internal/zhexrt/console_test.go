package zhexrt

import (
	"bufio"
	"os"
	"strings"
	"testing"
)

// captureFile redirects one of the process streams to a temp file and
// returns a reader for what was written.
func captureFile(t *testing.T, which string) func() string {
	t.Helper()
	old := os.Stdout
	if which == "stderr" {
		old = os.Stderr
	}
	f, err := os.CreateTemp(t.TempDir(), which)
	if err != nil {
		t.Fatal(err)
	}
	if which == "stderr" {
		os.Stderr = f
	} else {
		os.Stdout = f
	}
	t.Cleanup(func() {
		if which == "stderr" {
			os.Stderr = old
		} else {
			os.Stdout = old
		}
		_ = f.Close()
	})
	return func() string {
		_ = f.Sync()
		b, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
}

// TestConsoleWriteFailureIsConsoleOutput pins the hard diagnostic for a
// failed stdout write: code console-output, operation console.write, the
// same message print produces — and print keeps its own operation name.
func TestConsoleWriteFailureIsConsoleOutput(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func()
		want string
	}{
		{"console.write", func() { ConsoleWrite(At("f.zhex", 2, 5), "abc") }, "console.write"},
		{"print", func() { Print(At("f.zhex", 2, 5), "abc") }, "print"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			outR, outW, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := outR.Close(); err != nil {
				t.Fatal(err)
			}
			old := os.Stdout
			os.Stdout = outW
			t.Cleanup(func() { os.Stdout = old; _ = outW.Close() })
			var raised *Error
			func() {
				defer func() {
					if r := recover(); r != nil {
						e, ok := r.(*Error)
						if !ok {
							panic(r)
						}
						raised = e
					}
				}()
				tc.call()
			}()
			if raised == nil {
				t.Fatalf("%s on a broken stdout did not fail", tc.name)
			}
			if raised.Code != "console-output" || raised.Operation != tc.want {
				t.Fatalf("error = %s/%s, want console-output/%s", raised.Code, raised.Operation, tc.want)
			}
			if !strings.HasPrefix(raised.Message, "console output failed: ") {
				t.Fatalf("message = %q, want the console output failed shape", raised.Message)
			}
		})
	}
}

// TestConsoleWritePromptHandshakeWithReadLine pins the flush contract end to
// end: a console.write prompt is on stdout before read-line consumes its
// input.
func TestConsoleWritePromptHandshakeWithReadLine(t *testing.T) {
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldIn, oldPump, oldCancel := stdin, stdinPump, activeCancel
	stdin = bufio.NewReader(inR)
	stdinPump = nil
	activeCancel = nil
	oldOut := os.Stdout
	os.Stdout = outW
	t.Cleanup(func() {
		os.Stdout = oldOut
		activeCancel = oldCancel
		stdinPump = oldPump
		stdin = oldIn
		_ = outR.Close()
		_ = outW.Close()
		_ = inR.Close()
		_ = inW.Close()
	})
	go func() {
		// Answer stdin only after the prompt bytes are visible on stdout.
		seen := ""
		buf := make([]byte, 64)
		for !strings.Contains(seen, "name> ") {
			n, err := outR.Read(buf)
			if err != nil {
				return
			}
			seen += string(buf[:n])
		}
		_, _ = inW.WriteString("Ada\n")
	}()
	ConsoleWrite(At("f.zhex", 1, 1), "name> ")
	res := ReadLine(At("f.zhex", 1, 1), "")
	if res.Err != nil {
		t.Fatalf("read-line failed: %v", res.Err)
	}
	if res.Value != "Ada" {
		t.Fatalf("read-line = %q, want Ada", res.Value)
	}
}
