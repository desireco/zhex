package lang

import (
	"strings"
	"testing"
)

func compileErr(t *testing.T, source string) (string, string) {
	t.Helper()
	_, err := Compile("test.zhex", source)
	if err == nil {
		t.Fatal("expected a compile error")
	}
	info, ok := UnwrapDiagnostic(err)
	if !ok {
		t.Fatalf("not a diagnostic: %v", err)
	}
	return info.Code, err.Error()
}

func compileModulesErr(t *testing.T, entry string, files map[string]string) (string, string) {
	t.Helper()
	_, err := CompileModules("main.zhex", entry, mapResolver(files))
	if err == nil {
		t.Fatal("expected a compile error")
	}
	info, ok := UnwrapDiagnostic(err)
	if !ok {
		t.Fatalf("not a diagnostic: %v", err)
	}
	return info.Code, err.Error()
}

func TestInlineRecordConstructionFieldReadsAndCanonicalOrder(t *testing.T) {
	p, err := Compile("test.zhex", "word size() -> (cols: Int, rows: Int)\n    (cols: 80, rows: 24)\nlet s = (rows: 24, cols: 80)\nlet cols = s.cols\nlet rows = s.rows\nprint(cols + rows)\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := string(p.body[0].binding.typ); got != "(cols: Int, rows: Int)" {
		t.Fatalf("inferred literal type = %q", got)
	}
	if got := string(p.words[0].result); got != "(cols: Int, rows: Int)" {
		t.Fatalf("word result = %q", got)
	}
	if _, err := Compile("test.zhex", "let outer = (inner: (x: 1, y: 2), n: 3)\nprint(outer.inner.x)\n"); err != nil {
		t.Fatal(err)
	}
}

func TestInlineRecordStructuralIdentityAcrossFieldOrderAndModules(t *testing.T) {
	files := map[string]string{
		"geometry.zhex": "word size() -> (rows: Int, cols: Int)\n    (rows: 24, cols: 80)\n",
	}
	entry := "use geometry\nword take(s: (cols: Int, rows: Int)) -> Int\n    s.cols\ntype Size = (cols: Int, rows: Int)\nword take-alias(s: Size) -> Int\n    s.rows\nlet a = take(geometry.size())\nlet b = take-alias(geometry.size())\nprint(a + b)\n"
	if _, err := CompileModules("main.zhex", entry, mapResolver(files)); err != nil {
		t.Fatal(err)
	}
}

func TestInlineRecordUnknownFieldSuggestsField(t *testing.T) {
	code, msg := compileErr(t, "let s = (cols: 80, rows: 24)\nprint(s.col)\n")
	if code != "unknown-name" {
		t.Fatalf("code = %q", code)
	}
	if !strings.Contains(msg, `type (cols: Int, rows: Int) has no field "col"`) {
		t.Fatalf("message = %s", msg)
	}
	if !strings.Contains(msg, `did you mean "cols"?`) {
		t.Fatalf("hint = %s", msg)
	}
	code, msg = compileErr(t, "type Cell = record\n    x: Int\n    y: Int\nlet c = Cell(x: 1, y: 2)\nprint(c.xx)\n")
	if code != "unknown-name" || !strings.Contains(msg, `did you mean "x"?`) {
		t.Fatalf("nominal hint missing: %s %s", code, msg)
	}
}

func TestInlineRecordLiteralUnknownMissingAndDuplicateFields(t *testing.T) {
	code, msg := compileErr(t, "let s: (cols: Int, rows: Int) = (cols: 1, col: 2)\nprint(1)\n")
	if code != "argument-type" || !strings.Contains(msg, `inline record has no field "col"`) || !strings.Contains(msg, `did you mean "cols"?`) {
		t.Fatalf("unknown literal field: %s %s", code, msg)
	}
	code, msg = compileErr(t, "let s: (a: Int, b: Int, c: Int) = (a: 1, b: 2)\nprint(1)\n")
	if code != "argument-type" || !strings.Contains(msg, `inline record requires field "c"`) {
		t.Fatalf("missing literal field: %s %s", code, msg)
	}
	code, msg = compileErr(t, "let s: (cols: Int, rows: Int) = (cols: 1, cols: 2)\nprint(1)\n")
	if code != "duplicate-name" || !strings.Contains(msg, "cols") {
		t.Fatalf("duplicate literal field: %s %s", code, msg)
	}
}

