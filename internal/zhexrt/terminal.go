package zhexrt

import (
	"bufio"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Terminal key-decoding constants. KeyEscapeTimeout is how long a
// continuation byte may take before an ESC is returned alone; KeyCancelSlice
// bounds each poll while waiting for the first byte so a pending cancellation
// is observed promptly; KeyMaxEscapeLen caps an unrecognized escape sequence
// so it never grows without limit.
const (
	KeyEscapeTimeout = 50 * time.Millisecond
	KeyCancelSlice   = 25 * time.Millisecond
	KeyMaxEscapeLen  = 32
)

// errTerminalUnsupported marks a platform with no terminal syscalls; the
// terminal words report it as reason other.
var errTerminalUnsupported = errors.New("terminal operations are not supported on this platform")

// TerminalSizeValue is terminal.size()'s inline named record
// (cols: Int, rows: Int).
type TerminalSizeValue struct {
	Cols Int
	Rows Int
}

// The process descriptors the terminal words inspect. Tests point them at a
// pty slave in-process; compiled programs keep the process defaults.
var terminalStdinFD, terminalStdoutFD, terminalStderrFD = 0, 1, 2

// Raw mode is process-global: enter-raw captures stdin's cooked state once
// and leave-raw restores it. The mutex serializes the state with exit-time
// restoration.
var (
	termMu    sync.Mutex
	termRaw   bool
	termSaved savedTerminalState
)

// StdinIsTTY reports whether standard input is a terminal. Each call asks
// the OS — TTY-ness can change with a redirect or dup.
func StdinIsTTY() bool { return platformIsTTY(terminalStdinFD) }

// StdoutIsTTY reports whether standard output is a terminal.
func StdoutIsTTY() bool { return platformIsTTY(terminalStdoutFD) }

// StderrIsTTY reports whether standard error is a terminal.
func StderrIsTTY() bool { return platformIsTTY(terminalStderrFD) }

// TerminalEnterRaw is terminal.enter-raw: switch stdin to raw mode. It is
// idempotent — entering when already raw is a no-op and never overwrites the
// saved cooked state.
func TerminalEnterRaw(pos Pos) Result[Unit] {
	termMu.Lock()
	defer termMu.Unlock()
	if !terminalSupported {
		return ErrAt[Unit](pos, "terminal-raw", "terminal.enter-raw is not supported on this platform", map[string]string{"reason": "other"})
	}
	if termRaw {
		return Ok(Unit{})
	}
	if !platformIsTTY(terminalStdinFD) {
		return ErrAt[Unit](pos, "terminal-raw", "terminal.enter-raw requires standard input to be a terminal", map[string]string{"reason": "not-a-tty"})
	}
	saved, err := platformEnterRaw(terminalStdinFD)
	if err != nil {
		return ErrAt[Unit](pos, "terminal-raw", fmt.Sprintf("terminal.enter-raw failed: %v", err), map[string]string{"reason": "ioctl-failed"})
	}
	termSaved, termRaw = saved, true
	return Ok(Unit{})
}

// TerminalLeaveRaw is terminal.leave-raw: restore the cooked state captured
// by enter-raw. Leaving when not raw is a no-op. A restore failure is a hard
// diagnostic and leaves raw mode active so exit cleanup may retry.
func TerminalLeaveRaw(pos Pos) Unit {
	termMu.Lock()
	defer termMu.Unlock()
	if !termRaw {
		return Unit{}
	}
	if err := platformLeaveRaw(terminalStdinFD, termSaved); err != nil {
		panic(&Error{Pos: pos, Code: "terminal-raw", Operation: "terminal.leave-raw",
			Message: fmt.Sprintf("terminal.leave-raw failed: %v", err),
			Details: map[string]string{"reason": "ioctl-failed"}})
	}
	termRaw = false
	return Unit{}
}

// RestoreTerminalBestEffort returns the terminal to cooked mode when raw
// mode is active, ignoring failures. It is the exit-path safety net: when
// raw mode was never entered it is a single flag check with no syscall.
func RestoreTerminalBestEffort() {
	termMu.Lock()
	defer termMu.Unlock()
	if !termRaw {
		return
	}
	if err := platformLeaveRaw(terminalStdinFD, termSaved); err == nil {
		termRaw = false
	}
}

// TerminalRawActive reports whether raw mode is active (tests and the
// interpreter's read-line path consult it).
func TerminalRawActive() bool {
	termMu.Lock()
	defer termMu.Unlock()
	return termRaw
}

// TerminalSize is terminal.size: one atomic window-size query on the first
// terminal among stdout, stderr, and stdin.
func TerminalSize(pos Pos) Result[TerminalSizeValue] {
	if !terminalSupported {
		return ErrAt[TerminalSizeValue](pos, "terminal-size", "terminal.size is not supported on this platform", map[string]string{"reason": "other"})
	}
	for _, fd := range []int{terminalStdoutFD, terminalStderrFD, terminalStdinFD} {
		if !platformIsTTY(fd) {
			continue
		}
		cols, rows, err := platformSize(fd)
		if err != nil {
			return ErrAt[TerminalSizeValue](pos, "terminal-size", fmt.Sprintf("terminal.size failed: %v", err), map[string]string{"reason": "ioctl-failed"})
		}
		return Ok(TerminalSizeValue{Cols: I64(int64(cols)), Rows: I64(int64(rows))})
	}
	return ErrAt[TerminalSizeValue](pos, "terminal-size", "terminal.size requires a terminal", map[string]string{"reason": "not-a-tty"})
}

// KeySource supplies bytes to the key decoder with timeout waits: buffered
// bytes first, otherwise a bounded wait for the stream.
type KeySource interface {
	// ReadByteTimeout returns one byte if one arrives within timeout;
	// ok=false reports the timeout with no byte. A read failure returns err.
	ReadByteTimeout(timeout time.Duration) (b byte, ok bool, err error)
}

// TerminalReadKey is terminal.read-key over an explicit byte source. The
// timeout argument is validated first, then raw mode, then a pending
// cancellation; a cancelled read consumes the pending flag once.
func TerminalReadKey(pos Pos, timeoutMS Int, cancel *Cancel, src KeySource) Result[Option[string]] {
	if timeoutMS.Negative() {
		return ErrAt[Option[string]](pos, "terminal-raw", fmt.Sprintf("terminal.read-key timeout must be non-negative, found %s", Str(timeoutMS)), map[string]string{"reason": "invalid-argument"})
	}
	if !terminalSupported {
		return ErrAt[Option[string]](pos, "terminal-raw", "terminal.read-key is not supported on this platform", map[string]string{"reason": "other"})
	}
	termMu.Lock()
	raw := termRaw
	termMu.Unlock()
	if !raw {
		return ErrAt[Option[string]](pos, "terminal-raw", "terminal.read-key requires raw mode; call terminal.enter-raw first", map[string]string{"reason": "not-raw"})
	}
	k := &keyRead{src: src, cancel: cancel}
	if k.cancelled() {
		return CancelledResult[Option[string]](pos, "terminal.read-key")
	}
	key, ok, err := k.read(timeoutMS)
	if err == errKeyCancelled {
		return CancelledResult[Option[string]](pos, "terminal.read-key")
	}
	if err != nil {
		return ErrAt[Option[string]](pos, "terminal-raw", fmt.Sprintf("terminal.read-key failed: %v", err), map[string]string{"reason": "ioctl-failed"})
	}
	if !ok {
		return Ok(None[string]())
	}
	return Ok(Some(key))
}

// TerminalReadKeyActive is terminal.read-key in a compiled native program:
// the active cancellation and the shared stdin stream (the line pump when
// one owns it).
func TerminalReadKeyActive(pos Pos, timeoutMS Int) Result[Option[string]] {
	var src KeySource
	if src = platformConsoleSource(); src == nil {
		if stdinPump != nil {
			src = pumpKeySource{stdinPump}
		} else {
			src = fdKeySource{reader: stdin, fd: terminalStdinFD}
		}
	}
	return TerminalReadKey(pos, timeoutMS, activeCancel, src)
}

// NewPumpKeySource routes key reads through a line pump that owns the input
// stream, so an abandoned cancelled read-line never races a raw key read.
func NewPumpKeySource(pump *LinePump) KeySource { return pumpKeySource{pump} }

// NewStdinKeySource wraps a shared buffered reader over standard input for
// the interpreter's key reads: buffered bytes first, then a poll on stdin.
func NewStdinKeySource(reader *bufio.Reader) KeySource {
	return fdKeySource{reader: reader, fd: terminalStdinFD}
}

// StdinPollSupported reports whether the platform can poll stdin before
// reading, so a line pump can return to idle between reads.
func StdinPollSupported() bool { return stdinPollSupported() }

// PlatformConsoleSource returns the platform's whole-event key source
// (Windows console input events), or nil when key reads come from the byte
// stream (Unix).
func PlatformConsoleSource() KeySource { return platformConsoleSource() }
