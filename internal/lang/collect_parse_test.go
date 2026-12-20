package lang

import (
	"strings"
	"testing"
)

func TestCollectParsesEntriesSplicesIfAndFor(t *testing.T) {
	source := `let xs = collect
    0
    ...left
    if flag
        1
    elif other
        2
    else
        3
    for i, n in numbers
        n * 2
`
	p, err := parse("test.zhex", source)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.body) != 1 || p.body[0].kind != "let" {
		t.Fatalf("body = %#v", p.body)
	}
	x := p.body[0].expr
	if x.kind != "collect" || len(x.entries) != 4 {
		t.Fatalf("collect = %#v", x)
	}
	if x.entries[0].kind != "expression" || x.entries[1].kind != "splice" {
		t.Fatalf("entry kinds = %q %q", x.entries[0].kind, x.entries[1].kind)
	}
	if x.entries[1].expr.kind != "name" || x.entries[1].expr.text != "left" {
		t.Fatalf("splice expr = %#v", x.entries[1].expr)
	}
	iff := x.entries[2]
	if iff.kind != "if" || len(iff.body) != 1 || len(iff.otherwise) != 1 ||
		iff.otherwise[0].kind != "if" || iff.otherwise[0].expr.text != "other" ||
		len(iff.otherwise[0].otherwise) != 1 {
		t.Fatalf("if entry = %#v", iff)
	}
	f := x.entries[3]
	if f.kind != "for" || f.name != "i" || f.secondName != "n" || len(f.body) != 1 {
		t.Fatalf("for entry = %#v", f)
	}
}

func TestCollectEmptyBlockParsesInFiles(t *testing.T) {
	for _, source := range []string{
		"let xs: List<Int> = collect\n",
		"let xs: List<Int> = collect\nprint(1)\n",
	} {
		p, err := parse("test.zhex", source)
		if err != nil {
			t.Fatalf("%q: %v", source, err)
		}
		if p.body[0].expr.kind != "collect" || len(p.body[0].expr.entries) != 0 {
			t.Fatalf("%q: collect = %#v", source, p.body[0].expr)
		}
	}
}

func TestCollectRejectsMalformedEntries(t *testing.T) {
	cases := []struct{ name, source, wantCode, wantMsg string }{
		{"nested collect", "let xs = collect\n    collect\n        1\n", "argument-type", "collect cannot be nested inside collect"},
		{"nested collect expression", "let xs = collect\n    1 + collect\n        2\n", "argument-type", "collect cannot be nested inside collect"},
		{"let entry", "let xs = collect\n    let y = 1\n", "expected-expression", "collect entries must be expressions"},
		{"assignment entry", "let xs = collect\n    x = 1\n", "expected-expression", "collect entries cannot assign"},
		{"while entry", "let xs = collect\n    while true\n        1\n", "expected-expression", "collect entries must be expressions"},
		{"range for entry", "let xs = collect\n    for n in range(1, 3)\n        n\n", "range-type", "collection loop requires a List, Array, or Map"},
		{"file stream for entry", "let xs = collect\n    for line in file.stream(\"a\")\n        line\n", "range-type", "collection loop requires a List, Array, or Map"},
		{"bare splice", "let xs = collect\n    ...\n", "expected-expression", "expected an expression after ..."},
		{"missing if indent", "let xs = collect\n    if true\n", "expected-indent", "expected an indented collect block"},
		{"missing for indent", "let xs = collect\n    for n in xs\n", "expected-indent", "expected an indented collect block"},
		{"call argument", "print(collect)\n", "expected-expression", `expected an expression, found "collect"`},
		{"operator operand", "let x = 1 + collect\n    1\n", "expected-expression", `expected an expression, found "collect"`},
		{"return operand", "word f() -> List<Int>\n    return collect\n        1\n", "expected-expression", `expected an expression, found "collect"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parse("test.zhex", tc.source)
			if err == nil {
				t.Fatalf("parsed malformed collect: %q", tc.source)
			}
			d, ok := err.(*diagnostic)
			if !ok || string(d.code) != tc.wantCode || !strings.Contains(d.message, tc.wantMsg) {
				t.Fatalf("want %s %q, got %v", tc.wantCode, tc.wantMsg, err)
			}
		})
	}
}

func TestCollectIsAReservedKeyword(t *testing.T) {
	cases := []string{
		"let collect = 1\n",
		"word collect() -> Int\n    1\n",
		"type Box = record\n    collect: Int\n",
		"type Pick = choice\n    collect\n",
		"const collect = 1\n",
	}
	for _, source := range cases {
		if _, err := parse("test.zhex", source); err == nil ||
			!strings.Contains(err.Error(), `expected a name, found keyword "collect"`) {
			t.Fatalf("%q: wanted reserved-keyword diagnostic, got %v", source, err)
		}
	}
}
