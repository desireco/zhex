package lang

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// writeRawFile writes raw bytes to a fresh temporary file.
func writeRawFile(t *testing.T, name string, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// zhexString renders a Go string as a Zhex string literal (Zhex literals
// unquote like Go's).
func zhexString(s string) string { return strconv.Quote(s) }

// lossyVectors are the pinned maximal-subpart replacement vectors shared
// by #350's bytes.to-utf8-lossy and #335's file.read-lossy.
var lossyVectors = []struct {
	name string
	in   []byte
	want string
}{
	{"two lone bytes", []byte{0xFF, 0xFE}, "\uFFFD\uFFFD"},
	{"ascii then a truncated two-byte sequence", []byte("a\xC3"), "a\uFFFD"},
	{"a truncated valid three-byte prefix", []byte{0xE2, 0x82}, "\uFFFD"},
	{"an overlong two-byte sequence", []byte{0xC0, 0xAF}, "\uFFFD\uFFFD"},
	{"an overlong three-byte sequence", []byte{0xE0, 0x80, 0xAF}, "\uFFFD\uFFFD\uFFFD"},
	{"an overlong four-byte sequence", []byte{0xF0, 0x80, 0x80, 0x80}, "\uFFFD\uFFFD\uFFFD\uFFFD"},
	{"a surrogate", []byte{0xED, 0xA0, 0x80}, "\uFFFD\uFFFD\uFFFD"},
	{"a code point above U+10FFFF", []byte{0xF4, 0x90, 0x80, 0x80}, "\uFFFD\uFFFD\uFFFD\uFFFD"},
	{"a lone continuation byte 0x80", []byte{0x80}, "\uFFFD"},
	{"a lone continuation byte 0xBF", []byte{0xBF}, "\uFFFD"},
	{"a truncated valid four-byte prefix", []byte{0xF0, 0x9F, 0x92}, "\uFFFD"},
	{"valid multibyte text", []byte("café € 𝄞"), "café € 𝄞"},
	{"a NUL between ASCII", []byte("a\x00b"), "a\x00b"},
	{"mixed valid and invalid", []byte("ok\xff and \xC3\xa9 and \xE2\x82"), "ok\uFFFD and é and \uFFFD"},
}

// TestFileReadBytes pins file.read-bytes: arbitrary bytes (NUL, 0xFF,
// truncated UTF-8) come back as one immutable Bytes value with no
// file-utf8, an empty file reads empty, and the bound is inclusive.
func TestFileReadBytes(t *testing.T) {
	raw := []byte{0x00, 0xFF, 0x41, 0x80, 0x0A, 0xC3, 0x28}
	path := writeRawFile(t, "raw.bin", raw)
	out, err := runFile(t, "let b = file.read-bytes("+zhexString(path)+") try\n"+
		"print(b)\n"+
		"print(bytes.length(b))\n"+
		"print(bytes.at(b, 1))\n"+
		"print(bytes.at(b, 0))\n"+
		"print(b == bytes.from-list([0, 255, 65, 128, 10, 195, 40]) try)\n"+
		"print(b == file.read-bytes("+zhexString(path)+") try)\n"+
		"print(b[5:7] == bytes.from-list([195, 40]) try)\n")
	if err != nil {
		t.Fatal(err)
	}
	if want := "bytes(7)\n7\n255\n0\ntrue\ntrue\ntrue\n"; out != want {
		t.Fatalf("got %q, want %q", out, want)
	}

	// The strict read of the same file still fails file-utf8.
	if _, err := runFile(t, "let t = file.read("+zhexString(path)+") try\nprint(t)\n"); err == nil || !strings.Contains(err.Error(), "file-utf8") {
		t.Fatalf("file.read must reject the fixture: %v", err)
	}

	// An empty file reads the empty Bytes.
	empty := writeRawFile(t, "empty.bin", nil)
	out, err = runFile(t, "let e = file.read-bytes("+zhexString(empty)+") try\n"+
		"print(e)\nprint(e == bytes.empty())\nprint(bytes.length(e))\n")
	if err != nil {
		t.Fatal(err)
	}
	if want := "bytes(0)\ntrue\n0\n"; out != want {
		t.Fatalf("empty: got %q, want %q", out, want)
	}

	// A missing file fails file-open inside the Result, naming the path,
	// the reason, and the failing word.
	missing := filepath.Join(t.TempDir(), "missing.bin")
	_, err = runFile(t, "let b = file.read-bytes("+zhexString(missing)+") try\nprint(b)\n")
	code, message := codeOf(t, err)
	if code != "file-open" || !strings.Contains(message, "missing.bin") || !strings.Contains(message, "no such file or directory") {
		t.Fatalf("missing file: %s %q", code, message)
	}
	out, err = runFile(t, "let b = file.read-bytes("+zhexString(missing)+") catch problem\n"+
		"    print(error.code(problem))\n"+
		"    print(error.detail(problem, \"reason\"))\n"+
		"    print(error.detail(problem, \"path\"))\n"+
		"    print(error.operation(problem))\n"+
		"    bytes.empty()\n"+
		"print(b)\n")
	if err != nil {
		t.Fatal(err)
	}
	if want := "file-open\nnot-found\n" + missing + "\nfile.read-bytes\nbytes(0)\n"; out != want {
		t.Fatalf("missing details: got %q, want %q", out, want)
	}

	// A directory opens but does not read: file-read read-failed (unlike
	// file.read, whose whole-file open failure stays file-open).
	dir := t.TempDir()
	_, err = runFile(t, "let b = file.read-bytes("+zhexString(dir)+") try\nprint(b)\n")
	code, message = codeOf(t, err)
	if code != "file-read" || !strings.HasPrefix(message, "reading "+strconv.Quote(dir)+" failed: ") || !strings.HasSuffix(message, "is a directory") {
		t.Fatalf("directory: %s %q", code, message)
	}

	// The bound is inclusive: the exact size succeeds, one below is
	// too-large with no partial Bytes, 0 only reads an empty file, and
	// the default and anything above it bound the whole 128-bit value.
	quoted := strconv.Quote(path)
	for _, tc := range []struct {
		max     string
		length  string
		code    string
		reason  string
		message string
	}{
		{"7", "7", "", "", ""},
		{"67108864", "7", "", "", ""},
		{"6", "0", "file-read", "too-large", "file " + quoted + " exceeds 6 bytes"},
		{"0", "0", "file-read", "too-large", "file " + quoted + " exceeds 0 bytes"},
		{"-1", "0", "file-read", "invalid-argument", "max-bytes must be between 0 and 67108864, found -1"},
		{"67108865", "0", "file-read", "invalid-argument", "max-bytes must be between 0 and 67108864, found 67108865"},
		{"170141183460469231731687303715884105727", "0", "file-read", "invalid-argument", "max-bytes must be between 0 and 67108864, found 170141183460469231731687303715884105727"},
	} {
		source := ""
		want := tc.length + "\n"
		if tc.code == "" {
			source = "let b = file.read-bytes(" + zhexString(path) + ", " + tc.max + ") try\n"
		} else {
			source = "let b = file.read-bytes(" + zhexString(path) + ", " + tc.max + ") catch problem\n"
			source += "    print(error.code(problem))\n" +
				"    print(error.detail(problem, \"reason\"))\n" +
				"    print(error.message(problem))\n" +
				"    bytes.empty()\n"
			want = tc.code + "\n" + tc.reason + "\n" + tc.message + "\n" + tc.length + "\n"
		}
		source += "print(bytes.length(b))\n"
		out, err = runFile(t, source)
		if err != nil {
			t.Fatalf("max-bytes %s: %v", tc.max, err)
		}
		if out != want {
			t.Errorf("max-bytes %s: got %q, want %q", tc.max, out, want)
		}
	}
	// An invalid bound is reported before the path is opened.
	out, err = runFile(t, "let b = file.read-bytes("+zhexString(missing)+", -1) catch problem\n    print(error.detail(problem, \"reason\"))\n    bytes.empty()\nprint(b)\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "invalid-argument\nbytes(0)\n" {
		t.Fatalf("invalid bound on a missing file: got %q", out)
	}
	// A read never modifies the file.
	if got, rerr := os.ReadFile(path); rerr != nil || !bytes.Equal(got, raw) {
		t.Fatalf("read-bytes modified the file: %v %v", got, rerr)
	}

	// A file past the 1,000,000-element list cap reads whole with the
	// default and the explicit default alike.
	big := writeRawFile(t, "big.bin", bytes.Repeat([]byte{0xFF, 0x00, 0xFE}, 500000)) // 1.5 MB
	for _, call := range []string{"file.read-bytes(" + zhexString(big) + ")", "file.read-bytes(" + zhexString(big) + ", 67108864)"} {
		out, err = runFile(t, "let b = "+call+" try\nprint(bytes.length(b))\nprint(bytes.at(b, -1))\nprint(b[0])\n")
		if err != nil {
			t.Fatal(err)
		}
		if want := "1500000\n254\n255\n"; out != want {
			t.Fatalf("%s: got %q, want %q", call, out, want)
		}
	}

	// Partials keep the omitted default deferred and fix an explicit one.
	out, err = runFile(t, "let slurp = file.read-bytes _\n"+
		"print(bytes.length(slurp("+zhexString(big)+") try))\n"+
		"let head = file.read-bytes _, 8\n"+
		"print(head("+zhexString(path)+") try)\n"+
		"let r = head("+zhexString(big)+") catch problem\n"+
		"    print(error.detail(problem, \"reason\"))\n"+
		"    bytes.empty()\n"+
		"print(r)\n")
	if err != nil {
		t.Fatal(err)
	}
	if want := "1500000\nbytes(7)\ntoo-large\nbytes(0)\n"; out != want {
		t.Fatalf("partials: got %q, want %q", out, want)
	}

	// Flow use: the seed is the path, the default applies.
	out, err = runFile(t, "flow "+zhexString(path)+"\n    file.read-bytes try\n    bytes.length\n    print\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "7\n" {
		t.Fatalf("flow: got %q", out)
	}

	// A word whose read escapes infers the Result<Bytes, Error> signature.
	var session strings.Builder
	s := NewSession(strings.NewReader(""), &session, nil, nil)
	if _, err := s.Enter("word slurp(p: String)\n    file.read-bytes(p) try\n\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enter("word head(p: String, n: Int)\n    file.read-bytes(p, n) try\n\n"); err != nil {
		t.Fatal(err)
	}
	words := strings.Join(s.Words(), "\n")
	for _, want := range []string{"slurp(p: String) -> Result<Bytes, Error>", "head(p: String, n: Int) -> Result<Bytes, Error>"} {
		if !strings.Contains(words, want) {
			t.Fatalf("words %v miss %q", s.Words(), want)
		}
	}
}

// TestFileReadLossy pins file.read-lossy: every pinned invalid UTF-8
// vector is replaced under the maximal-subpart rule, valid text is
// byte-for-byte what file.read returns, and no input fails file-utf8.
func TestFileReadLossy(t *testing.T) {
	for _, tc := range lossyVectors {
		t.Run(tc.name, func(t *testing.T) {
			path := writeRawFile(t, "lossy.bin", tc.in)
			out, err := runFile(t, "let text = file.read-lossy("+zhexString(path)+") try\n"+
				"print(text == "+zhexString(tc.want)+")\n"+
				"print(text.length(text))\n")
			if err != nil {
				t.Fatal(err)
			}
			want := "true\n" + strconv.Itoa(len([]rune(tc.want))) + "\n"
			if out != want {
				t.Fatalf("got %q, want %q", out, want)
			}
			// Valid UTF-8 reads identically to file.read; invalid input
			// keeps failing file-utf8 there.
			out, err = runFile(t, "let text = file.read("+zhexString(path)+") catch problem\n"+
				"    print(error.code(problem))\n"+
				"    \"\"\n"+
				"print(text == file.read-lossy("+zhexString(path)+") try)\n")
			if err != nil {
				t.Fatal(err)
			}
			if utf8.Valid(tc.in) {
				if out != "true\n" {
					t.Fatalf("valid text must read the same both ways: got %q", out)
				}
			} else if out != "file-utf8\nfalse\n" {
				t.Fatalf("strict read of invalid text: got %q, want file-utf8", out)
			}
		})
	}

	// The lossy read never fails file-utf8 and has no cap: a binary file
	// comes back as replacement characters, one per byte.
	raw := writeRawFile(t, "raw.bin", bytes.Repeat([]byte{0xFF}, 1000))
	out, err := runFile(t, "let text = file.read-lossy("+zhexString(raw)+") try\nprint(text.length(text))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "1000\n" {
		t.Fatalf("binary lossy: got %q", out)
	}

	// Empty, missing, and directory paths mirror file.read.
	empty := writeRawFile(t, "empty.txt", nil)
	out, err = runFile(t, "print(file.read-lossy("+zhexString(empty)+") try == \"\")\n")
	if err != nil || out != "true\n" {
		t.Fatalf("empty: %q %v", out, err)
	}
	missing := filepath.Join(t.TempDir(), "missing.txt")
	_, err = runFile(t, "let t = file.read-lossy("+zhexString(missing)+") try\nprint(t)\n")
	code, message := codeOf(t, err)
	if code != "file-open" || !strings.Contains(message, "missing.txt") || !strings.Contains(message, "no such file or directory") {
		t.Fatalf("missing: %s %q", code, message)
	}
	out, err = runFile(t, "let t = file.read-lossy("+zhexString(missing)+") catch problem\n    print(error.detail(problem, \"reason\"))\n    print(error.operation(problem))\n    \"\"\nprint(t)\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "not-found\nfile.read-lossy\n\n" {
		t.Fatalf("missing details: got %q", out)
	}
	dir := t.TempDir()
	for _, word := range []string{"file.read", "file.read-lossy"} {
		_, err = runFile(t, "let t = "+word+"("+zhexString(dir)+") try\nprint(t)\n")
		if code, _ := codeOf(t, err); code != "file-open" {
			t.Fatalf("%s on a directory: %s, want file-open", word, code)
		}
	}

	// A word whose lossy read escapes infers Result<String, Error>; a
	// partial and a flow work like file.read's.
	var session strings.Builder
	s := NewSession(strings.NewReader(""), &session, nil, nil)
	if _, err := s.Enter("word load(p: String)\n    file.read-lossy(p) try\n\n"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(s.Words(), "\n"), "load(p: String) -> Result<String, Error>") {
		t.Fatalf("words %v", s.Words())
	}
	path := writeRawFile(t, "mixed.bin", []byte("ok\xff"))
	out, err = runFile(t, "let load = file.read-lossy _\nprint(load("+zhexString(path)+") try)\nflow "+zhexString(path)+"\n    file.read-lossy try\n    print\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "ok\uFFFD\nok\uFFFD\n" {
		t.Fatalf("partial and flow: got %q", out)
	}
}

// rebuildWord concatenates every chunk of a byte-mode handle back into
// one Bytes value — the chunked consumer read-chunk exists for.
const rebuildWord = "word rebuild(f: File, n: Int)\n" +
	"    var chunks: List<Bytes> = list.new()\n" +
	"    var again = true\n" +
	"    while again\n" +
	"        match file.read-chunk(f, n) try\n" +
	"            case Option.Some(chunk)\n" +
	"                chunks = list.append(chunks, chunk)\n" +
	"            case Option.None\n" +
	"                again = false\n" +
	"    bytes.concat(chunks) try\n" +
	"\n"

// isNoneWord is the test-side Option<Bytes> inspector: print rejects an
// Option, so tests report which alternative a chunk read produced.
const isNoneWord = "word is-none(c: Option<Bytes>) -> Bool\n" +
	"    match c\n" +
	"        case Option.Some(chunk)\n" +
	"            false\n" +
	"        case Option.None\n" +
	"            true\n" +
	"\n"

// describeChunkWord renders a chunk read for print, which rejects an
// Option: bytes(<length>) or none.
const describeChunkWord = "word describe(c: Option<Bytes>) -> String\n" +
	"    match c\n" +
	"        case Option.Some(chunk)\n" +
	"            \"bytes(\" + bytes.length(chunk) + \")\"\n" +
	"        case Option.None\n" +
	"            \"none\"\n" +
	"\n"

// chunkLengthsWord reads a byte-mode handle in chunks of n bytes and
// returns their lengths joined by commas, so a test can pin the chunking
// (the empty string means the very first call answered None).
const chunkLengthsWord = "word chunk-lengths(f: File, n: Int = 65536)\n" +
	"    var out = \"\"\n" +
	"    var again = true\n" +
	"    while again\n" +
	"        match file.read-chunk(f, n) try\n" +
	"            case Option.Some(chunk)\n" +
	"                if out != \"\"\n" +
	"                    out = out + \",\"\n" +
	"                out = out + bytes.length(chunk)\n" +
	"            case Option.None\n" +
	"                again = false\n" +
	"    out\n" +
	"\n"

// TestFileReadChunk pins file.open-bytes and file.read-chunk: chunk sizes
// and the short tail, the sticky Option.None at end of file, the
// argument range, both wrong-mode directions, closed precedence, the
// idempotent close, and the partial forms.
func TestFileReadChunk(t *testing.T) {
	path := writeRawFile(t, "ten.bin", []byte("0123456789"))
	quoted := strconv.Quote(path)
	missing := filepath.Join(t.TempDir(), "missing.bin")

	// Explicit small chunks concatenate back to the whole file; the next
	// pass over the drained handle is all None.
	out, err := runFile(t, chunkLengthsWord+
		"let f = file.open-bytes("+zhexString(path)+") try\n"+
		"print(chunk-lengths(f, 4) try)\n"+
		"print(chunk-lengths(f, 4) try)\n"+
		"file.close(f)\n")
	if err != nil {
		t.Fatal(err)
	}
	if want := "4,4,2\n\n"; out != want {
		t.Fatalf("small chunks: got %q, want %q", out, want)
	}

	// Chunked reads rebuild the file; an exact multiple ends with a final
	// None; the default 65_536 splits a larger file into a full chunk and
	// a short tail; a bound past the file reads it in one chunk.
	big := writeRawFile(t, "big.bin", bytes.Repeat([]byte("z"), 65536+100))
	out, err = runFile(t, chunkLengthsWord+rebuildWord+
		"let f = file.open-bytes("+zhexString(path)+") try\n"+
		"print(rebuild(f, 3) try == file.read-bytes("+zhexString(path)+") try)\n"+
		"file.close(f)\n"+
		"let g = file.open-bytes("+zhexString(path)+") try\n"+
		"print(chunk-lengths(g, 5) try)\n"+
		"file.close(g)\n"+
		"let h = file.open-bytes("+zhexString(big)+") try\n"+
		"print(chunk-lengths(h) try)\n"+
		"file.close(h)\n"+
		"let w = file.open-bytes("+zhexString(path)+") try\n"+
		"print(chunk-lengths(w, 65536) try)\n"+
		"file.close(w)\n")
	if err != nil {
		t.Fatal(err)
	}
	if want := "true\n5,5\n65536,100\n10\n"; out != want {
		t.Fatalf("got %q, want %q", out, want)
	}

	// None is sticky: the first call drains the file, and every later
	// call answers None without reading.
	out, err = runFile(t, "let f = file.open-bytes("+zhexString(path)+") try\n"+
		"var somes = 0\n"+
		"var nones = 0\n"+
		"var i = 0\n"+
		"while i < 5\n"+
		"    match file.read-chunk(f, 65536) try\n"+
		"        case Option.None\n"+
		"            nones = nones + 1\n"+
		"        case Option.Some(chunk)\n"+
		"            somes = somes + 1\n"+
		"    i = i + 1\n"+
		"print(somes)\n"+
		"print(nones)\n"+
		"file.close(f)\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "1\n4\n" {
		t.Fatalf("sticky None: got %q, want one draining read then four Nones", out)
	}

	// The Option payload is a Bytes value.
	out, err = runFile(t, "let f = file.open-bytes("+zhexString(path)+") try\n"+
		"match file.read-chunk(f, 4) try\n"+
		"    case Option.Some(chunk)\n"+
		"        print(chunk)\n"+
		"        print(bytes.to-utf8(chunk) try)\n"+
		"        print(chunk == bytes.from-list([48, 49, 50, 51]) try)\n"+
		"    case Option.None\n"+
		"        print(\"none\")\n"+
		"file.close(f)\n")
	if err != nil {
		t.Fatal(err)
	}
	if want := "bytes(4)\n0123\ntrue\n"; out != want {
		t.Fatalf("Some payload: got %q, want %q", out, want)
	}

	// An empty file answers None on the first call.
	empty := writeRawFile(t, "empty.bin", nil)
	out, err = runFile(t, chunkLengthsWord+
		"let f = file.open-bytes("+zhexString(empty)+") try\n"+
		"print(chunk-lengths(f) try)\n"+
		"file.close(f)\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "\n" {
		t.Fatalf("empty: got %q", out)
	}

	// A missing path fails file-open with the byte opener's operation
	// (the fallback is an ordinary line handle).
	out, err = runFile(t, "let good = file.open("+zhexString(path)+") try\n"+
		"let f = file.open-bytes("+zhexString(missing)+") catch problem\n"+
		"    print(error.code(problem))\n"+
		"    print(error.detail(problem, \"reason\"))\n"+
		"    print(error.detail(problem, \"path\"))\n"+
		"    print(error.operation(problem))\n"+
		"    good\n"+
		"file.close(f)\n")
	if err != nil {
		t.Fatal(err)
	}
	if want := "file-open\nnot-found\n" + missing + "\nfile.open-bytes\n"; out != want {
		t.Fatalf("open-bytes missing: got %q, want %q", out, want)
	}

	// max-bytes is valid in 1..16_777_216 and checked before the handle;
	// the largest bound is accepted.
	for _, tc := range []struct{ max, lengths, reason string }{
		{"0", "", "invalid-argument"},
		{"-1", "", "invalid-argument"},
		{"16777217", "", "invalid-argument"},
		{"16777216", "10", ""},
		{"1", "1,1,1,1,1,1,1,1,1,1", ""},
	} {
		source := chunkLengthsWord +
			"let f = file.open-bytes(" + zhexString(path) + ") try\n" +
			"let lengths = chunk-lengths(f, " + tc.max + ") catch problem\n" +
			"    print(error.code(problem))\n" +
			"    print(error.detail(problem, \"reason\"))\n" +
			"    print(error.message(problem))\n" +
			"    \"failed\"\n" +
			"print(lengths)\n" +
			"file.close(f)\n"
		out, err = runFile(t, source)
		if err != nil {
			t.Fatalf("max-bytes %s: %v", tc.max, err)
		}
		want := tc.lengths + "\n"
		if tc.reason != "" {
			want = "file-read\ninvalid-argument\nmax-bytes must be between 1 and 16777216, found " + tc.max + "\nfailed\n"
		}
		if out != want {
			t.Errorf("max-bytes %s: got %q, want %q", tc.max, out, want)
		}
	}

	// Wrong-mode, both directions: a line-mode handle refuses read-chunk
	// and a byte-mode handle refuses read-line.
	out, err = runFile(t, "let f = file.open("+zhexString(path)+") try\n"+
		"let c = file.read-chunk(f, 4) catch problem\n"+
		"    print(error.code(problem))\n"+
		"    print(error.detail(problem, \"reason\"))\n"+
		"    print(error.message(problem))\n"+
		"    print(error.operation(problem))\n"+
		"    Option.None\n"+
		"file.close(f)\n"+
		"let g = file.open-bytes("+zhexString(path)+") try\n"+
		"let l = file.read-line(g) catch problem\n"+
		"    print(error.code(problem))\n"+
		"    print(error.detail(problem, \"reason\"))\n"+
		"    print(error.message(problem))\n"+
		"    Option.Some(\"no\")\n"+
		"match l\n"+
		"    case Option.None\n"+
		"        print(\"end\")\n"+
		"    case Option.Some(text)\n"+
		"        print(text)\n"+
		"file.close(g)\n")
	if err != nil {
		t.Fatal(err)
	}
	if want := "file-read\nwrong-mode\nfile " + quoted + " is not open in byte mode\nfile.read-chunk\n" +
		"file-read\nwrong-mode\nfile " + quoted + " is not open in line mode\nno\n"; out != want {
		t.Fatalf("wrong-mode: got %q, want %q", out, want)
	}

	// Closed wins over wrong-mode; the argument check still comes first.
	for _, tc := range []struct{ opener, call, fallback string }{
		{"file.open-bytes", "file.read-chunk(f, 4)", "Option.None"},
		{"file.open", "file.read-chunk(f, 4)", "Option.None"},
		{"file.open-bytes", "file.read-line(f)", "Option.None"},
	} {
		out, err = runFile(t, "let f = "+tc.opener+"("+zhexString(path)+") try\n"+
			"file.close(f)\n"+
			"let r = "+tc.call+" catch problem\n"+
			"    print(error.code(problem))\n"+
			"    print(error.detail(problem, \"reason\"))\n"+
			"    print(error.detail(problem, \"path\"))\n"+
			"    "+tc.fallback+"\n"+
			"file.close(f)\n")
		if err != nil {
			t.Fatalf("%s then %s: %v", tc.opener, tc.call, err)
		}
		if want := "file-read\nclosed\n" + path + "\n"; out != want {
			t.Errorf("%s then %s after close: got %q, want %q", tc.opener, tc.call, out, want)
		}
	}
	out, err = runFile(t, isNoneWord+
		"let f = file.open-bytes("+zhexString(path)+") try\n"+
		"file.close(f)\n"+
		"let r = file.read-chunk(f, 0) catch problem\n"+
		"    print(error.detail(problem, \"reason\"))\n"+
		"    Option.None\n"+
		"print(is-none(r))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "invalid-argument\ntrue\n" {
		t.Fatalf("argument before closed: got %q", out)
	}

	// Closing twice is a no-op in both modes and stays Unit.
	out, err = runFile(t, "word unit(u: Unit) -> Int\n    7\n\n"+
		"let f = file.open-bytes("+zhexString(path)+") try\n"+
		"file.close(f)\n"+
		"print(unit(file.close(f)))\n"+
		"let g = file.open("+zhexString(path)+") try\n"+
		"file.close(g)\n"+
		"print(unit(file.close(g)))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "7\n7\n" {
		t.Fatalf("idempotent close: got %q", out)
	}

	// Partials keep the default deferred and fix an explicit bound; a
	// word whose chunk read escapes infers Result<Option<Bytes>, Error>.
	out, err = runFile(t, describeChunkWord+
		"let f = file.open-bytes("+zhexString(path)+") try\n"+
		"let next = file.read-chunk _\n"+
		"let pair = file.read-chunk _, 2\n"+
		"print(describe(pair(f) try))\n"+
		"print(describe(next(f) try))\n"+
		"let drained = file.read-chunk _\n"+
		"print(describe(drained(f) try))\n"+
		"file.close(f)\n")
	if err != nil {
		t.Fatal(err)
	}
	if want := "bytes(2)\nbytes(8)\nnone\n"; out != want {
		t.Fatalf("partials: got %q, want %q", out, want)
	}
	var session strings.Builder
	s := NewSession(strings.NewReader(""), &session, nil, nil)
	if _, err := s.Enter("word next(f: File)\n    file.read-chunk(f) try\n\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enter("word take(f: File, n: Int)\n    file.read-chunk(f, n) try\n\n"); err != nil {
		t.Fatal(err)
	}
	words := strings.Join(s.Words(), "\n")
	for _, want := range []string{"next(f: File) -> Result<Option<Bytes>, Error>", "take(f: File, n: Int) -> Result<Option<Bytes>, Error>"} {
		if !strings.Contains(words, want) {
			t.Fatalf("words %v miss %q", s.Words(), want)
		}
	}
}

// TestFileReadChunkWithDefer pins the intended cleanup pattern: a handle
// is closed by a deferred file.close on the normal tail and on an early
// failure alike, so the caller sees closed afterwards.
func TestFileReadChunkWithDefer(t *testing.T) {
	path := writeRawFile(t, "ten.bin", []byte("0123456789"))
	out, err := runFile(t, isNoneWord+
		"word first-length(f: File) -> Result<Int, Error>\n"+
		"    defer file.close(f)\n"+
		"    match file.read-chunk(f, 4) try\n"+
		"        case Option.Some(chunk)\n"+
		"            ok(bytes.length(chunk))\n"+
		"        case Option.None\n"+
		"            ok(0)\n"+
		"\n"+
		"word failing(f: File) -> Result<Int, Error>\n"+
		"    defer file.close(f)\n"+
		"    let n = text.to-int(\"nope\") try\n"+
		"    ok(n)\n"+
		"\n"+
		"let f = file.open-bytes("+zhexString(path)+") try\n"+
		"print(first-length(f) try)\n"+
		"let c = file.read-chunk(f) catch problem\n"+
		"    print(error.detail(problem, \"reason\"))\n"+
		"    Option.None\n"+
		"print(is-none(c))\n"+
		"let g = file.open-bytes("+zhexString(path)+") try\n"+
		"let r = failing(g) catch problem\n"+
		"    print(error.code(problem))\n"+
		"    -1\n"+
		"print(r)\n"+
		"let d = file.read-chunk(g) catch problem\n"+
		"    print(error.detail(problem, \"reason\"))\n"+
		"    Option.None\n"+
		"print(is-none(d))\n")
	if err != nil {
		t.Fatal(err)
	}
	if want := "4\nclosed\ntrue\ntext-to-int\n-1\nclosed\ntrue\n"; out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
}

// TestFileBytesReadDiagnostics pins every failure the new words raise:
// the code, the reason detail, the message, and the operation naming the
// failing word — all on the existing file-open and file-read codes, so
// the catalog gains no code.
func TestFileBytesReadDiagnostics(t *testing.T) {
	dir := t.TempDir()
	path := writeRawFile(t, "ten.bin", []byte("0123456789"))
	missing := filepath.Join(dir, "missing.bin")
	quoted := strconv.Quote(path)
	literal := map[string]string{
		"{path}":    zhexString(path),
		"{dir}":     zhexString(dir),
		"{missing}": zhexString(missing),
	}
	fill := func(s string) string {
		for name, value := range literal {
			s = strings.ReplaceAll(s, name, value)
		}
		return s
	}
	// handle names the handle the failing call reads: a line-mode one, a
	// byte-mode one, or a closed byte-mode one; "" needs only the
	// ordinary handle the open rows use as their catch fallback.
	setup := func(handle string) string {
		switch handle {
		case "line":
			return "let f = file.open(" + zhexString(path) + ") try\n"
		case "bytes":
			return "let f = file.open-bytes(" + zhexString(path) + ") try\n"
		case "closed":
			return "let f = file.open-bytes(" + zhexString(path) + ") try\nfile.close(f)\n"
		}
		return "let f = file.open(" + zhexString(path) + ") try\n"
	}
	for _, tc := range []struct {
		name, handle, call, fallback, code, reason, operation, message, detailPath string
	}{
		{"too-large", "", `file.read-bytes({path}, 3)`, "bytes.empty()",
			"file-read", "too-large", "file.read-bytes", "file " + quoted + " exceeds 3 bytes", path},
		{"read-bytes invalid-argument", "", `file.read-bytes({path}, -1)`, "bytes.empty()",
			"file-read", "invalid-argument", "file.read-bytes", "max-bytes must be between 0 and 67108864, found -1", path},
		{"read-chunk invalid-argument", "closed", `file.read-chunk(f, 0)`, "Option.None",
			"file-read", "invalid-argument", "file.read-chunk", "max-bytes must be between 1 and 16777216, found 0", path},
		{"read-failed", "", `file.read-bytes({dir})`, "bytes.empty()",
			"file-read", "read-failed", "file.read-bytes", "reading " + strconv.Quote(dir) + " failed: ", dir},
		{"read-chunk wrong-mode", "line", `file.read-chunk(f)`, "Option.None",
			"file-read", "wrong-mode", "file.read-chunk", "file " + quoted + " is not open in byte mode", path},
		{"read-line wrong-mode", "bytes", `file.read-line(f)`, `Option.None`,
			"file-read", "wrong-mode", "file.read-line", "file " + quoted + " is not open in line mode", path},
		{"read-chunk closed", "closed", `file.read-chunk(f)`, "Option.None",
			"file-read", "closed", "file.read-chunk", "file " + quoted + " is closed", path},
		{"read-bytes open", "", `file.read-bytes({missing})`, "bytes.empty()",
			"file-open", "not-found", "file.read-bytes", "cannot open " + strconv.Quote(missing) + ": ", missing},
		{"read-lossy open", "", `file.read-lossy({missing})`, `""`,
			"file-open", "not-found", "file.read-lossy", "cannot open " + strconv.Quote(missing) + ": ", missing},
		{"open-bytes open", "", `file.open-bytes({missing})`, "f",
			"file-open", "not-found", "file.open-bytes", "cannot open " + strconv.Quote(missing) + ": ", missing},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Unhandled: the report carries the code and the message.
			_, err := runFile(t, setup(tc.handle)+fill(tc.call)+" try\n")
			code, message := codeOf(t, err)
			if code != tc.code || !strings.Contains(message, tc.message) {
				t.Fatalf("unhandled: got %s %q, want %s containing %q", code, message, tc.code, tc.message)
			}
			// Caught: the inspection words see every field, and the
			// failing word is the operation.
			caught := setup(tc.handle) +
				"let r = " + fill(tc.call) + " catch problem\n" +
				"    print(error.code(problem))\n" +
				"    print(error.detail(problem, \"reason\"))\n" +
				"    print(error.detail(problem, \"path\"))\n" +
				"    print(error.operation(problem))\n" +
				"    print(error.message(problem))\n" +
				"    " + tc.fallback + "\n" +
				"file.close(f)\n"
			out, err := runFile(t, caught)
			if err != nil {
				t.Fatal(err)
			}
			// The message is a prefix: the operating system's own text
			// follows it for open and read failures.
			lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
			if len(lines) != 5 {
				t.Fatalf("caught: got %q, want five lines", out)
			}
			if want := []string{tc.code, tc.reason, tc.detailPath, tc.operation}; strings.Join(lines[:4], "\n") != strings.Join(want, "\n") {
				t.Fatalf("caught: got %q, want %q", lines[:4], want)
			}
			if !strings.HasPrefix(lines[4], tc.message) {
				t.Fatalf("caught message: got %q, want prefix %q", lines[4], tc.message)
			}
		})
	}
}

