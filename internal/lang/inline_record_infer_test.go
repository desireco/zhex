package lang

import (
	"strings"
	"testing"
)

func TestInlineRecordInferenceAcrossWordParametersAndReturns(t *testing.T) {
	src := `word divmod(a, b)
    (quotient: a / b, remainder: a % b)
word size()
    (rows: 24, cols: 80)
word cols-of(s)
    s.cols
let d = divmod(7, 2)
let s = size()
let c = cols-of(s)
`
	p, err := Compile("test.zhex", src)
	if err != nil {
		t.Fatal(err)
	}
	divmod := p.words[0]
	if string(divmod.params[0].typ) != "Int" || string(divmod.params[1].typ) != "Int" {
		t.Fatalf("divmod params = %s, %s", divmod.params[0].typ, divmod.params[1].typ)
	}
	if got := string(divmod.result); got != "(quotient: Int, remainder: Int)" {
		t.Fatalf("divmod result = %q", got)
	}
	if got := string(p.words[1].result); got != "(cols: Int, rows: Int)" {
		t.Fatalf("size result = %q", got)
	}
	if got := string(p.words[2].params[0].typ); got != "(cols: Int, rows: Int)" {
		t.Fatalf("cols-of param = %q", got)
	}
	if got := string(p.words[2].result); got != "Int" {
		t.Fatalf("cols-of result = %q", got)
	}
}

func TestInlineRecordInferenceThroughPartialsAndCallbacks(t *testing.T) {
	src := `word area(s: (cols: Int, rows: Int)) -> Int
    s.cols * s.rows
let f: ((cols: Int, rows: Int)) -> Int = area(_)
word use-partial(fn, s)
    fn(s)
let a = use-partial(f, (cols: 80, rows: 24))
let items: List<(x: Int, y: Int)> = [(x: 1, y: 2), (x: 3, y: 4)]
word twice(s: (x: Int, y: Int)) -> (x: Int, y: Int)
    (x: s.x + s.x, y: s.y)
let out = list.map(items, twice(_))
`
	p, err := Compile("test.zhex", src)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(p.body[1].binding.typ); got != "Int" {
		t.Fatalf("use-partial result = %q", got)
	}
	if got := string(p.body[3].binding.typ); got != "List<(x: Int, y: Int)>" {
		t.Fatalf("list.map result = %q", got)
	}
}

func TestInlineRecordInferenceAmbiguityRequiresAnnotation(t *testing.T) {
	_, err := Compile("test.zhex", "word make()\n    (a: [], b: 1)\nlet x = make()\n")
	if err == nil {
		t.Fatal("expected an inference error")
	}
	if !strings.Contains(err.Error(), "add an explicit return annotation") {
		t.Fatalf("error = %v", err)
	}
	_, err = Compile("test.zhex", "word take(s)\n    s.cols\n")
	if err == nil {
		t.Fatal("expected an inference error")
	}
	if !strings.Contains(err.Error(), "add an explicit parameter annotation") && !strings.Contains(err.Error(), "cannot infer") {
		t.Fatalf("error = %v", err)
	}
}

func TestInlineRecordDestructuringBindsByFieldNameAndRename(t *testing.T) {
	src := `word info() -> (cols: Int, label: String)
    (cols: 80, label: "term")
let (label: l, cols: c) = info()
let total = c + 1
print(total)
`
	p, err := Compile("test.zhex", src)
	if err != nil {
		t.Fatal(err)
	}
	s := p.body[0]
	if s.kind != "let-pattern" || s.pattern[0].field != "label" || s.pattern[0].name != "l" || s.pattern[1].field != "cols" || s.pattern[1].name != "c" {
		t.Fatalf("pattern = %#v", s.pattern)
	}
	if string(s.pattern[0].binding.typ) != "String" || string(s.pattern[1].binding.typ) != "Int" {
		t.Fatalf("binding types = %s, %s", s.pattern[0].binding.typ, s.pattern[1].binding.typ)
	}
}

