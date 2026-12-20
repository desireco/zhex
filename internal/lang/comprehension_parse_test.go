package lang

import (
	"strings"
	"testing"
)

func parseSingleExpr(t *testing.T, source string) *expression {
	t.Helper()
	p, err := parse("test.zhex", source)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.body) != 1 || p.body[0].expr == nil {
		t.Fatalf("body = %#v", p.body)
	}
	return p.body[0].expr
}

func TestComprehensionLowersToCollect(t *testing.T) {
	source := "let ys = [x * 2 for x in xs if x > 0]\n"
	x := parseSingleExpr(t, source)
	if x.kind != "collect" || !x.comprehension {
		t.Fatalf("comprehension = %#v", x)
	}
	if x.pos.line != 1 || x.pos.column != strings.Index(source, "[")+1 ||
		x.end.line != 1 || x.end.column <= x.pos.column {
		t.Fatalf("span = %v..%v", x.pos, x.end)
	}
	if len(x.entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(x.entries))
	}
	f := x.entries[0]
	if f.kind != "for" || f.name != "x" || f.secondName != "" ||
		f.pos.column != strings.Index(source, "for")+1 ||
		f.expr.kind != "name" || f.expr.text != "xs" || len(f.body) != 1 {
		t.Fatalf("for entry = %#v", f)
	}
	iff := f.body[0]
	if iff.kind != "if" || iff.pos.column != strings.Index(source, "if")+1 ||
		iff.expr.kind != "binary" || len(iff.body) != 1 {
		t.Fatalf("if entry = %#v", iff)
	}
	elem := iff.body[0]
	if elem.kind != "expression" || elem.expr.kind != "binary" || elem.expr.text != "*" {
		t.Fatalf("element entry = %#v", elem)
	}
}

func TestComprehensionMultipleClausesLowerRightToLeft(t *testing.T) {
	source := "let ys = [x + y for x in xs for y in ys if x > 0 if y > 0]\n"
	x := parseSingleExpr(t, source)
	f1 := x.entries[0]
	if f1.kind != "for" || f1.name != "x" {
		t.Fatalf("outer for = %#v", f1)
	}
	f2 := f1.body[0]
	if f2.kind != "for" || f2.name != "y" {
		t.Fatalf("inner for = %#v", f2)
	}
	i1 := f2.body[0]
	if i1.kind != "if" || i1.expr.kind != "binary" || i1.expr.left.text != "x" {
		t.Fatalf("first if = %#v", i1)
	}
	i2 := i1.body[0]
	if i2.kind != "if" || i2.expr.kind != "binary" || i2.expr.left.text != "y" {
		t.Fatalf("second if = %#v", i2)
	}
	elem := i2.body[0]
	if elem.kind != "expression" || elem.expr.kind != "binary" || elem.expr.text != "+" {
		t.Fatalf("element = %#v", elem)
	}
}

func TestComprehensionInterleavedForAndIf(t *testing.T) {
	source := "let ys = [x for x in xs if x > 0 for y in ys if y > 0]\n"
	x := parseSingleExpr(t, source)
	f1 := x.entries[0]
	if f1.kind != "for" || f1.name != "x" {
		t.Fatalf("outer for = %#v", f1)
	}
	i := f1.body[0]
	if i.kind != "if" || i.expr.left.text != "x" {
		t.Fatalf("first if = %#v", i)
	}
	f2 := i.body[0]
	if f2.kind != "for" || f2.name != "y" {
		t.Fatalf("inner for = %#v", f2)
	}
	i2 := f2.body[0]
	if i2.kind != "if" || i2.expr.left.text != "y" {
		t.Fatalf("inner if = %#v", i2)
	}
	if elem := i2.body[0]; elem.kind != "expression" || elem.expr.text != "x" {
		t.Fatalf("element = %#v", elem)
	}
}

