package zhexrt

import (
	"os"
	"testing"
)

// overrideTerminalFDs points the terminal words at the given descriptors and
// restores the process defaults after the test.
func overrideTerminalFDs(t *testing.T, stdin, stdout, stderr int) {
	t.Helper()
	oldIn, oldOut, oldErr := terminalStdinFD, terminalStdoutFD, terminalStderrFD
	terminalStdinFD, terminalStdoutFD, terminalStderrFD = stdin, stdout, stderr
	t.Cleanup(func() {
		terminalStdinFD, terminalStdoutFD, terminalStderrFD = oldIn, oldOut, oldErr
	})
}

func pipeFD(t *testing.T) int {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = r.Close()
		_ = w.Close()
	})
	return int(r.Fd())
}

// TestTerminalIsTTYFalseForPipes pins the plain Bool half on non-terminals.
func TestTerminalIsTTYFalseForPipes(t *testing.T) {
	fd := pipeFD(t)
	overrideTerminalFDs(t, fd, fd, fd)
	if StdinIsTTY() || StdoutIsTTY() || StderrIsTTY() {
		t.Fatal("a pipe must not report as a terminal")
	}
}

// TestTerminalEnterRawNonTTYErrorShape pins enter-raw's non-terminal failure:
// code terminal-raw, reason not-a-tty, and the pinned message.
func TestTerminalEnterRawNonTTYErrorShape(t *testing.T) {
	fd := pipeFD(t)
	overrideTerminalFDs(t, fd, fd, fd)
	res := TerminalEnterRaw(At("f.zhex", 3, 4))
	if res.Err == nil {
		t.Fatal("enter-raw on a pipe succeeded")
	}
	if res.Err.Code != "terminal-raw" || res.Err.Details["reason"] != "not-a-tty" {
		t.Fatalf("error = %+v; want terminal-raw reason not-a-tty", res.Err)
	}
	if want := "terminal.enter-raw requires standard input to be a terminal"; res.Err.Message != want {
		t.Fatalf("message = %q, want %q", res.Err.Message, want)
	}
}

// TestTerminalSizeNonTTYErrorShape pins size's non-terminal failure: code
// terminal-size, reason not-a-tty, and the pinned message.
func TestTerminalSizeNonTTYErrorShape(t *testing.T) {
	fd := pipeFD(t)
	overrideTerminalFDs(t, fd, fd, fd)
	res := TerminalSize(At("f.zhex", 3, 4))
	if res.Err == nil {
		t.Fatal("size on pipes succeeded")
	}
	if res.Err.Code != "terminal-size" || res.Err.Details["reason"] != "not-a-tty" {
		t.Fatalf("error = %+v; want terminal-size reason not-a-tty", res.Err)
	}
	if want := "terminal.size requires a terminal"; res.Err.Message != want {
		t.Fatalf("message = %q, want %q", res.Err.Message, want)
	}
}

// TestTerminalReadKeyValidationErrors pins the argument and mode checks in
// order: a negative timeout is invalid-argument even when raw mode is off,
// and a valid timeout without raw mode is not-raw.
func TestTerminalReadKeyValidationErrors(t *testing.T) {
	src := &scriptedSource{}
	negative := TerminalReadKey(At("f.zhex", 1, 1), I64(-1), nil, src)
	if negative.Err == nil || negative.Err.Code != "terminal-raw" || negative.Err.Details["reason"] != "invalid-argument" {
		t.Fatalf("negative timeout = %+v; want terminal-raw reason invalid-argument", negative.Err)
	}
	if want := "terminal.read-key timeout must be non-negative, found -1"; negative.Err.Message != want {
		t.Fatalf("message = %q, want %q", negative.Err.Message, want)
	}
	notRaw := TerminalReadKey(At("f.zhex", 1, 1), I64(0), nil, src)
	if notRaw.Err == nil || notRaw.Err.Code != "terminal-raw" || notRaw.Err.Details["reason"] != "not-raw" {
		t.Fatalf("not raw = %+v; want terminal-raw reason not-raw", notRaw.Err)
	}
	if want := "terminal.read-key requires raw mode; call terminal.enter-raw first"; notRaw.Err.Message != want {
		t.Fatalf("message = %q, want %q", notRaw.Err.Message, want)
	}
}

// TestTerminalLeaveRawTwiceAndWhenNotRawAreNoOps pins leave-raw's
// idempotence when raw mode was never entered.
func TestTerminalLeaveRawTwiceAndWhenNotRawAreNoOps(t *testing.T) {
	TerminalLeaveRaw(At("f.zhex", 1, 1))
	TerminalLeaveRaw(At("f.zhex", 1, 1))
	if TerminalRawActive() {
		t.Fatal("leave-raw left raw mode active")
	}
}

// TestTerminalRestoreBestEffortFastPath pins the exit safety net's fast
// path: restoring when raw mode was never entered is a no-op.
func TestTerminalRestoreBestEffortFastPath(t *testing.T) {
	RestoreTerminalBestEffort()
	RestoreTerminalBestEffort()
	if TerminalRawActive() {
		t.Fatal("restore left raw mode active")
	}
}

// TestTerminalMapResultMapsSuccessAndPreservesError pins the native
// inline-record bridge: success maps through f, failure stays unchanged.
func TestTerminalMapResultMapsSuccessAndPreservesError(t *testing.T) {
	ok := MapResult(Ok(TerminalSizeValue{Cols: I64(80), Rows: I64(24)}), func(v TerminalSizeValue) string {
		return Str(v.Cols) + "x" + Str(v.Rows)
	})
	if ok.Err != nil || ok.Value != "80x24" {
		t.Fatalf("mapped success = %+v", ok)
	}
	pos := At("f.zhex", 2, 3)
	failed := MapResult(ErrAt[TerminalSizeValue](pos, "terminal-size", "terminal.size requires a terminal", map[string]string{"reason": "not-a-tty"}), func(v TerminalSizeValue) string {
		t.Fatal("mapper called on a failure")
		return ""
	})
	if failed.Err == nil || failed.Err.Code != "terminal-size" || failed.Err.Pos != pos {
		t.Fatalf("mapped failure = %+v; want the original error", failed.Err)
	}
}
