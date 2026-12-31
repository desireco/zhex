package zhexrt

import (
	"runtime"
	"strings"
	"testing"
)

func bufferText(b *Buffer) string {
	res := BufferToText(At("t.zhex", 1, 1), b)
	if res.Err != nil {
		return "<utf8 error: " + res.Err.Message + ">"
	}
	return res.Value
}

func mustBufferText(t *testing.T, b *Buffer) string {
	t.Helper()
	res := BufferToText(At("t.zhex", 1, 1), b)
	if res.Err != nil {
		t.Fatalf("to-text failed: %v", res.Err)
	}
	return res.Value
}

func catchFail(t *testing.T, what string, fn func()) *Error {
	t.Helper()
	var got *Error
	func() {
		defer func() {
			r := recover()
			if r == nil {
				t.Fatalf("%s: expected a runtime failure, ran clean", what)
			}
			e, ok := r.(*Error)
			if !ok {
				panic(r)
			}
			got = e
		}()
		fn()
	}()
	return got
}

// TestBufferAppendRoundTripAndLineSemantics pins the accumulator laws:
// to-text(append(new, text)) == text for every text, add-line keeps the
// \n-join contract, the empty-line marker, add-line after append("a\n"),
// append("") as a no-op, and clear.
func TestBufferAppendRoundTripAndLineSemantics(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	for _, text := range []string{"", "a", "hello\nworld", "trailing\n", "\n", "\n\n", "café € 𝄞", "line1\nline2\nline3"} {
		b := BufferAppend(pos, BufferNew(), text)
		if got := mustBufferText(t, b); got != text {
			t.Errorf("append round-trip %q = %q", text, got)
		}
		if got := BufferByteLength(b).AsInt64(); got != int64(len(text)) {
			t.Errorf("byte-length after append %q = %d, want %d", text, got, len(text))
		}
		if got := BufferToTextLossy(b); got != text {
			t.Errorf("lossy after append %q = %q", text, got)
		}
	}

	// add-line join contract: no trailing newline.
	b := BufferAddLine(pos, BufferAddLine(pos, BufferNew(), "a"), "b")
	if got := mustBufferText(t, b); got != "a\nb" {
		t.Errorf("add-line join = %q", got)
	}
	if got := BufferLineCount(pos, b); got.AsInt64() != 2 {
		t.Errorf("add-line count = %s", Str(got))
	}

	// add-line("") on an empty buffer sets the empty-line marker: one line,
	// text "", zero bytes.
	empty := BufferAddLine(pos, BufferNew(), "")
	if got := BufferByteLength(empty); got.AsInt64() != 0 {
		t.Errorf("empty add-line byte-length = %s", Str(got))
	}
	if got := BufferLineCount(pos, empty); got.AsInt64() != 1 {
		t.Errorf("empty add-line line-count = %s, want 1", Str(got))
	}
	if got := mustBufferText(t, empty); got != "" {
		t.Errorf("empty add-line to-text = %q", got)
	}
	line := BufferLine(pos, empty, I64(0))
	if line.Err != nil || line.Value != "" {
		t.Errorf("empty add-line line 0 = %q, %v", line.Value, line.Err)
	}
	// a later add-line joins after the marker.
	if got := mustBufferText(t, BufferAddLine(pos, empty, "x")); got != "\nx" {
		t.Errorf("add-line after marker = %q", got)
	}

	// add-line("") after content appends a bare newline (the old ["a", ""] join).
	if got := mustBufferText(t, BufferAddLine(pos, BufferAddLine(pos, BufferNew(), "a"), "")); got != "a\n" {
		t.Errorf("add-line empty after content = %q", got)
	}

	// add-line after append("a\n"): content exists, so "\n" + line.
	after := BufferAddLine(pos, BufferAppend(pos, BufferNew(), "a\n"), "b")
	if got := mustBufferText(t, after); got != "a\n\nb" {
		t.Errorf("add-line after append = %q", got)
	}
	if got := BufferLineCount(pos, after); got.AsInt64() != 3 {
		t.Errorf("add-line after append line-count = %s, want 3", Str(got))
	}

	// append("") is a no-op and never sets the empty-line marker.
	none := BufferAppend(pos, BufferNew(), "")
	if got := BufferLineCount(pos, none); got.AsInt64() != 0 {
		t.Errorf("append empty line-count = %s, want 0", Str(got))
	}
	if got := mustBufferText(t, BufferAddLine(pos, none, "a")); got != "a" {
		t.Errorf("append empty then add-line = %q, want a (no marker)", got)
	}
	seeded := BufferAddLine(pos, BufferNew(), "a")
	if got := mustBufferText(t, BufferAppend(pos, seeded, "")); got != "a" {
		t.Errorf("append empty after content = %q", got)
	}

	// clear resets bytes and the marker, and keeps returning the receiver.
	cleared := BufferClear(after)
	if cleared != after {
		t.Fatal("clear must return its receiver")
	}
	if got := BufferByteLength(after); got.AsInt64() != 0 {
		t.Errorf("clear byte-length = %s", Str(got))
	}
	if got := BufferLineCount(pos, after); got.AsInt64() != 0 {
		t.Errorf("clear line-count = %s, want 0", Str(got))
	}
	marked := BufferClear(BufferAddLine(pos, BufferNew(), ""))
	if got := BufferLineCount(pos, marked); got.AsInt64() != 0 {
		t.Errorf("clear after marker line-count = %s, want 0", Str(got))
	}
	if got := mustBufferText(t, BufferAddLine(pos, marked, "a")); got != "a" {
		t.Errorf("add-line after clear = %q, want a", got)
	}
}

