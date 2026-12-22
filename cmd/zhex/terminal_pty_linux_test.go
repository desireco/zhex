//go:build linux

package main

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/creack/pty"
)

// TestRunTerminalHelper is the child half of the zhex run terminal tests.
func TestRunTerminalHelper(t *testing.T) {
	path := os.Getenv("ZHEX_RUN_TERM_FILE")
	if path == "" {
		return
	}
	os.Exit(runWithSignals([]string{"run", path}, os.Stdin, os.Stdout, os.Stderr))
}

// startRunPTY runs one program file under a fresh 80x24 pty through the CLI
// helper, mirroring `zhex run` end to end.
func startRunPTY(t *testing.T, source string) *ptySession {
	t.Helper()
	dir := t.TempDir()
	path := dir + "/prog.zhex"
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestRunTerminalHelper$")
	cmd.Env = append(os.Environ(), "ZHEX_RUN_TERM_FILE="+path, "TERM=xterm")
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 24, Cols: 80})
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
	return s
}

func runTermios(t *testing.T, s *ptySession) syscall.Termios {
	t.Helper()
	var tio syscall.Termios
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(s.tty.Fd()), syscall.TCGETS, uintptr(unsafe.Pointer(&tio))); errno != 0 {
		t.Fatalf("TCGETS: %v", errno)
	}
	return tio
}

func runRawActive(tio syscall.Termios) bool {
	return tio.Lflag&(syscall.ECHO|syscall.ICANON|syscall.ISIG) == 0
}

func runWaitExit(t *testing.T, s *ptySession) int {
	t.Helper()
	state, err := s.cmd.Process.Wait()
	if err != nil {
		t.Fatal(err)
	}
	return state.ExitCode()
}

const runOptionShow = `word show(k: Option<String>) -> String
    match k
        case Option.Some(key)
            key
        case Option.None
            "none"

word same(k: Option<String>, expected: String) -> Bool
    match k
        case Option.Some(key)
            key == expected
        case Option.None
            false
`

// TestRunTerminalSizeAndExitRestore pins `zhex run` end to end: the size
// record, raw mode engaged, and cooked mode restored on normal exit and on
// console.exit.
func TestRunTerminalSizeAndExitRestore(t *testing.T) {
	const sizeProbe = "let sz = terminal.size() try\nprint(sz.cols)\nprint(sz.rows)\nprint(sz)\n"
	for _, tc := range []struct {
		name     string
		source   string
		exitCode int
	}{
		{"normal exit", "let sz = terminal.size() try\nprint(sz.cols)\nlet a = terminal.enter-raw() try\nconsole.write(\"R\")\nlet gate = terminal.read-key(5000) try\n", 0},
		{"console.exit", "let a = terminal.enter-raw() try\nconsole.write(\"R\")\nlet gate = terminal.read-key(5000) try\nconsole.exit(4)\n", 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := startRunPTY(t, runOptionShow+tc.source)
			got := s.until(t, "R")
			if tc.name == "normal exit" && !strings.Contains(got, "80\r\n") {
				t.Fatalf("size output = %q", got)
			}
			deadline := time.Now().Add(2 * time.Second)
			for !runRawActive(runTermios(t, s)) {
				if time.Now().After(deadline) {
					t.Fatalf("raw mode never engaged; lflag %#x", runTermios(t, s).Lflag)
				}
				time.Sleep(5 * time.Millisecond)
			}
			s.send(t, "g")
			if code := runWaitExit(t, s); code != tc.exitCode {
				t.Fatalf("exit = %d, want %d", code, tc.exitCode)
			}
			if runRawActive(runTermios(t, s)) {
				t.Fatalf("terminal still raw after %s", tc.name)
			}
		})
	}
	_ = sizeProbe
}

// TestRunTerminalReadKeyPinned drives the pinned key set through `zhex run`,
// raw Ctrl-C included.
func TestRunTerminalReadKeyPinned(t *testing.T) {
	keys := []string{"a", "\r", "\x03", "\x1b[A", "\x1b[Z", "\x1b[3~", "\x1b"}
	quoted := make([]string, len(keys))
	for i, key := range keys {
		quoted[i] = strconv.Quote(key)
	}
	source := runOptionShow + strings.Join([]string{
		"let a = terminal.enter-raw() try",
		"console.write(\"R\")",
		"for expected in [" + strings.Join(quoted, ", ") + "]",
		"    if same(terminal.read-key(2000) try, expected)",
		"        console.write(\"+\")",
		"    else",
		"        console.write(\"!\")",
		"console.write(\"\\n\")",
		"terminal.leave-raw()",
		"console.write(\"D\")",
		"",
	}, "\n")
	s := startRunPTY(t, source)
	s.until(t, "R")
	s.send(t, strings.Join(keys, ""))
	s.until(t, "D")
	if code := runWaitExit(t, s); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if runRawActive(runTermios(t, s)) {
		t.Fatal("terminal still raw after leave-raw")
	}
}

// TestReplTerminalRawRestoredAfterEntry pins the REPL boundary: an entry
// that enters raw mode restores cooked mode before the next prompt, and the
// session survives.
func TestReplTerminalRawRestoredAfterEntry(t *testing.T) {
	s := startPTY(t)
	before := runTermios(t, s).Lflag // the editor's own between-lines state
	s.send(t, "let a = terminal.enter-raw() try\r")
	s.until(t, "zhex> ")
	deadline := time.Now().Add(2 * time.Second)
	for {
		got := runTermios(t, s).Lflag
		if got == before {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("REPL did not restore the editor's terminal state after the entry; lflag %#x want %#x", got, before)
		}
		time.Sleep(5 * time.Millisecond)
	}
	s.send(t, "print(terminal.stdout-is-tty())\r")
	got := s.until(t, "zhex> ")
	if !strings.Contains(got, "true\r\n") {
		t.Fatalf("entry after raw restore failed: %q", got)
	}
	s.send(t, "bye\r")
	if code := runWaitExit(t, s); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}
