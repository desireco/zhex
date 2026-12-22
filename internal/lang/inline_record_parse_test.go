package lang

import (
	"strings"
	"testing"
)

func parseCode(t *testing.T, source string) string {
	t.Helper()
	_, err := parse("test.zhex", source)
	if err == nil {
		t.Fatal("expected a parse error")
	}
	info, ok := UnwrapDiagnostic(err)
	if !ok {
		t.Fatalf("not a diagnostic: %v", err)
	}
	return info.Code
}

func TestInlineRecordTypeParsesAndCanonicalizesFields(t *testing.T) {
	p, err := parse("test.zhex", "word size() -> (rows: Int, cols: Int)\n    0\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := string(p.words[0].result); got != "(cols: Int, rows: Int)" {
		t.Fatalf("result = %q, want canonical order", got)
	}
	p, err = parse("test.zhex", "word f(x: List<(x: Int, y: Int)>) -> Result<(a: String, b: Int), Error>\n    ok((a: \"\", b: 1))\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := string(p.words[0].params[0].typ); got != "List<(x: Int, y: Int)>" {
		t.Fatalf("nested type = %q", got)
	}
	if got := string(p.words[0].result); got != "Result<(a: String, b: Int), Error>" {
		t.Fatalf("result = %q", got)
	}
	if _, err := parse("test.zhex", "word f(x: (cols: Int, rows: Int,)) -> Int\n    0\n"); err != nil {
		t.Fatalf("trailing comma: %v", err)
	}
}

func TestInlineRecordLiteralParsesAndCanonicalizesFields(t *testing.T) {
	p, err := parse("test.zhex", "let p = (rows: 24, cols: 80)\n")
	if err != nil {
		t.Fatal(err)
	}
	x := p.body[0].expr
	if x.kind != "inline-record" {
		t.Fatalf("kind = %q", x.kind)
	}
	if len(x.args) != 2 || x.args[0].kind != "int" || x.args[1].kind != "int" {
		t.Fatalf("args = %#v", x.args)
	}
	if strings.Join(x.argNames, ",") != "rows,cols" {
		t.Fatalf("argNames = %v", x.argNames)
	}
	if len(x.argFields) != 2 || x.argFields[0] != 1 || x.argFields[1] != 0 {
		t.Fatalf("argFields = %v", x.argFields)
	}
	p, err = parse("test.zhex", "let p = (inner: (x: 1, y: 2), n: 3,)\n")
	if err != nil {
		t.Fatal(err)
	}
	x = p.body[0].expr
	if x.args[0].kind != "inline-record" {
		t.Fatalf("nested literal kind = %q", x.args[0].kind)
	}
}

func TestInlineRecordDestructuringParsesNamesAndRenames(t *testing.T) {
	p, err := parse("test.zhex", "let (cols, rows) = size\n")
	if err != nil {
		t.Fatal(err)
	}
	s := p.body[0]
	if s.kind != "let-pattern" {
		t.Fatalf("kind = %q", s.kind)
	}
	if len(s.pattern) != 2 || s.pattern[0].field != "cols" || s.pattern[0].name != "cols" || s.pattern[1].field != "rows" || s.pattern[1].name != "rows" {
		t.Fatalf("pattern = %#v", s.pattern)
	}
	if s.pattern[0].fieldPos.line != 1 || s.pattern[0].fieldPos.column != 6 {
		t.Fatalf("fieldPos = %#v", s.pattern[0].fieldPos)
	}
	p, err = parse("test.zhex", "let (cols: w, rows: h) = size\n")
	if err != nil {
		t.Fatal(err)
	}
	s = p.body[0]
	if s.pattern[0].field != "cols" || s.pattern[0].name != "w" || s.pattern[1].field != "rows" || s.pattern[1].name != "h" {
		t.Fatalf("rename pattern = %#v", s.pattern)
	}
}

func TestInlineRecordTypeDoesNotCollideWithGroupingOrFunctionTypes(t *testing.T) {
	p, err := parse("test.zhex", "let x = (1)\n")
	if err != nil {
		t.Fatal(err)
	}
	if p.body[0].expr.kind != "int" || !p.body[0].expr.grouped {
		t.Fatalf("grouping = %#v", p.body[0].expr)
	}
	p, err = parse("test.zhex", "word f(g: (Int, Int) -> Bool) -> Bool\n    true\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := string(p.words[0].params[0].typ); got != "(Int, Int) -> Bool" {
		t.Fatalf("two-param function type = %q", got)
	}
	p, err = parse("test.zhex", "word f(g: (cols: Int, rows: Int) -> Bool) -> Bool\n    true\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := string(p.words[0].params[0].typ); got != "((cols: Int, rows: Int)) -> Bool" {
		t.Fatalf("single inline-record function type = %q", got)
	}
	p, err = parse("test.zhex", "word f(g: ((cols: Int, rows: Int), Int) -> Bool) -> Bool\n    true\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := string(p.words[0].params[0].typ); got != "((cols: Int, rows: Int), Int) -> Bool" {
		t.Fatalf("multi-param function type = %q", got)
	}
}