// TestBufferAppendBytesSnapshotImmutability pins to-bytes as a total fresh
// snapshot: later appends, clears, and set-line calls never alias it.
func TestBufferAppendBytesSnapshotImmutability(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	raw := BytesFromBytes([]byte{0x00, 0xFF, 0x41, 0x80, 0x0A})
	b := BufferAppendBytes(pos, BufferNew(), raw)
	if got := BufferByteLength(b); got.AsInt64() != 5 {
		t.Fatalf("byte-length = %s, want 5", Str(got))
	}
	snap := BufferToBytes(b)
	if string(BytesData(snap)) != string([]byte{0x00, 0xFF, 0x41, 0x80, 0x0A}) {
		t.Fatalf("snapshot = %v", BytesData(snap))
	}
	BufferAppend(pos, b, "tail")
	if string(BytesData(snap)) != string([]byte{0x00, 0xFF, 0x41, 0x80, 0x0A}) {
		t.Fatalf("append mutated the snapshot: %v", BytesData(snap))
	}
	BufferAppendBytes(pos, b, BytesFromBytes([]byte{1, 2}))
	if string(BytesData(snap)) != string([]byte{0x00, 0xFF, 0x41, 0x80, 0x0A}) {
		t.Fatalf("append-bytes mutated the snapshot: %v", BytesData(snap))
	}
	BufferClear(b)
	if string(BytesData(snap)) != string([]byte{0x00, 0xFF, 0x41, 0x80, 0x0A}) {
		t.Fatalf("clear mutated the snapshot: %v", BytesData(snap))
	}
	text := BufferAddLine(pos, BufferNew(), "one")
	second := BufferToBytes(text)
	if res := BufferSetLine(pos, text, I64(0), "ONE"); res.Err != nil {
		t.Fatalf("set-line: %v", res.Err)
	}
	if string(BytesData(second)) != "one" {
		t.Fatalf("set-line mutated the snapshot: %q", BytesData(second))
	}
	// empty buffer -> empty Bytes
	empty := BufferToBytes(BufferNew())
	if BytesLength(empty) != I64(0) || len(BytesData(empty)) != 0 {
		t.Fatalf("empty snapshot = %v", BytesData(empty))
	}
	// append-bytes with empty Bytes is a no-op that keeps the receiver.
	kept := BufferAppendBytes(pos, BufferNew(), BytesEmpty())
	if kept == nil || BufferByteLength(kept).AsInt64() != 0 {
		t.Fatal("append-bytes empty must be a no-op")
	}
	// the appended bytes are copied: mutating the source never leaks in.
	source := BytesFromBytes([]byte{9, 9})
	b2 := BufferAppendBytes(pos, BufferNew(), source)
	BytesData(source)[0] = 7 //nolint: the caller misbehaving on purpose
	if got := string(BytesData(BufferToBytes(b2))); got != string([]byte{9, 9}) {
		t.Fatalf("append-bytes aliased its source: %v", got)
	}
}

