package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestBytesVocabulary(t *testing.T) {
	cases := []struct{ name, source, want string }{
		{"empty", "let b = bytes.empty()\nprint(b)\nprint(bytes.length(b))\nprint(b == bytes.empty())\n", "bytes(0)\n0\ntrue\n"},
		{"from-list valid", "let b = bytes.from-list([0, 255, 65]) try\nprint(b)\nprint(bytes.length(b))\nprint(bytes.to-list(b)[0])\nprint(bytes.to-list(b)[1])\nprint(bytes.to-list(b)[2])\n", "bytes(3)\n3\n0\n255\n65\n"},
		{"from-list empty literal", "let b = bytes.from-list([]) try\nprint(b)\nprint(list.length(bytes.to-list(b)))\n", "bytes(0)\n0\n"},
		{"from-list range caught", "let b = bytes.from-list([1, 256]) catch problem\n    print(error.code(problem))\n    print(error.message(problem))\n    bytes.empty()\nprint(b)\n", "bytes-range\nbytes.from-list byte 256 is outside 0..255\nbytes(0)\n"},
		{"from-list negative and wide caught", "let a = bytes.from-list([-1]) catch p\n    print(error.message(p))\n    bytes.empty()\nlet b = bytes.from-list([170141183460469231731687303715884105727]) catch p\n    print(error.message(p))\n    bytes.empty()\n", "bytes.from-list byte -1 is outside 0..255\nbytes.from-list byte 170141183460469231731687303715884105727 is outside 0..255\n"},
		{"to-list round trip", "let b = bytes.from-utf8(\"Hi\")\nlet xs = bytes.to-list(b)\nprint(list.length(xs))\nprint(xs[0])\nprint(xs[1])\n", "2\n72\n105\n"},
		{"length utf8 bytes", "print(bytes.length(bytes.from-utf8(\"café\")))\nprint(bytes.length(bytes.from-utf8(\"€\")))\nprint(bytes.length(bytes.from-utf8(\"𝄞\")))\n", "5\n3\n4\n"},
		{"at positive and negative", "let b = bytes.from-list([10, 20, 30]) try\nprint(bytes.at(b, 0))\nprint(bytes.at(b, 2))\nprint(bytes.at(b, -1))\nprint(bytes.at(b, -3))\n", "10\n30\n30\n10\n"},
		{"at bracket plain and checked", "let b = bytes.from-list([10, 20, 30]) try\nprint(b[1])\nprint(b[-1])\nprint(b[9] catch 7)\nlet bad = b[9] catch p\n    print(error.code(p))\n    0\nprint(bad)\n", "20\n30\n7\nbytes-range\n0\n"},
		{"at out of range plain", "let b = bytes.from-list([1]) try\nprint(bytes.at(b, 2))\n", ""},
		{"at try propagates", "let b = bytes.from-list([1]) try\nprint(bytes.at(b, 2) try)\n", ""},
		{"slice word and bracket", "let b = bytes.from-list([1, 2, 3, 4]) try\nprint(bytes.slice(b, 1, 3))\nprint(bytes.slice(b, -2, 99))\nprint(bytes.slice(b, 3, 1))\nprint(b[1:3])\nprint(b[:2])\nprint(b[2:])\nprint(b[:])\nprint(b[-3:-1])\nprint(bytes.length(b))\n", "bytes(2)\nbytes(2)\nbytes(0)\nbytes(2)\nbytes(2)\nbytes(2)\nbytes(4)\nbytes(2)\n4\n"},
		{"slice content unchanged", "let b = bytes.from-utf8(\"abcdef\")\nlet c = b[1:4]\nprint(bytes.to-utf8(c) try)\nprint(bytes.to-utf8(b) try)\nlet joined = bytes.concat([b[0:1], b[1:2]]) try\nprint(bytes.to-utf8(joined) try)\n", "bcd\nabcdef\nab\n"},
		{"concat order and empty", "let a = bytes.from-list([1, 2]) try\nlet b = bytes.from-list([3]) try\nlet c = bytes.concat([a, bytes.empty(), b]) try\nprint(bytes.to-list(c)[0])\nprint(bytes.to-list(c)[2])\nprint(c)\nprint(bytes.concat([]) try)\n", "1\n3\nbytes(3)\nbytes(0)\n"},
		{"concat large over million", "let chunk = bytes.from-utf8(text.repeat(\"a\", 600000))\nlet joined = bytes.concat([chunk, chunk]) try\nprint(bytes.length(joined))\nprint(joined[0])\nprint(joined[1199999])\n", "1200000\n97\n97\n"},
		{"concat checked range error", "let huge = bytes.from-utf8(text.repeat(\"a\", 34603008))\nlet joined = bytes.concat([huge, huge]) catch p\n    print(error.code(p))\n    print(error.message(p))\n    bytes.empty()\nprint(joined)\n", "bytes-limit\nbytes exceeds 64 MiB limit\nbytes(0)\n"},
		{"from-utf8 encodings", "let b = bytes.from-utf8(\"café€𝄞\")\nprint(bytes.length(b))\nprint(bytes.to-utf8(b) try)\nprint(bytes.to-utf8-lossy(b))\n", "12\ncafé€𝄞\ncafé€𝄞\n"},
		{"to-utf8 invalid caught", "let b = bytes.from-list([255, 254]) try\nlet s = bytes.to-utf8(b) catch p\n    print(error.code(p))\n    print(error.message(p))\n    \"bad\"\nprint(s)\n", "bytes-utf8\nbytes.to-utf8 input is not valid UTF-8\nbad\n"},
		{"to-utf8-lossy pinned vectors", "word lossy(xs: List<Int>) -> String\n    let b = bytes.from-list(xs) catch problem\n        bytes.empty()\n    bytes.to-utf8-lossy(b)\nprint(lossy([255, 254]) == \"\\uFFFD\\uFFFD\")\nprint(lossy([97, 195]) == \"a\\uFFFD\")\nprint(lossy([226, 130]) == \"\\uFFFD\")\nprint(lossy([192, 175]) == \"\\uFFFD\\uFFFD\")\nprint(lossy([224, 128, 175]) == \"\\uFFFD\\uFFFD\\uFFFD\")\nprint(lossy([240, 128, 128, 128]) == \"\\uFFFD\\uFFFD\\uFFFD\\uFFFD\")\nprint(lossy([237, 160, 128]) == \"\\uFFFD\\uFFFD\\uFFFD\")\nprint(lossy([244, 144, 128, 128]) == \"\\uFFFD\\uFFFD\\uFFFD\\uFFFD\")\nprint(lossy([128]) == \"\\uFFFD\")\nprint(lossy([191]) == \"\\uFFFD\")\nprint(lossy([240, 159, 146]) == \"\\uFFFD\")\n", "true\ntrue\ntrue\ntrue\ntrue\ntrue\ntrue\ntrue\ntrue\ntrue\ntrue\n"},
		{"equality and inequality", "let a = bytes.from-utf8(\"ab\")\nlet b = bytes.from-utf8(\"ab\")\nlet c = bytes.from-utf8(\"ac\")\nprint(a == b)\nprint(a != b)\nprint(a == c)\nprint(a != c)\n", "true\nfalse\nfalse\ntrue\n"},
		{"print summary", "print(bytes.from-utf8(\"hello\"))\nprint(bytes.empty())\nprint(bytes.from-utf8(\"𝄞\"))\n", "bytes(5)\nbytes(0)\nbytes(4)\n"},
		{"records choices collections options", "type Blob = record\n    data: Bytes\n    label: String = \"x\"\ntype Body = choice\n    Bin(value: Bytes)\n    Empty\nlet blob = Blob(bytes.from-utf8(\"hi\"))\nprint(blob.data)\nprint(blob.label)\nlet body = Body.Bin(bytes.from-utf8(\"yo\"))\nmatch body\n    case Body.Bin(value)\n        print(value)\n    case Body.Empty\n        print(\"empty\")\nlet xs: List<Bytes> = [bytes.from-utf8(\"a\"), bytes.empty()]\nprint(list.length(xs))\nprint(xs[0])\nlet m: Map<String, Bytes> = {\"k\": bytes.from-utf8(\"v\")}\nlet o: Option<Bytes> = Option.Some(bytes.from-utf8(\"opt\"))\nlet mv = m[\"k\"]\nlet mlen = match mv\n    case Option.Some(v)\n        bytes.length(v)\n    case Option.None\n        0\nprint(mlen)\nmatch o\n    case Option.Some(v)\n        print(bytes.length(v))\n    case Option.None\n        print(0)\n", "bytes(2)\nx\nbytes(2)\n2\nbytes(1)\n1\n3\n"},
		{"map key lookup value", "let m: Map<String, Bytes> = {\"a\": bytes.from-utf8(\"xy\")}\nlet found = m[\"a\"]\nmatch found\n    case Option.Some(v)\n        print(v)\n    case Option.None\n        print(\"none\")\n", "bytes(2)\n"},
		{"partials", "let len = bytes.length _\nprint(len(bytes.from-utf8(\"abc\")))\nlet second = bytes.at _, 1\nprint(second(bytes.from-list([5, 6]) try))\nlet parse = bytes.from-list _\nprint(parse([65]) try)\nlet join = bytes.concat _\nprint(join([bytes.empty()]))\n", "3\n6\nbytes(1)\nbytes(0)\n"},
		{"flow and inference", "word decode(raw: Bytes) -> String\n    bytes.to-utf8(raw) try\nprint(decode(bytes.from-utf8(\"ok\")) try)\nflow bytes.from-utf8(\"ab\")\n    bytes.length\n    print\n", "ok\n2\n"},
		{"index write in catch-free code rejected separately", "let b = bytes.from-utf8(\"abc\")\nprint(b[0])\n", "97\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := runFile(t, tc.source)
			if tc.want == "" && tc.name == "at out of range plain" {
				code, message := codeOf(t, err)
				if code != "bytes-range" || message != "byte index is out of range" {
					t.Fatalf("got code %s message %q", code, message)
				}
				return
			}
			if tc.want == "" && tc.name == "at try propagates" {
				code, message := codeOf(t, err)
				if code != "bytes-range" || message != "byte index is out of range" {
					t.Fatalf("got code %s message %q", code, message)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if out != tc.want {
				t.Fatalf("got %q, want %q", out, tc.want)
			}
		})
	}
}

func TestBytesAtDetails(t *testing.T) {
	out, err := runFile(t, "let b = bytes.from-list([1, 2]) try\nlet x = bytes.at(b, 5) catch p\n    print(error.code(p))\n    print(error.detail(p, \"index\"))\n    print(error.detail(p, \"length\"))\n    0\nprint(x)\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "bytes-range\n5\n2\n0\n" {
		t.Fatalf("got %q", out)
	}
	_, err = runFile(t, "let b = bytes.from-list([1, 2]) try\nprint(bytes.at(b, 5))\n")
	code, message := codeOf(t, err)
	if code != "bytes-range" || message != "byte index is out of range" {
		t.Fatalf("got %s %q", code, message)
	}
}

func TestBytesToListLimit(t *testing.T) {
	source := "var big = \"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\"\nfor i in range(1, 16)\n    big = big + big\nlet b = bytes.from-utf8(big)\nprint(bytes.length(b))\nprint(list.length(bytes.to-list(b)))\n"
	out, err := runFile(t, source)
	if err == nil || !strings.Contains(err.Error(), "bytes.to-list exceeds element limit") {
		t.Fatalf("wanted collection-limit, got out=%q err=%v", out, err)
	}
	code, _ := codeOf(t, err)
	if code != "collection-limit" {
		t.Fatalf("code = %s", code)
	}
}

func TestBytesDiagnostics(t *testing.T) {
	cases := []struct{ name, source, code, contains string }{
		{"ordering-type", "print(bytes.empty() < bytes.empty())\n", "ordering-type", "ordering requires type Int"},
		{"map key", "word f(x: Map<Bytes, Int>) -> Int\n    1\nprint(1)\n", "unknown-type", "unknown type"},
		{"set element", "word f(x: Set<Bytes>) -> Int\n    1\nprint(1)\n", "unknown-type", "Set elements must be Int, String, or Bool"},
		{"reserved type name", "type Bytes = record\n    x: Int\nprint(1)\n", "duplicate-name", "Bytes"},
		{"reserved const name", "const Bytes = 1\nprint(1)\n", "duplicate-name", "Bytes"},
		{"alias works", "type Raw = Bytes\nlet b: Raw = bytes.empty()\nprint(b)\n", "", ""},
		{"use bytes reserved", "use bytes\n", "use-reserved", "bytes"},
		{"indexed write", "let b = bytes.from-utf8(\"abc\")\nb[0] = 65\n", "argument-type", "Bytes is immutable and cannot be assigned by index"},
		{"json encode rejects", "print(json.encode(bytes.empty()) try)\n", "argument-type", "json.encode does not support type Bytes"},
		{"json decode rejects", "let b = json.decode(\"{}\", bytes.empty()) try\nprint(b)\n", "argument-type", "json.decode does not support type Bytes"},
		{"xml decode rejects", "let b = xml.decode(\"<a/>\", bytes.empty()) try\nprint(b)\n", "argument-type", "xml.decode does not support type Bytes"},
		{"try on to-list rejected", "let b = bytes.to-list(bytes.empty()) try\nprint(b)\n", "try-input", "try requires a Result"},
		{"try on slice rejected", "let b = bytes.slice(bytes.empty(), 0, 0) try\nprint(b)\n", "try-input", "try requires a Result"},
		{"wrong arg type", "print(bytes.length(\"x\"))\n", "argument-type", "argument 1 of bytes.length requires type Bytes, found String"},
		{"wrong slice bounds", "print(bytes.slice(bytes.empty(), \"a\", 0))\n", "argument-type", "argument 2 of bytes.slice requires type Int, found String"},
		{"concat element type", "print(bytes.concat([\"a\"]))\n", "argument-type", "list element has type String; expected Bytes"},
		{"for loop rejected", "let b = bytes.empty()\nfor x in b\n    print(x)\n", "range-type", "collection loop requires a List, Array, or Map"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := runFile(t, tc.source)
			if tc.code == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if tc.name == "alias works" && out != "bytes(0)\n" {
					t.Fatalf("got %q", out)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected %s, got output %q", tc.code, out)
			}
			code, message := codeOf(t, err)
			if code != tc.code {
				t.Fatalf("code = %s, want %s (err %v)", code, tc.code, err)
			}
			if !strings.Contains(message, tc.contains) {
				t.Fatalf("message %q missing %q", message, tc.contains)
			}
			if tc.name == "indexed write" && !strings.Contains(err.Error(), "build a new Bytes with bytes.concat or bytes.slice") {
				t.Fatalf("missing hint: %v", err)
			}
		})
	}
}

