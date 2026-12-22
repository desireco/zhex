//go:build windows

package zhexrt

import (
	"errors"
	"os"
	"syscall"
	"time"
	"unsafe"
)

const terminalSupported = true

// savedTerminalState is the cooked console input mode captured by enter-raw.
type savedTerminalState = uint32

var (
	kernel32                       = syscall.NewLazyDLL("kernel32.dll")
	procGetConsoleMode             = kernel32.NewProc("GetConsoleMode")
	procSetConsoleMode             = kernel32.NewProc("SetConsoleMode")
	procGetConsoleScreenBufferInfo = kernel32.NewProc("GetConsoleScreenBufferInfo")
	procReadConsoleInputW          = kernel32.NewProc("ReadConsoleInputW")
	procWaitForSingleObject        = kernel32.NewProc("WaitForSingleObject")
)

const (
	enableProcessedInput = 0x0001
	enableLineInput      = 0x0002
	enableEchoInput      = 0x0004
)

// winHandle maps a process descriptor number to its Windows console handle.
func winHandle(fd int) syscall.Handle {
	switch fd {
	case 0:
		return syscall.Handle(os.Stdin.Fd())
	case 1:
		return syscall.Handle(os.Stdout.Fd())
	case 2:
		return syscall.Handle(os.Stderr.Fd())
	}
	return syscall.InvalidHandle
}

func platformIsTTY(fd int) bool {
	var mode uint32
	r, _, _ := procGetConsoleMode.Call(uintptr(winHandle(fd)), uintptr(unsafe.Pointer(&mode)))
	return r != 0
}

func platformSize(fd int) (cols, rows int, err error) {
	var info winConsoleScreenBufferInfo
	r, _, callErr := procGetConsoleScreenBufferInfo.Call(uintptr(winHandle(fd)), uintptr(unsafe.Pointer(&info)))
	if r == 0 {
		return 0, 0, callErr
	}
	return int(info.Window.Right-info.Window.Left) + 1, int(info.Window.Bottom-info.Window.Top) + 1, nil
}

func platformEnterRaw(fd int) (savedTerminalState, error) {
	handle := winHandle(fd)
	var mode uint32
	r, _, callErr := procGetConsoleMode.Call(uintptr(handle), uintptr(unsafe.Pointer(&mode)))
	if r == 0 {
		return 0, callErr
	}
	raw := mode &^ (enableEchoInput | enableLineInput | enableProcessedInput)
	r, _, callErr = procSetConsoleMode.Call(uintptr(handle), uintptr(raw))
	if r == 0 {
		return mode, callErr
	}
	return mode, nil
}

func platformLeaveRaw(fd int, saved savedTerminalState) error {
	r, _, callErr := procSetConsoleMode.Call(uintptr(winHandle(fd)), uintptr(saved))
	if r == 0 {
		return callErr
	}
	return nil
}

// waitReadable waits for the console handle to become readable within
// timeout. Windows keeps the blocking line-pump path; the terminal words use
// console input events.
func waitReadable(fd int, timeout time.Duration) bool {
	ms := uint32(timeout / time.Millisecond)
	wait, _, _ := procWaitForSingleObject.Call(uintptr(winHandle(fd)), uintptr(ms))
	return wait == 0
}

// stdinPollSupported is false on Windows: the line pump keeps blocking
// reads, and raw key reads consume console input events instead.
func stdinPollSupported() bool { return false }

func platformConsoleSource() KeySource { return &winConsoleSource{} }

type winCoord struct{ X, Y int16 }

type winSmallRect struct{ Left, Top, Right, Bottom int16 }

type winConsoleScreenBufferInfo struct {
	Size              winCoord
	CursorPosition    winCoord
	Attributes        uint16
	Window            winSmallRect
	MaximumWindowSize winCoord
}

// winInputRecord mirrors INPUT_RECORD: a 2-byte event type, 2 bytes of
// alignment, and a 16-byte event union.
type winInputRecord struct {
	EventType uint16
	_         uint16
	Event     [16]byte
}

