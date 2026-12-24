package main

import (
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

const linesProgram = `word echo() -> Unit
    defer print("cleanup")
    for line in console.lines()
        print("got " + line)

echo()
print("end")
`

// TestRunSignalEndsConsoleLines: a signal during a blocked loop read ends the
// program with cancelled after its defers have run.
func TestRunSignalEndsConsoleLines(t *testing.T) {
	for _, sig := range []os.Signal{os.Interrupt, termSignal()} {
		file := writeZhex(t, t.TempDir(), "lines.zhex", linesProgram)
		p := startCancelProc(t, "run", file)
		p.write("a\n")
		waitForProcOutput(t, p.out, "got a\n")
		p.signal(sig)
		err := p.waitExit(10 * time.Second)
		if code := exitCode(err); code != 1 {
			t.Fatalf("exit = %d\n%s", code, p.diag.String())
		}
		if got, want := p.out.String(), "got a\ncleanup\n"; got != want {
			t.Fatalf("stdout = %q, want %q", got, want)
		}
		if got := p.diag.String(); !strings.Contains(got, "lines.zhex:3:5: console.lines was cancelled") {
			t.Fatalf("stderr = %q", got)
		}
	}
}

// TestRunConsoleLinesEndsAtEndOfInput: lines typed into an open pipe are
// handled as they arrive, and closing it ends the loop.
func TestRunConsoleLinesEndsAtEndOfInput(t *testing.T) {
	file := writeZhex(t, t.TempDir(), "lines.zhex", linesProgram)
	p := startCancelProc(t, "run", file)
	p.write("a\r\n")
	waitForProcOutput(t, p.out, "got a\n")
	p.write("b")
	if err := p.stdin.Close(); err != nil {
		t.Fatal(err)
	}
	if err := p.waitExit(10 * time.Second); err != nil {
		t.Fatalf("exit: %v\n%s", err, p.diag.String())
	}
	if got, want := p.out.String(), "got a\ngot b\ncleanup\nend\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

// TestReplPipedConsoleLines: the loop reads the lines piped after its entry,
// and SIGINT ends a blocked one while the session survives.
func TestReplPipedConsoleLines(t *testing.T) {
	p := startCancelProc(t, "repl")
	p.write("for line in console.lines()\n    print(\"got \" + line)\n\n")
	p.write("a\n")
	waitForProcOutput(t, p.out, "got a\n")
	p.signal(syscall.SIGINT)
	waitForProcOutput(t, p.diag, "console.lines was cancelled")
	p.write("print(\"alive\")\n")
	waitForProcOutput(t, p.out, "alive\n")
	p.write("for line in console.lines()\n    print(\"got \" + line)\n\nb\nc\n")
	if err := p.stdin.Close(); err != nil {
		t.Fatal(err)
	}
	if err := p.waitExit(10 * time.Second); err != nil {
		t.Fatalf("exit: %v\n%s", err, p.diag.String())
	}
	for _, want := range []string{"got b\n", "got c\n"} {
		if !strings.Contains(p.out.String(), want) {
			t.Fatalf("stdout = %q", p.out.String())
		}
	}
}

// TestRunSignalWithEndOfInputIsCancelled: Ctrl-C on a pipeline ends the input
// and signals the program at once; the cut-off input must not look complete.
func TestRunSignalWithEndOfInputIsCancelled(t *testing.T) {
	file := writeZhex(t, t.TempDir(), "lines.zhex", linesProgram)
	for i := 0; i < 5; i++ {
		p := startCancelProc(t, "run", file)
		p.write("a\n")
		waitForProcOutput(t, p.out, "got a\n")
		p.signal(os.Interrupt)
		if err := p.stdin.Close(); err != nil {
			t.Fatal(err)
		}
		if code := exitCode(p.waitExit(10 * time.Second)); code != 1 {
			t.Fatalf("exit = %d, want 1\nstdout %q\nstderr %s", code, p.out.String(), p.diag.String())
		}
		if got, want := p.out.String(), "got a\ncleanup\n"; got != want {
			t.Fatalf("stdout = %q, want %q", got, want)
		}
	}
}
