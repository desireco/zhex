//go:build linux

package native

import (
	"bytes"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/creack/pty"
)

// nativeSession is one compiled native program under a pty.
type nativeSession struct {
	master   *os.File
	cmd      *exec.Cmd
	mu       sync.Mutex
	out      bytes.Buffer
	exitOnce sync.Once
}

func startNativePTY(t *testing.T, name, source string) *nativeSession {
	t.Helper()
	binary := compileAndBuild(t, name, source)
	cmd := exec.Command(binary)
	s := &nativeSession{cmd: cmd}
	master, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 24, Cols: 80})
	if err != nil {
		t.Fatal(err)
	}
	s.master = master
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := master.Read(buf)
			if n > 0 {
				s.mu.Lock()
				s.out.Write(buf[:n])
				s.mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() { s.close() })
	return s
}

func (s *nativeSession) close() {
	s.exitOnce.Do(func() {
		_ = s.master.Close()
		if s.cmd.ProcessState == nil {
			_ = s.cmd.Process.Kill()
			_, _ = s.cmd.Process.Wait()
		}
	})
}

func (s *nativeSession) output() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.ReplaceAll(s.out.String(), "\r\n", "\n")
}

func (s *nativeSession) until(t *testing.T, want string) string {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		if got := s.output(); strings.Contains(got, want) {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %q; output so far %q", want, s.output())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (s *nativeSession) send(t *testing.T, text string) {
	t.Helper()
	if _, err := s.master.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

func (s *nativeSession) waitExit(t *testing.T) int {
	t.Helper()
	state, err := s.cmd.Process.Wait()
	if err != nil {
		t.Fatal(err)
	}
	return state.ExitCode()
}

func (s *nativeSession) termios(t *testing.T) syscall.Termios {
	t.Helper()
	var tio syscall.Termios
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(s.master.Fd()), syscall.TCGETS, uintptr(unsafe.Pointer(&tio))); errno != 0 {
		t.Fatalf("TCGETS: %v", errno)
	}
	return tio
}

func nativeRawActive(tio syscall.Termios) bool {
	return tio.Lflag&(syscall.ECHO|syscall.ICANON|syscall.ISIG) == 0
}

const nativeOptionShow = `word show(k: Option<String>) -> String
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

// TestNativeTerminalPTYFullParity drives the native binary through the
// terminal contract under a real pty: TTY checks, the inline-record size
// (print, field, destructure), idempotent enter-raw, the pinned key set
// including raw Ctrl-C, lone ESC, and idempotent leave-raw.
func TestNativeTerminalPTYFullParity(t *testing.T) {
	keys := []string{"a", "é", "𝄞", "\r", "\t", "\x7f", "\x03", "\x04", "\n",
		"\x1b[A", "\x1b[B", "\x1b[C", "\x1b[D", "\x1b[H", "\x1b[F",
		"\x1b[3~", "\x1b[5~", "\x1b[6~", "\x1b[Z", "\x1b[1;5A", "\x1b[99~", "\x1bOA", "\x1b"}
	quoted := make([]string, len(keys))
	for i, key := range keys {
		// The Zhex lexer decodes Go-compatible escapes (strconv.Unquote).
		quoted[i] = strconv.Quote(key)
	}
	source := nativeOptionShow + strings.Join([]string{
		"print(terminal.stdin-is-tty())",
		"print(terminal.stdout-is-tty())",
		"print(terminal.stderr-is-tty())",
		"let sz = terminal.size() try",
		"print(sz.cols)",
		"print(sz.rows)",
		"print(sz)",
		"let (cols, rows) = terminal.size() try",
		"print(cols + rows)",
		"let a = terminal.enter-raw() try",
		"let b = terminal.enter-raw() try",
		"console.write(\"R\")",
		"for expected in [" + strings.Join(quoted, ", ") + "]",
		"    if same(terminal.read-key(2000) try, expected)",
		"        console.write(\"+\")",
		"    else",
		"        console.write(\"!\")",
		"console.write(\"\\n\")",
		"terminal.leave-raw()",
		"terminal.leave-raw()",
		"console.write(\"D\")",
		"",
	}, "\n")
	s := startNativePTY(t, "terminal-full", source)
	got := s.until(t, "R")
	if !strings.Contains(got, "true\ntrue\ntrue\n80\n24\n(cols: 80, rows: 24)\n104\n") {
		t.Fatalf("preamble output = %q", got)
	}
	if !nativeRawActive(s.termios(t)) {
		t.Fatalf("pty not raw after enter-raw: lflag %#x", s.termios(t).Lflag)
	}
	s.send(t, strings.Join(keys, ""))
	s.until(t, "D")
	out := s.output()
	if strings.Count(out, "+") != len(keys) || strings.Contains(out, "!") {
		t.Fatalf("key set mismatch: %q", out)
	}
	if code := s.waitExit(t); code != 0 {
		t.Fatalf("exit = %d (output %q)", code, out)
	}
}

// TestNativeTerminalRawRestoredOnEveryExitPath pins the native exit safety
// net: normal return, defer leave-raw, console.exit, a runtime diagnostic,
// and cancellation all leave the pty cooked.
func TestNativeTerminalRawRestoredOnEveryExitPath(t *testing.T) {
	const gate = "let gate = terminal.read-key(5000) try\n"
	for _, tc := range []struct {
		name     string
		source   string
		signal   bool
		exitCode int
	}{
		{"normal", "let a = terminal.enter-raw() try\nconsole.write(\"R\")\n" + gate, false, 0},
		{"defer leave-raw", "let a = terminal.enter-raw() try\ndefer terminal.leave-raw()\nconsole.write(\"R\")\n" + gate, false, 0},
		{"console.exit", "let a = terminal.enter-raw() try\nconsole.write(\"R\")\n" + gate + "console.exit(3)\n", false, 3},
		{"runtime diagnostic", "let a = terminal.enter-raw() try\nconsole.write(\"R\")\n" + gate + "print(1 / 0)\n", false, 1},
		{"unhandled cancelled read-key", "let a = terminal.enter-raw() try\nconsole.write(\"R\")\nlet k = terminal.read-key(5000) try\nprint(show(k))\n", true, 1},
		{"caught cancellation with defer", "let a = terminal.enter-raw() try\ndefer terminal.leave-raw()\nconsole.write(\"R\")\nlet k = terminal.read-key(5000) catch problem\n    print(error.code(problem))\n    Option.None\n", true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := startNativePTY(t, "terminal-exit", nativeOptionShow+tc.source)
			s.until(t, "R")
			deadline := time.Now().Add(20 * time.Second)
			for !nativeRawActive(s.termios(t)) {
				if time.Now().After(deadline) {
					t.Fatalf("raw mode never engaged; lflag %#x", s.termios(t).Lflag)
				}
				time.Sleep(5 * time.Millisecond)
			}
			if tc.signal {
				if err := s.cmd.Process.Signal(syscall.SIGTERM); err != nil {
					t.Fatal(err)
				}
			} else {
				s.send(t, "g")
			}
			if code := s.waitExit(t); code != tc.exitCode {
				t.Fatalf("exit = %d, want %d", code, tc.exitCode)
			}
			if nativeRawActive(s.termios(t)) {
				t.Fatalf("terminal still raw after %s exit: lflag %#x", tc.name, s.termios(t).Lflag)
			}
		})
	}
}

// TestNativeTerminalReadKeyCancelledBySIGTERM pins the unhandled cancelled
// read-key diagnostic on the native binary — message, learn URL, exit 1,
// cooked mode — and that a caught cancellation leaves the next read working.
func TestNativeTerminalReadKeyCancelledBySIGTERM(t *testing.T) {
	t.Run("unhandled", func(t *testing.T) {
		source := nativeOptionShow + "let a = terminal.enter-raw() try\nconsole.write(\"R\")\nlet k = terminal.read-key(5000) try\nprint(show(k))\n"
		s := startNativePTY(t, "terminal-cancel", source)
		s.until(t, "R")
		if err := s.cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		if code := s.waitExit(t); code != 1 {
			t.Fatalf("exit = %d, want 1", code)
		}
		if nativeRawActive(s.termios(t)) {
			t.Fatal("terminal still raw after the cancelled exit")
		}
		// The diagnostic went to the pty's stderr (the same pty here).
		out := s.output()
		if !strings.Contains(out, "terminal.read-key was cancelled") || !strings.Contains(out, "learn: https://desireco.github.io/zhex/errors.html#cancelled") {
			t.Fatalf("diagnostic output = %q", out)
		}
	})
	t.Run("caught then next key", func(t *testing.T) {
		source := nativeOptionShow + strings.Join([]string{
			"let a = terminal.enter-raw() try",
			"console.write(\"R\")",
			"let k = terminal.read-key(5000) catch problem",
			"    print(error.code(problem))",
			"    print(error.operation(problem))",
			"    print(error.message(problem))",
			"    Option.None",
			"print(show(terminal.read-key(1000) try))",
			"terminal.leave-raw()",
			"",
		}, "\n")
		s := startNativePTY(t, "terminal-cancel-caught", source)
		s.until(t, "R")
		if err := s.cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		s.until(t, "terminal.read-key was cancelled\n")
		s.send(t, "z")
		s.until(t, "z\n")
		if code := s.waitExit(t); code != 0 {
			t.Fatalf("exit = %d (output %q)", code, s.output())
		}
	})
}

// TestNativeTerminalReadKeyAfterCancelledReadLineNoLostInput pins the native
// single-owner stdin contract: cancelled read-line, raw key reads, then a
// later read-line still sees its own line.
func TestNativeTerminalReadKeyAfterCancelledReadLineNoLostInput(t *testing.T) {
	source := nativeOptionShow + strings.Join([]string{
		"console.write(\"P1\")",
		"let first = read-line(\"\") catch problem",
		"    error.code(problem)",
		"print(first)",
		"let ready = terminal.enter-raw() try",
		"console.write(\"R\")",
		"print(show(terminal.read-key(2000) try))",
		"print(show(terminal.read-key(2000) try))",
		"terminal.leave-raw()",
		"console.write(\"P2\")",
		"let second = read-line(\"\") try",
		"print(second)",
		"",
	}, "\n")
	s := startNativePTY(t, "terminal-pump", source)
	s.until(t, "P1")
	if err := s.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	s.until(t, "cancelled\n")
	s.until(t, "R")
	s.send(t, "k\rrest\n")
	s.until(t, "k\n")
	s.until(t, "P2rest\n")
	if code := s.waitExit(t); code != 0 {
		t.Fatalf("exit = %d (output %q)", code, s.output())
	}
}

// TestNativeConsoleWriteFlushBeforeReadLine pins the native prompt
// handshake: console.write reaches the terminal before read-line reads.
func TestNativeConsoleWriteFlushBeforeReadLine(t *testing.T) {
	source := "console.write(\"name> \")\nlet name = read-line(\"\") try\nprint(name)\n"
	s := startNativePTY(t, "console-prompt", source)
	s.until(t, "name> ")
	s.send(t, "Ada\r")
	s.until(t, "Ada\n")
	if code := s.waitExit(t); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}