func TestInlineRecordDestructuringRejectsMissingUnknownNonInlineAndDuplicates(t *testing.T) {
	cases := []struct {
		src, code, want string
	}{
		{"word size() -> (cols: Int, rows: Int, depth: Int)\n    (cols: 1, rows: 2, depth: 3)\nlet (cols, rows) = size()\n", "argument-type", `inline record requires field "depth"`},
		{"word size() -> (cols: Int, rows: Int)\n    (cols: 1, rows: 2)\nlet (cols, nope) = size()\n", "argument-type", "inline record has no field"},
		{"let (a, b) = 1\n", "argument-type", "cannot destructure Int as an inline named record"},
		{"let (a: x, b: x) = (a: 1, b: 2)\n", "duplicate-name", "bound more than once"},
		{"var (a, b) = (a: 1, b: 2)\n", "expected-token", ""},
		{"let (a, b): (a: Int, b: Int) = (a: 1, b: 2)\n", "expected-token", ""},
	}
	for _, tc := range cases {
		code, msg := compileErr(t, tc.src)
		if code != tc.code || (tc.want != "" && !strings.Contains(msg, tc.want)) {
			t.Errorf("%q: code=%s msg=%s", tc.src, code, msg)
		}
	}
}

func TestInlineRecordDestructuringInferenceAcrossWordsAndBlocks(t *testing.T) {
	src := `word size()
    (cols: 80, rows: 24)
word sum()
    let (cols, rows) = size()
    if cols > 0
        let (cols: c, rows: r) = size()
        c + r
    else
        0
word loop()
    let (cols, rows) = size()
    var total = 0
    for i in range(0, cols)
        total = total + rows
    total
word pair(s)
    s
let (x, y) = pair((x: 1, y: 2))
let z = x + y
`
	p, err := Compile("test.zhex", src)
	if err != nil {
		t.Fatal(err)
	}
	if string(p.words[1].result) != "Int" || string(p.words[2].result) != "Int" {
		t.Fatalf("inferred results = %s, %s", p.words[1].result, p.words[2].result)
	}
	if string(p.words[3].params[0].typ) != "(x: Int, y: Int)" || string(p.words[3].result) != "(x: Int, y: Int)" {
		t.Fatalf("pair signature = %s -> %s", p.words[3].params[0].typ, p.words[3].result)
	}
	if string(p.body[1].binding.typ) != "Int" {
		t.Fatalf("destructured sum type = %s", p.body[1].binding.typ)
	}
}

func TestInlineRecordInferenceDiagnosticsMatchChecker(t *testing.T) {
	probe := "word probe(v)\n    v + 1\n"
	compareDiagnostics(t, "let s = (cols: 80, rows: 24)\nprint(s.col)\n", probe)
	compareDiagnostics(t, "let s: (cols: Int, rows: Int) = (cols: \"x\", rows: 1)\nprint(1)\n", probe)
	base := "word take(s: (cols: Int, rows: Int)) -> Int\n    s.cols\ntake((cols: 1, col: 2))\nprint(1)\n"
	compareDiagnostics(t, base, probe)
	got := runError(t, base+probe)
	if !strings.Contains(got, `inline record has no field "col"`) || !strings.Contains(got, `did you mean "cols"?`) {
		t.Fatalf("diagnostic = %s", got)
	}
}

func TestInlineRecordInferenceNestedContainersAndChoicePayloads(t *testing.T) {
	src := `type Maybe<T> = choice
    Nothing
    Just(value: T)
word size()
    (rows: 24, cols: 80)
word wrap(s)
    Maybe.Just(s)
word checked-size() -> Result<(cols: Int, rows: Int), Error>
    ok((cols: 80, rows: 24))
let m = wrap(size())
let r = checked-size() try
let xs = [size()]
let o = Option.Some(size())
`
	p, err := Compile("test.zhex", src)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(p.words[1].result); got != "Maybe<(cols: Int, rows: Int)>" {
		t.Fatalf("wrap result = %q", got)
	}
	if got := string(p.body[1].binding.typ); got != "(cols: Int, rows: Int)" {
		t.Fatalf("try result = %q", got)
	}
	if got := string(p.body[2].binding.typ); got != "List<(cols: Int, rows: Int)>" {
		t.Fatalf("list result = %q", got)
	}
}
