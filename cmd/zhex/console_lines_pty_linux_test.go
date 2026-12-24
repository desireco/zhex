package main

import (
	"strings"
	"testing"
)

// TestInteractiveReplConsoleLinesEndsAtCtrlD: typed lines feed the loop, Ctrl-D
// ends it, and the session goes on to read the next entry, more than once.
func TestInteractiveReplConsoleLinesEndsAtCtrlD(t *testing.T) {
	s := startSignalsPTY(t)
	s.send(t, "word echo() -> Unit\rprint(\"ready\")\rfor line in console.lines()\rprint(\"got:\" + line)\r\r")
	s.until(t, "zhex> ")
	for _, word := range []string{"console.lines", "read-line"} {
		// A program's read enables bracketed paste once the terminal is raw,
		// so what is sent after that reaches the read.
		if word == "console.lines" {
			s.send(t, "echo()\r")
			s.until(t, "ready\r\n")
			s.until(t, "\x1b[?2004h")
			s.send(t, "typed\r")
			s.until(t, "got:typed\r\n")
			s.until(t, "\x1b[?2004h")
		} else {
			s.send(t, "let x = read-line(\"wait> \") catch \"ended\"\r")
			s.until(t, "wait> \x1b[?2004h")
		}
		s.send(t, "\x04")
		s.until(t, "zhex> ")
		s.send(t, "print(\"alive\")\r")
		if got := s.until(t, "zhex> "); !strings.Contains(got, "alive\r\n") {
			t.Fatalf("after Ctrl-D in %s: %q", word, got)
		}
	}
	s.send(t, "\x04")
	if err := s.cmd.Wait(); err != nil {
		t.Fatal(err)
	}
}