type winKeyEventRecord struct {
	KeyDown         int32
	RepeatCount     uint16
	VirtualKeyCode  uint16
	VirtualScanCode uint16
	UnicodeChar     uint16
	ControlKeyState uint32
}

// Virtual-key codes and the shift state bit the console reports for Shift+Tab.
const (
	vkBack       = 0x08
	vkTab        = 0x09
	vkReturn     = 0x0d
	vkEscape     = 0x1b
	vkPrior      = 0x21
	vkNext       = 0x22
	vkEnd        = 0x23
	vkHome       = 0x24
	vkLeft       = 0x25
	vkUp         = 0x26
	vkRight      = 0x27
	vkDown       = 0x28
	vkDelete     = 0x2e
	shiftPressed = 0x0010
)

// translateConsoleKey maps one key-down console event to the pinned key
// strings the Unix decoder produces: arrows/Home/End/Delete/PgUp/PgDn and
// Shift+Tab become their ANSI sequences, Backspace is 0x7f, and every other
// key is its Unicode character (control characters included).
func translateConsoleKey(vk, ch uint16, state uint32) (string, bool) {
	switch vk {
	case vkUp:
		return "\x1b[A", true
	case vkDown:
		return "\x1b[B", true
	case vkRight:
		return "\x1b[C", true
	case vkLeft:
		return "\x1b[D", true
	case vkHome:
		return "\x1b[H", true
	case vkEnd:
		return "\x1b[F", true
	case vkDelete:
		return "\x1b[3~", true
	case vkPrior:
		return "\x1b[5~", true
	case vkNext:
		return "\x1b[6~", true
	case vkTab:
		if state&shiftPressed != 0 {
			return "\x1b[Z", true
		}
		return "\t", true
	case vkBack:
		return "\x7f", true
	case vkReturn:
		return "\r", true
	case vkEscape:
		return "\x1b", true
	}
	if ch != 0 {
		return string(rune(ch)), true
	}
	return "", false
}

// winConsoleSource expands console key events into the byte stream the key
// decoder groups, so Windows yields the same pinned key strings as Unix.
type winConsoleSource struct {
	pending []byte
}

func (s *winConsoleSource) ReadByteTimeout(timeout time.Duration) (byte, bool, error) {
	if len(s.pending) > 0 {
		b := s.pending[0]
		s.pending = s.pending[1:]
		return b, true, nil
	}
	handle := winHandle(0)
	deadline := time.Now().Add(timeout)
	for {
		remaining := time.Until(deadline)
		if remaining < 0 {
			remaining = 0
		}
		ms := uint32(remaining / time.Millisecond)
		if remaining > 0 && ms == 0 {
			ms = 1
		}
		wait, _, _ := procWaitForSingleObject.Call(uintptr(handle), uintptr(ms))
		if wait == ^uintptr(0) {
			return 0, false, errors.New("waiting for console input failed")
		}
		if wait != 0 {
			return 0, false, nil // timeout
		}
		var rec winInputRecord
		var n uint32
		r, _, callErr := procReadConsoleInputW.Call(uintptr(handle), uintptr(unsafe.Pointer(&rec)), 1, uintptr(unsafe.Pointer(&n)))
		if r == 0 {
			return 0, false, callErr
		}
		if n == 0 || rec.EventType != 1 { // only KEY_EVENT records
			if !time.Now().Before(deadline) {
				return 0, false, nil
			}
			continue
		}
		key := (*winKeyEventRecord)(unsafe.Pointer(&rec.Event))
		if key.KeyDown == 0 {
			if !time.Now().Before(deadline) {
				return 0, false, nil
			}
			continue
		}
		if text, ok := translateConsoleKey(key.VirtualKeyCode, key.UnicodeChar, key.ControlKeyState); ok {
			s.pending = append(s.pending, text...)
			b := s.pending[0]
			s.pending = s.pending[1:]
			return b, true, nil
		}
		if !time.Now().Before(deadline) {
			return 0, false, nil
		}
	}
}
