package native

import (
	"os"
	"strings"
	"testing"
	"time"
)

// TestNativeBufferVocabulary drives all twelve buffer.* words through the
// native binary: receiver returns in plain calls, flows, with blocks, and
// partials; to-text as a Result; to-bytes as an immutable snapshot that
// bytes.* reads back; clear and byte-length.
func TestNativeBufferVocabulary(t *testing.T) {
	t.Parallel()
	diffCase(t, "buffer-vocab", `let b = buffer.new()
let same = buffer.add-line(b, "one")
buffer.append(same, "two")
buffer.append-bytes(same, bytes.from-list([32, 33]) try)
print(buffer.to-text(b) try)
print(buffer.byte-length(b))
print(buffer.line-count(b))
print(buffer.line(b, 0) try)
let again = buffer.set-line(b, 0, "ONE") try
print(buffer.to-text(again) try)
let snap = buffer.to-bytes(b)
print(snap)
print(bytes.length(snap))
print(bytes.to-utf8(snap) try)
buffer.append(b, "!")
print(bytes.length(snap))
print(buffer.to-text(b) try)
buffer.clear(b)
print(buffer.byte-length(b))
print(buffer.line-count(b))
print("<" + buffer.to-text(b) try + ">")
print(buffer.to-bytes(b))
print(buffer.to-text-lossy(b) == "")
let alias = b
buffer.append(alias, "x")
print(buffer.to-text(b) try)
flow b
    buffer.append "y"
    buffer.add-line "z"
    buffer.to-text try
    print
let fresh = flow buffer.new()
with buffer
    append("a")
    append-bytes(bytes.from-utf8("b"))
    add-line("c")
    clear
    append("kept")
print(buffer.to-text(fresh) try)
let add = buffer.append(b, _)
add("1")
let push = buffer.append-bytes(b, _)
push(bytes.from-list([50]) try)
let join = buffer.add-line b, _
join("3")
let size = buffer.byte-length _
print(size(b))
let wipe = buffer.clear(_)
wipe(b)
let snap-of = buffer.to-bytes _
let text-of = buffer.to-text-lossy _
let strict = buffer.to-text _
let grow = buffer.append _, "x"
let grown = grow(buffer.new())
print(text-of(grown))
print(strict(grown) try)
print(snap-of(grown))
print(buffer.byte-length(wipe(grown)))
print("<" + buffer.to-text(b) try + ">")
let raw = buffer.new()
buffer.append-bytes(raw, bytes.from-list([255, 65]) try)
print(buffer.to-text(raw) catch "binary")
print(buffer.to-text-lossy(raw) == "\uFFFDA")
`, "")
}

// TestNativeBufferLineSemanticsAndUTF8 pins the line-view laws and the
// UTF-8 failures on the native target: the add-line join contract, the
// empty-line marker, add-line after append("a\n"), the \n-delimited count
// that keeps a trailing empty line, set-line with embedded newlines, the
// pinned lossy vectors, and buffer-utf8/buffer-range diagnostics with
// their details.
func TestNativeBufferLineSemanticsAndUTF8(t *testing.T) {
	t.Parallel()
	diffCase(t, "buffer-lines", `let b = buffer.new()
buffer.add-line(b, "")
print(buffer.line-count(b))
print(buffer.byte-length(b))
buffer.add-line(b, "x")
print(buffer.to-text(b) try)
print(buffer.line-count(b))
buffer.clear(b)
buffer.append(b, "a\n")
print(buffer.line-count(b))
buffer.add-line(b, "b")
print(buffer.to-text(b) try)
print(buffer.line-count(b))
buffer.append(b, "é")
print(buffer.byte-length(b))
buffer.set-line(b, 0, "one\ntwo") try
print(buffer.line-count(b))
print(buffer.line(b, 1) try)
print(buffer.line(b, 3) try)
let bad = buffer.line(b, 9) catch problem
    print(error.code(problem))
    print(error.detail(problem, "index"))
    print(error.detail(problem, "line-count"))
    print(error.operation(problem))
    "fallback"
print(bad)
let none = buffer.new()
let wide = buffer.set-line(b, -1, "x") catch problem
    print(error.message(problem))
    none
print(buffer.byte-length(wide))
let raw = buffer.new()
buffer.append-bytes(raw, bytes.from-list([255, 254, 65, 195]) try)
print(buffer.to-text-lossy(raw) == "\uFFFD\uFFFDA\uFFFD")
let strict = buffer.to-text(raw) catch problem
    print(error.code(problem))
    print(error.message(problem))
    print(error.operation(problem))
    "bad"
print(strict)
let views = buffer.line(raw, 0) catch problem
    print(error.code(problem))
    "no line"
print(views)
let set = buffer.set-line(raw, 0, "x") catch problem
    print(error.code(problem))
    none
print(buffer.byte-length(set))
print(buffer.byte-length(raw))
`, "")
	diffCase(t, "buffer-line-count-utf8", "let b = buffer.new()\nbuffer.append-bytes(b, bytes.from-list([255]) try)\nprint(buffer.line-count(b))\n", "")
	diffCase(t, "buffer-to-text-utf8", "let b = buffer.new()\nbuffer.append-bytes(b, bytes.from-list([255]) try)\nprint(buffer.to-text(b) try)\n", "")
}

