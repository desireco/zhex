package lang

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestBufferRoundTrip pins the preserved line vocabulary, including that
// buffer.new() parses and runs with zero arguments and that to-text is a
// Result handled with try.
func TestBufferRoundTrip(t *testing.T) {
	source := "let b = buffer.new()\n" +
		"buffer.add-line(b, \"one\")\n" +
		"buffer.add-line(b, \"two\")\n" +
		"print(buffer.line-count(b))\n" +
		"print(buffer.line(b, 0) try)\n" +
		"buffer.set-line(b, 1, \"TWO\") try\n" +
		"print(buffer.line(b, 1) try)\n" +
		"print(buffer.to-text(b) try)\n"
	var out strings.Builder
	if err := Run("buffer.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if want := "2\none\nTWO\none\nTWO\n"; out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}

// TestBufferAliasing documents the ratified semantics: let binds the name,
// not a copy, so two names can observe one buffer.
func TestBufferAliasing(t *testing.T) {
	source := "let b = buffer.new()\n" +
		"let alias = b\n" +
		"buffer.add-line(alias, \"one\")\n" +
		"buffer.add-line(alias, \"two\")\n" +
		"print(buffer.line-count(b))\n" +
		"print(buffer.to-text(b) try)\n"
	var out strings.Builder
	if err := Run("alias.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if want := "2\none\ntwo\n"; out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}

// TestBufferRange pins the out-of-range policy: the failure lives inside the
// Result and surfaces via try as buffer-range, with text and JSON agreeing.
func TestBufferRange(t *testing.T) {
	for _, tc := range []struct{ name, source, message string }{
		{"line", "let b = buffer.new()\nbuffer.add-line(b, \"one\")\nbuffer.add-line(b, \"two\")\nprint(buffer.line(b, 5) try)\n", "buffer index 5 is outside 0..1"},
		{"set-line", "let b = buffer.new()\nbuffer.add-line(b, \"one\")\nbuffer.set-line(b, -1, \"x\") try\n", "buffer index -1 is outside 0..0"},
		{"empty buffer", "let s = buffer.line(buffer.new(), 0) try\n", "buffer index 0 is outside 0..-1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := Run("bad.zhex", tc.source, strings.NewReader(""), &strings.Builder{})
			if err == nil {
				t.Fatalf("expected buffer-range, ran clean")
			}
			if !strings.Contains(err.Error(), tc.message) || !strings.Contains(err.Error(), "bad.zhex:") {
				t.Fatalf("wrong diagnostic: %v", err)
			}
			report, ok := Report(err)
			if !ok || !strings.Contains(report, `"code":"buffer-range"`) {
				t.Fatalf("wanted code buffer-range, got %s", report)
			}
			var fields map[string]any
			if json.Unmarshal([]byte(report), &fields) != nil || fields["message"] != tc.message {
				t.Fatalf("text and JSON disagree: %s vs %v", err.Error(), fields["message"])
			}
		})
	}
}

// TestBufferAppendRoundTripLaw pins the exact law
// to-text(append(new(), text)) == ok(text) for every String shape: empty,
// embedded \n, trailing \n, no trailing \n, and Unicode; append(b, "") is a
// no-op.
func TestBufferAppendRoundTripLaw(t *testing.T) {
	source := `word round-trip(text: String) -> Bool
    let b = buffer.append(buffer.new(), text)
    buffer.to-text(b) try == text

print(round-trip("") try)
print(round-trip("a") try)
print(round-trip("line1\nline2") try)
print(round-trip("trailing\n") try)
print(round-trip("no trailing") try)
print(round-trip("café € 𝄞") try)
print(round-trip("\n") try)
print(round-trip("\n\n") try)
let none = buffer.append(buffer.new(), "")
print(buffer.byte-length(none))
print(buffer.line-count(none))
print("<" + buffer.to-text(none) try + ">")
`
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Repeat("true\n", 8) + "0\n0\n<>\n"; out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
}

// TestBufferAppendAndAddLineComposition pins how the raw appends and the
// line joins compose: the \n-join contract, the empty-line marker, the
// \n-delimited line count that keeps a trailing empty line, and add-line
// after append("a\n").
func TestBufferAppendAndAddLineComposition(t *testing.T) {
	cases := []struct{ name, source, want string }{
		{"add-line join", `let b = buffer.new()
buffer.add-line(b, "a")
buffer.add-line(b, "b")
print(buffer.to-text(b) try)
print(buffer.line-count(b))
`, "a\nb\n2\n"},
		{"add-line empty marker", `let b = buffer.new()
buffer.add-line(b, "")
print(buffer.line-count(b))
print("<" + buffer.to-text(b) try + ">")
print(buffer.byte-length(b))
print("<" + buffer.line(b, 0) try + ">")
buffer.add-line(b, "x")
print(buffer.to-text(b) try)
print(buffer.line-count(b))
`, "1\n<>\n0\n<>\n\nx\n2\n"},
		{"add-line empty after content", `let b = buffer.new()
buffer.add-line(b, "a")
buffer.add-line(b, "")
print(buffer.to-text(b) try)
print(buffer.line-count(b))
`, "a\n\n2\n"},
		{"two empty lines", `let b = buffer.new()
buffer.add-line(b, "")
buffer.add-line(b, "")
print(buffer.line-count(b))
print(buffer.byte-length(b))
`, "2\n1\n"},
		{"add-line after append with trailing newline", `let b = buffer.new()
buffer.append(b, "a\n")
buffer.add-line(b, "b")
print(buffer.to-text(b) try)
print(buffer.line-count(b))
`, "a\n\nb\n3\n"},
		{"add-line after append without newline", `let b = buffer.new()
buffer.append(b, "a")
buffer.add-line(b, "b")
print(buffer.to-text(b) try)
`, "a\nb\n"},
		{"line-count split keeps trailing empty", `let b = buffer.new()
buffer.append(b, "a\n")
print(buffer.line-count(b))
buffer.append(b, "b")
print(buffer.line-count(b))
buffer.append(b, "\n")
print(buffer.line-count(b))
print("<" + buffer.line(b, 2) try + ">")
`, "2\n2\n3\n<>\n"},
		{"marker then append", `let b = buffer.new()
buffer.add-line(b, "")
buffer.append(b, "x")
print(buffer.byte-length(b))
print(buffer.line-count(b))
print(buffer.to-text(b) try)
`, "1\n1\nx\n"},
		{"flow threads one buffer", `let b = flow buffer.new()
    buffer.add-line("one")
    buffer.append("two")
    buffer.add-line("three")
print(buffer.to-text(b) try)
`, "onetwo\nthree\n"},
		{"with block threads the seed", `let b = buffer.new()
let same = flow b
with buffer
    add-line("a")
    append("b")
    add-line("")
print(buffer.to-text(same) try)
print(buffer.line-count(b))
`, "ab\n\n2\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := runFile(t, tc.source)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if out != tc.want {
				t.Fatalf("got %q, want %q", out, tc.want)
			}
		})
	}
}

// TestBufferAppendBytesAndToBytesSnapshot pins binary accumulation and the
// to-bytes snapshot: later mutations never change the returned Bytes.
func TestBufferAppendBytesAndToBytesSnapshot(t *testing.T) {
	source := `let b = buffer.new()
buffer.append-bytes(b, bytes.from-list([0, 255, 65, 128, 10]) try)
print(buffer.byte-length(b))
let snap = buffer.to-bytes(b)
print(snap)
print(bytes.length(snap))
print(bytes.to-list(snap)[1])
print(bytes.to-list(snap)[4])
buffer.append-bytes(b, bytes.from-list([1, 2]) try)
print(bytes.length(snap))
buffer.append(b, "tail")
print(bytes.length(snap))
buffer.clear(b)
print(bytes.length(snap))
print(bytes.to-list(snap)[3])
let text = buffer.append(buffer.new(), "ab")
let words = buffer.to-bytes(text)
buffer.set-line(text, 0, "longer") try
print(bytes.to-utf8(words) try)
print(buffer.to-text(text) try)
let empty = buffer.to-bytes(buffer.new())
print(empty)
print(empty == bytes.empty())
buffer.append-bytes(text, bytes.empty())
print(buffer.byte-length(text))
`
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	want := "5\nbytes(5)\n5\n255\n10\n5\n5\n5\n128\nab\nlonger\nbytes(0)\ntrue\n6\n"
	if out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
}

// TestBufferToTextStrictAndLossyVectors pins strict to-text failing
// buffer-utf8 inside its Result (code, message, operation) and
// to-text-lossy applying #350's maximal-subpart vectors byte for byte.
func TestBufferToTextStrictAndLossyVectors(t *testing.T) {
	source := `let b = buffer.new()
buffer.append-bytes(b, bytes.from-list([255, 254]) try)
let failure = buffer.to-text(b) catch problem
    print(error.code(problem))
    print(error.message(problem))
    print(error.operation(problem))
    "bad"
print(failure)
print(buffer.byte-length(b))
word lossy(xs: List<Int>) -> String
    let raw = buffer.new()
    buffer.append-bytes(raw, bytes.from-list(xs) try)
    buffer.to-text-lossy(raw)
print(lossy([255, 254]) try == "\uFFFD\uFFFD")
print(lossy([97, 195]) try == "a\uFFFD")
print(lossy([226, 130]) try == "\uFFFD")
print(lossy([192, 175]) try == "\uFFFD\uFFFD")
print(lossy([224, 128, 175]) try == "\uFFFD\uFFFD\uFFFD")
print(lossy([240, 128, 128, 128]) try == "\uFFFD\uFFFD\uFFFD\uFFFD")
print(lossy([237, 160, 128]) try == "\uFFFD\uFFFD\uFFFD")
print(lossy([244, 144, 128, 128]) try == "\uFFFD\uFFFD\uFFFD\uFFFD")
print(lossy([128]) try == "\uFFFD")
print(lossy([191]) try == "\uFFFD")
print(lossy([240, 159, 146]) try == "\uFFFD")
print(lossy([0, 255, 65, 128, 10]) try == "\u0000\uFFFDA\uFFFD\n")
let text = buffer.append(buffer.new(), "café€𝄞")
print(buffer.to-text(text) try)
print(buffer.to-text-lossy(text))
`
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	want := "buffer-utf8\nbuffer content is not valid UTF-8\nbuffer.to-text\nbad\n2\n" + strings.Repeat("true\n", 12) + "café€𝄞\ncafé€𝄞\n"
	if out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
	// An unhandled strict failure reports like any top-level try.
	got := runError(t, "let b = buffer.new()\nbuffer.append-bytes(b, bytes.from-list([255]) try)\nprint(buffer.to-text(b) try)\n")
	if !strings.HasPrefix(got, "bad.zhex:3:7: buffer content is not valid UTF-8") {
		t.Fatalf("first line changed: %q", got)
	}
	if !strings.Contains(got, "learn: https://desireco.github.io/zhex/errors.html#buffer-utf8") {
		t.Fatalf("missing learn line: %q", got)
	}
}

// TestBufferLineViewsUTF8AndRange pins the line views over raw bytes, the
// buffer-range details, set-line with embedded newlines, and that invalid
// UTF-8 fails buffer-utf8 — at runtime for line-count, inside the Result
// for line/set-line — before any bounds check.
func TestBufferLineViewsUTF8AndRange(t *testing.T) {
	source := `let b = buffer.new()
buffer.append(b, "alpha\nbeta\ngamma")
print(buffer.line-count(b))
print(buffer.line(b, 1) try)
buffer.set-line(b, 1, "BETA") try
print(buffer.to-text(b) try)
buffer.set-line(b, 0, "one\ntwo") try
print(buffer.line-count(b))
print(buffer.line(b, 1) try)
print(buffer.byte-length(b))
buffer.set-line(b, 3, "") try
print(buffer.line-count(b))
print("<" + buffer.line(b, 3) try + ">")
let bad = buffer.line(b, 9) catch problem
    print(error.code(problem))
    print(error.detail(problem, "index"))
    print(error.detail(problem, "line-count"))
    print(error.operation(problem))
    "fallback"
print(bad)
let solo = buffer.new()
buffer.add-line(solo, "only")
buffer.set-line(solo, 0, "") try
print(buffer.line-count(solo))
print(buffer.byte-length(solo))
print("<" + buffer.to-text(solo) try + ">")
let raw = buffer.new()
buffer.append-bytes(raw, bytes.from-list([255, 10, 120]) try)
let count = buffer.line-count(raw)
print(count)
`
	out, err := runFile(t, source)
	if err == nil {
		t.Fatalf("line-count on invalid UTF-8 must raise: out=%q", out)
	}
	if want := "3\nbeta\nalpha\nBETA\ngamma\n4\ntwo\n18\n4\n<>\nbuffer-range\n9\n4\nbuffer.line\nfallback\n1\n0\n<>\n"; out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
	code, message := codeOf(t, err)
	if code != "buffer-utf8" || message != "buffer content is not valid UTF-8" {
		t.Fatalf("line-count invalid UTF-8: code %s message %q", code, message)
	}
	if !strings.Contains(err.Error(), `file.zhex:29:`) {
		t.Fatalf("line-count diagnostic must point at the call: %v", err)
	}

	// line and set-line fail inside their Results with buffer-utf8 first.
	checked := `let raw = buffer.new()
buffer.append-bytes(raw, bytes.from-list([255, 10, 120]) try)
let none = buffer.new()
let l = buffer.line(raw, 0) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print("<" + error.detail(problem, "index") + ">")
    "no line"
print(l)
let wide = buffer.line(raw, 99) catch problem
    error.code(problem)
print(wide)
let s = buffer.set-line(raw, 0, "x") catch problem
    print(error.code(problem))
    none
print(buffer.byte-length(s))
print(buffer.byte-length(raw))
`
	out, err = runFile(t, checked)
	if err != nil {
		t.Fatal(err)
	}
	if want := "buffer-utf8\nbuffer.line\n<>\nno line\nbuffer-utf8\nbuffer-utf8\n0\n3\n"; out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
}

// TestBufferClearByteLengthAndReceiverReturns pins clear, byte-length, and
// that every mutation word returns its receiver, in plain calls, flows,
// with blocks, and partials.
func TestBufferClearByteLengthAndReceiverReturns(t *testing.T) {
	source := `let b = buffer.new()
let same = buffer.add-line(b, "one")
buffer.append(same, "two")
print(buffer.to-text(b) try)
let again = buffer.set-line(b, 0, "first") try
buffer.add-line(again, "three")
print(buffer.to-text(b) try)
let appended = buffer.append(b, "!")
print(buffer.to-text(appended) try)
let cleared = buffer.clear(b)
print(buffer.byte-length(cleared))
print(buffer.line-count(b))
print("<" + buffer.to-text(b) try + ">")
buffer.append(cleared, "café")
print(buffer.byte-length(b))
let bytes-added = buffer.append-bytes(b, bytes.from-utf8("€"))
print(buffer.byte-length(bytes-added))
let alias = b
buffer.clear(alias)
buffer.append(alias, "x")
print(buffer.to-text(b) try)
let count = buffer.line-count(b)
print(count)
print(buffer.byte-length(buffer.new()))
`
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	want := "onetwo\nfirst\nthree\nfirst\nthree!\n0\n0\n<>\n5\n8\nx\n1\n0\n"
	if out != want {
		t.Fatalf("got %q, want %q", out, want)
	}

	partials := `let b = buffer.new()
let add = buffer.append(b, _)
add("a")
add("b")
let push = buffer.append-bytes(b, _)
push(bytes.from-list([10]) try)
let join = buffer.add-line b, _
join("c")
let wipe = buffer.clear(_)
wipe(b)
buffer.append(b, "kept")
let size = buffer.byte-length _
print(size(b))
let raw = buffer.append _, "x"
let fresh = raw(buffer.new())
print(buffer.to-text(fresh) try)
let snap = buffer.to-bytes _
print(snap(fresh))
let text = buffer.to-text-lossy _
print(text(fresh))
let strict = buffer.to-text _
print(strict(fresh) try)
let adder = buffer.append _, "y"
flow fresh
    adder
    buffer.append "z"
print(buffer.to-text(fresh) try)
`
	out, err = runFile(t, partials)
	if err != nil {
		t.Fatal(err)
	}
	if want := "4\nx\nbytes(1)\nx\nx\nxyz\n"; out != want {
		t.Fatalf("partials: got %q, want %q", out, want)
	}
}

// TestBufferCapLimitDiagnostics pins the 64 MiB cap: growing words fail
// bytes-limit with the fixed buffer message (a runtime diagnostic for the
// plain words, a Result failure for set-line) and never mutate.
func TestBufferCapLimitDiagnostics(t *testing.T) {
	limit := 64 << 20
	cases := []struct {
		name, source string
	}{
		{"append", "let b = buffer.new()\nbuffer.append(b, text.repeat(\"a\", 67108864))\nbuffer.append(b, \"x\")\nprint(\"unreachable\")\n"},
		{"append-bytes", "let b = buffer.new()\nbuffer.append-bytes(b, bytes.from-utf8(text.repeat(\"a\", 67108864)))\nbuffer.append-bytes(b, bytes.from-list([1]) try)\nprint(\"unreachable\")\n"},
		{"add-line", "let b = buffer.new()\nbuffer.append(b, text.repeat(\"a\", 67108864))\nbuffer.add-line(b, \"\")\nprint(\"unreachable\")\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := runFileErr(t, tc.source)
			code, message := codeOf(t, err)
			if code != "bytes-limit" || message != "buffer exceeds 64 MiB limit" {
				t.Fatalf("got code %s message %q", code, message)
			}
		})
	}
	// Exactly at the cap still fits; set-line fails inside its Result and
	// leaves the buffer unchanged.
	source := `let b = buffer.new()
buffer.append(b, text.repeat("a", 67108861))
buffer.append(b, "abc")
print(buffer.byte-length(b) == 67108864)
buffer.clear(b)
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
print(buffer.line-count(b))
buffer.set-line(b, 0, "xyz") try
print(buffer.byte-length(b))
`
	out, err := runFile(t, source)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := "true\nbytes-limit\nbuffer exceeds 64 MiB limit\nbuffer.set-line\n0\n67108864\n2\n67108864\n"; out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
	if limit != 67108864 {
		t.Fatal("cap constant drifted")
	}
}

