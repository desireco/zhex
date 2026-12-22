package zhexrt

import (
	"bufio"
	"errors"
	"time"
	"unicode/utf8"
)

// errKeyCancelled is the decoder's cancellation sentinel; TerminalReadKey
// converts it into the cataloged cancelled error.
var errKeyCancelled = errors.New("zhexrt: key read cancelled")

// keyRead drives one read-key call: the overall deadline for the first byte
// and the escape-continuation timeout for grouping.
type keyRead struct {
	src      KeySource
	cancel   *Cancel
	deadline time.Time // zero means poll only (timeout 0)
}

// cancelled consumes and reports a pending cancellation.
func (k *keyRead) cancelled() bool {
	return k.cancel.Consume()
}

// maxKeyWait clamps a timeout too large to represent: the deadline is far
// past any practical wait instead of overflowing.
const maxKeyWait = time.Duration(1<<62 - 1)

// first waits for the leading byte within the overall timeout, polling in
// KeyCancelSlice slices so a pending cancellation is observed promptly.
// timeoutMS 0 polls once and reports none immediately.
func (k *keyRead) first(timeoutMS Int) (b byte, ok bool, err error) {
	if !timeoutMS.IsZero() {
		if !timeoutMS.Fits64() {
			k.deadline = time.Now().Add(maxKeyWait)
		} else if ms := timeoutMS.AsInt64(); ms > int64(maxKeyWait/time.Millisecond) {
			k.deadline = time.Now().Add(maxKeyWait)
		} else {
			k.deadline = time.Now().Add(time.Duration(ms) * time.Millisecond)
		}
		for {
			if k.cancelled() {
				return 0, false, errKeyCancelled
			}
			remaining := time.Until(k.deadline)
			if remaining <= 0 {
				return 0, false, nil
			}
			slice := remaining
			if slice > KeyCancelSlice {
				slice = KeyCancelSlice
			}
			b, ok, err := k.src.ReadByteTimeout(slice)
			if err != nil || ok {
				return b, ok, err
			}
		}
	}
	if k.cancelled() {
		return 0, false, errKeyCancelled
	}
	return k.src.ReadByteTimeout(0)
}

// next waits KeyEscapeTimeout for one continuation byte inside an escape
// sequence or multibyte rune, checking cancellation first.
func (k *keyRead) next() (b byte, ok bool, err error) {
	if k.cancelled() {
		return 0, false, errKeyCancelled
	}
	return k.src.ReadByteTimeout(KeyEscapeTimeout)
}

// read decodes one grouped keypress: a UTF-8 rune, a control byte, or an
// ANSI escape sequence returned intact.
func (k *keyRead) read(timeoutMS Int) (key string, ok bool, err error) {
	b, got, err := k.first(timeoutMS)
	if err != nil || !got {
		return "", false, err
	}
	if b == 0x1b {
		return k.escape()
	}
	if b < 0x20 || b == 0x7f {
		return string([]byte{b}), true, nil
	}
	return k.rune(b)
}

// rune decodes one UTF-8 rune starting at the already-read lead byte; an
// ASCII byte is itself. An invalid or truncated sequence decodes to U+FFFD,
// consuming the bytes read.
func (k *keyRead) rune(lead byte) (string, bool, error) {
	if lead < 0x80 {
		return string([]byte{lead}), true, nil
	}
	n := 0
	switch {
	case lead >= 0xc2 && lead <= 0xdf:
		n = 2
	case lead >= 0xe0 && lead <= 0xef:
		n = 3
	case lead >= 0xf0 && lead <= 0xf4:
		n = 4
	}
	if n == 0 {
		return "\uFFFD", true, nil
	}
	buf := []byte{lead}
	for len(buf) < n {
		b, ok, err := k.next()
		if err != nil {
			return "", false, err
		}
		if !ok {
			break // timeout mid-rune: the partial bytes become U+FFFD
		}
		buf = append(buf, b)
	}
	if r, _ := utf8.DecodeRune(buf); r != utf8.RuneError {
		return string(r), true, nil
	}
	return "\uFFFD", true, nil
}

// safeKeyString ensures every returned escape sequence is valid UTF-8.
func safeKeyString(seq []byte) string {
	if utf8.Valid(seq) {
		return string(seq)
	}
	return UTF8DecodeLossy(seq)
}

// escape decodes one escape sequence starting after the ESC byte. Every
// continuation wait is bounded, so a truncated or unrecognized sequence
// never hangs and returns what was collected intact.
func (k *keyRead) escape() (string, bool, error) {
	seq := []byte{0x1b}
	b, ok, err := k.next()
	if err != nil {
		return "", false, err
	}
	if !ok {
		return string(seq), true, nil // lone ESC
	}
	seq = append(seq, b)
	switch b {
	case '[':
		// CSI: parameter and intermediate bytes until a final byte
		// 0x40..0x7e, bounded by KeyMaxEscapeLen.
		for len(seq) < KeyMaxEscapeLen {
			b, ok, err := k.next()
			if err != nil {
				return "", false, err
			}
			if !ok {
				return safeKeyString(seq), true, nil
			}
			seq = append(seq, b)
			if b >= 0x40 && b <= 0x7e {
				return safeKeyString(seq), true, nil
			}
		}
		return safeKeyString(seq), true, nil
	case 'O':
		// SS3: one more byte.
		if len(seq) < KeyMaxEscapeLen {
			b, ok, err := k.next()
			if err != nil {
				return "", false, err
			}
			if ok {
				seq = append(seq, b)
			}
		}
		return safeKeyString(seq), true, nil
	default:
		// ESC + an ordinary key is Alt+key; a multibyte rune completes.
		if b >= 0x80 {
			key, _, err := k.rune(b)
			if err != nil {
				return "", false, err
			}
			return "\x1b" + key, true, nil
		}
		return string(seq), true, nil
	}
}

// fdKeySource reads one shared buffered reader over a pollable descriptor:
// buffered bytes first, otherwise a bounded wait for the descriptor then a
// single byte — so key reads and read-line share one buffer, never two
// readers.
type fdKeySource struct {
	reader *bufio.Reader
	fd     int
}

func (s fdKeySource) ReadByteTimeout(timeout time.Duration) (byte, bool, error) {
	if s.reader.Buffered() > 0 {
		b, err := s.reader.ReadByte()
		if err != nil {
			return 0, false, err
		}
		return b, true, nil
	}
	if timeout < 0 {
		timeout = 0
	}
	if !waitReadable(s.fd, timeout) {
		return 0, false, nil
	}
	b, err := s.reader.ReadByte()
	if err != nil {
		return 0, false, err
	}
	return b, true, nil
}

// pumpKeySource routes key reads through the line pump when the pump owns
// the input stream, so an abandoned cancelled read-line never races a raw
// key read.
type pumpKeySource struct {
	pump *LinePump
}

func (s pumpKeySource) ReadByteTimeout(timeout time.Duration) (byte, bool, error) {
	return s.pump.ReadByteTimeout(timeout)
}