// TestBufferUTF8StrictAndLossyVectors reuses the #350 maximal-subpart
// vectors: strict to-text fails buffer-utf8 inside the Result with the
// fixed message, lossy matches bytes.to-utf8-lossy, and both agree on
// valid input.
func TestBufferUTF8StrictAndLossyVectors(t *testing.T) {
	pos := At("t.zhex", 3, 7)
	fffd := "\uFFFD"
	vectors := []struct {
		name  string
		in    []byte
		lossy string
		valid bool
	}{
		{"FF FE", []byte{0xFF, 0xFE}, fffd + fffd, false},
		{"61 C3", []byte{'a', 0xC3}, "a" + fffd, false},
		{"E2 82", []byte{0xE2, 0x82}, fffd, false},
		{"C0 AF", []byte{0xC0, 0xAF}, fffd + fffd, false},
		{"E0 80 AF", []byte{0xE0, 0x80, 0xAF}, fffd + fffd + fffd, false},
		{"F0 80 80 80", []byte{0xF0, 0x80, 0x80, 0x80}, fffd + fffd + fffd + fffd, false},
		{"ED A0 80", []byte{0xED, 0xA0, 0x80}, fffd + fffd + fffd, false},
		{"F4 90 80 80", []byte{0xF4, 0x90, 0x80, 0x80}, fffd + fffd + fffd + fffd, false},
		{"lone continuation", []byte{0x80}, fffd, false},
		{"truncated 4-byte", []byte{0xF0, 0x9F, 0x92}, fffd, false},
		{"café", []byte("café"), "café", true},
		{"euro", []byte("€"), "€", true},
		{"clef", []byte("𝄞"), "𝄞", true},
	}
	for _, tc := range vectors {
		t.Run(tc.name, func(t *testing.T) {
			b := BufferAppendBytes(pos, BufferNew(), BytesFromBytes(append([]byte(nil), tc.in...)))
			if got := BufferToTextLossy(b); got != tc.lossy {
				t.Errorf("to-text-lossy(% x) = %q, want %q", tc.in, got, tc.lossy)
			}
			if got := UTF8DecodeLossy(tc.in); got != tc.lossy {
				t.Errorf("helper drift: UTF8DecodeLossy(% x) = %q, want %q", tc.in, got, tc.lossy)
			}
			res := BufferToText(pos, b)
			if tc.valid {
				if res.Err != nil || res.Value != tc.lossy {
					t.Errorf("to-text(% x) = %q, %v; want %q", tc.in, res.Value, res.Err, tc.lossy)
				}
				return
			}
			if res.Err == nil {
				t.Fatalf("to-text(% x) accepted invalid bytes as %q", tc.in, res.Value)
			}
			if res.Err.Code != "buffer-utf8" || res.Err.Message != "buffer content is not valid UTF-8" || res.Err.Operation != "buffer.to-text" {
				t.Errorf("to-text(% x) err = %+v", tc.in, res.Err)
			}
			if res.Err.Pos != pos {
				t.Errorf("to-text err pos = %v, want %v", res.Err.Pos, pos)
			}
		})
	}
}

