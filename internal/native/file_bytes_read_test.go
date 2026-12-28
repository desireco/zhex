package native

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// nativeRawFile writes raw bytes to a fresh temporary file.
func nativeRawFile(t *testing.T, name string, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// pinnedCase is diffCase behind an interpreter-oracle pin: the interpreted
// run must succeed and print exactly want before native and interpreter are
// compared, so a differential pass can never hide two targets agreeing on
// an output the program never meant to produce.
func pinnedCase(t *testing.T, name, source, want string) {
	t.Helper()
	out, diag, code := interpret(t, name, source, "")
	if code != 0 || diag != "" {
		t.Fatalf("%s: the interpreter exited %d with %q", name, code, diag)
	}
	if out != want {
		t.Fatalf("%s: the interpreter printed:\n%q\nwant:\n%q", name, out, want)
	}
	diffCase(t, name, source, "")
}

// nativeLossyVectors are the pinned maximal-subpart replacement vectors
// shared by bytes.to-utf8-lossy (#350) and file.read-lossy (#335).
var nativeLossyVectors = []struct {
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

// TestNativeFileReadBytes pins file.read-bytes on the native target against
// the interpreter: binary bytes with no UTF-8 validation, an empty file,
// the inclusive bound, the argument range, and every failure code.
func TestNativeFileReadBytes(t *testing.T) {
	t.Parallel()
	raw := []byte{0x00, 0xFF, 0x41, 0x80, 0x0A, 0xC3, 0x28}
	path := nativeRawFile(t, "raw.bin", raw)
	empty := nativeRawFile(t, "empty.bin", nil)
	// 1.5 MB: past the list element cap, under the 64 MiB default.
	big := nativeRawFile(t, "big.bin", bytes.Repeat([]byte{0xFF, 0x00, 0xFE}, 500000))
	pinnedCase(t, "file-read-bytes", fmt.Sprintf(`let b = file.read-bytes(%q) try
print(b)
print(bytes.length(b))
print(bytes.at(b, 1))
print(b[0])
print(b == bytes.from-list([0, 255, 65, 128, 10, 195, 40]) try)
print(b == file.read-bytes(%q, 67108864) try)
print(b[5:7] == bytes.from-list([195, 40]) try)
let e = file.read-bytes(%q) try
print(e == bytes.empty())
print(bytes.length(file.read-bytes(%q, 0) try))
print(bytes.length(file.read-bytes(%q) try))
print(bytes.length(file.read-bytes(%q) try))
print(bytes.at(file.read-bytes(%q) try, -1))
flow %q
    file.read-bytes try
    bytes.length
    print
let slurp = file.read-bytes _
print(bytes.length(slurp(%q) try))
let head = file.read-bytes _, 8
print(head(%q) try)
let r = head(%q) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    print(error.message(problem))
    bytes.empty()
print(r)
let zero = file.read-bytes _, 0
let z = zero(%q) catch problem
    print(error.detail(problem, "reason"))
    print(error.message(problem))
    bytes.empty()
print(z)
print(bytes.length(file.read-bytes(%q, 1500000) try))
`, path, path, empty, empty, path, big, big, path, big, path, big, empty, big),
		"bytes(7)\n7\n255\n0\ntrue\ntrue\ntrue\ntrue\n0\n7\n1500000\n254\n7\n1500000\nbytes(7)\n"+
			"file-read\ntoo-large\nfile \""+big+"\" exceeds 8 bytes\nbytes(0)\nbytes(0)\n1500000\n")

	// Unhandled failures: the diagnostic (position, excerpt, caret, learn
	// URL) matches the interpreter byte for byte, and the exit status too.
	for _, tc := range []struct{ name, source string }{
		{"too-large", fmt.Sprintf("print(bytes.length(file.read-bytes(%q, 6) try))\n", path)},
		{"negative", fmt.Sprintf("print(bytes.length(file.read-bytes(%q, -1) try))\n", path)},
		{"over-cap", fmt.Sprintf("print(bytes.length(file.read-bytes(%q, 67108865) try))\n", path)},
		{"zero-on-content", fmt.Sprintf("print(bytes.length(file.read-bytes(%q, 0) try))\n", path)},
		{"missing", "print(bytes.length(file.read-bytes(\"/nonexistent-zhex/missing.bin\") try))\n"},
		{"missing-default", "print(bytes.length(file.read-bytes(\"/nonexistent-zhex/missing.bin\", 16) try))\n"},
		{"directory", fmt.Sprintf("print(bytes.length(file.read-bytes(%q, 16) try))\n", t.TempDir())},
	} {
		diffCase(t, "file-read-bytes-"+tc.name, tc.source, "")
	}

	// Caught: every field the interpreter reports — the code, the reason,
	// the path, the operation naming the failing word. The invalid bound is
	// reported before the missing path is ever opened.
	missing := "/nonexistent-zhex/missing.bin"
	dir := t.TempDir()
	// An open failure on the missing path, and — for the invalid bound —
	// invalid-argument naming the same path: the bound is checked before
	// the path is ever opened.
	opened := "file-open not-found\n" + missing + "\nfile.read-bytes\n"
	badBound := "file-read invalid-argument\n" + missing + "\nfile.read-bytes\n"
	pinnedCase(t, "file-read-bytes-caught", fmt.Sprintf(`word show(code: String, reason: String) -> String
    code + " " + reason

let a = file.read-bytes(%q) catch problem
    print(show(error.code(problem), error.detail(problem, "reason")))
    print(error.detail(problem, "path"))
    print(error.operation(problem))
    bytes.empty()
let b = file.read-bytes(%q, -1) catch problem
    print(show(error.code(problem), error.detail(problem, "reason")))
    print(error.detail(problem, "path"))
    print(error.operation(problem))
    bytes.empty()
let c = file.read-bytes(%q, -1) catch problem
    print(show(error.code(problem), error.detail(problem, "reason")))
    print(error.detail(problem, "path"))
    print(error.operation(problem))
    bytes.empty()
let d = file.read-bytes(%q, 3) catch problem
    print(show(error.code(problem), error.detail(problem, "reason")))
    print(error.detail(problem, "path"))
    print(error.operation(problem))
    print(error.message(problem))
    bytes.empty()
let e = file.read-bytes(%q, 16) catch problem
    print(show(error.code(problem), error.detail(problem, "reason")))
    print(error.detail(problem, "path"))
    print(error.operation(problem))
    bytes.empty()
`, missing, missing, path, path, dir),
		opened+badBound+
			"file-read invalid-argument\n"+path+"\nfile.read-bytes\n"+
			"file-read too-large\n"+path+"\nfile.read-bytes\nfile \""+path+"\" exceeds 3 bytes\n"+
			"file-read read-failed\n"+dir+"\nfile.read-bytes\n")
}

// TestNativeFileReadLossy pins file.read-lossy on the native target: every
// pinned vector decodes as the interpreter decodes it, valid text equals
// file.read, and the strict read of invalid text still fails.
func TestNativeFileReadLossy(t *testing.T) {
	t.Parallel()
	var source strings.Builder
	for i, tc := range nativeLossyVectors {
		path := nativeRawFile(t, "lossy-"+strconv.Itoa(i)+".bin", tc.in)
		fmt.Fprintf(&source, "print(file.read-lossy(%q) try == %q)\n", path, tc.want)
		fmt.Fprintf(&source, "print(text.length(file.read-lossy(%q) try))\n", path)
		if utf8.Valid(tc.in) {
			fmt.Fprintf(&source, "print(file.read-lossy(%q) try == file.read(%q) try)\n", path, path)
		} else {
			fmt.Fprintf(&source, "let strict%d = file.read(%q) catch problem\n    print(error.code(problem))\n    \"\"\nprint(strict%d == \"\")\n", i, path, i)
		}
	}
	empty := nativeRawFile(t, "empty.txt", nil)
	fmt.Fprintf(&source, "print(file.read-lossy(%q) try == \"\")\n", empty)
	bin := nativeRawFile(t, "bin.bin", bytes.Repeat([]byte{0xFF}, 1000))
	fmt.Fprintf(&source, "print(text.length(file.read-lossy(%q) try))\n", bin)
	fmt.Fprintf(&source, "let load = file.read-lossy _\nprint(load(%q) try)\n", empty)
	fmt.Fprintf(&source, "flow %q\n    file.read-lossy try\n    text.length\n    print\n", bin)
	want := ""
	for _, tc := range nativeLossyVectors {
		want += "true\n" + strconv.Itoa(len([]rune(tc.want))) + "\n"
		if utf8.Valid(tc.in) {
			want += "true\n"
		} else {
			want += "file-utf8\ntrue\n"
		}
	}
	pinnedCase(t, "file-read-lossy", source.String(), want+"true\n1000\n\n1000\n")

	diffCase(t, "file-read-lossy-missing", "print(file.read-lossy(\"/nonexistent-zhex/missing.txt\") try)\n", "")
	diffCase(t, "file-read-lossy-directory", fmt.Sprintf("print(file.read-lossy(%q) try)\n", t.TempDir()), "")
	diffCase(t, "file-read-lossy-caught", `let t = file.read-lossy("/nonexistent-zhex/missing.txt") catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    print(error.detail(problem, "path"))
    print(error.operation(problem))
    "fallback"
print(t)
`, "")
}

// describeChunk holds the test-side Option<Bytes> inspectors: print rejects
// an Option, so tests report a chunk's length or which alternative came.
const describeChunk = `word describe(c: Option<Bytes>) -> String
    match c
        case Option.Some(chunk)
            "bytes(" + bytes.length(chunk) + ")"
        case Option.None
            "none"

word chunk-length(c: Option<Bytes>) -> Int
    match c
        case Option.Some(chunk)
            bytes.length(chunk)
        case Option.None
            -1

`

// rebuild concatenates every chunk of a byte-mode handle back into one
// Bytes value — the chunked consumer file.read-chunk exists for.
const rebuild = `word rebuild(f: File, n: Int)
    var chunks: List<Bytes> = list.new()
    var again = true
    while again
        match file.read-chunk(f, n) try
            case Option.Some(chunk)
                chunks = list.append(chunks, chunk)
            case Option.None
                again = false
    bytes.concat(chunks) try

`

// TestNativeFileReadChunk pins file.open-bytes and file.read-chunk on the
// native target: chunk sizes and the short tail, the sticky None, the
// argument range, both wrong-mode directions, closed precedence, the
// idempotent close, and the partial forms.
func TestNativeFileReadChunk(t *testing.T) {
	t.Parallel()
	path := nativeRawFile(t, "ten.bin", []byte("0123456789"))
	empty := nativeRawFile(t, "empty.bin", nil)
	big := nativeRawFile(t, "big.bin", bytes.Repeat([]byte("z"), 65536+100))
	pinnedCase(t, "file-read-chunk", describeChunk+rebuild+fmt.Sprintf(`let f = file.open-bytes(%q) try
print(describe(file.read-chunk(f, 4) try))
print(describe(file.read-chunk(f, 4) try))
print(describe(file.read-chunk(f, 4) try))
print(describe(file.read-chunk(f, 4) try))
print(describe(file.read-chunk(f, 4) try))
file.close(f)
let g = file.open-bytes(%q) try
print(rebuild(g, 3) try == file.read-bytes(%q) try)
file.close(g)
let h = file.open-bytes(%q) try
match file.read-chunk(h, 4) try
    case Option.Some(chunk)
        print(chunk)
        print(bytes.to-utf8(chunk) try)
        print(chunk == bytes.from-list([48, 49, 50, 51]) try)
    case Option.None
        print("none")
file.close(h)
let w = file.open-bytes(%q) try
print(chunk-length(file.read-chunk(w, 5) try))
print(chunk-length(file.read-chunk(w, 5) try))
print(describe(file.read-chunk(w, 5) try))
file.close(w)
let x = file.open-bytes(%q) try
print(chunk-length(file.read-chunk(x) try))
print(chunk-length(file.read-chunk(x) try))
print(describe(file.read-chunk(x) try))
print(describe(file.read-chunk(x) try))
file.close(x)
let y = file.open-bytes(%q) try
print(chunk-length(file.read-chunk(y, 65536) try))
print(describe(file.read-chunk(y, 65536) try))
file.close(y)
let e = file.open-bytes(%q) try
print(describe(file.read-chunk(e) try))
file.close(e)
flow file.open-bytes(%q) try
    file.read-chunk try
    describe
    print
let next = file.read-chunk _
let pair = file.read-chunk _, 2
let n = file.open-bytes(%q) try
print(describe(pair(n) try))
print(describe(next(n) try))
print(describe(file.read-chunk(n, 3) try))
file.close(n)
word unit(u: Unit) -> Int
    7

let c = file.open-bytes(%q) try
file.close(c)
print(unit(file.close(c)))
file.close(c)
`, path, path, path, path, path, path, big, empty, path, path, path),
		"bytes(4)\nbytes(4)\nbytes(2)\nnone\nnone\ntrue\nbytes(4)\n0123\ntrue\n5\n5\nnone\n"+
			"10\n-1\nnone\nnone\n65536\nbytes(100)\nnone\nbytes(10)\nbytes(2)\nbytes(8)\nnone\n7\n")

	// The argument range: caught inside the Result before the handle.
	pinnedCase(t, "file-read-chunk-bounds", describeChunk+fmt.Sprintf(`let f = file.open-bytes(%q) try
let a = file.read-chunk(f, 0) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    print(error.detail(problem, "path"))
    print(error.operation(problem))
    print(error.message(problem))
    Option.None
let b = file.read-chunk(f, -1) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    print(error.message(problem))
    Option.None
let c = file.read-chunk(f, 16777217) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    print(error.message(problem))
    Option.None
print(describe(a))
print(describe(b))
print(describe(c))
print(describe(file.read-chunk(f, 1) try))
print(describe(file.read-chunk(f, 16777216) try))
file.close(f)
`, path),
		"file-read\ninvalid-argument\n"+path+"\nfile.read-chunk\nmax-bytes must be between 1 and 16777216, found 0\n"+
			"file-read\ninvalid-argument\nmax-bytes must be between 1 and 16777216, found -1\n"+
			"file-read\ninvalid-argument\nmax-bytes must be between 1 and 16777216, found 16777217\n"+
			"none\nnone\nnone\nbytes(1)\nbytes(9)\n")

	// Wrong-mode in both directions, closed winning over it, and the
	// argument check still first on a closed handle.
	pinnedCase(t, "file-read-chunk-modes", fmt.Sprintf(`let line = file.open(%q) try
let a = file.read-chunk(line, 4) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    print(error.detail(problem, "path"))
    print(error.operation(problem))
    print(error.message(problem))
    Option.None
let b = file.read-chunk(line) catch problem
    print(error.detail(problem, "reason"))
    Option.None
file.close(line)
let bytes-mode = file.open-bytes(%q) try
let c = file.read-line(bytes-mode) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    print(error.detail(problem, "path"))
    print(error.operation(problem))
    print(error.message(problem))
    Option.None
file.close(bytes-mode)
let closed-bytes = file.open-bytes(%q) try
file.close(closed-bytes)
let d = file.read-chunk(closed-bytes, 4) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    print(error.detail(problem, "path"))
    print(error.operation(problem))
    Option.None
let e = file.read-line(closed-bytes) catch problem
    print(error.detail(problem, "reason"))
    Option.None
let g = file.read-chunk(closed-bytes, 0) catch problem
    print(error.detail(problem, "reason"))
    Option.None
let closed-line = file.open(%q) try
file.close(closed-line)
let h = file.read-chunk(closed-line, 4) catch problem
    print(error.detail(problem, "reason"))
    Option.None
let opened = file.open(%q) try
let missing = file.open-bytes("/nonexistent-zhex/missing.bin") catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    print(error.detail(problem, "path"))
    print(error.operation(problem))
    opened
file.close(missing)
`, path, path, path, path, path),
		"file-read\nwrong-mode\n"+path+"\nfile.read-chunk\nfile \""+path+"\" is not open in byte mode\n"+
			"wrong-mode\n"+
			"file-read\nwrong-mode\n"+path+"\nfile.read-line\nfile \""+path+"\" is not open in line mode\n"+
			"file-read\nclosed\n"+path+"\nfile.read-chunk\nclosed\ninvalid-argument\nclosed\n"+
			"file-open\nnot-found\n/nonexistent-zhex/missing.bin\nfile.open-bytes\n")

	// Unhandled failures render the interpreter's diagnostic exactly.
	for _, tc := range []struct{ name, source string }{
		{"invalid-argument", fmt.Sprintf("let f = file.open-bytes(%q) try\nlet c = file.read-chunk(f, 0) try\n", path)},
		{"wrong-mode", fmt.Sprintf("let f = file.open(%q) try\nlet c = file.read-chunk(f) try\n", path)},
		{"wrong-mode-line", fmt.Sprintf("let f = file.open-bytes(%q) try\nlet l = file.read-line(f) try\n", path)},
		{"closed", fmt.Sprintf("let f = file.open-bytes(%q) try\nfile.close(f)\nlet c = file.read-chunk(f) try\n", path)},
		{"open", "let f = file.open-bytes(\"/nonexistent-zhex/missing.bin\") try\n"},
	} {
		diffCase(t, "file-read-chunk-"+tc.name, tc.source, "")
	}
}

// TestNativeFileReadChunkWithDefer pins the cleanup pattern natively: a
// deferred file.close runs on the normal tail and on an early failure, so
// the caller sees closed afterwards (Go's own defer carries it).
func TestNativeFileReadChunkWithDefer(t *testing.T) {
	t.Parallel()
	path := nativeRawFile(t, "ten.bin", []byte("0123456789"))
	pinnedCase(t, "file-read-chunk-defer", describeChunk+fmt.Sprintf(`word first-length(f: File) -> Result<Int, Error>
    defer file.close(f)
    match file.read-chunk(f, 4) try
        case Option.Some(chunk)
            ok(bytes.length(chunk))
        case Option.None
            ok(0)

word failing(f: File) -> Result<Int, Error>
    defer file.close(f)
    let n = text.to-int("nope") try
    ok(n)

let f = file.open-bytes(%q) try
print(first-length(f) try)
let c = file.read-chunk(f) catch problem
    print(error.detail(problem, "reason"))
    Option.None
print(describe(c))
let g = file.open-bytes(%q) try
let r = failing(g) catch problem
    print(error.code(problem))
    -1
print(r)
let d = file.read-chunk(g) catch problem
    print(error.detail(problem, "reason"))
    Option.None
print(describe(d))
let h = file.open-bytes(%q) try
defer file.close(h)
let k = file.read-chunk(h, 2) try
print(describe(k))
`, path, path, path), "4\nclosed\nnone\ntext-to-int\n-1\nclosed\nnone\nbytes(2)\n")
}

// TestNativeFileBytesReadDiagnostics pins the unhandled runtime diagnostics
// of the new words: stderr, exit status, and stdout produced before the
// failure all match the interpreter.
func TestNativeFileBytesReadDiagnostics(t *testing.T) {
	t.Parallel()
	path := nativeRawFile(t, "ten.bin", []byte("0123456789"))
	for _, tc := range []struct{ name, call string }{
		{"too-large", fmt.Sprintf("print(bytes.length(file.read-bytes(%q, 3) try))", path)},
		{"invalid-argument-bytes", fmt.Sprintf("print(bytes.length(file.read-bytes(%q, -1) try))", path)},
		{"invalid-argument-chunk", fmt.Sprintf("let f = file.open-bytes(%q) try\nlet c = file.read-chunk(f, 0) try\nprint(\"after\")", path)},
		{"read-failed", fmt.Sprintf("print(bytes.length(file.read-bytes(%q) try))", t.TempDir())},
		{"wrong-mode", fmt.Sprintf("let f = file.open(%q) try\nlet c = file.read-chunk(f) try\nprint(1)", path)},
		{"closed", fmt.Sprintf("let f = file.open-bytes(%q) try\nfile.close(f)\nlet c = file.read-chunk(f) try\nprint(1)", path)},
		{"open-bytes", "let f = file.open-bytes(\"/nonexistent-zhex/missing.bin\") try\nprint(1)"},
		{"read-lossy-open", "print(file.read-lossy(\"/nonexistent-zhex/missing.bin\") try)"},
	} {
		diffCase(t, "file-bytes-read-diag-"+tc.name, "print(\"before\")\n"+tc.call+"\nprint(\"after\")\n", "")
	}
}
