//go:build linux

package lang

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/creack/pty"

	"zhex/internal/zhexrt"
)

// TestInterpTerminalHelper is the child half of the interpreter terminal
// tests: it runs one program with the process's own descriptors and the
// cooperative-cancellation runtime installed, exactly like zhex run.
func TestInterpTerminalHelper(t *testing.T) {
	path := os.Getenv("ZHEX_INTERP_TERM_SOURCE")
	if path == "" {
		return
	}
	source, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	cancel := zhexrt.NewCancel()
	stop := zhexrt.InstallSignals(cancel)
	runErr := RunWithModulesOptions(path, string(source), os.Stdin, os.Stdout, RunOptions{Diagnostics: os.Stderr, Cancel: cancel}, nil)
	stop()
	if runErr != nil {
		if exit, ok := runErr.(*ExitError); ok {
			os.Exit(exit.Status)
		}
		fmt.Fprintln(os.Stderr, runErr)
		os.Exit(1)
	}
	os.Exit(0)
}

// interpSession is one helper child under a pty: the master, the command,
// and everything the child wrote to the master.
type interpSession struct {
	master       *os.File
	cmd          *exec.Cmd
	mu           sync.Mutex
	out          bytes.Buffer
	errPipe      *os.File // nil when stderr shares the pty
	errPipeClose func()
	exitOnce     sync.Once
	state        *os.ProcessState
}

// startInterpPTY runs one program under a fresh 80x24 pty. When
// stderrToPipe is set, the child's standard error goes to a pipe instead of
// the terminal.
func startInterpPTY(t *testing.T, source string, stderrToPipe bool) *interpSession {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "prog.zhex")
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := pty.Setsize(master, &pty.Winsize{Rows: 24, Cols: 80}); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestInterpTerminalHelper$")
	cmd.Env = append(os.Environ(), "ZHEX_INTERP_TERM_SOURCE="+path, "TERM=xterm")
	cmd.Stdin = slave
	cmd.Stdout = slave
	s := &interpSession{master: master, cmd: cmd}
	if stderrToPipe {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		cmd.Stderr = w
		s.errPipe = r
		// The parent's copy of the write end must go away so a reader
		// sees EOF once the child exits; closed right after Start below.
		s.errPipeClose = func() { _ = w.Close() }
	} else {
		cmd.Stderr = slave
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if s.errPipeClose != nil {
		s.errPipeClose()
	}
	_ = slave.Close()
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

func (s *interpSession) close() {
	s.exitOnce.Do(func() {
		_ = s.master.Close()
		if s.errPipe != nil {
			_ = s.errPipe.Close()
		}
		if s.cmd.ProcessState == nil {
			_ = s.cmd.Process.Kill()
			_, _ = s.cmd.Process.Wait()
		}
	})
}

func (s *interpSession) output() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	// The pty translates newlines to CRLF in cooked mode; assertions speak
	// in plain lines.
	return strings.ReplaceAll(s.out.String(), "\r\n", "\n")
}

func (s *interpSession) stderr() string {
	if s.errPipe == nil {
		return ""
	}
	b, _ := io.ReadAll(s.errPipe)
	return string(b)
}