// TestBufferLineViewsAndUTF8Failures pins the \n-delimited line views over
// raw bytes: trailing empty line, the empty-line marker, UTF-8 validation
// preceding every bounds check, the buffer-range message and details, and
// set-line with embedded newlines.
func TestBufferLineViewsAndUTF8Failures(t *testing.T) {
	pos := At("t.zhex", 2, 5)

	// raw text: add-line("") twice -> "\n" -> two empty lines.
	two := BufferAddLine(pos, BufferAddLine(pos, BufferNew(), ""), "")
	if got := mustBufferText(t, two); got != "\n" {
		t.Fatalf("two empty lines = %q", got)
	}
	if got := BufferLineCount(pos, two); got.AsInt64() != 2 {
		t.Errorf("two empty lines count = %s, want 2", Str(got))
	}

	// append("a\n") -> two lines: "a" and the trailing empty one.
	trailing := BufferAppend(pos, BufferNew(), "a\n")
	if got := BufferLineCount(pos, trailing); got.AsInt64() != 2 {
		t.Errorf("trailing newline count = %s, want 2", Str(got))
	}
	if res := BufferLine(pos, trailing, I64(1)); res.Err != nil || res.Value != "" {
		t.Errorf("trailing empty line = %q, %v", res.Value, res.Err)
	}

	// line views over appended multi-line text.
	raw := BufferAppend(pos, BufferNew(), "alpha\nbeta\ngamma")
	if got := BufferLineCount(pos, raw); got.AsInt64() != 3 {
		t.Fatalf("raw count = %s, want 3", Str(got))
	}
	for i, want := range []string{"alpha", "beta", "gamma"} {
		if res := BufferLine(pos, raw, I64(int64(i))); res.Err != nil || res.Value != want {
			t.Errorf("line %d = %q, %v; want %q", i, res.Value, res.Err, want)
		}
	}

	// range failures keep the pinned message and details.
	bad := BufferLine(pos, raw, I64(3))
	if bad.Err == nil || bad.Err.Code != "buffer-range" || bad.Err.Message != "buffer index 3 is outside 0..2" || bad.Err.Operation != "buffer.line" {
		t.Fatalf("line 3 err = %+v", bad.Err)
	}
	if bad.Err.Details["index"] != "3" || bad.Err.Details["line-count"] != "3" {
		t.Errorf("line 3 details = %v", bad.Err.Details)
	}
	negative := BufferLine(pos, raw, I64(-1))
	if negative.Err == nil || negative.Err.Code != "buffer-range" || negative.Err.Message != "buffer index -1 is outside 0..2" {
		t.Errorf("line -1 err = %+v", negative.Err)
	}
	wide := BufferSetLine(pos, raw, Max, "x")
	if wide.Err == nil || wide.Err.Code != "buffer-range" || wide.Err.Message != "buffer index "+Str(Max)+" is outside 0..2" {
		t.Errorf("set-line wide err = %+v", wide.Err)
	}
	empty := BufferNew()
	if res := BufferLine(pos, empty, I64(0)); res.Err == nil || res.Err.Message != "buffer index 0 is outside 0..-1" {
		t.Errorf("empty buffer line 0 err = %+v", res.Err)
	}

	// set-line replaces one segment and preserves the delimiters.
	if res := BufferSetLine(pos, raw, I64(1), "BETA"); res.Err != nil || res.Value != raw {
		t.Fatalf("set-line 1 = %v", res.Err)
	}
	if got := mustBufferText(t, raw); got != "alpha\nBETA\ngamma" {
		t.Errorf("after set-line = %q", got)
	}
	// embedded newlines in the replacement become line breaks in later views.
	if res := BufferSetLine(pos, raw, I64(0), "one\ntwo"); res.Err != nil {
		t.Fatal(res.Err)
	}
	if got := mustBufferText(t, raw); got != "one\ntwo\nBETA\ngamma" {
		t.Errorf("after newline set-line = %q", got)
	}
	if got := BufferLineCount(pos, raw); got.AsInt64() != 4 {
		t.Errorf("newline set-line count = %s, want 4", Str(got))
	}
	// the trailing empty line is addressable.
	tail := BufferAppend(pos, BufferNew(), "a\n")
	if res := BufferSetLine(pos, tail, I64(1), "b"); res.Err != nil {
		t.Fatal(res.Err)
	}
	if got := mustBufferText(t, tail); got != "a\nb" {
		t.Errorf("set trailing empty = %q", got)
	}
	// set-line to empty shrinks the segment and keeps its delimiters.
	if res := BufferSetLine(pos, tail, I64(0), ""); res.Err != nil {
		t.Fatal(res.Err)
	}
	if got := mustBufferText(t, tail); got != "\nb" {
		t.Errorf("set-line empty = %q", got)
	}
	// setting the only line to empty keeps one empty line (byte length 0).
	solo := BufferAddLine(pos, BufferNew(), "only")
	if res := BufferSetLine(pos, solo, I64(0), ""); res.Err != nil {
		t.Fatal(res.Err)
	}
	if got := BufferByteLength(solo); got.AsInt64() != 0 {
		t.Errorf("solo set-line empty byte-length = %s", Str(got))
	}
	if got := BufferLineCount(pos, solo); got.AsInt64() != 1 {
		t.Errorf("solo set-line empty line-count = %s, want 1", Str(got))
	}
	if res := BufferLine(pos, solo, I64(0)); res.Err != nil || res.Value != "" {
		t.Errorf("solo set-line empty line 0 = %q, %v", res.Value, res.Err)
	}
	if got := mustBufferText(t, solo); got != "" {
		t.Errorf("solo set-line empty to-text = %q", got)
	}

	// invalid UTF-8: line-count raises at runtime, line/set-line/to-text
	// fail inside their Results, and UTF-8 validation precedes bounds.
	binary := BufferAppendBytes(pos, BufferNew(), BytesFromBytes([]byte{'o', 'k', 0xFF, '\n', 'x'}))
	err := catchFail(t, "line-count", func() { BufferLineCount(pos, binary) })
	if err.Code != "buffer-utf8" || err.Message != "buffer content is not valid UTF-8" || err.Operation != "buffer.line-count" {
		t.Errorf("line-count err = %+v", err)
	}
	for name, res := range map[string]*Error{
		"line":     BufferLine(pos, binary, I64(0)).Err,
		"line-oob": BufferLine(pos, binary, I64(99)).Err,
		"set-line": BufferSetLine(pos, binary, I64(0), "x").Err,
		"to-text":  BufferToText(pos, binary).Err,
	} {
		if res == nil || res.Code != "buffer-utf8" || res.Message != "buffer content is not valid UTF-8" {
			t.Errorf("%s err = %+v, want buffer-utf8 before bounds", name, res)
			continue
		}
		if res.Operation != "buffer."+name && name != "line-oob" {
			t.Errorf("%s operation = %q", name, res.Operation)
		}
		if res.Details != nil {
			t.Errorf("%s must carry no range details: %v", name, res.Details)
		}
	}
	// a set-line failure never mutates.
	if got := BufferToBytes(binary); string(BytesData(got)) != string([]byte{'o', 'k', 0xFF, '\n', 'x'}) {
		t.Errorf("failed set-line mutated the buffer: %v", BytesData(got))
	}
	// fixing the bytes through a binary append restores the views.
	fixed := BufferClear(binary)
	BufferAppend(pos, fixed, "a\nb")
	if got := BufferLineCount(pos, fixed); got.AsInt64() != 2 {
		t.Errorf("fixed count = %s, want 2", Str(got))
	}
}