func TestInlineRecordShortFormCallNamedArgsHint(t *testing.T) {
	code, msg := compileErr(t, "print (cols: 1, rows: 2)\n")
	if code != "unknown-name" || !strings.Contains(msg, `print has no parameter "cols"`) {
		t.Fatalf("code=%s msg=%s", code, msg)
	}
	if !strings.Contains(msg, "print has parameters: value") {
		t.Fatalf("parameter hint missing: %s", msg)
	}
	if _, err := Compile("test.zhex", "print(value: 1)\n"); err != nil {
		t.Fatalf("named word argument refused: %v", err)
	}
	if _, err := Compile("test.zhex", "print((cols: 1, rows: 2))\n"); err != nil {
		t.Fatalf("parenthesized inline record argument refused: %v", err)
	}
}

func TestInlineRecordFieldTypeMismatchNarrates(t *testing.T) {
	src := "word label() -> String\n    \"x\"\nlet name = label()\nlet s: (cols: Int, rows: Int) = (cols: name, rows: 1)\nprint(1)\n"
	code, msg := compileErr(t, src)
	if code != "argument-type" {
		t.Fatalf("code = %q", code)
	}
	if !strings.Contains(msg, `field "cols" requires type Int, found String`) || !strings.Contains(msg, "name comes from label") {
		t.Fatalf("message = %s", msg)
	}
}

func TestInlineRecordNestedAndContainerPositions(t *testing.T) {
	src := `type Pair = record
    size: (cols: Int, rows: Int)
type Shape = choice
    Rect(size: (w: Int, h: Int))
word id(x: (cols: Int, rows: Int)) -> (cols: Int, rows: Int)
    x
word size() -> Result<(cols: Int, rows: Int), Error>
    ok((cols: 80, rows: 24))
let opt: Option<(x: Int, y: Int)> = Option.Some((x: 1, y: 2))
let res = size() try
let xs: List<(x: Int, y: Int)> = [(x: 1, y: 2)]
let m: Map<String, (x: Int, y: Int)> = {"a": (x: 1, y: 2)}
let pair = Pair(size: (cols: 80, rows: 24))
let shape = Shape.Rect((w: 3, h: 4))
let nested = (inner: (x: 1, y: 2), n: 3)
print(xs[0].x + pair.size.cols + nested.inner.y)
`
	if _, err := Compile("test.zhex", src); err != nil {
		t.Fatal(err)
	}
}

func TestInlineRecordRejectsResultFields(t *testing.T) {
	for _, src := range []string{
		"let s: (a: Result<Int, Error>, b: Int) = (a: ok(1), b: 2)\nprint(1)\n",
		"type Size = (a: Result<Int, Error>, b: Int)\nprint(1)\n",
		"word f(s: (a: Result<Int, Error>, b: Int)) -> Int\n    0\nprint(1)\n",
		"word f() -> (a: Result<Int, Error>, b: Int)\n    (a: ok(1), b: 2)\nprint(1)\n",
		"type Holder = record\n    s: (a: Result<Int, Error>, b: Int)\nprint(1)\n",
		"const s: (a: Result<Int, Error>, b: Int) = (a: ok(1), b: 2)\nprint(1)\n",
		"let xs: List<(a: Result<Int, Error>, b: Int)> = []\nprint(1)\n",
		"let s = (a: text.to-int(\"1\"), b: 2)\nprint(1)\n",
		"type R = Result<Int, Error>\ntype Size = (a: R, b: Int)\nprint(1)\n",
	} {
		code, msg := compileErr(t, src)
		if code != "unhandled-result" || !strings.Contains(msg, "a Result cannot be stored in an inline record") {
			t.Errorf("%q: code=%s msg=%s", src, code, msg)
		}
	}
}

func TestInlineRecordAliasAndGenericChoiceInteraction(t *testing.T) {
	src := `type Size = (cols: Int, rows: Int)
type Maybe<T> = choice
    Nothing
    Just(value: T)
type Box<T> = choice
    Boxed(payload: (value: T, tag: String))
word wrap(x: (cols: Int, rows: Int)) -> Maybe<(cols: Int, rows: Int)>
    Maybe.Just(x)
word box(x: Int) -> Box<Int>
    Box.Boxed((value: x, tag: "n"))
let m = wrap((cols: 80, rows: 24))
let b = box(3)
print(1)
`
	if _, err := Compile("test.zhex", src); err != nil {
		t.Fatal(err)
	}
}

func TestInlineRecordPrivateTypeLeakThroughFields(t *testing.T) {
	files := map[string]string{
		"m.zhex": "type _Hidden = record\n    n: Int\nword make() -> (h: _Hidden, n: Int)\n    (h: _Hidden(1), n: 2)\n",
	}
	code, _ := compileModulesErr(t, "use m\nprint(1)\n", files)
	if code != "private-use" {
		t.Fatalf("module return leak code = %q", code)
	}
	files = map[string]string{
		"m.zhex": "type _Hidden = record\n    n: Int\nword keep() -> Int\n    1\n",
	}
	code, _ = compileModulesErr(t, "use m\nword f(x: (h: m._Hidden, n: Int)) -> Int\n    0\nprint(1)\n", files)
	if code != "private-use" {
		t.Fatalf("imported param leak code = %q", code)
	}
}

