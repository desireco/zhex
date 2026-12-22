//go:build linux

package zhexrt

import (
	"bufio"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/creack/pty"
)

// openPTY opens a pty pair and points the terminal words at the slave for
// the test's lifetime, restoring cooked mode and the process defaults after.
func openPTY(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	fd := int(slave.Fd())
	overrideTerminalFDs(t, fd, fd, fd)
	t.Cleanup(func() {
		RestoreTerminalBestEffort()
		_ = master.Close()
		_ = slave.Close()
	})
	return master, slave
}

func termiosOf(t *testing.T, fd int) syscall.Termios {
	t.Helper()
	var tio syscall.Termios
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.TCGETS, uintptr(unsafe.Pointer(&tio))); errno != 0 {
		t.Fatalf("TCGETS: %v", errno)
	}
	return tio
}

func writeMaster(t *testing.T, master *os.File, text string) {
	t.Helper()
	if _, err := master.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

func readKeyPTY(t *testing.T, src KeySource, timeoutMS int64, cancel *Cancel) Result[Option[string]] {
	t.Helper()
	return TerminalReadKey(At("f.zhex", 1, 1), I64(timeoutMS), cancel, src)
}

func someKey(t *testing.T, res Result[Option[string]], want string) {
	t.Helper()
	if res.Err != nil {
		t.Fatalf("read-key failed: %s", res.Err.render())
	}
	if !res.Value.Some || res.Value.Value != want {
		t.Fatalf("read-key = Some(%q)?%v, want Some(%q)", res.Value.Value, res.Value.Some, want)
	}
}

func noneKey(t *testing.T, res Result[Option[string]]) {
	t.Helper()
	if res.Err != nil {
		t.Fatalf("read-key failed: %s", res.Err.render())
	}
	if res.Value.Some {
		t.Fatalf("read-key = Some(%q), want None", res.Value.Value)
	}
}

// TestTerminalIsTTYDetectsPTYAndPipe: a pty slave reports as a terminal on
// all three descriptors, a pipe does not.
func TestTerminalIsTTYDetectsPTYAndPipe(t *testing.T) {
	master, slave := openPTY(t)
	_ = master
	if !StdinIsTTY() || !StdoutIsTTY() || !StderrIsTTY() {
		t.Fatal("pty slave must report as a terminal on stdin, stdout, and stderr")
	}
	fd := pipeFD(t)
	overrideTerminalFDs(t, fd, fd, fd)
	if StdinIsTTY() || StdoutIsTTY() || StderrIsTTY() {
		t.Fatal("pipe must not report as a terminal")
	}
	_ = slave
}

// TestTerminalSizeSingleQueryOnPTY pins size on a real terminal: the pty's
// 80x24 window, a resize, and the stdout-then-stderr-then-stdin fallback.
func TestTerminalSizeSingleQueryOnPTY(t *testing.T) {
	master, _ := openPTY(t)
	if err := pty.Setsize(master, &pty.Winsize{Rows: 24, Cols: 80}); err != nil {
		t.Fatal(err)
	}
	res := TerminalSize(At("f.zhex", 1, 1))
	if res.Err != nil {
		t.Fatalf("size failed: %s", res.Err.render())
	}
	if Str(res.Value.Cols) != "80" || Str(res.Value.Rows) != "24" {
		t.Fatalf("size = %sx%s, want 80x24", Str(res.Value.Cols), Str(res.Value.Rows))
	}
	if err := pty.Setsize(master, &pty.Winsize{Rows: 40, Cols: 120}); err != nil {
		t.Fatal(err)
	}
	res = TerminalSize(At("f.zhex", 1, 1))
	if res.Err != nil {
		t.Fatalf("size after resize failed: %s", res.Err.render())
	}
	if Str(res.Value.Cols) != "120" || Str(res.Value.Rows) != "40" {
		t.Fatalf("size after resize = %sx%s, want 120x40", Str(res.Value.Cols), Str(res.Value.Rows))
	}
	// stdout non-terminal: stderr still answers.
	fd := pipeFD(t)
	overrideTerminalFDs(t, terminalStdinFD, fd, terminalStderrFD)
	if res := TerminalSize(At("f.zhex", 1, 1)); res.Err != nil {
		t.Fatalf("size through stderr failed: %s", res.Err.render())
	}
}

// TestTerminalEnterRawIdempotentPreservesCookedState pins the raw-mode
// contract: raw flags applied, a second enter-raw a no-op that never
// overwrites the saved cooked state, leave-raw restoring the exact original.
func TestTerminalEnterRawIdempotentPreservesCookedState(t *testing.T) {
	master, _ := openPTY(t)
	before := termiosOf(t, int(master.Fd()))
	if res := TerminalEnterRaw(At("f.zhex", 1, 1)); res.Err != nil {
		t.Fatalf("enter-raw failed: %s", res.Err.render())
	}
	raw := termiosOf(t, int(master.Fd()))
	if raw.Lflag&(syscall.ECHO|syscall.ICANON|syscall.ISIG) != 0 {
		t.Fatalf("raw mode left canonical/echo/signal processing on: lflag %#x", raw.Lflag)
	}
	if raw.Oflag&syscall.OPOST != 0 {
		t.Fatalf("raw mode left output processing on: oflag %#x", raw.Oflag)
	}
	if raw.Cc[syscall.VMIN] != 1 || raw.Cc[syscall.VTIME] != 0 {
		t.Fatalf("raw mode VMIN/VTIME = %d/%d, want 1/0", raw.Cc[syscall.VMIN], raw.Cc[syscall.VTIME])
	}
	// The second enter is a no-op: the settings stay raw and the saved
	// cooked state is untouched.
	if res := TerminalEnterRaw(At("f.zhex", 1, 1)); res.Err != nil {
		t.Fatalf("second enter-raw failed: %s", res.Err.render())
	}
	if again := termiosOf(t, int(master.Fd())); again != raw {
		t.Fatal("second enter-raw changed the raw settings")
	}
	TerminalLeaveRaw(At("f.zhex", 1, 1))
	if after := termiosOf(t, int(master.Fd())); after != before {
		t.Fatalf("leave-raw did not restore the cooked state exactly:\nraw now:  %+v\noriginal: %+v", after, before)
	}
	// Idempotence: leaving twice and entering after leaving round-trips.
	TerminalLeaveRaw(At("f.zhex", 1, 1))
	if TerminalRawActive() {
		t.Fatal("leave-raw left raw mode active")
	}
}

// TestTerminalRestoreBestEffortOnPTY pins the exit safety net against a real
// terminal: after enter-raw the best-effort restore returns cooked mode.
func TestTerminalRestoreBestEffortOnPTY(t *testing.T) {
	master, _ := openPTY(t)
	before := termiosOf(t, int(master.Fd()))
	if res := TerminalEnterRaw(At("f.zhex", 1, 1)); res.Err != nil {
		t.Fatalf("enter-raw failed: %s", res.Err.render())
	}
	RestoreTerminalBestEffort()
	if termiosOf(t, int(master.Fd())) != before {
		t.Fatal("RestoreTerminalBestEffort did not restore the cooked state")
	}
	if TerminalRawActive() {
		t.Fatal("restore left raw mode active")
	}
}

// TestTerminalReadKeyPinnedSetOverPTY drives every pinned key through the
// pty: sequences arrive grouped, runes decode, and raw Ctrl-C arrives as the
// "\x03" key, not a signal.
func TestTerminalReadKeyPinnedSetOverPTY(t *testing.T) {
	master, slave := openPTY(t)
	if res := TerminalEnterRaw(At("f.zhex", 1, 1)); res.Err != nil {
		t.Fatalf("enter-raw failed: %s", res.Err.render())
	}
	defer TerminalLeaveRaw(At("f.zhex", 1, 1))
	src := NewStdinKeySource(bufio.NewReader(slave))
	noneKey(t, readKeyPTY(t, src, 0, nil))
	keys := []string{"a", "é", "𝄞", "\r", "\t", "\x7f", "\x03", "\x04", "\n",
		"\x1b[A", "\x1b[B", "\x1b[C", "\x1b[D", "\x1b[H", "\x1b[F",
		"\x1b[3~", "\x1b[5~", "\x1b[6~", "\x1b[Z"}
	for _, key := range keys {
		writeMaster(t, master, key)
		someKey(t, readKeyPTY(t, src, 1000, nil), key)
	}
}

// TestTerminalReadKeyLoneEscapeAndUnrecognizedOverPTY: lone ESC resolves to
// "\x1b", unrecognized sequences return intact, and the next key still
// reads — nothing hangs.
func TestTerminalReadKeyLoneEscapeAndUnrecognizedOverPTY(t *testing.T) {
	master, slave := openPTY(t)
	if res := TerminalEnterRaw(At("f.zhex", 1, 1)); res.Err != nil {
		t.Fatalf("enter-raw failed: %s", res.Err.render())
	}
	defer TerminalLeaveRaw(At("f.zhex", 1, 1))
	src := NewStdinKeySource(bufio.NewReader(slave))
	for _, key := range []string{"\x1b", "\x1b[1;5A", "\x1b[99~", "\x1bOA", "\x1ba"} {
		writeMaster(t, master, key)
		someKey(t, readKeyPTY(t, src, 1000, nil), key)
	}
	// A plain key still reads after the unrecognized ones: nothing hangs.
	writeMaster(t, master, "z")
	someKey(t, readKeyPTY(t, src, 1000, nil), "z")
}

// TestTerminalReadKeyPollAndTimeoutOverPTY pins the poll/timeout halves:
// timeout 0 reports None immediately, a positive timeout waits then reports
// None, and a ready key returns.
func TestTerminalReadKeyPollAndTimeoutOverPTY(t *testing.T) {
	master, slave := openPTY(t)
	if res := TerminalEnterRaw(At("f.zhex", 1, 1)); res.Err != nil {
		t.Fatalf("enter-raw failed: %s", res.Err.render())
	}
	defer TerminalLeaveRaw(At("f.zhex", 1, 1))
	src := NewStdinKeySource(bufio.NewReader(slave))
	start := time.Now()
	noneKey(t, readKeyPTY(t, src, 0, nil))
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Fatalf("poll took %v; want an immediate None", elapsed)
	}
	noneKey(t, readKeyPTY(t, src, 120, nil))
	writeMaster(t, master, "q")
	someKey(t, readKeyPTY(t, src, 1000, nil), "q")
	noneKey(t, readKeyPTY(t, src, 0, nil))
}