// TestBufferClearByteLengthAndReceiverReturns pins the O(1) words and that
// every mutation returns its receiver.
func TestBufferClearByteLengthAndReceiverReturns(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	b := BufferNew()
	if BufferAppend(pos, b, "ab") != b || BufferAppendBytes(pos, b, BytesFromBytes([]byte{1})) != b ||
		BufferAddLine(pos, b, "cd") != b || BufferClear(b) != b {
		t.Fatal("mutation words must return their receiver")
	}
	if res := BufferSetLine(pos, BufferAddLine(pos, b, "x"), I64(0), "y"); res.Err != nil || res.Value != b {
		t.Fatalf("set-line must succeed with its receiver: %v", res.Err)
	}
	// byte-length counts UTF-8 bytes, not code points.
	u := BufferAppend(pos, BufferNew(), "café")
	if got := BufferByteLength(u); got.AsInt64() != 5 {
		t.Errorf("byte-length(café) = %s, want 5", Str(got))
	}
	// clear keeps capacity (amortized growth resumes) and resets the view.
	before := cap(BufferData(b))
	BufferClear(b)
	if after := cap(BufferData(b)); after != before {
		t.Errorf("clear dropped capacity: %d -> %d", before, after)
	}
	if got := mustBufferText(t, BufferAddLine(pos, b, "again")); got != "again" {
		t.Errorf("after clear = %q", got)
	}
	// BufferData exposes the live bytes read-only.
	if string(BufferData(b)) != "again" {
		t.Errorf("BufferData = %q", BufferData(b))
	}
	if BufferEmptyLine(BufferAddLine(pos, BufferNew(), "")) != true || BufferEmptyLine(b) {
		t.Error("BufferEmptyLine mismatch")
	}
}

