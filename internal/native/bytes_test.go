package native

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNativeBytesVocabulary(t *testing.T) {
	t.Parallel()
	diffCase(t, "bytes-vocab", `let e = bytes.empty()
print(e)
print(bytes.length(e))
let b = bytes.from-list([0, 255, 65, 128, 10]) try
print(b)
print(bytes.length(b))
let xs = bytes.to-list(b)
print(list.length(xs))
print(xs[0])
print(xs[1])
print(xs[4])
print(bytes.at(b, 2))
print(bytes.at(b, -1))
print(bytes.at(b, 9) catch 7)
let bad = bytes.at(b, 9) catch p
    print(error.code(p))
    print(error.detail(p, "index"))
    print(error.detail(p, "length"))
    0
print(bad)
print(b[0])
print(b[-1])
print(b[9] catch 8)
let s = bytes.slice(b, 1, 4)
print(s)
print(b[1:4])
print(b[:2])
print(b[2:])
print(b[:])
print(b[-3:-1])
let c = bytes.concat([bytes.from-utf8("ab"), bytes.empty(), bytes.from-utf8("cd")]) try
print(c)
print(bytes.to-utf8(c) try)
print(bytes.to-utf8-lossy(bytes.from-list([255, 254]) try) == "\uFFFD\uFFFD")
print(bytes.to-utf8-lossy(bytes.from-list([226, 130]) try) == "\uFFFD")
print(bytes.to-utf8-lossy(bytes.from-list([192, 175]) try) == "\uFFFD\uFFFD")
print(bytes.to-utf8-lossy(bytes.from-list([237, 160, 128]) try) == "\uFFFD\uFFFD\uFFFD")
print(bytes.from-utf8("café€𝄞") == bytes.from-utf8("café€𝄞"))
print(bytes.from-utf8("a") != bytes.from-utf8("b"))
let u = bytes.to-utf8(bytes.from-list([255]) try) catch p
    print(error.code(p))
    print(error.message(p))
    "bad"
print(u)
`, "")
}

func TestNativeBytesCheckedAndCollections(t *testing.T) {
	t.Parallel()
	diffCase(t, "bytes-collections", `type Blob = record
    data: Bytes
    label: String = "x"
type Body = choice
    Bin(value: Bytes)
    Empty
let blob = Blob(bytes.from-utf8("hi"))
print(blob.data)
print(blob.label)
let body = Body.Bin(bytes.from-utf8("yo"))
match body
    case Body.Bin(value)
        print(value)
    case Body.Empty
        print("empty")
let listBytes: List<Bytes> = [bytes.from-utf8("a"), bytes.empty()]
print(list.length(listBytes))
print(listBytes[0])
let m: Map<String, Bytes> = {"k": bytes.from-utf8("v")}
let mv = m["k"]
match mv
    case Option.Some(v)
        print(v)
    case Option.None
        print("none")
let o: Option<Bytes> = Option.Some(bytes.from-utf8("opt"))
match o
    case Option.Some(v)
        print(bytes.length(v))
    case Option.None
        print(0)
let len = bytes.length _
print(len(bytes.from-utf8("abc")))
let second = bytes.at _, 1
print(second(bytes.from-list([5, 6]) try))
let parse = bytes.from-list _
print(parse([65]) try)
let join = bytes.concat _
print(join([bytes.empty()]))
let checked = bytes.at(bytes.from-utf8("z"), 0) try
print(checked)
let joined = bytes.concat([bytes.from-utf8("x")]) try
print(joined)
flow bytes.from-utf8("ab")
    bytes.length
    print
`, "")
	diffCase(t, "bytes-flow-infer", `word decode(raw: Bytes) -> String
    bytes.to-utf8(raw) try
print(decode(bytes.from-utf8("ok")) try)
`, "")
}

func TestNativeBytesConsts(t *testing.T) {
	t.Parallel()
	diffCase(t, "bytes-consts", `const E: Bytes = bytes.empty()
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
`, "")
}

func TestNativeBytesRuntimeDiagnostics(t *testing.T) {
	t.Parallel()
	diffCase(t, "bytes-at-oob", "let b = bytes.from-list([1, 2]) try\nprint(bytes.at(b, 5))\n", "")
	diffCase(t, "bytes-to-list-limit", "var big = \"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\"\nfor i in range(1, 16)\n    big = big + big\nlet b = bytes.from-utf8(big)\nprint(list.length(bytes.to-list(b)))\n", "")
	diffCase(t, "bytes-from-utf8-cap", "let b = bytes.from-utf8(text.repeat(\"a\", 67108865))\nprint(b)\n", "")
	diffCase(t, "bytes-concat-cap", "let huge = bytes.from-utf8(text.repeat(\"a\", 34603008))\nlet c = bytes.concat([huge, huge])\nprint(c)\n", "")
	path := filepath.Join(t.TempDir(), "b.bin")
	diffCase(t, "bytes-write",
		"let b = bytes.from-list([0, 255, 65, 128]) try\n"+
			"file.write-bytes(b, \""+path+"\") try\n"+
			"print(\"size: \" + file.size(\""+path+"\") try)\n", "")
}

// TestNativeBytesFileAppend runs the wasm differential's append fixture
// natively. diffCase runs both builds in one folder, so the program removes
// what it appends to.
func TestNativeBytesFileAppend(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "wasm", "testdata", "write-bytes-append.zhex"))
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	cleanup := ""
	for _, name := range []string{"log.bin", "empty.bin", "partial.bin", "deferred.bin", "replaced.bin", "raw.bin"} {
		cleanup += "file.delete(\"" + name + "\") try\n"
	}
	diffCase(t, "bytes-append", string(source)+cleanup, "")
}

func TestNativeBytesInlineRecords(t *testing.T) {
	t.Parallel()
	diffCase(t, "bytes-inline-records", `const PAIR = (data: bytes.from-utf8("ab"), n: 1)
let b = bytes.from-utf8("abc")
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
print(PAIR)
print(PAIR == (data: bytes.from-utf8("ab"), n: 1))
`, "")
}

func TestNativeDeferBytesPlainFailure(t *testing.T) {
	t.Parallel()
	diffCase(t, "defer-bytes-at-oob", `word bad() -> Int
    let b = bytes.from-utf8("hi")
    defer bytes.at(b, 9)
    1

print(bad())
`, "")
}