// TestBufferLinearScalingAppendAndAppendBytes appends 100,000 single-line
// chunks through append and through append-bytes: the result is checked
// by length and digest, and the run must stay far below the bound a
// per-append full copy would blow.
func TestBufferLinearScalingAppendAndAppendBytes(t *testing.T) {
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
	start := time.Now()
	out, err := runFile(t, source)
	if elapsed := time.Since(start); elapsed > 30*time.Second {
		t.Fatalf("100k appends took %s: accumulation is not linear", elapsed)
	}
	if err != nil {
		t.Fatal(err)
	}
	// 100000 * (8 + 16) bytes, one line, and a digest over fixed offsets.
	if want := "2400000\n1\n2400000\n2400000\n1624\n"; out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
}

// TestBufferPrintHintAndEqualityUnchanged pins the Buffer resource rules:
// rejected by print with the to-text hint naming try, no equality, no
// check.equal, no JSON/XML codecs, and no const.
func TestBufferPrintHintAndEqualityUnchanged(t *testing.T) {
	got := runError(t, "let b = buffer.new()\nprint(b)\n")
	if !strings.HasPrefix(got, "bad.zhex:2:1: print does not support type Buffer") {
		t.Fatalf("first line changed: %q", got)
	}
	if !strings.Contains(got, "a Buffer holds bytes; convert it with buffer.to-text first, as in print(buffer.to-text(b) try)") {
		t.Fatalf("hint must name buffer.to-text(b) try: %q", got)
	}
	got = runError(t, "let b = buffer.new()\nif b == b\n    print(1)\n")
	if !strings.Contains(got, "cannot compare type Buffer") {
		t.Fatalf("wrong equality diagnostic: %q", got)
	}
	got = runError(t, "let b = buffer.new()\nif b != buffer.new()\n    print(1)\n")
	if !strings.Contains(got, "cannot compare type Buffer") {
		t.Fatalf("wrong inequality diagnostic: %q", got)
	}
	for _, tc := range []struct{ name, source, code, contains string }{
		{"check.equal", "check.equal(buffer.new(), buffer.new())\n", "argument-type", "Buffer"},
		{"json.encode", "let data = buffer.new()\njson.encode(data) try\n", "argument-type", "Buffer"},
		{"json.decode", "let data = buffer.new()\njson.decode(\"<a/>\", data) try\n", "argument-type", "Buffer"},
		{"xml.decode", "let data = buffer.new()\nxml.decode(\"<a/>\", data) try\n", "argument-type", "Buffer"},
		{"const", "const b: Buffer = buffer.new()\nprint(1)\n", "const-type", "Buffer"},
		{"try on plain append", "let b = buffer.new()\nlet x = buffer.append(b, \"a\") try\n", "try-input", "try requires a Result"},
		{"try on line-count", "let b = buffer.new()\nlet x = buffer.line-count(b) try\n", "try-input", "try requires a Result"},
		{"try on to-bytes", "let b = buffer.new()\nlet x = buffer.to-bytes(b) try\n", "try-input", "try requires a Result"},
		{"try on to-text-lossy", "let b = buffer.new()\nlet x = buffer.to-text-lossy(b) try\n", "try-input", "try requires a Result"},
		{"catch on append", "let b = buffer.new()\nlet x = buffer.append(b, \"a\") catch 1\n", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := runFile(t, tc.source)
			if err == nil {
				t.Fatalf("expected a rejection, got output %q", out)
			}
			code, message := codeOf(t, err)
			if tc.code != "" && code != tc.code {
				t.Fatalf("code = %s, want %s (err %v)", code, tc.code, err)
			}
			if tc.contains != "" && !strings.Contains(message, tc.contains) {
				t.Fatalf("message %q missing %q", message, tc.contains)
			}
		})
	}
}