// TestBufferCapFailsBeforeMutation pins the 64 MiB cap: every growing word
// fails bytes-limit with the fixed buffer message, and the buffer is
// unchanged afterwards (set-line fails inside its Result).
func TestBufferCapFailsBeforeMutation(t *testing.T) {
	pos := At("t.zhex", 4, 2)
	if MaxBytes != 64<<20 {
		t.Fatalf("MaxBytes = %d", MaxBytes)
	}
	full := func() *Buffer {
		b := BufferNew()
		b.data = make([]byte, MaxBytes, MaxBytes)
		for i := range b.data {
			b.data[i] = 'a'
		}
		return b
	}
	check := func(t *testing.T, what string, err *Error, operation string) {
		t.Helper()
		if err == nil || err.Code != "bytes-limit" || err.Message != "buffer exceeds 64 MiB limit" || err.Operation != operation {
			t.Fatalf("%s err = %+v, want bytes-limit %s", what, err, operation)
		}
		if err.Pos != pos {
			t.Errorf("%s pos = %v", what, err.Pos)
		}
	}
	t.Run("append", func(t *testing.T) {
		b := full()
		err := catchFail(t, "append", func() { BufferAppend(pos, b, "x") })
		check(t, "append", err, "buffer.append")
		if got := BufferByteLength(b); got.AsInt64() != MaxBytes || b.data[MaxBytes-1] != 'a' {
			t.Errorf("failed append mutated the buffer (len %s)", Str(got))
		}
		// exactly at the cap still succeeds.
		room := BufferNew()
		room.data = make([]byte, MaxBytes-3, MaxBytes)
		if BufferAppend(pos, room, "abc") != room || BufferByteLength(room).AsInt64() != MaxBytes {
			t.Fatal("append up to the cap must succeed")
		}
	})
	t.Run("append-bytes", func(t *testing.T) {
		b := full()
		err := catchFail(t, "append-bytes", func() { BufferAppendBytes(pos, b, BytesFromBytes([]byte{1, 2})) })
		check(t, "append-bytes", err, "buffer.append-bytes")
		if got := BufferByteLength(b); got.AsInt64() != MaxBytes {
			t.Errorf("failed append-bytes mutated the buffer (len %s)", Str(got))
		}
		// an empty Bytes never trips the cap.
		if BufferByteLength(BufferAppendBytes(pos, b, BytesEmpty())).AsInt64() != MaxBytes {
			t.Error("append-bytes empty changed the buffer")
		}
	})
	t.Run("add-line", func(t *testing.T) {
		b := full()
		err := catchFail(t, "add-line", func() { BufferAddLine(pos, b, "") })
		check(t, "add-line", err, "buffer.add-line")
		if got := BufferByteLength(b); got.AsInt64() != MaxBytes {
			t.Errorf("failed add-line mutated the buffer (len %s)", Str(got))
		}
		// one byte of room: add-line("") needs "\n" and fits.
		room := BufferNew()
		room.data = make([]byte, MaxBytes-1, MaxBytes)
		if BufferAddLine(pos, room, "") != room || BufferByteLength(room).AsInt64() != MaxBytes {
			t.Fatal("add-line to the cap must succeed")
		}
		// clear releases the cap: a full buffer empties in O(1) and grows
		// again.
		cleared := full()
		BufferClear(cleared)
		if got := BufferLineCount(pos, BufferAddLine(pos, cleared, "")); got.AsInt64() != 1 {
			t.Fatal("add-line after clear must fit")
		}
	})
	t.Run("set-line", func(t *testing.T) {
		// two lines: a short first line and the rest filling the buffer.
		b := full()
		copy(b.data, "abc\n")
		res := BufferSetLine(pos, b, I64(0), strings.Repeat("b", 100))
		if res.Err == nil {
			t.Fatal("set-line past the cap succeeded")
		}
		check(t, "set-line", res.Err, "buffer.set-line")
		if got := BufferByteLength(b); got.AsInt64() != MaxBytes || b.data[0] != 'a' {
			t.Errorf("failed set-line mutated the buffer (len %s)", Str(got))
		}
		// an equal-length replacement at the cap succeeds in place.
		ok := BufferSetLine(pos, b, I64(0), "xyz")
		if ok.Err != nil || ok.Value != b || b.data[0] != 'x' || BufferByteLength(b).AsInt64() != MaxBytes {
			t.Fatalf("same-length set-line at the cap = %v", ok.Err)
		}
		// growing by the last free byte succeeds; one more fails.
		room := full()
		room.data = room.data[:MaxBytes-1]
		copy(room.data, "abc\n")
		if ok := BufferSetLine(pos, room, I64(0), "cccc"); ok.Err != nil || BufferByteLength(room).AsInt64() != MaxBytes {
			t.Fatalf("set-line to the cap = %v (len %s)", ok.Err, Str(BufferByteLength(room)))
		}
		if over := BufferSetLine(pos, room, I64(0), "ccccc"); over.Err == nil || over.Err.Code != "bytes-limit" {
			t.Fatalf("set-line past the cap = %v", over.Err)
		}
	})
	t.Run("total words are not capped on output", func(t *testing.T) {
		// to-bytes and to-text-lossy are total: a full buffer still
		// snapshots and decodes.
		b := BufferNew()
		b.data = make([]byte, 1000, 1000)
		for i := range b.data {
			b.data[i] = 0xFF
		}
		if got := BufferToTextLossy(b); int64(len(got)) != 3000 {
			t.Errorf("lossy expansion: %d bytes", len(got))
		}
		if got := BufferToBytes(b); BytesLength(got) != I64(1000) {
			t.Errorf("snapshot length = %s", Str(BytesLength(got)))
		}
	})
}

