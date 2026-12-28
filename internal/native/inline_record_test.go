package native

import "testing"

func TestNativeInlineRecordConstructionFieldsAndDestructuring(t *testing.T) {
	t.Parallel()
	diffCase(t, "inline-record-basic", `let p = (rows: 24, cols: 80)
print(p)
print(p.cols)
let (cols: w, rows: h) = p
print(w + h)
let (cols, rows) = (cols: 3, rows: 4)
print(cols * rows)
word size() -> (cols: Int, rows: Int)
    (cols: 7, rows: 9)
let s = size()
let (rows: y, cols: x) = s
print(x - y)
`, "")
}

func TestNativeInlineRecordNestedContainersAndEquality(t *testing.T) {
	t.Parallel()
	diffCase(t, "inline-record-nested", `let a = (x: 1, y: (z: true, s: "q"))
let b = (y: (s: "q", z: true), x: 1)
print(a == b)
print(a != b)
print(a)
let xs = [(cols: 1, rows: 2), (cols: 3, rows: 4)]
for p in xs
    print(p.cols + p.rows)
let m = {"k": (a: 1, b: 2)}
match m["k"]
    case Option.Some(v)
        print(v.a)
    case Option.None
        print(0)
let opt = Option.Some((a: 5, b: 6))
match opt
    case Option.Some(inner)
        print(inner.a + inner.b)
    case Option.None
        print(0)
type Pair = record
    size: (cols: Int, rows: Int)
let pair = Pair(size: (cols: 10, rows: 20))
print(pair.size.cols + pair.size.rows)
`, "")
}

func TestNativeInlineRecordPrintConstAndModules(t *testing.T) {
	t.Parallel()
	diffCase(t, "inline-record-const", `const size: (cols: Int, rows: Int) = (rows: 24, cols: 80)
const area: Int = size.cols * size.rows
print(size)
print(area)
print(size.cols)
let n = (inner: (s: "q", n: 1), b: true, a: "x")
print(n)
`, "")
}

func TestNativeInlineRecordInferenceAcrossWordsAndPartials(t *testing.T) {
	t.Parallel()
	diffCase(t, "inline-record-infer", `word divmod(a, b)
    (quotient: a / b, remainder: a % b)
word area(s)
    s.cols * s.rows
let d = divmod(7, 2)
print(d.quotient + d.remainder)
let f: ((cols: Int, rows: Int)) -> Int = area(_)
print(f((cols: 8, rows: 9)))
let items: List<(x: Int, y: Int)> = [(x: 1, y: 2), (x: 3, y: 4)]
word twice(s: (x: Int, y: Int)) -> (x: Int, y: Int)
    (x: s.x + s.x, y: s.y)
let out = list.map(items, twice(_))
for item in out
    print(item.x)
`, "")
}

func TestNativeInlineRecordConstBackend(t *testing.T) {
	t.Parallel()
	diffCase(t, "inline-record-const-128", `const big: (a: Int, b: Int) = (b: 170141183460469231731687303715884105727, a: -170141183460469231731687303715884105727)
print(big)
print(big.a)
`, "")
}

func TestNativeInlineRecordEvaluatesFieldsInSourceOrder(t *testing.T) {
	t.Parallel()
	diffCase(t, "inline-record-order", `word mark(n: Int) -> Int
    print(n)
    n
let x = (b: mark(2), a: mark(1))
print(x.a)
let nested = (outer: (b: mark(4), a: mark(3)), z: mark(5))
print(nested.outer.a + nested.z)
`, "")
}

func TestNativeInlineRecordPrintPartial(t *testing.T) {
	t.Parallel()
	diffCase(t, "inline-record-print-partial", `let x = (cols: 1, rows: 2)
let show = print _
show(x)
let show-nested = print _
show-nested((inner: (b: 4, a: 3), z: 5))
`, "")
}

func TestNativeInlineRecordReviewRegressions(t *testing.T) {
	t.Parallel()
	diffCase(t, "inline-record-review", `word same(a, b)
    a == b

word area size: (cols: Int, rows: Int) -> Int
    size.cols * size.rows

const eq: Bool = (cols: 80, rows: 24) == (rows: 24, cols: 80)
print(eq)
print(same((x: 1, y: 2), (y: 2, x: 1)))
print(area((cols: 3, rows: 4)))
let u = (_: 7, b: 9)
print(u._ + u.b)
`, "")
}