// TestBufferTypePositionsAndUnhandledResult covers Buffer in word
// signatures, try unwrapping buffer.line to String and buffer.set-line to
// its Buffer receiver, inferred Result propagation through to-text's try,
// and the diagnostics for a bare to-text Result and wrong arguments.
func TestBufferTypePositionsAndUnhandledResult(t *testing.T) {
	source := "word first(b: Buffer) -> Result<String, Error>\n" +
		"    ok(buffer.line(b, 0) try)\n" +
		"word fresh() -> Buffer\n" +
		"    buffer.new()\n" +
		"word seed(b: Buffer) -> Result<Buffer, Error>\n" +
		"    ok(buffer.set-line(b, 0, \"set\") try)\n" +
		"word text-of(b: Buffer) -> String\n" +
		"    buffer.to-text(b) try\n" +
		"let b = fresh()\n" +
		"buffer.add-line(b, \"line\")\n" +
		"seed(b) try\n" +
		"print(first(b) try)\n" +
		"print(text-of(b) try)\n"
	var out strings.Builder
	if err := Run("types.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if want := "set\nset\n"; out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}

	// Inferred words: a try that can escape infers an effective Result.
	inferred := `word render(b: Buffer)
    buffer.to-text(b) try
word size(b: Buffer)
    buffer.byte-length(b)
word fed(b: Buffer)
    buffer.append-bytes(b, bytes.from-list([1]) try)
let b = buffer.new()
print(render(b) try)
print(size(b))
fed(b) try
print(buffer.byte-length(b))
`
	out.Reset()
	if err := Run("infer.zhex", inferred, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if want := "\n0\n1\n"; out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}

	for _, tc := range []struct{ name, source, code, contains string }{
		{"bare to-text Result", "let b = buffer.new()\nprint(buffer.to-text(b))\n", "print-type", "Result<String, Error>"},
		{"to-text as String", "let b = buffer.new()\nlet s: String = buffer.to-text(b)\n", "unhandled-result", "cannot hold a Result"},
		{"append wrong text", "let b = buffer.new()\nbuffer.append(b, 1)\n", "argument-type", "argument 2 of buffer.append requires type String, found Int"},
		{"append-bytes wrong data", "let b = buffer.new()\nbuffer.append-bytes(b, \"a\")\n", "argument-type", "argument 2 of buffer.append-bytes requires type Bytes, found String"},
		{"append-bytes list rejected", "let b = buffer.new()\nbuffer.append-bytes(b, [1])\n", "argument-type", "Bytes"},
		{"byte-length wrong receiver", "print(buffer.byte-length(\"a\"))\n", "argument-type", "argument 1 of buffer.byte-length requires type Buffer, found String"},
		{"to-bytes wrong receiver", "print(buffer.to-bytes(\"a\"))\n", "argument-type", "argument 1 of buffer.to-bytes requires type Buffer, found String"},
		{"clear arity", "let b = buffer.new()\nbuffer.clear(b, b)\n", "argument-count", "buffer.clear"},
		{"append arity", "let b = buffer.new()\nbuffer.append(b)\n", "argument-count", "buffer.append"},
		{"to-text wrong receiver", "print(buffer.to-text(1) try)\n", "argument-type", "argument 1 of buffer.to-text requires type Buffer, found Int"},
		{"unhandled to-text in let", "let b = buffer.new()\nlet t = buffer.to-text(b)\nprint(1)\n", "unhandled-result", "cannot hold a Result"},
		{"partial hole count", "let b = buffer.new()\nlet p = buffer.append-bytes(b)\n", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := runFile(t, tc.source)
			if err == nil {
				t.Fatal("expected a rejection")
			}
			code, message := codeOf(t, err)
			if tc.code != "" && code != tc.code {
				t.Fatalf("code = %s, want %s (err %v)", code, tc.code, err)
			}
			if !strings.Contains(message, tc.contains) {
				t.Fatalf("message %q missing %q", message, tc.contains)
			}
		})
	}
}