func TestComprehensionSpliceAndNestedComprehension(t *testing.T) {
	x := parseSingleExpr(t, "let ys = [...row for row in rows]\n")
	f := x.entries[0]
	elem := f.body[0]
	if elem.kind != "splice" || elem.expr.kind != "name" || elem.expr.text != "row" {
		t.Fatalf("splice element = %#v", elem)
	}
	x = parseSingleExpr(t, "let grid = [[x * 2 for x in row] for row in rows]\n")
	outer := x.entries[0]
	innerEntry := outer.body[0]
	if innerEntry.kind != "expression" || innerEntry.expr.kind != "collect" ||
		!innerEntry.expr.comprehension {
		t.Fatalf("nested element = %#v", innerEntry)
	}
	innerFor := innerEntry.expr.entries[0]
	if innerFor.kind != "for" || innerFor.name != "x" {
		t.Fatalf("inner for = %#v", innerFor)
	}
}

func TestComprehensionMultilineAndLiteralUnchanged(t *testing.T) {
	x := parseSingleExpr(t, "let ys = [\n    x * 2\n    for x in xs\n    if x > 0\n]\n")
	if !x.comprehension || x.end.line != 5 ||
		x.entries[0].pos.line != 3 || x.entries[0].body[0].pos.line != 4 {
		t.Fatalf("multiline comprehension = %#v", x)
	}
	for _, source := range []string{
		"let xs = []\n",
		"let xs: List<Int> = []\n",
		"let xs = [x]\n",
		"let xs = [1, 2,]\n",
	} {
		lit := parseSingleExpr(t, source)
		if lit.kind != "list" || lit.comprehension {
			t.Fatalf("%q parsed as %#v", source, lit)
		}
	}
	if lit := parseSingleExpr(t, "let xs = [1, 2]\n"); len(lit.args) != 2 {
		t.Fatalf("list args = %d", len(lit.args))
	}
}

func TestComprehensionRejectsMalformedAndReservedForms(t *testing.T) {
	cases := []struct {
		name, source, code, msg string
	}{
		{"range source", "let ys = [x for x in range(1, 3)]\n", "range-type", "collection loop requires a List, Array, or Map"},
		{"file stream source", "let ys = [x for x in file.stream(\"a\")]\n", "range-type", "collection loop requires a List, Array, or Map"},
		{"bare splice literal", "let ys = [...xs]\n", "expected-expression", `expected an expression, found "..."`},
		{"comma before for", "let ys = [x for x in xs, y]\n", "expected-token", `expected ], found ","`},
		{"if before for", "let ys = [x if p for x in xs]\n", "expected-token", `expected ], found "if"`},
		{"for element without expression", "let ys = [for x in xs]\n", "expected-expression", `expected an expression, found "for"`},
		{"missing binding name", "let ys = [x for in xs]\n", "expected-name", `expected a name, found keyword "in"`},
		{"missing filter expression", "let ys = [x for x in xs if]\n", "expected-expression", `expected an expression, found "]"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parse("test.zhex", tc.source)
			if err == nil {
				t.Fatalf("parsed malformed comprehension: %q", tc.source)
			}
			d, ok := err.(*diagnostic)
			if !ok || string(d.code) != tc.code || !strings.Contains(d.message, tc.msg) {
				t.Fatalf("want %s %q, got %v", tc.code, tc.msg, err)
			}
		})
	}
}

func TestComprehensionClauseNestingLimit(t *testing.T) {
	source := "let ys = [x for x in xs" + strings.Repeat(" if true", 300) + "]\n"
	_, err := parse("test.zhex", source)
	d, ok := err.(*diagnostic)
	if !ok || d.code != CodeNestingLimit || !strings.Contains(d.message, "syntax nesting limit exceeded") {
		t.Fatalf("want nesting-limit, got %v", err)
	}
}

func TestComprehensionKeywordsStayReserved(t *testing.T) {
	for _, source := range []string{
		"let for = 1\n",
		"let if = 1\n",
		"let ys = [x for for in xs]\n",
	} {
		_, err := parse("test.zhex", source)
		if err == nil || !strings.Contains(err.Error(), "expected a name, found keyword") {
			t.Fatalf("%q: wanted reserved-keyword diagnostic, got %v", source, err)
		}
	}
}