func TestInlineRecordEqualityCheckerAndOrderingRejection(t *testing.T) {
	src := "let a = (x: 1, y: (z: true, s: \"q\"))\nlet b = (x: 1, y: (z: false, s: \"q\"))\nprint(a == b)\nprint(a != b)\n"
	if _, err := Compile("test.zhex", src); err != nil {
		t.Fatal(err)
	}
	cases := []string{
		"word f(a: (xs: List<Buffer>, n: Int), b: (xs: List<Buffer>, n: Int)) -> Bool\n    a == b\n",
		"type R = record\n    b: Buffer\nword f(a: (r: R, n: Int), b: (r: R, n: Int)) -> Bool\n    a == b\n",
		"word f(a: (o: Option<List<Buffer>>, n: Int), b: (o: Option<List<Buffer>>, n: Int)) -> Bool\n    a == b\n",
	}
	for _, src := range cases {
		code, msg := compileErr(t, src)
		if code != "compare-type" || !strings.Contains(msg, "cannot compare type") || !(strings.Contains(msg, `field "`) || strings.Contains(msg, `the elements of "`)) {
			t.Errorf("comparison %q: code=%s msg=%s", src, code, msg)
		}
	}
	code, _ := compileErr(t, "let a = (x: 1, y: 2)\nlet b = (x: 3, y: 4)\nprint(a < b)\n")
	if code != "ordering-type" {
		t.Fatalf("ordering code = %q", code)
	}
}

func TestInlineRecordPrintCheckerAndFieldPrintability(t *testing.T) {
	src := "let s: (a: Int, b: String, c: Bool, d: (x: Int, y: Bool)) = (a: 1, b: \"q\", c: true, d: (x: 2, y: false))\nprint(s)\n"
	if _, err := Compile("test.zhex", src); err != nil {
		t.Fatal(err)
	}
	src = "let base: Set<Int> = set.new()\nlet s: (a: Set<Int>, b: Int) = (a: set.add(base, 1), b: 2)\nprint(s)\n"
	if _, err := Compile("test.zhex", src); err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{
		"let s: (xs: List<Int>, n: Int) = (xs: [1], n: 2)\nprint(s)\n",
		"type R = record\n    n: Int\nlet s = (r: R(1), n: 2)\nprint(s)\n",
		"type C = choice\n    A\nlet s = (c: C.A, n: 2)\nprint(s)\n",
	} {
		code, msg := compileErr(t, src)
		if code != "print-type" || !strings.Contains(msg, "print does not support type") || !(strings.Contains(msg, `field "`) || strings.Contains(msg, `payload "o.Some"`)) {
			t.Errorf("print %q: code=%s msg=%s", src, code, msg)
		}
	}
}

func TestInlineRecordJSONAndXMLRejectedIncludingNested(t *testing.T) {
	for _, src := range []string{
		"let s = (cols: 80, rows: 24)\njson.encode(s)\n",
		"json.decode(\"{}\", (cols: 0, rows: 0))\n",
		"xml.decode(\"<x/>\", (cols: 0, rows: 0))\n",
		"let xs: List<(a: Int, b: Int)> = [(a: 1, b: 2)]\njson.encode(xs)\n",
		"type R = record\n    s: (a: Int, b: Int)\njson.encode(R(s: (a: 1, b: 2)))\n",
	} {
		code, msg := compileErr(t, src)
		if code != "argument-type" || !strings.Contains(msg, "does not support type") {
			t.Errorf("%q: code=%s msg=%s", src, code, msg)
		}
	}
}

func TestInlineRecordNoDefaultsMutationOrWidthSubtyping(t *testing.T) {
	if code, _ := compileErr(t, "let s: (cols: Int = 80, rows: Int) = (cols: 80, rows: 24)\nprint(1)\n"); code == "" {
		t.Fatal("field defaults must be rejected")
	}
	code, msg := compileErr(t, "let s: (cols: Int, rows: Int) = (cols: 1, rows: 2, extra: 3)\nprint(1)\n")
	if code != "argument-type" || !strings.Contains(msg, "extra") {
		t.Fatalf("extra field: %s %s", code, msg)
	}
	code, msg = compileErr(t, "let s: (cols: Int, rows: Int, depth: Int) = (cols: 1, rows: 2)\nprint(1)\n")
	if code != "argument-type" || !strings.Contains(msg, `requires field "depth"`) {
		t.Fatalf("missing field: %s %s", code, msg)
	}
	if code, _ := compileErr(t, "let s = (cols: 80, rows: 24)\ns.cols = 90\nprint(1)\n"); code == "" {
		t.Fatal("field assignment must be rejected")
	}
}
