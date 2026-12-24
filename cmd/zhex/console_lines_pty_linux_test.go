package main

import (
	"strings"
	"testing"
)

// TestInteractiveReplConsoleLinesEndsAtCtrlD: typed lines feed the loop, Ctrl-D
// ends it, and the session goes on to read the next entry, more than once.
func TestInteractiveReplConsoleLinesEndsAtCtrlD(t *testing.T) {
	s := startSignalsPTY(t)
	for _, word := range []string{"console.lines", "read-line"} {
		if word == "console.lines" {
			s.send(t, "for line in console.lines()\rprint(\"got:\" + line)\r\r")
		} else {
			s.send(t, "let x = read-line(\"wait> \") catch \"ended\"\r")
		}
		// The program's read enters bracketed-paste mode on an empty prompt.
		if word == "console.lines" {
			s.until(t, "\x1b[?2004h")
			s.until(t, "\x1b[?2004l")
			s.until(t, "\x1b[?2004h")
			s.send(t, "typed\r")
			s.until(t, "got:typed\r\n")
			s.until(t, "\x1b[?2004h")
		} else {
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
