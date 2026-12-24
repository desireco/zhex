package zhexrt

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFixture writes raw bytes to a fresh temporary file.
func writeFixture(t *testing.T, name string, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// wantFileFailure asserts a failed Result carries the pinned code, reason,
// and message.
func wantFileFailure(t *testing.T, err *Error, code, reason, message string) {
	t.Helper()
	if err == nil {
		t.Fatalf("wanted %s/%s, got success", code, reason)
	}
	if err.Code != code || err.Details["reason"] != reason || err.Message != message {
		t.Fatalf("got %s/%s %q\nwant %s/%s %q", err.Code, err.Details["reason"], err.Message, code, reason, message)
	}
}

// TestFileReadBytesBoundedAndOwnership pins the whole-file byte read: the
// exact bytes come back (NUL, 0xFF, and arbitrary binary included), the
// bound is inclusive, an over-bound file fails too-large with nothing
// partial, the argument range is 0..MaxBytes, and the open/read failures
// reuse the existing codes.
func TestFileReadBytesBoundedAndOwnership(t *testing.T) {
	pos := At("f.zhex", 1, 1)
	missing := filepath.Join(t.TempDir(), "missing.bin")

	// Empty file: empty Bytes.
	empty := writeFixture(t, "empty.bin", nil)
	if res := FileReadBytes(pos, empty, I64(MaxBytes)); res.Err != nil || len(res.Value.data) != 0 {
		t.Fatalf("empty file: %v %v", res.Err, res.Value)
	}
	// max-bytes 0: valid, an empty file reads empty, a non-empty file is too large.
	if res := FileReadBytes(pos, empty, I64(0)); res.Err != nil || len(res.Value.data) != 0 {
		t.Fatalf("empty file at bound 0: %v %v", res.Err, res.Value)
	}
	five := writeFixture(t, "five.bin", []byte{0, 255, 65, 128, 10})
	wantFileFailure(t, FileReadBytes(pos, five, I64(0)).Err, "file-read", "too-large", `file "`+five+`" exceeds 0 bytes`)

	// Binary content is returned unchanged: no UTF-8 validation, no conversion.
	res := FileReadBytes(pos, five, I64(MaxBytes))
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if !bytes.Equal(res.Value.data, []byte{0, 255, 65, 128, 10}) {
		t.Fatalf("read %v", res.Value.data)
	}
	// The exact bound succeeds; one below fails.
	if res := FileReadBytes(pos, five, I64(5)); res.Err != nil || !bytes.Equal(res.Value.data, []byte{0, 255, 65, 128, 10}) {
		t.Fatalf("exact bound: %v", res.Err)
	}
	wantFileFailure(t, FileReadBytes(pos, five, I64(4)).Err, "file-read", "too-large", `file "`+five+`" exceeds 4 bytes`)

	// The argument range is 0..MaxBytes; outside it is invalid-argument,
	// naming the full value, before anything is opened.
	for _, bad := range []Int{I64(-1), I64(MaxBytes + 1), Max} {
		wantFileFailure(t, FileReadBytes(pos, five, bad).Err, "file-read", "invalid-argument",
			"max-bytes must be between 0 and 67108864, found "+Str(bad))
	}
	// The argument check wins over a missing file.
	wantFileFailure(t, FileReadBytes(pos, missing, I64(-1)).Err, "file-read", "invalid-argument",
		"max-bytes must be between 0 and 67108864, found -1")

	// Open failures reuse file-open with the not-found reason.
	if err := FileReadBytes(pos, missing, I64(16)).Err; err == nil || err.Code != "file-open" || err.Details["reason"] != "not-found" || !strings.HasPrefix(err.Message, `cannot open "`+missing+`": `) {
		t.Fatalf("missing file: %v", err)
	}

	// A directory opens but does not read: file-read read-failed, unlike
	// file.read's os.ReadFile failure that stays file-open.
	dir := t.TempDir()
	if err := FileReadBytes(pos, dir, I64(16)).Err; err == nil || err.Code != "file-read" || err.Details["reason"] != "read-failed" || !strings.HasPrefix(err.Message, `reading "`+dir+`" failed: `) {
		t.Fatalf("directory: %v", err)
	}

	// Reading never modifies the file.
	if got, err := os.ReadFile(five); err != nil || !bytes.Equal(got, []byte{0, 255, 65, 128, 10}) {
		t.Fatalf("read-bytes modified the file: %v %v", got, err)
	}

	// A file past the 1,000,000-element list cap reads in one piece, and
	// the Bytes value owns its buffer (mutating the file afterwards does
	// not change it).
	big := writeFixture(t, "big.bin", bytes.Repeat([]byte{0x00, 0xFF, 0x7F}, 400000)) // 1.2 MB
	res = FileReadBytes(pos, big, I64(MaxBytes))
	if res.Err != nil || len(res.Value.data) != 1200000 || res.Value.data[0] != 0 || res.Value.data[1] != 0xFF || res.Value.data[1199999] != 0x7F {
		t.Fatalf("1.2 MB read: %v len %d", res.Err, len(res.Value.data))
	}
	wantFileFailure(t, FileReadBytes(pos, big, I64(1199999)).Err, "file-read", "too-large", `file "`+big+`" exceeds 1199999 bytes`)
}

// TestFileReadLossyPinnedVectors runs every pinned maximal-subpart vector
// through the whole-file lossy read: invalid sequences become U+FFFD and
// nothing fails file-utf8; valid UTF-8 (and NUL) is byte-for-byte what
// file.read returns.
func TestFileReadLossyPinnedVectors(t *testing.T) {
	pos := At("f.zhex", 1, 1)
	fffd := "\uFFFD"
	for _, tc := range []struct {
		name string
		in   []byte
		want string
	}{
		{"lone bytes", []byte{0xFF, 0xFE}, fffd + fffd},
		{"ascii then truncated two-byte", []byte("a\xC3"), "a" + fffd},
		{"truncated three-byte prefix", []byte{0xE2, 0x82}, fffd},
		{"overlong two-byte", []byte{0xC0, 0xAF}, fffd + fffd},
		{"overlong three-byte", []byte{0xE0, 0x80, 0xAF}, fffd + fffd + fffd},
		{"overlong four-byte", []byte{0xF0, 0x80, 0x80, 0x80}, fffd + fffd + fffd + fffd},
		{"surrogate", []byte{0xED, 0xA0, 0x80}, fffd + fffd + fffd},
		{"above U+10FFFF", []byte{0xF4, 0x90, 0x80, 0x80}, fffd + fffd + fffd + fffd},
		{"lone continuation 80", []byte{0x80}, fffd},
		{"lone continuation BF", []byte{0xBF}, fffd},
		{"truncated four-byte prefix", []byte{0xF0, 0x9F, 0x92}, fffd},
		{"valid multibyte", []byte("café € 𝄞"), "café € 𝄞"},
		{"valid with NUL", []byte("a\x00b"), "a\x00b"},
		{"mixed", []byte("ok\xff and \xC3\xa9 and \xE2\x82"), "ok" + fffd + " and é and " + fffd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeFixture(t, "lossy.bin", tc.in)
			res := FileReadLossy(pos, path)
			if res.Err != nil {
				t.Fatalf("lossy read failed: %v", res.Err)
			}
			if res.Value != tc.want {
				t.Fatalf("got %q, want %q", res.Value, tc.want)
			}
			// Valid UTF-8 reads identically to file.read; invalid input
			// still fails file-utf8 there (strict is unchanged).
			strict := FileRead(pos, path)
			if utf8Valid(tc.in) {
				if strict.Err != nil || strict.Value != res.Value {
					t.Fatalf("valid UTF-8: read %q %v vs lossy %q", strict.Value, strict.Err, res.Value)
				}
			} else if strict.Err == nil || strict.Err.Code != "file-utf8" {
				t.Fatalf("file.read must stay strict: %v", strict.Err)
			}
		})
	}
	empty := writeFixture(t, "empty.txt", nil)
	if res := FileReadLossy(pos, empty); res.Err != nil || res.Value != "" {
		t.Fatalf("empty: %q %v", res.Value, res.Err)
	}
	missing := filepath.Join(t.TempDir(), "missing.txt")
	if err := FileReadLossy(pos, missing).Err; err == nil || err.Code != "file-open" || err.Details["reason"] != "not-found" || !strings.HasPrefix(err.Message, `cannot open "`+missing+`": `) {
		t.Fatalf("missing: %v", err)
	}
	// A directory mirrors file.read: os.ReadFile fails inside file-open.
	dir := t.TempDir()
	if err := FileReadLossy(pos, dir).Err; err == nil || err.Code != "file-open" {
		t.Fatalf("directory: %v", err)
	}
}

