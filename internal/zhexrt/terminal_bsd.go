//go:build freebsd || openbsd || netbsd || dragonfly

package zhexrt

import (
	"syscall"
	"time"
	"unsafe"
)

const terminalSupported = true

// savedTerminalState is the cooked termios captured by enter-raw.
type savedTerminalState = syscall.Termios

func ioctlTermios(fd int, req uintptr, t *syscall.Termios) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, uintptr(unsafe.Pointer(t)))
	if errno != 0 {
		return errno
	}
	return nil
}

func platformIsTTY(fd int) bool {
	var t syscall.Termios
	return ioctlTermios(fd, syscall.TIOCGETA, &t) == nil
}

func platformSize(fd int) (cols, rows int, err error) {
	var ws struct{ Row, Col, Xpixel, Ypixel uint16 }
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&ws))); errno != 0 {
		return 0, 0, errno
	}
	return int(ws.Col), int(ws.Row), nil
}

// platformEnterRaw applies the cfmakeraw-equivalent flags x/term.MakeRaw
// uses: input and output translations off, echo/canonical/signal processing
// off, 8-bit characters, one-byte reads.
func platformEnterRaw(fd int) (savedTerminalState, error) {
	var old syscall.Termios
	if err := ioctlTermios(fd, syscall.TIOCGETA, &old); err != nil {
		return old, err
	}
	raw := old
	raw.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP | syscall.INLCR | syscall.IGNCR | syscall.ICRNL | syscall.IXON
	raw.Oflag &^= syscall.OPOST
	raw.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	raw.Cflag &^= syscall.CSIZE | syscall.PARENB
	raw.Cflag |= syscall.CS8
	raw.Cc[syscall.VMIN] = 1
	raw.Cc[syscall.VTIME] = 0
	if err := ioctlTermios(fd, syscall.TIOCSETA, &raw); err != nil {
		return old, err
	}
	return old, nil
}

func platformLeaveRaw(fd int, saved savedTerminalState) error {
	return ioctlTermios(fd, syscall.TIOCSETA, &saved)
}

// waitReadable waits for fd to become readable within timeout using select.
// Only descriptors below 64 are supported — the terminal words inspect the
// process's standard descriptors.
func waitReadable(fd int, timeout time.Duration) bool {
	if fd < 0 || fd >= 64 {
		return false
	}
	deadline := time.Now().Add(timeout)
	for {
		var set syscall.FdSet
		// The fd_set is one array of words; set the bit for fd directly so
		// every BSD's field spelling works.
		raw := (*[64]byte)(unsafe.Pointer(&set))
		raw[fd/8] |= 1 << (uint(fd) % 8)
		wait := time.Until(deadline)
		if wait < 0 {
			wait = 0
		}
		tv := syscall.NsecToTimeval(wait.Nanoseconds())
		err := syscall.Select(fd+1, &set, nil, nil, &tv)
		if err == syscall.EINTR {
			if !time.Now().Before(deadline) {
				return false
			}
			continue
		}
		return err == nil
	}
}

// stdinPollSupported reports whether stdin reads can poll before blocking,
// letting an abandoned read-line return to idle beside raw key reads.
func stdinPollSupported() bool { return true }

// platformConsoleSource returns the platform's whole-event key source, or
// nil when key reads come from the byte stream (Unix).
func platformConsoleSource() KeySource { return nil }
