package main

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
)

func TestReplPTYSignalsHelper(t *testing.T) {
	if os.Getenv("ZHEX_REPL_PTY_SIGNALS_HELPER") != "1" {
		return
	}
	os.Exit(runWithSignals([]string{"repl"}, os.Stdin, os.Stdout, os.Stderr))
}

func startSignalsPTY(t *testing.T) *ptySession {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestReplPTYSignalsHelper$")
	cmd.Env = append(os.Environ(), "ZHEX_REPL_PTY_SIGNALS_HELPER=1", "TERM=xterm")
	tty, err := pty.Start(cmd)
	if err != nil {
		t.Fatal(err)
	}
	s := &ptySession{tty: tty, cmd: cmd, output: make(chan []byte, 32)}
	go func() {
		b := make([]byte, 1024)
		for {
			n, err := tty.Read(b)
			if n > 0 {
				data := append([]byte(nil), b[:n]...)
				s.output <- data
			}
			if err != nil {
				close(s.output)
				return
			}
		}
	}()
	t.Cleanup(func() {
		_ = tty.Close()
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	s.until(t, "zhex> ")
	return s
}

// TestInteractiveReplSignalCancelsBlockedProgramReadLine pins the interactive
// REPL contract: a signal during a blocked program read-line must not leave a
// second reader racing the editor for the terminal. The synchronous editor
// read returns the typed line, and the REPL prompt reads the next entry intact.
func TestInteractiveReplSignalCancelsBlockedProgramReadLine(t *testing.T) {
	s := startSignalsPTY(t)
	s.send(t, "let line = read-line(\"wait> \") try\r")
	// The entry source echoes the prompt text too; wait for the program's own
	// prompt, which enters bracketed-paste mode after writing it.
	s.until(t, "wait> \x1b[?2004h")
	if err := s.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	s.send(t, "hello\r")
	s.until(t, "zhex> ")
	s.send(t, "print(\"alive\")\r")
	got := s.until(t, "zhex> ")
	if !strings.Contains(got, "alive\r\n") {
		t.Fatalf("after signal, typed entry did not reach the REPL intact: %q", got)
	}
	s.send(t, "print(line)\r")
	got = s.until(t, "zhex> ")
	if !strings.Contains(got, "hello\r\n") {
		t.Fatalf("blocked program read did not keep the typed line: %q", got)
	}
	s.send(t, "\x04")
	if err := s.cmd.Wait(); err != nil {
		t.Fatal(err)
	}
}

func TestInteractiveReplSecondSignalWhilePendingForceExits(t *testing.T) {
	s := startSignalsPTY(t)
	s.send(t, "let line = read-line(\"wait> \") try\r")
	s.until(t, "wait> \x1b[?2004h")
	done := make(chan error, 1)
	go func() { done <- s.cmd.Wait() }()
	if err := s.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		t.Fatalf("first signal exited the interactive REPL (%v); it should only mark cancellation pending", err)
	case <-time.After(200 * time.Millisecond):
	}
	if err := s.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("second signal while pending must force-exit")
		}
		requireSignaledWith(t, err, syscall.SIGTERM)
	case <-time.After(5 * time.Second):
		t.Fatal("interactive REPL did not force-exit after second signal")
	}
	// Output reader goroutine may still hold the closed tty; cleanup closes it.
}

func TestInteractiveReplCtrlCCancelsProgramReadLine(t *testing.T) {
	s := startSignalsPTY(t)
	s.send(t, "let x = read-line(\"wait> \") catch e\rprint(\"caught:\" + error.code(e))\r\"\"\r\r")
	s.until(t, "wait> \x1b[?2004h")
	s.send(t, "\x03")
	got := s.until(t, "zhex> ")
	if !strings.Contains(got, "caught:cancelled") {
		t.Fatalf("Ctrl-C at interactive read-line did not produce caught:cancelled: %q", got)
	}
	s.send(t, "print(\"survived\")\r")
	got = s.until(t, "zhex> ")
	if !strings.Contains(got, "survived\r\n") {
		t.Fatalf("REPL did not survive Ctrl-C at read-line: %q", got)
	}
	s.send(t, "\x04")
	if err := s.cmd.Wait(); err != nil {
		t.Fatal(err)
	}
}

func TestInteractiveReplPendingSignalConsumedBeforeReadLine(t *testing.T) {
	dir := t.TempDir()
	marker := dir + "/go"
	s := startSignalsPTY(t)
	s.send(t, "let m = \""+marker+"\"\r")
	s.until(t, "zhex> ")
	s.send(t, "word spin(path: String) -> String\rprint(\"spinning\")\rwhile not file.exists(path)\r1 + 1\r\x7f\x7f\x7f\x7fread-line(\"after> \") catch e\r\"caught:\" + error.code(e)\r\r")
	s.until(t, "zhex> ")
	s.send(t, "print(spin(m))\r")
	s.until(t, "spinning\r\n")
	if err := s.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if err := os.WriteFile(marker, []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := s.until(t, "zhex> ")
	if !strings.Contains(got, "caught:cancelled") {
		t.Fatalf("pending SIGTERM was not consumed before read-line in interactive REPL: %q", got)
	}
	s.send(t, "\x04")
	if err := s.cmd.Wait(); err != nil {
		t.Fatal(err)
	}
}