func utf8Valid(b []byte) bool { _, ok := UTF8DecodeStrict(b); return ok }

// TestFileOpenBytesAndReadChunk pins the byte-mode handle: chunk sizes,
// the sticky Option.None at end of file, the argument range, both
// wrong-mode directions, closed-before-wrong-mode, and the idempotent
// close in both modes.
func TestFileOpenBytesAndReadChunk(t *testing.T) {
	pos := At("f.zhex", 1, 1)
	content := []byte("0123456789") // 10 bytes
	path := writeFixture(t, "ten.bin", content)
	missing := filepath.Join(t.TempDir(), "missing.bin")

	// Missing path: file-open not-found.
	if err := FileOpenBytes(pos, missing).Err; err == nil || err.Code != "file-open" || err.Details["reason"] != "not-found" {
		t.Fatalf("open-bytes missing: %v", err)
	}

	// Explicit small chunks: 4, 4, 2, then None; None is sticky.
	f := FileOpenBytes(pos, path).Value
	var got []byte
	for _, want := range []int{4, 4, 2} {
		res := FileReadChunk(pos, f, I64(4))
		if res.Err != nil || !res.Value.Some || len(res.Value.Value.data) != want {
			t.Fatalf("chunk of %d: %+v %v", want, res.Value, res.Err)
		}
		got = append(got, res.Value.Value.data...)
	}
	for i := 0; i < 3; i++ {
		if res := FileReadChunk(pos, f, I64(4)); res.Err != nil || res.Value.Some {
			t.Fatalf("sticky None #%d: %+v %v", i, res.Value, res.Err)
		}
	}
	if !bytes.Equal(got, content) {
		t.Fatalf("chunks gave %q", got)
	}
	FileClose(f)

	// An exact multiple: the call after the last full chunk is None.
	f = FileOpenBytes(pos, path).Value
	for i := 0; i < 2; i++ {
		if res := FileReadChunk(pos, f, I64(5)); res.Err != nil || !res.Value.Some || len(res.Value.Value.data) != 5 {
			t.Fatalf("full chunk #%d: %+v %v", i, res.Value, res.Err)
		}
	}
	if res := FileReadChunk(pos, f, I64(5)); res.Err != nil || res.Value.Some {
		t.Fatalf("after exact multiple: %+v %v", res.Value, res.Err)
	}
	FileClose(f)

	// Default-sized chunks over a file larger than the default: the last
	// one is short, then None.
	big := writeFixture(t, "big.bin", bytes.Repeat([]byte("z"), 65536+100))
	f = FileOpenBytes(pos, big).Value
	first := FileReadChunk(pos, f, I64(65536))
	if first.Err != nil || !first.Value.Some || len(first.Value.Value.data) != 65536 {
		t.Fatalf("default chunk: %v %d", first.Err, len(first.Value.Value.data))
	}
	second := FileReadChunk(pos, f, I64(65536))
	if second.Err != nil || !second.Value.Some || len(second.Value.Value.data) != 100 {
		t.Fatalf("short tail: %v %d", second.Err, len(second.Value.Value.data))
	}
	if res := FileReadChunk(pos, f, I64(65536)); res.Err != nil || res.Value.Some {
		t.Fatalf("tail None: %+v %v", res.Value, res.Err)
	}
	// A chunk larger than the file returns the short file in one call.
	f = FileOpenBytes(pos, path).Value
	if res := FileReadChunk(pos, f, I64(65536)); res.Err != nil || !res.Value.Some || !bytes.Equal(res.Value.Value.data, content) {
		t.Fatalf("short file: %v", res.Err)
	}
	FileClose(f)

	// Empty file: first call is None.
	empty := writeFixture(t, "empty.bin", nil)
	f = FileOpenBytes(pos, empty).Value
	if res := FileReadChunk(pos, f, I64(65536)); res.Err != nil || res.Value.Some {
		t.Fatalf("empty: %+v %v", res.Value, res.Err)
	}
	FileClose(f)

	// Argument range 1..16_777_216, validated before the handle is consulted.
	f = FileOpenBytes(pos, path).Value
	for _, bad := range []Int{I64(0), I64(-1), I64(16777217), Min} {
		wantFileFailure(t, FileReadChunk(pos, f, bad).Err, "file-read", "invalid-argument",
			"max-bytes must be between 1 and 16777216, found "+Str(bad))
	}
	// The largest bound is accepted (and allocates one 16 MiB buffer).
	if res := FileReadChunk(pos, f, I64(16777216)); res.Err != nil || !res.Value.Some || len(res.Value.Value.data) != 10 {
		t.Fatalf("max bound: %v", res.Err)
	}
	FileClose(f)

	// read-line on a byte-mode handle: wrong-mode; read-chunk on a
	// line-mode handle: wrong-mode (even at end of file).
	f = FileOpenBytes(pos, path).Value
	wantFileFailure(t, FileReadLineOf(pos, f).Err, "file-read", "wrong-mode", `file "`+path+`" is not open in line mode`)
	FileClose(f)
	line := FileOpen(pos, path).Value
	for i := 0; i < 3; i++ { // drain: "0123456789" is one line without a newline
		FileReadLineOf(pos, line)
	}
	wantFileFailure(t, FileReadChunk(pos, line, I64(4)).Err, "file-read", "wrong-mode", `file "`+path+`" is not open in byte mode`)
	FileClose(line)

	// Closed wins over wrong-mode, in both directions.
	f = FileOpenBytes(pos, path).Value
	FileClose(f)
	wantFileFailure(t, FileReadChunk(pos, f, I64(4)).Err, "file-read", "closed", `file "`+path+`" is closed`)
	wantFileFailure(t, FileReadLineOf(pos, f).Err, "file-read", "closed", `file "`+path+`" is closed`)
	line = FileOpen(pos, path).Value
	FileClose(line)
	wantFileFailure(t, FileReadChunk(pos, line, I64(4)).Err, "file-read", "closed", `file "`+path+`" is closed`)
	// The argument check still comes first on a closed handle.
	wantFileFailure(t, FileReadChunk(pos, f, I64(0)).Err, "file-read", "invalid-argument",
		"max-bytes must be between 1 and 16777216, found 0")

	// Closing twice is a no-op in both modes.
	f = FileOpenBytes(pos, path).Value
	FileClose(f)
	FileClose(f)
	line = FileOpen(pos, path).Value
	FileClose(line)
	FileClose(line)

	// Sticky None survives a close and reopen is a fresh handle.
	f = FileOpenBytes(pos, path).Value
	FileReadChunk(pos, f, I64(65536))
	if res := FileReadChunk(pos, f, I64(4)); res.Err != nil || res.Value.Some {
		t.Fatalf("None after a full read: %+v", res.Value)
	}
	FileClose(f)
	f = FileOpenBytes(pos, path).Value
	if res := FileReadChunk(pos, f, I64(4)); res.Err != nil || !res.Value.Some || string(res.Value.Value.data) != "0123" {
		t.Fatalf("reopened: %v", res.Err)
	}
	FileClose(f)
}