func TestBytesCheckEqual(t *testing.T) {
	out, err := runFile(t, "let a = bytes.from-utf8(\"ab\")\nlet b = bytes.from-utf8(\"ab\")\ncheck.equal(a, b)\ncheck.not-equal(a, bytes.from-utf8(\"ac\"))\nprint(\"ok\")\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "ok\n" {
		t.Fatalf("got %q", out)
	}
	_, err = runFile(t, "let a = bytes.from-utf8(\"ab\")\nlet b = bytes.from-utf8(\"ac\")\ncheck.equal(a, b)\n")
	if err == nil || !strings.Contains(err.Error(), "first difference at byte 1: got 98, expected 99") || !strings.Contains(err.Error(), "bytes(2)") {
		t.Fatalf("diff error = %v", err)
	}
	_, err = runFile(t, "let a = bytes.from-utf8(\"a\")\nlet b = bytes.from-utf8(\"ab\")\ncheck.equal(a, b)\n")
	if err == nil || !strings.Contains(err.Error(), "length mismatch: got 1 bytes, expected 2 bytes") {
		t.Fatalf("length mismatch = %v", err)
	}
	_, err = runFile(t, "type Payload = record\n    payload: Bytes\nlet a = Payload(bytes.from-utf8(\"ab\"))\nlet b = Payload(bytes.from-utf8(\"ac\"))\ncheck.equal(a, b)\n")
	if err == nil || !strings.Contains(err.Error(), "payload[1]: got 98, expected 99") {
		t.Fatalf("nested diff = %v", err)
	}
	_, err = runFile(t, "let a = [bytes.from-utf8(\"a\")]\nlet b = [bytes.from-utf8(\"ab\")]\ncheck.equal(a, b)\n")
	if err == nil || !strings.Contains(err.Error(), "at index 0: length mismatch: got 1 bytes, expected 2 bytes") {
		t.Fatalf("list length mismatch = %v", err)
	}
	_, err = runFile(t, "let a = bytes.from-utf8(\"ab\")\nlet b = bytes.from-utf8(\"ab\")\ncheck.not-equal(a, b)\n")
	if err == nil || !strings.Contains(err.Error(), "check.not-equal failed") || !strings.Contains(err.Error(), "bytes(2)") {
		t.Fatalf("not-equal = %v", err)
	}
}