func TestBufferMutatorsReturnTheirBuffer(t *testing.T) {
	source := `let b = buffer.new()
let same = buffer.add-line(b, "one")
buffer.add-line(same, "two")
print(buffer.line-count(b))
let again = buffer.set-line(b, 0, "first") try
buffer.add-line(again, "three")
print(buffer.to-text(b) try)
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\nfirst\ntwo\nthree\n" {
		t.Fatal(out.String())
	}
}

// TestBufferReplSession lists the twelve buffer words and drives them in
// the REPL: appends, snapshots, clear, the Result echo, and persistence.
func TestBufferReplSession(t *testing.T) {
	found := map[string]bool{}
	for _, w := range HostWords() {
		found[w] = true
	}
	for _, w := range []string{"buffer.new", "buffer.add-line", "buffer.line-count", "buffer.line", "buffer.set-line", "buffer.to-text", "buffer.append", "buffer.append-bytes", "buffer.clear", "buffer.byte-length", "buffer.to-bytes", "buffer.to-text-lossy"} {
		if !found[w] {
			t.Errorf("HostWords missing %s", w)
		}
	}
	var out bytes.Buffer
	s := NewSession(strings.NewReader(""), &out, nil, nil)
	enter := func(entry, want string) {
		t.Helper()
		echo, err := s.Enter(entry)
		if err != nil {
			t.Fatalf("%q: %v", entry, err)
		}
		if echo != want {
			t.Fatalf("%q echoed %q, want %q", entry, echo, want)
		}
	}
	enter("let b = buffer.new()", "")
	enter("buffer.append(b, \"hello\")", "buffer(5 bytes)")
	enter("buffer.append-bytes(b, bytes.from-list([32, 255]) try)", "buffer(7 bytes)")
	enter("buffer.byte-length(b)", "7")
	enter("buffer.to-bytes(b)", "bytes(7)")
	enter("buffer.to-text-lossy(b)", "hello \uFFFD")
	if echo, err := s.Enter("buffer.to-text(b) catch \"binary\""); err != nil || echo != "binary" {
		t.Fatalf("strict echo = %q, err = %v (a binary buffer must fail strictly)", echo, err)
	}
	enter("buffer.clear(b)", "buffer(0 bytes)")
	enter("buffer.add-line(b, \"a\")", "buffer(1 bytes)")
	enter("buffer.add-line(b, \"b\")", "buffer(3 bytes)")
	enter("buffer.line-count(b)", "2")
	enter("buffer.line(b, 1) try", "b")
	enter("buffer.set-line(b, 0, \"A\") try", "buffer(3 bytes)")
	enter("buffer.to-text(b) try", "A\nb")
	// the session keeps the buffer across entries
	enter("buffer.append(b, \"!\")", "buffer(4 bytes)")
	enter("buffer.to-text(b) try", "A\nb!")
	if echo, err := s.Enter("b"); err != nil || echo != "buffer(4 bytes)" {
		t.Fatalf("buffer echo = %q, err = %v", echo, err)
	}
	if _, err := s.Enter("buffer.to-text(b)"); err == nil {
		t.Fatal("a naked Result must be handled in the same entry")
	}
}

// TestBufferToTextCallersHandleTheResult guards the #342 caller migration:
// every repository program that calls buffer.to-text handles its Result on
// the same line (postfix try or catch), so no shipped caller regresses to
// the retired plain String form.
func TestBufferToTextCallersHandleTheResult(t *testing.T) {
	for _, root := range []string{"../../examples", "../../aoc", "../../performance", "../wasm/testdata"} {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if entry.Name() == "build" || entry.Name() == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".zhex") {
				return nil
			}
			source, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for n, line := range strings.Split(string(source), "\n") {
				if code, _, _ := strings.Cut(line, "#"); strings.Contains(code, "buffer.to-text(") && !strings.Contains(code, " try") && !strings.Contains(code, " catch") {
					t.Errorf("%s:%d calls buffer.to-text without handling its Result: %s", path, n+1, strings.TrimSpace(line))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// buffer.line and buffer.set-line follow the list convention (#323): the
// plain form gives the value or stops the program, and a direct try or catch
// selects the checked Result.
func TestBufferLineAndSetLinePlainAndChecked(t *testing.T) {
	source, err := os.ReadFile("../wasm/testdata/buffer-plain.zhex")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Run("test.zhex", string(source), strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	want := "one\ntwo\nthree\nTHIRD\nfirst\nput\nmissing\nfirst\nfirst\ndeferred\nput\nTHIRD\ndeferred\n"
	if out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
}

func TestBufferLinePlainFailures(t *testing.T) {
	const head = "let b = buffer.new()\nbuffer.add-line(b, \"one\")\n"
	for _, tc := range []struct{ source, code, message string }{
		{head + "print(buffer.line(b, 5))\n", "buffer-range", "buffer index 5 is outside 0..0"},
		{head + "buffer.set-line(b, -1, \"x\")\n", "buffer-range", "buffer index -1 is outside 0..0"},
		{head + "let view = buffer.line(b, _)\nprint(view(2))\n", "buffer-range", "buffer index 2 is outside 0..0"},
		{"let b = buffer.new()\nbuffer.append-bytes(b, bytes.from-list([255]) try)\nprint(buffer.line(b, 0))\n", "buffer-utf8", "buffer content is not valid UTF-8"},
	} {
		_, err := runFile(t, tc.source)
		if err == nil {
			t.Fatalf("no failure for %q", tc.source)
		}
		if code, message := codeOf(t, err); code != tc.code || message != tc.message {
			t.Errorf("source %q: %s %q, want %s %q", tc.source, code, message, tc.code, tc.message)
		}
	}
}