// TestBufferLinearGrowthAllocations pins amortized growth: appending many
// small chunks allocates a bounded multiple of the final size, never a
// fresh copy per append.
func TestBufferLinearGrowthAllocations(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	const chunks = 20000
	chunk := strings.Repeat("x", 8)
	run := func(appendBytes bool) uint64 {
		b := BufferNew()
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		data := BytesFromBytes([]byte(chunk))
		for i := 0; i < chunks; i++ {
			if appendBytes {
				BufferAppendBytes(pos, b, data)
			} else {
				BufferAppend(pos, b, chunk)
			}
		}
		runtime.ReadMemStats(&after)
		if got := BufferByteLength(b); got.AsInt64() != int64(chunks*len(chunk)) {
			t.Fatalf("byte-length = %s, want %d", Str(got), chunks*len(chunk))
		}
		if got := BufferByteLength(BufferAddLine(pos, b, "tail")); got.AsInt64() != int64(chunks*len(chunk)+5) {
			t.Fatalf("add-line after growth = %s", Str(got))
		}
		return after.TotalAlloc - before.TotalAlloc
	}
	final := uint64(chunks * 8)
	for _, tc := range []struct {
		name        string
		appendBytes bool
	}{
		{"append", false},
		{"append-bytes", true},
	} {
		allocated := run(tc.appendBytes)
		// Doubling growth allocates under 4x the final size in total; a
		// copy per append would allocate ~chunks*final/2 = 1.6 GB.
		if allocated > 8*final {
			t.Errorf("%s allocated %d bytes for %d bytes of content: growth is not amortized", tc.name, allocated, final)
		}
	}
	// one large single-line text and one large binary blob.
	big := strings.Repeat("ab", 1<<20)
	if got := BufferByteLength(BufferAppend(pos, BufferNew(), big)); got.AsInt64() != int64(len(big)) {
		t.Errorf("large append byte-length = %s", Str(got))
	}
	blob := make([]byte, 1<<20)
	if got := BufferByteLength(BufferAppendBytes(pos, BufferNew(), BytesFromBytes(blob))); got.AsInt64() != int64(len(blob)) {
		t.Errorf("large append-bytes byte-length = %s", Str(got))
	}
}

// TestBufferToBytesAndBytesInterop pins the snapshot as an ordinary Bytes
// value: equality, length, strict/lossy UTF-8 conversion.
func TestBufferToBytesAndBytesInterop(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	b := BufferAddLine(pos, BufferAddLine(pos, BufferNew(), "ab"), "cd")
	snap := BufferToBytes(b)
	if !BytesEqual(snap, BytesFromUTF8(pos, "ab\ncd")) || BytesLength(snap) != I64(5) {
		t.Fatalf("snapshot = %v", BytesData(snap))
	}
	if res := BytesToUTF8(pos, snap); res.Err != nil || res.Value != "ab\ncd" {
		t.Errorf("bytes.to-utf8(snapshot) = %q, %v", res.Value, res.Err)
	}
	if got := BytesToUTF8Lossy(snap); got != "ab\ncd" {
		t.Errorf("lossy(snapshot) = %q", got)
	}
	raw := BufferToBytes(BufferAppendBytes(pos, BufferNew(), BytesFromBytes([]byte{0xFF})))
	if res := BytesToUTF8(pos, raw); res.Err == nil || res.Err.Code != "bytes-utf8" {
		t.Errorf("bytes.to-utf8(raw snapshot) = %v", res.Err)
	}
	// round trip: bytes from a buffer feed another buffer.
	again := BufferAppendBytes(pos, BufferNew(), snap)
	if got := mustBufferText(t, again); got != "ab\ncd" {
		t.Errorf("round trip = %q", got)
	}
	if got := BufferLineCount(pos, again); got.AsInt64() != 2 {
		t.Errorf("round trip line-count = %s", Str(got))
	}
}