// until waits for the master output to contain want.
func (s *interpSession) until(t *testing.T, want string) string {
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

func (s *interpSession) send(t *testing.T, text string) {
	t.Helper()
	if _, err := s.master.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

// waitExit waits for the child and returns its exit code.
func (s *interpSession) waitExit(t *testing.T) int {
	t.Helper()
	state, err := s.cmd.Process.Wait()
	if err != nil {
		t.Fatal(err)
	}
	s.state = state
	return state.ExitCode()
}

// termios reports the pty's line settings from the master side.
func (s *interpSession) termios(t *testing.T) syscall.Termios {
	t.Helper()
	var tio syscall.Termios
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(s.master.Fd()), syscall.TCGETS, uintptr(unsafe.Pointer(&tio))); errno != 0 {
		t.Fatalf("TCGETS: %v", errno)
	}
	return tio
}

func rawActive(tio syscall.Termios) bool {
	return tio.Lflag&(syscall.ECHO|syscall.ICANON|syscall.ISIG) == 0
}

// waitRaw polls the pty settings until raw mode is on (or the child exits).
func (s *interpSession) waitRaw(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for rawActive(s.termios(t)) == false {
		if time.Now().After(deadline) {
			t.Fatalf("raw mode never engaged; lflag %#x", s.termios(t).Lflag)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

const optionShow = `word show(k: Option<String>) -> String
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

// TestTerminalIsTTYChecksInterpreter pins all three TTY checks on a real
// terminal — and that a piped stderr reports false while the pty pair
// reports true.
func TestTerminalIsTTYChecksInterpreter(t *testing.T) {
	s := startInterpPTY(t, "print(terminal.stdin-is-tty())\nprint(terminal.stdout-is-tty())\nprint(terminal.stderr-is-tty())\n", false)
	got := s.until(t, "true\ntrue\ntrue\n")
	if code := s.waitExit(t); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if !strings.HasSuffix(got, "true\ntrue\ntrue\n") {
		t.Fatalf("output = %q, want three trues", got)
	}

	s2 := startInterpPTY(t, "print(terminal.stdin-is-tty())\nprint(terminal.stdout-is-tty())\nprint(terminal.stderr-is-tty())\nconsole.err-write(\"E\")\n", true)
	got2 := s2.until(t, "true\ntrue\nfalse\n")
	if code := s2.waitExit(t); code != 0 {
		t.Fatalf("stderr-piped exit = %d", code)
	}
	if !strings.HasSuffix(got2, "true\ntrue\nfalse\n") {
		t.Fatalf("output = %q, want stdin/stdout true and stderr false", got2)
	}
	if s2.stderr() != "E" {
		t.Fatalf("console.err-write wrote %q to the pipe, want E with no newline", s2.stderr())
	}
}

// TestTerminalEnterRawIdempotentAndRestoreInterpreter pins raw mode end to
// end: two enters, the raw settings visible on the pty, a key read in raw
// mode, and leave-raw restoring cooked mode exactly.
func TestTerminalEnterRawIdempotentAndRestoreInterpreter(t *testing.T) {
	source := optionShow + strings.Join([]string{
		"let first = terminal.enter-raw() try",
		"let second = terminal.enter-raw() try",
		"console.write(\"R\")",
		"print(show(terminal.read-key(1000) try))",
		"terminal.leave-raw()",
		"console.write(\"D\")",
		"",
	}, "\n")
	s := startInterpPTY(t, source, false)
	s.until(t, "R")
	if !rawActive(s.termios(t)) {
		t.Fatalf("pty not raw after enter-raw: lflag %#x", s.termios(t).Lflag)
	}
	s.send(t, "a")
	s.until(t, "a\n")
	s.until(t, "D")
	if rawActive(s.termios(t)) {
		t.Fatal("pty still raw after leave-raw")
	}
	if code := s.waitExit(t); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}

// TestTerminalRawRestoredOnEveryExitPathInterpreter pins the exit safety
// net: normal exit, a deferred leave-raw, console.exit, a runtime
// diagnostic, an unhandled cancelled read-key, and a caught cancellation
// under defer all leave the terminal cooked.
func TestTerminalRawRestoredOnEveryExitPathInterpreter(t *testing.T) {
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
			s := startInterpPTY(t, optionShow+tc.source, false)
			s.until(t, "R")
			s.waitRaw(t)
			if tc.signal {
				if err := s.cmd.Process.Signal(syscall.SIGTERM); err != nil {
					t.Fatal(err)
				}
			} else {
				s.send(t, "g")
			}
			code := s.waitExit(t)
			if code != tc.exitCode {
				t.Fatalf("exit = %d, want %d (output %q, stderr not visible here)", code, tc.exitCode, s.output())
			}
			if rawActive(s.termios(t)) {
				t.Fatalf("terminal still raw after %s exit: lflag %#x", tc.name, s.termios(t).Lflag)
			}
		})
	}
}

// TestTerminalReadKeyPinnedSetInterpreter drives the full pinned key set
// through the interpreter under a pty, raw Ctrl-C included.
func TestTerminalReadKeyPinnedSetInterpreter(t *testing.T) {
	keys := []string{"a", "é", "𝄞", "\r", "\t", "\x7f", "\x03", "\x04", "\n",
		"\x1b[A", "\x1b[B", "\x1b[C", "\x1b[D", "\x1b[H", "\x1b[F",
		"\x1b[3~", "\x1b[5~", "\x1b[6~", "\x1b[Z", "\x1b[1;5A", "\x1b[99~", "\x1bOA", "\x1b"}
	source := optionShow + strings.Join([]string{
		"let ready = terminal.enter-raw() try",
		"console.write(\"R\")",
		"for expected in [" + strings.Join(mapIndex(keys), ", ") + "]",
		"    if same(terminal.read-key(2000) try, expected)",
		"        console.write(\"+\")",
		"    else",
		"        console.write(\"!\")",
		"console.write(\"\\n\")",
		"terminal.leave-raw()",
		"",
	}, "\n")
	s := startInterpPTY(t, source, false)
	s.until(t, "R")
	s.send(t, strings.Join(keys, ""))
	s.until(t, "\n")
	if got := s.output(); strings.Count(got, "+") != len(keys) || strings.Contains(got, "!") {
		t.Fatalf("key set mismatch: %q", got)
	}
	if code := s.waitExit(t); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}

func mapIndex(keys []string) []string {
	quoted := make([]string, len(keys))
	for i, key := range keys {
		quoted[i] = `"` + zhexEscape(key) + `"`
	}
	return quoted
}

// zhexEscape renders a string as a Zhex literal body (Go-compatible escapes).
func zhexEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\r':
			b.WriteString(`\r`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// TestTerminalReadKeyLoneEscapePollAndTimeoutInterpreter pins the poll and
// timeout halves and lone-ESC disambiguation end to end.
func TestTerminalReadKeyLoneEscapePollAndTimeoutInterpreter(t *testing.T) {
	source := optionShow + strings.Join([]string{
		"let ready = terminal.enter-raw() try",
		"console.write(\"R\")",
		"print(show(terminal.read-key() try))",
		"let start = instant.now()",
		"print(show(terminal.read-key(150) try))",
		"print(duration.to-milliseconds(duration.between(start, instant.now())) >= 100)",
		"print(show(terminal.read-key(5000) try))",
		"print(show(terminal.read-key() try))",
		"print(show(terminal.read-key(5000) try))",
		"terminal.leave-raw()",
		"",
	}, "\n")
	s := startInterpPTY(t, source, false)
	s.until(t, "R")
	// Nothing has been sent: the poll reads None and the 150ms timeout
	// waits, so the elapsed check is true.
	s.until(t, "true\n")
	s.send(t, "g")
	s.until(t, "g\nnone\n")
	// The gate key was consumed; the next poll is None. Now the lone ESC.
	s.send(t, "\x1b")
	s.until(t, "\x1b\n")
	if code := s.waitExit(t); code != 0 {
		t.Fatalf("exit = %d (output %q)", code, s.output())
	}
}

// TestTerminalReadKeyCancelledErrorShapeInterpreter pins the cancelled
// read-key error end to end: code, operation, and message, the flag
// consumed once, and a later read-key still reading.
func TestTerminalReadKeyCancelledErrorShapeInterpreter(t *testing.T) {
	source := optionShow + strings.Join([]string{
		"let ready = terminal.enter-raw() try",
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
	s := startInterpPTY(t, source, false)
	s.until(t, "R")
	s.waitRaw(t)
	if err := s.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	s.until(t, "terminal.read-key was cancelled\n")
	s.send(t, "z")
	s.until(t, "z\n")
	if code := s.waitExit(t); code != 0 {
		t.Fatalf("exit = %d (output %q)", code, s.output())
	}
}

// TestTerminalSizePTYInterpreter pins terminal.size under a pty: the inline
// named record values, a live resize, destructuring, and the printed form.
func TestTerminalSizePTYInterpreter(t *testing.T) {
	source := optionShow + strings.Join([]string{
		"let sz = terminal.size() try",
		"print(sz.cols)",
		"print(sz.rows)",
		"print(sz)",
		"let (cols, rows) = terminal.size() try",
		"print(cols + rows)",
		"let ready = terminal.enter-raw() try",
		"console.write(\"R\")",
		"let gate = terminal.read-key(5000) try",
		"let after = terminal.size() try",
		"print(after.cols)",
		"print(after.rows)",
		"terminal.leave-raw()",
		"",
	}, "\n")
	s := startInterpPTY(t, source, false)
	s.until(t, "(cols: 80, rows: 24)\n")
	s.until(t, "104\n")
	s.until(t, "R")
	if err := pty.Setsize(s.master, &pty.Winsize{Rows: 40, Cols: 120}); err != nil {
		t.Fatal(err)
	}
	s.send(t, "g")
	s.until(t, "120\n40\n")
	if code := s.waitExit(t); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}

// TestConsoleWriteFlushPromptHandshakeInterpreter pins the prompt handshake
// on a real terminal: a console.write prompt is visible before read-line
// consumes its line.
func TestConsoleWriteFlushPromptHandshakeInterpreter(t *testing.T) {
	source := strings.Join([]string{
		"console.write(\"name> \")",
		"let name = read-line(\"\") try",
		"print(name)",
		"",
	}, "\n")
	s := startInterpPTY(t, source, false)
	s.until(t, "name> ")
	s.send(t, "Ada\r")
	s.until(t, "Ada\n")
	if code := s.waitExit(t); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}

// TestTerminalReadKeyAfterCancelledReadLineNoLostInput pins the single-owner
// stdin contract in the interpreter: a cancelled read-line's abandoned pump
// read returns to idle, raw key reads take over without losing bytes, and a
// later read-line still sees its own line.
func TestTerminalReadKeyAfterCancelledReadLineNoLostInput(t *testing.T) {
	source := optionShow + strings.Join([]string{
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
	s := startInterpPTY(t, source, false)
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
