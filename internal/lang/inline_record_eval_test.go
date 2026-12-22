package lang

import (
	"bytes"
	"strings"
	"testing"
)

func runOut(t *testing.T, source string) string {
	t.Helper()
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestInlineRecordConstructionEvaluatesFieldsInSourceOrder(t *testing.T) {
	src := `word mark(n: Int) -> Int
    print(n)
    n
let p = (rows: mark(2), cols: mark(1))
print(p.cols)
print(p.rows)
`
	if got, want := runOut(t, src), "2\n1\n1\n2\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestInlineRecordFieldReadsAndNestedChains(t *testing.T) {
	src := `let xs: List<(x: Int, y: (z: Int, s: String))> = [(x: 1, y: (z: 2, s: "a"))]
print(xs[0].y.z)
print(xs[0].y.s)
let p = (xs: [1, 2], n: 3)
print(p.xs[1])
type Box = record
    inner: (a: Int, b: Int)
let b = Box(inner: (a: 4, b: 5))
print(b.inner.a + b.inner.b)
`
	if got, want := runOut(t, src), "2\na\n2\n9\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestInlineRecordDestructuringEvaluatesOnceAndBindsImmutable(t *testing.T) {
	src := `word mark(n: Int) -> (a: Int, b: Int)
    print(n)
    (a: n, b: n + 1)
let (b: y, a: x) = mark(5)
print(x + y)
`
	if got, want := runOut(t, src), "5\n11\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	code, _ := compileErr(t, "let (a, b) = (a: 1, b: 2)\na = 3\nprint(1)\n")
	if code != "immutable-name" {
		t.Fatalf("reassignment code = %q", code)
	}
}

func TestInlineRecordEqualityAndNotEqualRecursive(t *testing.T) {
	src := `let a = (x: 1, y: (z: true, s: "q"))
let b = (y: (s: "q", z: true), x: 1)
let c = (x: 1, y: (z: false, s: "q"))
print(a == b)
print(a != b)
print(a == c)
print(a != c)
`
	if got, want := runOut(t, src), "true\nfalse\nfalse\ntrue\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestInlineRecordPrintFormatQuotesStringsAndNests(t *testing.T) {
	src := `let s = (rows: 24, cols: 80)
print(s)
let n = (inner: (s: "q", n: 1), b: true, a: "x")
print(n)
let base: Set<Int> = set.new()
let withset = (a: set.add(base, 1), b: "ok")
print(withset)
`
	want := "(cols: 80, rows: 24)\n(a: \"x\", b: true, inner: (n: 1, s: \"q\"))\n(a: {1}, b: \"ok\")\n"
	if got := runOut(t, src); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestInlineRecordCheckEqualDeepComparisonAndDiffPath(t *testing.T) {
	src := `let a = (cols: 80, rows: 24)
let b = (rows: 24, cols: 80)
check.equal(a, b)
check.not-equal(a, (cols: 81, rows: 24))
let xs = [(cols: 1, rows: 2), (cols: 3, rows: 4)]
check.equal(xs, [(cols: 1, rows: 2), (cols: 3, rows: 4)])
let m = {"k": (cols: 1, rows: 2)}
check.equal(m, {"k": (cols: 1, rows: 2)})
let o = Option.Some((cols: 1, rows: 2))
check.equal(o, Option.Some((cols: 1, rows: 2)))
type Pair = record
    size: (cols: Int, rows: Int)
check.equal(Pair(size: (cols: 1, rows: 2)), Pair(size: (cols: 1, rows: 2)))
type Shape = choice
    Rect(size: (w: Int, h: Int))
check.equal(Shape.Rect((w: 1, h: 2)), Shape.Rect((w: 1, h: 2)))
check.equal((a: [], b: 1), (a: [1], b: 1))
`
	if _, err := Compile("test.zhex", src); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := Run("test.zhex", "let a = (cols: 80, rows: 24)\nlet b = (cols: 81, rows: 24)\ncheck.equal(a, b)\n", strings.NewReader(""), &out)
	if err == nil {
		t.Fatal("expected check.equal failure")
	}
	if !strings.Contains(err.Error(), "first difference at .cols: got 80, expected 81") {
		t.Fatalf("diff = %v", err)
	}
	if !strings.Contains(err.Error(), "(cols: 80, rows: 24)") || !strings.Contains(err.Error(), "(cols: 81, rows: 24)") {
		t.Fatalf("rendering = %v", err)
	}
}

func TestInlineRecordContainersAndMutationSharing(t *testing.T) {
	src := `let xs = [1]
let r = (xs: xs, n: 2)
list.append(xs, 2)
print(list.length(r.xs))
let m = {"a": 1}
let rec = (m: m, n: 2)
map.put(m, "b", 2)
print(map.length(rec.m))
word size() -> Result<(cols: Int, rows: Int), Error>
    ok((cols: 80, rows: 24))
let v = size() try
print(v.cols + v.rows)
let opt = Option.Some((a: 1, b: 2))
match opt
    case Option.Some(inner)
        print(inner.a + inner.b)
    case Option.None
        print(0)
`
	if got, want := runOut(t, src), "2\n2\n104\n3\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestInlineRecordTraceRendersReadableValues(t *testing.T) {
	src := "let s = (cols: 80, rows: 24)\nprint(s.cols)\n"
	var out, trace bytes.Buffer
	if err := RunWithTrace("test.zhex", src, strings.NewReader(""), &out, &trace); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(trace.String(), `(cols: 80, rows: 24)`) {
		t.Fatalf("trace = %s", trace.String())
	}
}

func TestInlineRecordConstRuntimePrintAndFieldReads(t *testing.T) {
	src := `const size: (cols: Int, rows: Int) = (rows: 24, cols: 80)
const area: Int = size.cols * size.rows
print(size)
print(area)
print(size.cols)
`
	want := "(cols: 80, rows: 24)\n1920\n80\n"
	if got := runOut(t, src); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}
