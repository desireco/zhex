package main

import (
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestInteractiveReplSignalCancelsSleep pins #334 in the interactive REPL,
// where program reads stay synchronous (the editor owns the terminal) but
// waits still see the entry's cancellation: a Ctrl-C key (SIGINT from the
// cooked terminal the editor hands back for entry execution) or an external
// SIGTERM wakes a program's duration.sleep with the cancelled Result, a
// caught cancellation keeps the session alive, and an unhandled one reports
// and the session still survives. Each word's own marker line proves the
// entry is executing before the signal, because the REPL installs its
// handler only around entry execution (a signal at the idle prompt keeps the
// default disposition).
func TestInteractiveReplSignalCancelsSleep(t *testing.T) {
	s := startSignalsPTY(t)
	define := func(lines ...string) {
		t.Helper()
		s.send(t, lines[0]+"\r")
		for _, line := range lines[1:] {
			s.send(t, line+"\r")
		}
		s.send(t, "\r")
		// the entry runs once the blank line lands; the top-level prompt
		// (not a continuation `....> `) returns when it has finished
		s.until(t, "\x1b[?2004hzhex> ")
	}
	define("word nap() -> Unit",
		"print(\"sleeping\")",
		"duration.sleep(duration.from-milliseconds(5000)) catch problem",
		"print(\"caught:\" + error.code(problem))")
	s.send(t, "nap()\r")
	s.until(t, "\x1b[?2004lsleeping\r\n")
	start := time.Now()
	s.send(t, "\x03")
	s.until(t, "caught:cancelled\r\n")
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("Ctrl-C took %v to interrupt the sleep", elapsed)
	}
	s.until(t, "\x1b[?2004hzhex> ")
	if s.cmd.ProcessState != nil {
		t.Fatal("the REPL exited after a caught sleep cancellation")
	}
	s.send(t, "print(\"alive\")\r")
	got := s.until(t, "\x1b[?2004hzhex> ")
	if !strings.Contains(got, "alive\r\n") {
		t.Fatalf("the entry after a cancelled sleep did not run: %q", got)
	}

	// an unhandled cancellation reports and the session still survives
	define("word nod() -> Unit",
		"print(\"napping\")",
		"duration.sleep(duration.from-milliseconds(5000)) try")
	s.send(t, "nod() try\r")
	s.until(t, "\x1b[?2004lnapping\r\n")
	if err := s.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	s.until(t, "duration.sleep was cancelled")
	s.until(t, "\x1b[?2004hzhex> ")
	if s.cmd.ProcessState != nil {
		t.Fatal("the REPL exited after an unhandled sleep cancellation")
	}
	s.send(t, "print(\"still-alive\")\r")
	got = s.until(t, "\x1b[?2004hzhex> ")
	if !strings.Contains(got, "still-alive\r\n") {
		t.Fatalf("the entry after an unhandled cancellation did not run: %q", got)
	}
	s.send(t, "\x04")
	if err := s.cmd.Wait(); err != nil {
		t.Fatal(err)
	}
}