// TestFileModesKeepLineReadersUnchanged pins the line mode after the mode
// split: file.open and file.stream still read, chomp, and validate UTF-8,
// end of file is a sticky None, and a closed line handle reports
// closed.
func TestFileModesKeepLineReadersUnchanged(t *testing.T) {
	pos := At("f.zhex", 1, 1)
	path := writeFixture(t, "lines.txt", []byte("one\r\ntwo\nthrée"))
	f := FileOpen(pos, path).Value
	for _, want := range []string{"one", "two", "thrée"} {
		if res := FileReadLineOf(pos, f); res.Err != nil || res.Value != Some(want) {
			t.Fatalf("line %q: %+v %v", want, res.Value, res.Err)
		}
	}
	for range 2 {
		if res := FileReadLineOf(pos, f); res.Err != nil || res.Value.Some {
			t.Fatalf("end of file: %+v %v", res.Value, res.Err)
		}
		// None is sticky: a line appended afterwards is not read.
		if res := FileWrite(pos, "four\n", path, true); res.Err != nil {
			t.Fatal(res.Err)
		}
	}
	FileClose(f)
	wantFileFailure(t, FileReadLineOf(pos, f).Err, "file-read", "closed", `file "`+path+`" is closed`)

	// file.stream's handle is line mode too.
	s := StreamOpen(pos, path)
	if line, ok := StreamLine(pos, s); !ok || line != "one" {
		t.Fatalf("stream line %q %v", line, ok)
	}
	FileClose(s)

	// Invalid UTF-8 in a line still fails file-utf8.
	bad := writeFixture(t, "bad.txt", []byte("ok\n\xff\n"))
	f = FileOpen(pos, bad).Value
	if res := FileReadLineOf(pos, f); res.Err != nil || res.Value != Some("ok") {
		t.Fatalf("first line: %+v %v", res.Value, res.Err)
	}
	if err := FileReadLineOf(pos, f).Err; err == nil || err.Code != "file-utf8" {
		t.Fatalf("invalid line: %v", err)
	}
	FileClose(f)
}