// TestNativeBufferCapAndRuntimeDiagnostics pins the 64 MiB cap on the
// native target: growing words fail bytes-limit with the fixed buffer
// message as runtime diagnostics, set-line fails inside its Result, and
// nothing mutates on failure.
func TestNativeBufferCapAndRuntimeDiagnostics(t *testing.T) {
	t.Parallel()
	diffCase(t, "buffer-cap-append", "let b = buffer.new()\nbuffer.append(b, text.repeat(\"a\", 67108864))\nprint(buffer.byte-length(b))\nbuffer.append(b, \"x\")\nprint(\"unreachable\")\n", "")
	diffCase(t, "buffer-cap-append-bytes", "let b = buffer.new()\nbuffer.append-bytes(b, bytes.from-utf8(text.repeat(\"a\", 67108864)))\nbuffer.append-bytes(b, bytes.from-list([1]) try)\nprint(\"unreachable\")\n", "")
	diffCase(t, "buffer-cap-add-line", "let b = buffer.new()\nbuffer.append(b, text.repeat(\"a\", 67108864))\nbuffer.add-line(b, \"\")\nprint(\"unreachable\")\n", "")
	diffCase(t, "buffer-cap-set-line", `let b = buffer.new()
buffer.append(b, "abc\n")
buffer.append(b, text.repeat("a", 67108860))
let marker = buffer.new()
let failure = buffer.set-line(b, 0, "abcd") catch problem
    print(error.code(problem))
    print(error.message(problem))
    print(error.operation(problem))
    marker
print(buffer.byte-length(failure))
print(buffer.byte-length(b))
buffer.set-line(b, 0, "xyz") try
print(buffer.byte-length(b))
`, "")
}

// TestNativeBufferLinearScaling appends 100,000 single-line chunks through
// append and append-bytes in the native binary; the digest must match the
// interpreter and the run must stay far below a per-append-copy bound.
func TestNativeBufferLinearScaling(t *testing.T) {
	source := `let b = buffer.new()
let chunk = bytes.from-utf8("0123456789abcdef")
for i in range(0, 100000)
    let text = "chunk-" + int.to-string(i % 10) + "-"
    buffer.append(b, text)
    buffer.append-bytes(b, chunk)
print(buffer.byte-length(b))
print(buffer.line-count(b))
print(text.length(buffer.to-text(b) try))
print(bytes.length(buffer.to-bytes(b)))
var digest = 0
for i in range(0, 24)
    digest = digest + bytes.at(buffer.to-bytes(b), i * 100000) try
print(digest)
`
	wantOut, wantDiag, wantCode := interpret(t, "buffer-linear", source, "")
	binary := compileAndBuild(t, "buffer-linear", source)
	start := time.Now()
	out, stderr, code := runBinary(t, binary, "")
	if elapsed := time.Since(start); elapsed > 30*time.Second {
		t.Fatalf("native 100k appends took %s: accumulation is not linear", elapsed)
	}
	if out != wantOut || code != wantCode || stderr != wantDiag {
		t.Fatalf("buffer-linear: native code=%d (want %d)\nnative stdout: %q\ninterp stdout: %q\nnative stderr: %q\ninterp stderr: %q",
			code, wantCode, out, wantOut, stderr, wantDiag)
	}
	if !strings.HasPrefix(out, "2400000\n1\n2400000\n2400000\n") {
		t.Fatalf("digest drifted: %q", out)
	}
}

// buffer.line and buffer.set-line plain and checked (#323), success and
// failure, match the interpreter.
func TestNativeBufferPlainLines(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../wasm/testdata/buffer-plain.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "buffer-plain", string(source), "")
	const head = "let b = buffer.new()\nbuffer.add-line(b, \"one\")\n"
	diffCase(t, "buffer-line-range", head+"print(buffer.line(b, 5))\n", "")
	diffCase(t, "buffer-set-line-range", head+"buffer.set-line(b, -1, \"x\")\n", "")
}