func TestBufferUTF8InvalidationAndRecovery(t *testing.T) {
	pos := At("t.zhex", 1, 1)

	// BufferNew, BufferAppend, BufferAddLine, valid BufferAppendBytes keep utf8KnownValid true.
	b := BufferNew()
	if !b.utf8KnownValid {
		t.Fatal("BufferNew must start with utf8KnownValid=true")
	}
	BufferAppend(pos, b, "hello")
	BufferAddLine(pos, b, "world")
	BufferAppendBytes(pos, b, BytesFromBytes([]byte(" café")))
	if !b.utf8KnownValid {
		t.Fatal("valid appends must keep utf8KnownValid=true")
	}

	// Invalid bytes clear utf8KnownValid; subsequent text appends must NOT restore it.
	BufferAppendBytes(pos, b, BytesFromBytes([]byte{0xFF}))
	if b.utf8KnownValid {
		t.Fatal("invalid BufferAppendBytes must clear utf8KnownValid")
	}
	BufferAppend(pos, b, "valid text\nsecond line")
	BufferAddLine(pos, b, "third line")
	if b.utf8KnownValid {
		t.Fatal("BufferAppend/BufferAddLine must not restore utf8KnownValid on invalid buffer")
	}
	if res := BufferToText(pos, b); res.Err == nil || res.Err.Code != "buffer-utf8" {
		t.Fatalf("to-text after invalid bytes + append = %q, %v; want buffer-utf8", res.Value, res.Err)
	}
	if err := catchFail(t, "line-count after invalid+append", func() { BufferLineCount(pos, b) }); err.Code != "buffer-utf8" {
		t.Fatalf("line-count err = %+v", err)
	}
	if res := BufferLine(pos, b, I64(0)); res.Err == nil || res.Err.Code != "buffer-utf8" {
		t.Fatalf("line err = %+v", res.Err)
	}
	if res := BufferSetLine(pos, b, I64(0), "x"); res.Err == nil || res.Err.Code != "buffer-utf8" {
		t.Fatalf("set-line err = %+v", res.Err)
	}

	// Split valid multi-byte UTF-8 across two BufferAppendBytes calls becomes valid.
	split := BufferAppendBytes(pos, BufferNew(), BytesFromBytes([]byte{0xC3}))
	if split.utf8KnownValid {
		t.Fatal("half UTF-8 rune must clear utf8KnownValid")
	}
	if res := BufferToText(pos, split); res.Err == nil || res.Err.Code != "buffer-utf8" {
		t.Fatalf("half UTF-8 rune accepted: %q, %v", res.Value, res.Err)
	}
	BufferAppendBytes(pos, split, BytesFromBytes([]byte{0xA9}))
	if res := BufferToText(pos, split); res.Err != nil || res.Value != "é" {
		t.Fatalf("completed UTF-8 rune = %q, %v; want é", res.Value, res.Err)
	}
	if !split.utf8KnownValid {
		t.Fatal("validated UTF-8 buffer should cache utf8KnownValid=true")
	}
	if got := BufferLineCount(pos, split); got != I64(1) {
		t.Fatalf("completed UTF-8 line-count = %s, want 1", Str(got))
	}

	// Clear resets validity so subsequent text operations work cleanly.
	BufferClear(b)
	if !b.utf8KnownValid {
		t.Fatal("BufferClear must restore utf8KnownValid=true")
	}
	BufferAddLine(pos, b, "clean")
	if got := mustBufferText(t, b); got != "clean" {
		t.Fatalf("after clear = %q", got)
	}

	// Failing bytes-limit on invalid BufferAppendBytes leaves utf8KnownValid intact.
	full := BufferNew()
	full.data = make([]byte, MaxBytes, MaxBytes)
	_ = catchFail(t, "append-bytes over cap", func() {
		BufferAppendBytes(pos, full, BytesFromBytes([]byte{0xFF}))
	})
	if !full.utf8KnownValid {
		t.Fatal("failed BufferAppendBytes must not mutate utf8KnownValid")
	}

	// Zero-value Buffer (not created via BufferNew) still validates conservatively.
	zero := &Buffer{data: []byte{0xFF}}
	if res := BufferToText(pos, zero); res.Err == nil || res.Err.Code != "buffer-utf8" {
		t.Fatalf("zero-value buffer with invalid bytes = %q, %v", res.Value, res.Err)
	}
}

var (
	benchBufferIntSink Int
	benchBufferStrSink string
)

func BenchmarkBufferLineCountLargeValid(b *testing.B) {
	pos := At("bench.zhex", 1, 1)
	buf := BufferNew()
	chunk := strings.Repeat("hello café world\n", 1000)
	for i := 0; i < 64; i++ {
		BufferAppend(pos, buf, chunk)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchBufferIntSink = BufferLineCount(pos, buf)
	}
}

func BenchmarkBufferToTextLargeValid(b *testing.B) {
	pos := At("bench.zhex", 1, 1)
	buf := BufferNew()
	chunk := strings.Repeat("hello café world\n", 1000)
	for i := 0; i < 64; i++ {
		BufferAppend(pos, buf, chunk)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res := BufferToText(pos, buf)
		if res.Err != nil {
			b.Fatal(res.Err)
		}
		benchBufferStrSink = res.Value
	}
}