// TestFileBytesReadContract pins the family contract of the four words:
// each Result must be handled, arguments are typed, arities include the
// trailing defaults, and no new diagnostic code exists for them.
func TestFileBytesReadContract(t *testing.T) {
	path := writeRawFile(t, "ten.bin", []byte("0123456789"))
	for _, tc := range []struct{ source, want string }{
		{"file.read-bytes(" + zhexString(path) + ")\n", "Result must be handled or propagated"},
		{"file.read-lossy(" + zhexString(path) + ")\n", "Result must be handled or propagated"},
		{"file.open-bytes(" + zhexString(path) + ")\n", "Result must be handled or propagated"},
		{"let f = file.open-bytes(" + zhexString(path) + ") try\nfile.read-chunk(f)\n", "Result must be handled or propagated"},
		{"file.read-bytes(" + zhexString(path) + ", 1, 2) try\n", "file.read-bytes requires 1 to 2 arguments, found 3"},
		{"file.read-bytes() try\n", "file.read-bytes requires 1 to 2 arguments, found 0"},
		{"file.read-bytes(1) try\n", "argument 1 of file.read-bytes requires type String, found Int"},
		{"file.read-bytes(" + zhexString(path) + ", \"8\") try\n", "argument 2 of file.read-bytes requires type Int, found String"},
		{"file.read-bytes _, _, _\n", "file.read-bytes requires 1 to 2 arguments, found 3"},
		{"file.read-lossy(" + zhexString(path) + ", 2) try\n", "file.read-lossy requires 1 argument, found 2"},
		{"file.read-lossy _, _\n", "file.read-lossy requires 1 argument, found 2"},
		{"file.read-lossy(1) try\n", "argument 1 of file.read-lossy requires type String, found Int"},
		{"file.open-bytes() try\n", "file.open-bytes requires 1 argument, found 0"},
		{"file.open-bytes _, _\n", "file.open-bytes requires 1 argument, found 2"},
		{"file.open-bytes(1) try\n", "argument 1 of file.open-bytes requires type String, found Int"},
		{"file.read-chunk(" + zhexString(path) + ") try\n", "argument 1 of file.read-chunk requires type File, found String"},
		{"let f = file.open-bytes(" + zhexString(path) + ") try\nfile.read-chunk(f, \"4\") try\n", "argument 2 of file.read-chunk requires type Int, found String"},
		{"let f = file.open-bytes(" + zhexString(path) + ") try\nfile.read-chunk(f, 1, 2) try\n", "file.read-chunk requires 1 to 2 arguments, found 3"},
		{"let f = file.open-bytes(" + zhexString(path) + ") try\nfile.read-chunk()\n", "file.read-chunk requires 1 to 2 arguments, found 0"},
		{"let f = file.open-bytes(" + zhexString(path) + ") try\nfile.read-chunk _, _, _\n", "file.read-chunk requires 1 to 2 arguments, found 3"},
		// A File stays excluded from the value words in both modes.
		{"let f = file.open-bytes(" + zhexString(path) + ") try\nprint(f)\n", "print does not support type File"},
		{"let f = file.open-bytes(" + zhexString(path) + ") try\nif f == f\n    print(1)\n", "cannot compare type File"},
	} {
		if got := runError(t, tc.source); !strings.Contains(got, tc.want) {
			t.Errorf("source %q: wanted %q, got %q", tc.source, tc.want, got)
		}
	}
}