func TestInlineRecordMultilineTrailingCommaAndNesting(t *testing.T) {
	src := "let p = (\n    rows: 24,\n    cols: 80,\n)\n"
	p, err := parse("test.zhex", src)
	if err != nil {
		t.Fatal(err)
	}
	if p.body[0].expr.kind != "inline-record" {
		t.Fatalf("multiline literal kind = %q", p.body[0].expr.kind)
	}
	src = "word f(x: (\n    rows: Int,\n    cols: Int,\n)) -> Int\n    0\n"
	if _, err := parse("test.zhex", src); err != nil {
		t.Fatalf("multiline type: %v", err)
	}
	src = "let (cols, rows,) = size\n"
	if _, err := parse("test.zhex", src); err != nil {
		t.Fatalf("pattern trailing comma: %v", err)
	}
}

func TestInlineRecordRejectsZeroAndOneFieldWithArityCode(t *testing.T) {
	for _, src := range []string{
		"word f(x: (cols: Int)) -> Int\n    0\n",
		"word f(x: ()) -> Int\n    0\n",
		"let x = (cols: 1)\n",
		"let (cols) = x\n",
		"let () = x\n",
	} {
		if code := parseCode(t, src); code != "inline-record-arity" {
			t.Errorf("%q: code = %q, want inline-record-arity", src, code)
		}
	}
}

func TestInlineRecordEmptyParensIsExpectedExpression(t *testing.T) {
	for _, src := range []string{
		"print(())\n",
		"let x = ()\n",
		"let x = ()\nprint(x)\n",
	} {
		if code := parseCode(t, src); code != "expected-expression" {
			t.Errorf("%q: code = %q, want expected-expression", src, code)
		}
	}
}

func TestInlineRecordPatternRenameRejectsBuiltinTypeNames(t *testing.T) {
	for _, src := range []string{
		"let (cols, rows: Int) = size\n",
		"let (cols: Int, rows: Int) = size\n",
		"let (cols: String, rows: h) = size\n",
		"let (cols: Json, rows: h) = size\n",
		"let (cols: Bytes, rows: h) = size\n",
	} {
		_, err := parse("test.zhex", src)
		if err == nil {
			t.Errorf("%q: expected a parse error", src)
			continue
		}
		info, ok := UnwrapDiagnostic(err)
		if !ok {
			t.Errorf("%q: not a diagnostic: %v", src, err)
			continue
		}
		if info.Code != "expected-name" {
			t.Errorf("%q: code = %q, want expected-name", src, info.Code)
		}
		if !strings.Contains(info.Hint, "field: newName") || !strings.Contains(info.Hint, "field: Type") {
			t.Errorf("%q: hint = %q", src, info.Hint)
		}
	}
	if _, err := parse("test.zhex", "let Int = 5\nprint(Int)\n"); err != nil {
		t.Fatalf("ordinary binding of a type-like name changed: %v", err)
	}
}

func TestInlineRecordFieldsRejectsOneFieldType(t *testing.T) {
	if _, ok := inlineRecordFields("(cols: Int)"); ok {
		t.Fatal("inlineRecordFields accepted a one-field type")
	}
}

func TestInlineRecordRejectsDuplicateFieldsInTypeAndLiteral(t *testing.T) {
	for _, src := range []string{
		"word f(x: (cols: Int, cols: Int)) -> Int\n    0\n",
		"let x = (cols: 1, cols: 2)\n",
		"let (cols: a, cols: b) = x\n",
		"let (cols: a, rows: a) = x\n",
	} {
		if code := parseCode(t, src); code != "duplicate-name" {
			t.Errorf("%q: code = %q, want duplicate-name", src, code)
		}
	}
}

func TestInlineRecordParserNestingLimit(t *testing.T) {
	inner := "Int"
	for i := 0; i < 260; i++ {
		inner = "(a: " + inner + ", b: Int)"
	}
	if code := parseCode(t, "word f(x: "+inner+") -> Int\n    0\n"); code != "nesting-limit" {
		t.Fatalf("type nesting code = %q", code)
	}
	inner = "1"
	for i := 0; i < 260; i++ {
		inner = "(a: " + inner + ", b: 1)"
	}
	if code := parseCode(t, "let x = "+inner+"\n"); code != "nesting-limit" {
		t.Fatalf("literal nesting code = %q", code)
	}
}

func TestInlineRecordKeywordsStayReserved(t *testing.T) {
	for _, src := range []string{
		"word f(x: (let: Int, rows: Int)) -> Int\n    0\n",
		"let x = (let: 1, rows: 2)\n",
		"let (let, rows) = x\n",
		"let (cols: if, rows: h) = x\n",
	} {
		if code := parseCode(t, src); code != "expected-name" {
			t.Errorf("%q: code = %q, want expected-name", src, code)
		}
	}
}