// TestTerminalReadKeyCancelledErrorShape pins read-key's cancellation
// contract from both sides: a pending cancellation before the read, and one
// arriving while waiting — each consumed once, the next read works.
func TestTerminalReadKeyCancelledErrorShape(t *testing.T) {
	master, slave := openPTY(t)
	if res := TerminalEnterRaw(At("f.zhex", 1, 1)); res.Err != nil {
		t.Fatalf("enter-raw failed: %s", res.Err.render())
	}
	defer TerminalLeaveRaw(At("f.zhex", 1, 1))
	src := NewStdinKeySource(bufio.NewReader(slave))
	cancel := NewCancel()
	cancel.Signal()
	res := readKeyPTY(t, src, 0, cancel)
	if res.Err == nil || res.Err.Code != "cancelled" || res.Err.Operation != "terminal.read-key" {
		t.Fatalf("pending cancel = %+v; want cancelled for terminal.read-key", res.Err)
	}
	if want := "terminal.read-key was cancelled"; res.Err.Message != want {
		t.Fatalf("message = %q, want %q", res.Err.Message, want)
	}
	if cancel.Pending() {
		t.Fatal("cancellation was not consumed")
	}
	cancel = NewCancel()
	go func() {
		time.Sleep(40 * time.Millisecond)
		cancel.Signal()
	}()
	start := time.Now()
	res = readKeyPTY(t, src, 10000, cancel)
	if res.Err == nil || res.Err.Code != "cancelled" {
		t.Fatalf("mid-wait cancel = %+v; want cancelled", res.Err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("mid-wait cancel took %v; want the poll slices", elapsed)
	}
	writeMaster(t, master, "x")
	someKey(t, readKeyPTY(t, src, 1000, nil), "x")
}

// TestTerminalReadKeyAfterCancelledReadLineNoLostInput pins the single-owner
// stdin contract: a cancelled read-line's abandoned pump read returns to
// idle, raw key reads take over without losing bytes, and a later read-line
// still sees its own line in order.
func TestTerminalReadKeyAfterCancelledReadLineNoLostInput(t *testing.T) {
	master, slave := openPTY(t)
	pump := NewStdinLinePump(bufio.NewReader(slave))
	t.Cleanup(pump.Close)
	cancel := NewCancel()
	done := make(chan bool, 1)
	go func() {
		_, _, cancelled := pump.ReadLine(cancel)
		done <- cancelled
	}()
	time.Sleep(150 * time.Millisecond) // the pump's read is in flight
	cancel.Signal()
	select {
	case cancelled := <-done:
		if !cancelled {
			t.Fatal("cancelled read-line must report cancelled")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for the cancelled read-line")
	}
	if res := TerminalEnterRaw(At("f.zhex", 1, 1)); res.Err != nil {
		t.Fatalf("enter-raw failed: %s", res.Err.render())
	}
	writeMaster(t, master, "k\rrest\n")
	src := pumpKeySource{pump}
	someKey(t, readKeyPTY(t, src, 1000, nil), "k")
	someKey(t, readKeyPTY(t, src, 1000, nil), "\r")
	TerminalLeaveRaw(At("f.zhex", 1, 1))
	line, err, cancelled := pump.ReadLine(nil)
	if cancelled || err != nil || line != "rest\n" {
		t.Fatalf("later read-line = %q, %v, cancelled=%v; want the retained line", line, err, cancelled)
	}
}

// TestRunTerminalRestoreHelper is the child half of the Run restore tests.
func TestRunTerminalRestoreHelper(t *testing.T) {
	mode := os.Getenv("ZHEXRT_TERM_RUN_MODE")
	if mode == "" {
		return
	}
	if res := TerminalEnterRaw(At("f.zhex", 1, 1)); res.Err != nil {
		os.Stderr.WriteString("enter-raw failed: " + res.Err.Message + "\n")
		os.Exit(3)
	}
	Sources["f.zhex"] = "terminal.enter-raw()\n"
	Run(func() *Error {
		switch mode {
		case "normal":
			return nil
		case "exit":
			Do(7)
		case "diag":
			return ErrAt[Unit](At("f.zhex", 1, 1), "division-zero", "division by zero", nil).Err
		case "panic":
			panic("surprise")
		}
		return nil
	})
}

// TestRunRestoresTerminalOnEveryExitPath runs the child under a pty, enters
// raw mode inside Run, and checks the pty's termios is cooked again after a
// normal return, a deliberate exit, a diagnostic exit, and a stray panic.
func TestRunRestoresTerminalOnEveryExitPath(t *testing.T) {
	for _, tc := range []struct {
		mode     string
		exitCode int
	}{
		{"normal", 0},
		{"exit", 7},
		{"diag", 1},
		{"panic", 1},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestRunTerminalRestoreHelper$", "-test.v")
			cmd.Env = append(os.Environ(), "ZHEXRT_TERM_RUN_MODE="+tc.mode, "TERM=xterm")
			master, err := pty.Start(cmd)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_ = master.Close()
				if cmd.ProcessState == nil {
					_ = cmd.Process.Kill()
					_, _ = cmd.Process.Wait()
				}
			})
			state, err := cmd.Process.Wait()
			if err != nil {
				t.Fatal(err)
			}
			if code := state.ExitCode(); code != tc.exitCode {
				t.Fatalf("exit = %d, want %d", code, tc.exitCode)
			}
			after := termiosOf(t, int(master.Fd()))
			if after.Lflag&(syscall.ECHO|syscall.ICANON|syscall.ISIG) == 0 {
				t.Fatalf("terminal still raw after %s exit: lflag %#x", tc.mode, after.Lflag)
			}
		})
	}
}