// TestTraceFileBytesRead pins the trace of the new words: a call event
// carries the default Int the dispatch appended, the File argument
// renders as file("<path>"), and Bytes and Option values render safely.
func TestTraceFileBytesRead(t *testing.T) {
	path := writeRawFile(t, "trace.bin", []byte("0123456789"))
	var out, trace bytes.Buffer
	src := "let f = file.open-bytes(" + zhexString(path) + ") try\n" +
		"match file.read-chunk(f) try\n" +
		"    case Option.Some(chunk)\n" +
		"        print(chunk)\n" +
		"    case Option.None\n" +
		"        print(\"none\")\n" +
		"let b = file.read-bytes(" + zhexString(path) + ") try\n" +
		"print(bytes.length(b))\n" +
		"let t = file.read-lossy(" + zhexString(path) + ") try\n" +
		"print(t)\n" +
		"file.close(f)\n"
	if err := RunWithTrace("trace.zhex", src, strings.NewReader(""), &out, &trace); err != nil {
		t.Fatal(err)
	}
	if want := "bytes(10)\n10\n0123456789\n"; out.String() != want {
		t.Fatalf("output: got %q, want %q", out.String(), want)
	}
	pathJSON, err := json.Marshal(path)
	if err != nil {
		t.Fatal(err)
	}
	fileJSON, err := json.Marshal("file(\"" + path + "\")")
	if err != nil {
		t.Fatal(err)
	}
	stripped := stripTraceTimestamps(t, trace.String())
	for _, want := range []string{
		`{"event":"word-call","word":"file.open-bytes","file":"trace.zhex","line":1,"args":[` + string(pathJSON) + `]}`,
		`{"event":"binding","name":"f","value":` + string(fileJSON) + `,"file":"trace.zhex","line":1}`,
		`{"event":"word-call","word":"file.read-chunk","file":"trace.zhex","line":2,"args":[` + string(fileJSON) + `,"65536"]}`,
		`{"event":"word-call","word":"file.read-bytes","file":"trace.zhex","line":7,"args":[` + string(pathJSON) + `,"67108864"]}`,
		`{"event":"binding","name":"b","value":"bytes(10)","file":"trace.zhex","line":7}`,
		`{"event":"word-call","word":"file.read-lossy","file":"trace.zhex","line":9,"args":[` + string(pathJSON) + `]}`,
		`{"event":"binding","name":"t","value":"0123456789","file":"trace.zhex","line":9}`,
	} {
		if !strings.Contains(stripped, want) {
			t.Fatalf("trace missing %s:\n%s", want, stripped)
		}
	}
}