func TestBytesConst(t *testing.T) {
	source := `const E: Bytes = bytes.empty()
const B = bytes.from-utf8("café")
type Blob = record
    data: Bytes
    tag: Int = 1
type Box = choice
    Empty
    Bin(data: Bytes)
const blob = Blob(B)
const bin = Box.Bin(B)
const same = B == bytes.from-utf8("café")
print(E)
print(B)
print(bytes.length(B))
print(blob.data)
print(blob.tag)
print(same)
match bin
    case Box.Bin(d)
        print(d)
    case Box.Empty
        print("empty")
`
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	want := "bytes(0)\nbytes(5)\n5\nbytes(5)\n1\ntrue\nbytes(5)\n"
	if out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
	// const-type still rejects mutable collections, accepts Bytes.
	if _, err := runFile(t, "const xs: List<Int> = [1]\n"); err == nil {
		t.Fatal("List const must be rejected")
	} else if code, _ := codeOf(t, err); code != "const-type" {
		t.Fatalf("code = %s", code)
	}
	// bytes.from-list returns a Result and is not a const expression.
	if _, err := runFile(t, "const B = bytes.from-list([1]) try\n"); err == nil {
		t.Fatal("bytes.from-list must not fold as const")
	} else if code, _ := codeOf(t, err); code != "const-expr" {
		t.Fatalf("code = %s", code)
	}
	// const bytes constructor cap at check time.
	var b strings.Builder
	b.WriteString("const a0 = \"" + strings.Repeat("a", 1024) + "\"\n")
	for i := 1; i <= 16; i++ {
		b.WriteString("const a")
		b.WriteString(bytesTestItoa(i))
		b.WriteString(" = a")
		b.WriteString(bytesTestItoa(i - 1))
		b.WriteString(" + a")
		b.WriteString(bytesTestItoa(i - 1))
		b.WriteString("\n")
	}
	b.WriteString("const big = a16 + \"a\"\nconst B = bytes.from-utf8(big)\nprint(B)\n")
	if _, err := runFile(t, b.String()); err == nil {
		t.Fatal("oversize const must fail at check time")
	} else if code, _ := codeOf(t, err); code != "bytes-limit" {
		t.Fatalf("code = %s", code)
	}
}

func bytesTestItoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func TestLawsRejectsBytes(t *testing.T) {
	for _, tc := range []struct{ name, source, want string }{
		{"parameter", `word requires(b: Bytes) -> Bool
    true

word expects(b: Bytes, result: Int) -> Bool
    true

word target(b: Bytes) -> Int
    1
`, "law.zhex:7:13: laws: parameter type Bytes in target"},
		{"result", `word requires() -> Bool
    true

word expects(result: Bytes) -> Bool
    true

word target() -> Bytes
    bytes.empty()
`, "law.zhex:7:6: laws: return type Bytes in target"},
		{"expression", `word requires() -> Bool
    true

word expects(result: Int) -> Bool
    true

word target() -> Int
    let b = bytes.empty()
    1
`, "law.zhex:8:13: laws: expression type Bytes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Compile("law.zhex", tc.source)
			if err != nil {
				t.Fatal(err)
			}
			out, err := p.ExportLeanLaw(Law{Word: "target", Requires: "requires", Expects: "expects"})
			if out != "" || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("export = %q, error = %v, want %q", out, err, tc.want)
			}
			if info, ok := UnwrapDiagnostic(err); !ok || info.Code != string(CodeUnsupportedCode) {
				t.Fatalf("fence = %v (info %+v)", err, info)
			}
		})
	}
}

