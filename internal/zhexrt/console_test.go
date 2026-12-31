package zhexrt

import (
	"bufio"
	"os"
	"strings"
	"sync"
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
		{"read-line prompt", func() { _ = ReadLine(At("f.zhex", 2, 5), "prompt> ") }, "read-line"},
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

func TestConsoleReadAll(t *testing.T) {
	installTestStdin(t, strings.NewReader("a\nb\r\n"))
	pos := At("f.zhex", 2, 3)
	res := ConsoleReadAll(pos)
	if res.Err != nil || res.Value != "a\nb\r\n" {
		t.Fatalf("read-all = %q / %v", res.Value, res.Err)
	}
	next := ReadLine(pos, "")
	if next.Err == nil || next.Err.Code != "console-input" || next.Err.Details["reason"] != "end-of-file" {
		t.Fatalf("read-line after read-all = %v, want console-input end-of-file", next.Err)
	}
	again := ConsoleReadAll(pos)
	if again.Err != nil || again.Value != "" {
		t.Fatalf("second read-all = %q / %v, want empty", again.Value, again.Err)
	}

	installTestStdin(t, strings.NewReader("ok\xff"))
	bad := ConsoleReadAll(pos)
	if bad.Err == nil || bad.Err.Code != "console-utf8" || bad.Err.Message != "console input is not valid UTF-8" {
		t.Fatalf("invalid UTF-8 = %+v", bad.Err)
	}

	c := installTestStdin(t, strings.NewReader("kept\n"))
	c.Signal()
	cancelled := ConsoleReadAll(pos)
	if cancelled.Err == nil || cancelled.Err.Code != "cancelled" || cancelled.Err.Operation != "console.read-all" || cancelled.Err.Message != "console.read-all was cancelled" {
		t.Fatalf("cancelled = %v", cancelled.Err)
	}
	line := ReadLine(pos, "")
	if line.Err != nil || line.Value != "kept" {
		t.Fatalf("read-line after cancelled read-all = %q / %v", line.Value, line.Err)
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

func TestConsolePrintZeroAllocAndConcurrent(t *testing.T) {
	pos := At("f.zhex", 1, 1)
	readOut := captureFile(t, "stdout")
	readErr := captureFile(t, "stderr")

	Print(pos, "hello")
	PrintInt(pos, I64(-42))
	PrintInt(pos, Max)
	PrintBool(pos, true)
	PrintBool(pos, false)
	ConsoleErr("warn")

	wantOut := "hello\n-42\n170141183460469231731687303715884105727\ntrue\nfalse\n"
	if got := readOut(); got != wantOut {
		t.Fatalf("stdout = %q, want %q", got, wantOut)
	}
	if got := readErr(); got != "warn\n" {
		t.Fatalf("stderr = %q, want %q", got, "warn\n")
	}

	// Steady-state Print, PrintInt (int64), PrintBool, ConsoleErr allocate 0 times.
	devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = devNull, devNull
	t.Cleanup(func() {
		os.Stdout, os.Stderr = oldOut, oldErr
		_ = devNull.Close()
	})

	// Warm up scratch buffer once.
	Print(pos, "warmup line")
	PrintInt(pos, I64(123456789))
	PrintBool(pos, true)
	ConsoleErr("warmup err")

	if allocs := testing.AllocsPerRun(100, func() {
		Print(pos, "hello world")
	}); allocs != 0 {
		t.Fatalf("Print allocated %v times, want 0", allocs)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		PrintInt(pos, I64(123456789))
	}); allocs != 0 {
		t.Fatalf("PrintInt(64-bit) allocated %v times, want 0", allocs)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		PrintBool(pos, true)
	}); allocs != 0 {
		t.Fatalf("PrintBool allocated %v times, want 0", allocs)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		ConsoleErr("stderr line")
	}); allocs != 0 {
		t.Fatalf("ConsoleErr allocated %v times, want 0", allocs)
	}

	// Concurrent Print / PrintInt / ConsoleErr must be data-race-free.
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				Print(pos, "concurrent line")
				PrintInt(pos, I64(int64(id*1000+i)))
				ConsoleErr("concurrent err")
			}
		}(g)
	}
	wg.Wait()
}

func BenchmarkConsolePrint(b *testing.B) {
	devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		b.Fatal(err)
	}
	oldOut := os.Stdout
	os.Stdout = devNull
	b.Cleanup(func() {
		os.Stdout = oldOut
		_ = devNull.Close()
	})
	pos := At("bench.zhex", 1, 1)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Print(pos, "hello world from zhex benchmark")
	}
}

func BenchmarkConsolePrintInt(b *testing.B) {
	devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		b.Fatal(err)
	}
	oldOut := os.Stdout
	os.Stdout = devNull
	b.Cleanup(func() {
		os.Stdout = oldOut
		_ = devNull.Close()
	})
	pos := At("bench.zhex", 1, 1)
	v := I64(123456789)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		PrintInt(pos, v)
	}
}
