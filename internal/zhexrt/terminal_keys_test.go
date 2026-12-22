package zhexrt

import (
	"errors"
	"testing"
	"time"
)

// scriptedSource feeds a fixed byte queue; reads past the end report the
// timeout with no byte, so the decoder's escape waits are exercised in real
// (short) time.
type scriptedSource struct {
	bytes []byte
	pos   int
}

func (s *scriptedSource) ReadByteTimeout(timeout time.Duration) (byte, bool, error) {
	if s.pos >= len(s.bytes) {
		if timeout > 0 {
			time.Sleep(timeout)
		}
		return 0, false, nil
	}
	b := s.bytes[s.pos]
	s.pos++
	return b, true, nil
}

func decodeScripted(t *testing.T, bytes ...byte) string {
	t.Helper()
	k := &keyRead{src: &scriptedSource{bytes: bytes}}
	key, ok, err := k.read(I64(0))
	if err != nil || !ok {
		t.Fatalf("decode %q = err %v ok %v", bytes, err, ok)
	}
	return key
}

// TestTerminalKeyDecoderUTF8RunesAndControlChars pins the plain-key layer:
// one UTF-8 rune per keypress, control bytes as one-byte strings, and an
// invalid lead byte as U+FFFD consuming that byte.
func TestTerminalKeyDecoderUTF8RunesAndControlChars(t *testing.T) {
	for _, tc := range []struct {
		name  string
		bytes []byte
		want  string
	}{
		{"ascii", []byte{'a'}, "a"},
		{"two-byte rune", []byte{0xc3, 0xa9}, "é"},
		{"four-byte rune", []byte{0xf0, 0x9d, 0x84, 0x9e}, "𝄞"},
		{"carriage return", []byte{'\r'}, "\r"},
		{"tab", []byte{'\t'}, "\t"},
		{"backspace", []byte{0x7f}, "\x7f"},
		{"ctrl-c", []byte{0x03}, "\x03"},
		{"ctrl-d", []byte{0x04}, "\x04"},
		{"newline", []byte{'\n'}, "\n"},
		{"esc is an escape", []byte{0x1b, 'a'}, "\x1ba"},
		{"invalid lead byte", []byte{0xff}, "\uFFFD"},
		{"invalid continuation", []byte{0xc3, 0x28}, "\uFFFD"},
		{"invalid lead 0x80", []byte{0x80}, "\uFFFD"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := decodeScripted(t, tc.bytes...); got != tc.want {
				t.Fatalf("decode = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestTerminalKeyDecoderPinnedSequences pins the recognized escape set: the
// sequences arrive grouped exactly as the terminal sent them.
func TestTerminalKeyDecoderPinnedSequences(t *testing.T) {
	for _, seq := range []string{
		"\x1b[A", "\x1b[B", "\x1b[C", "\x1b[D",
		"\x1b[H", "\x1b[F",
		"\x1b[3~", "\x1b[5~", "\x1b[6~", "\x1b[Z",
	} {
		if got := decodeScripted(t, []byte(seq)...); got != seq {
			t.Fatalf("decode %q = %q, want the sequence intact", seq, got)
		}
	}
}

// TestTerminalKeyDecoderLoneEscapeTimesOut pins lone-ESC disambiguation: an
// ESC with no continuation inside the escape timeout returns "\x1b" alone.
func TestTerminalKeyDecoderLoneEscapeTimesOut(t *testing.T) {
	k := &keyRead{src: &scriptedSource{bytes: []byte{0x1b}}}
	start := time.Now()
	key, ok, err := k.read(I64(0))
	elapsed := time.Since(start)
	if err != nil || !ok || key != "\x1b" {
		t.Fatalf("lone ESC = %q ok %v err %v; want \\x1b", key, ok, err)
	}
	if elapsed < KeyEscapeTimeout-15*time.Millisecond {
		t.Fatalf("lone ESC returned after %v; want the %v escape timeout", elapsed, KeyEscapeTimeout)
	}
}

// TestTerminalKeyDecoderUnrecognizedSequencesReturnIntact: unknown CSI and
// SS3 sequences, Alt+key, and a truncated sequence all return what was
// collected — bounded, never hanging.
func TestTerminalKeyDecoderUnrecognizedSequencesReturnIntact(t *testing.T) {
	for _, tc := range []struct {
		name  string
		bytes []byte
		want  string
	}{
		{"ctrl-arrow", []byte("\x1b[1;5A"), "\x1b[1;5A"},
		{"unknown tilde", []byte("\x1b[99~"), "\x1b[99~"},
		{"ss3", []byte("\x1bOA"), "\x1bOA"},
		{"alt-key", []byte("\x1ba"), "\x1ba"},
		{"alt-rune", []byte("\x1b\xc3\xa9"), "\x1bé"},
		{"truncated csi", []byte("\x1b[1"), "\x1b[1"},
		{"csi invalid high byte sanitized", []byte{0x1b, '[', 0xff, 'A'}, "\x1b[\uFFFDA"},
		{"ss3 invalid high byte sanitized", []byte{0x1b, 'O', 0xff}, "\x1bO\uFFFD"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := decodeScripted(t, tc.bytes...); got != tc.want {
				t.Fatalf("decode = %q, want %q", got, tc.want)
			}
		})
	}
	t.Run("bounded at the escape length cap", func(t *testing.T) {
		bytes := []byte{0x1b, '['}
		for i := 0; i < 64; i++ { // parameters that never reach a final byte
			bytes = append(bytes, '0')
		}
		k := &keyRead{src: &scriptedSource{bytes: bytes}}
		key, ok, err := k.read(I64(0))
		if err != nil || !ok {
			t.Fatalf("decode = err %v ok %v", err, ok)
		}
		if len(key) != KeyMaxEscapeLen {
			t.Fatalf("sequence length = %d, want the cap %d", len(key), KeyMaxEscapeLen)
		}
	})
}

// TestTerminalKeyDecoderTimeoutZeroPollAndPositiveTimeoutNone pins the poll
// and timeout halves: timeout 0 reports none without waiting, a positive
// timeout waits and reports none, and a byte inside the window is returned.
func TestTerminalKeyDecoderTimeoutZeroPollAndPositiveTimeoutNone(t *testing.T) {
	empty := &scriptedSource{}
	k := &keyRead{src: empty}
	start := time.Now()
	if _, ok, err := k.read(I64(0)); err != nil || ok {
		t.Fatalf("poll on empty source = ok %v err %v; want none", ok, err)
	}
	if elapsed := time.Since(start); elapsed > 50*time.Millisecond {
		t.Fatalf("timeout 0 waited %v; want an immediate poll", elapsed)
	}
	k = &keyRead{src: &scriptedSource{}}
	start = time.Now()
	if _, ok, err := k.read(I64(80)); err != nil || ok {
		t.Fatalf("80ms wait on empty source = ok %v err %v; want none", ok, err)
	}
	if elapsed := time.Since(start); elapsed < 70*time.Millisecond {
		t.Fatalf("80ms timeout returned after %v; want the wait to hold", elapsed)
	}
	k = &keyRead{src: &scriptedSource{bytes: []byte("z")}}
	key, ok, err := k.read(I64(200))
	if err != nil || !ok || key != "z" {
		t.Fatalf("ready key = %q ok %v err %v; want z", key, ok, err)
	}
}

// TestTerminalKeyDecoderCancellation pins the read-key cancellation seam: a
// pending cancellation before the read and one arriving while waiting both
// return the cancellation sentinel, consuming the flag once.
func TestTerminalKeyDecoderCancellation(t *testing.T) {
	cancel := NewCancel()
	cancel.Signal()
	k := &keyRead{src: &scriptedSource{bytes: []byte("x")}, cancel: cancel}
	if _, _, err := k.read(I64(0)); !errors.Is(err, errKeyCancelled) {
		t.Fatalf("pending cancel = %v; want the cancellation sentinel", err)
	}
	if cancel.Pending() {
		t.Fatal("cancellation was not consumed")
	}
	// A fresh cancel signalled mid-wait wakes the poll slices.
	cancel = NewCancel()
	k = &keyRead{src: &scriptedSource{}, cancel: cancel}
	go func() {
		time.Sleep(30 * time.Millisecond)
		cancel.Signal()
	}()
	start := time.Now()
	if _, _, err := k.read(I64(10000)); !errors.Is(err, errKeyCancelled) {
		t.Fatalf("mid-wait cancel = %v; want the cancellation sentinel", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("cancellation took %v; want the 25ms poll slices", elapsed)
	}
	if cancel.Pending() {
		t.Fatal("mid-wait cancellation was not consumed")
	}
	// The consumed flag re-arms: the next read proceeds normally.
	if _, ok, err := (&keyRead{src: &scriptedSource{bytes: []byte("y")}, cancel: cancel}).read(I64(0)); err != nil || !ok {
		t.Fatalf("read after cancellation = ok %v err %v", ok, err)
	}
}