func TestReplBytesSession(t *testing.T) {
	found := map[string]bool{}
	for _, w := range HostWords() {
		found[w] = true
	}
	for _, w := range []string{"bytes.empty", "bytes.from-list", "bytes.to-list", "bytes.length", "bytes.at", "bytes.slice", "bytes.concat", "bytes.from-utf8", "bytes.to-utf8", "bytes.to-utf8-lossy"} {
		if !found[w] {
			t.Errorf("HostWords missing %s", w)
		}
	}
	var out bytes.Buffer
	s := NewSession(strings.NewReader(""), &out, nil, nil)
	if _, err := s.Enter("const B = bytes.from-utf8(\"hi\")\n"); err != nil {
		t.Fatal(err)
	}
	echo, err := s.Enter("bytes.concat([B, bytes.empty()]) try\n")
	if err != nil {
		t.Fatal(err)
	}
	if echo != "bytes(2)" {
		t.Fatalf("echo = %q", echo)
	}
	echo, err = s.Enter("B\n")
	if err != nil || echo != "bytes(2)" {
		t.Fatalf("const echo = %q, err = %v", echo, err)
	}
}

func TestBytesInlineRecords(t *testing.T) {
	out, err := runFile(t, `let b = bytes.from-utf8("abc")
print((data: b, n: 1))
print((inner: (data: bytes.empty(), flag: true), n: 2))
let a = (data: bytes.from-utf8("ab"), n: 1)
let b2 = (data: bytes.from-utf8("ab"), n: 1)
let c = (data: bytes.from-utf8("ac"), n: 1)
print(a == b2)
print(a != b2)
print(a == c)
print(a != c)
print((inner: (data: bytes.from-utf8("ab"), flag: true), n: 2) == (inner: (data: bytes.from-utf8("ab"), flag: true), n: 2))
print((inner: (data: bytes.from-utf8("ab"), flag: true), n: 2) != (inner: (data: bytes.from-utf8("ac"), flag: true), n: 2))
const PAIR = (data: bytes.from-utf8("ab"), n: 1)
const SAME = PAIR == (data: bytes.from-utf8("ab"), n: 1)
print(PAIR)
print(SAME)
`)
	if err != nil {
		t.Fatal(err)
	}
	want := "(data: bytes(3), n: 1)\n(inner: (data: bytes(0), flag: true), n: 2)\ntrue\nfalse\nfalse\ntrue\ntrue\ntrue\n(data: bytes(2), n: 1)\ntrue\n"
	if out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
	// check.equal diffs inline-record Bytes fields with .field[byte] paths.
	out, err = runFile(t, `let a = (data: bytes.from-utf8("ab"), n: 1)
let b = (data: bytes.from-utf8("ab"), n: 1)
check.equal(a, b)
print("ok")
`)
	if err != nil || out != "ok\n" {
		t.Fatalf("check.equal pass: out=%q err=%v", out, err)
	}
	_, err = runFile(t, `let a = (data: bytes.from-utf8("ab"), n: 1)
let b = (data: bytes.from-utf8("ac"), n: 1)
check.equal(a, b)
`)
	if err == nil || !strings.Contains(err.Error(), "first difference at .data[1]: got 98, expected 99") || !strings.Contains(err.Error(), "(data: bytes(2), n: 1)") {
		t.Fatalf("check.equal diff = %v", err)
	}
}