// TestFileBytesReadStrictUnchanged pins that the strict readers keep
// their contract beside the new words: file.read, file.read-line, and
// file.stream still reject invalid UTF-8 with file-utf8 and read normal
// text as before.
func TestFileBytesReadStrictUnchanged(t *testing.T) {
	path := writeRawFile(t, "bad.txt", []byte("one\n\xff\nthree\n"))
	for _, source := range []string{
		"let t = file.read(" + zhexString(path) + ") try\nprint(t)\n",
		"let f = file.open(" + zhexString(path) + ") try\nlet a = file.read-line(f) try\nlet b = file.read-line(f) try\nprint(\"unreachable\")\n",
		"for line in file.stream(" + zhexString(path) + ")\n    print(line)\n",
	} {
		if _, err := runFile(t, source); err == nil || !strings.Contains(err.Error(), "file-utf8") {
			t.Errorf("strict reader accepted invalid UTF-8: %v", err)
		}
	}
	good := writeRawFile(t, "good.txt", []byte("one\r\ntwo\nthrée"))
	out, err := runFile(t,
		"word show(f: File) -> Unit\n"+
			"    match file.read-line(f) try\n"+
			"        case Option.None\n"+
			"            print(\"end\")\n"+
			"        case Option.Some(line)\n"+
			"            print(line)\n"+
			"let f = file.open("+zhexString(good)+") try\n"+
			"show(f) try\n"+
			"show(f) try\n"+
			"show(f) try\n"+
			"file.close(f)\n"+
			"for line in file.stream("+zhexString(good)+")\n"+
			"    print(text.upper(line))\n"+
			"print(file.read-lossy("+zhexString(good)+") try == file.read("+zhexString(good)+") try)\n")
	if err != nil {
		t.Fatal(err)
	}
	if want := "one\ntwo\nthrée\nONE\nTWO\nTHRÉE\ntrue\n"; out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
}