func TestBytesReverseSliceInferenceAndHints(t *testing.T) {
	// Return annotation determines parameter type through slice even when uncalled.
	for _, src := range []string{
		"word tail-bytes(b) -> Bytes\n    b[1:]\n",
		"word tail-ints(xs) -> List<Int>\n    xs[1:]\n",
	} {
		if _, err := Compile("t.zhex", src); err != nil {
			t.Fatalf("compile %q failed: %v", src, err)
		}
	}
	out, err := runFile(t, `word tail-bytes(b) -> Bytes
    b[1:]

word tail-ints(xs) -> List<Int>
    xs[1:]

print(bytes.to-utf8-lossy(tail-bytes(bytes.from-utf8("abcd"))))
print(tail-ints([10, 20, 30])[0])
`)
	if err != nil || out != "bcd\n20\n" {
		t.Fatalf("out=%q err=%v, want bcd\\n20\\n", out, err)
	}
	_, err = Compile("t.zhex", "let x = bytes.length(bytes.empty)\n")
	if err == nil || !strings.Contains(err.Error(), "call bytes.empty()") {
		t.Fatalf("bytes.empty hint = %v, want call bytes.empty()", err)
	}
	_, err = Compile("t.zhex", "let x = 1[0:1]\n")
	if err == nil || !strings.Contains(err.Error(), "slicing requires a List or Bytes") {
		t.Fatalf("slice diagnostic = %v, want slicing requires a List or Bytes", err)
	}
}
