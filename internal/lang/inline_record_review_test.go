package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestInlineRecordReviewRegressions(t *testing.T) {
	t.Run("inferred equality on unannotated and partially bound inline records", func(t *testing.T) {
		src := `word same(a, b)
    a == b

word has-x(a, p)
    p == (x: a, y: 0)

print(same((x: 1, y: 2), (y: 2, x: 1)))
print(same((x: 1, y: 2), (x: 1, y: 3)))
print(has-x(1, (x: 1, y: 0)))
print(has-x(2, (x: 1, y: 0)))
`
		var out bytes.Buffer
		if err := Run("eq-infer.zhex", src, strings.NewReader(""), &out); err != nil {
			t.Fatalf("Run error: %v", err)
		}
		if out.String() != "true\nfalse\ntrue\nfalse\n" {
			t.Fatalf("got %q, want true/false/true/false", out.String())
		}
	})

	t.Run("short-form word with inline record parameter keeps arrow return type", func(t *testing.T) {
		src := `word area size: (cols: Int, rows: Int) -> Int
    size.cols * size.rows

print(area((cols: 3, rows: 4)))
`
		var out bytes.Buffer
		if err := Run("short-word.zhex", src, strings.NewReader(""), &out); err != nil {
			t.Fatalf("Run error: %v", err)
		}
		if out.String() != "12\n" {
			t.Fatalf("got %q, want 12\\n", out.String())
		}
	})

	t.Run("const folding equality on inline named records", func(t *testing.T) {
		src := `const same: Bool = (cols: 80, rows: 24) == (rows: 24, cols: 80)
const diff: Bool = (cols: 80, rows: 24) != (cols: 80, rows: 25)
print(same)
print(diff)
`
		var out bytes.Buffer
		if err := Run("const-eq.zhex", src, strings.NewReader(""), &out); err != nil {
			t.Fatalf("Run error: %v", err)
		}
		if out.String() != "true\ntrue\n" {
			t.Fatalf("got %q, want true\\ntrue\\n", out.String())
		}
	})

	t.Run("wasm compiles inline record with Unit field and drops unit leaf read", func(t *testing.T) {
		src := `word noop() -> Unit
    let x = 1

let r = (a: noop(), b: 42)
r.a
print(r.b)
`
		if _, err := CompileWat("unit-inline.zhex", src, nil, WatSkinBrowser); err != nil {
			t.Fatalf("CompileWat error: %v", err)
		}
	})

	t.Run("destructuring rejects wildcard underscore and dotted rename", func(t *testing.T) {
		for _, src := range []string{
			"let (cols: _, rows: h) = (cols: 80, rows: 24)\n",
			"let (_, b) = (_: 1, b: 2)\n",
			"let (cols: a.b, rows: c) = (cols: 80, rows: 24)\n",
		} {
			_, err := Compile("bad-pattern.zhex", src)
			if err == nil {
				t.Errorf("%q: compiled; want expected-name error", src)
				continue
			}
			report, ok := Report(err)
			if !ok || !strings.Contains(report, `"code":"expected-name"`) {
				t.Errorf("%q: err = %v (report %q); want expected-name", src, err, report)
			}
		}
	})

	t.Run("destructuring Result inside inferred word reports unhandled-result", func(t *testing.T) {
		src := `word size() -> Result<(cols: Int, rows: Int), Error>
    ok((cols: 80, rows: 24))

word bad()
    let (cols, rows) = size()
    cols + rows
`
		_, err := Compile("bad-res.zhex", src)
		if err == nil {
			t.Fatal("expected unhandled-result error")
		}
		report, ok := Report(err)
		if !ok || !strings.Contains(report, `"code":"unhandled-result"`) {
			t.Fatalf("err = %v (report %q); want unhandled-result", err, report)
		}
	})

	t.Run("nested record, underscore field, and const record completions", func(t *testing.T) {
		src := `const cfg: (cols: Int, rows: Int) = (cols: 80, rows: 24)
let outer = (inner: (_secret: 1, x: 2), n: 3)
let v = outer.inner.x
`
		info, err := Inspect("comp.zhex", src, nil)
		if err != nil {
			t.Fatalf("Inspect error: %v", err)
		}
		nested := info.CompletionsAt(3, 21, "outer.inner.")
		var labels []string
		for _, item := range nested {
			labels = append(labels, item.Label)
		}
		got := strings.Join(labels, ",")
		if got != "_secret,x" {
			t.Fatalf("outer.inner. completions = %q, want \"_secret,x\"", got)
		}
		constComp := info.CompletionsAt(3, 1, "cfg.")
		labels = nil
		for _, item := range constComp {
			labels = append(labels, item.Label)
		}
		if got := strings.Join(labels, ","); got != "cols,rows" {
			t.Fatalf("cfg. completions = %q, want \"cols,rows\"", got)
		}
	})

	t.Run("containsResultResolved does not poison seen or misclassify function return Result", func(t *testing.T) {
		src1 := `type R = Result<Int, Error>
word bad(f: ((Int) -> R) -> (a: R, b: Int)) -> Int
    1
`
		_, err := Compile("alias-reuse.zhex", src1)
		if err == nil {
			t.Fatal("expected unhandled-result")
		}
		if report, ok := Report(err); !ok || !strings.Contains(report, `"code":"unhandled-result"`) {
			t.Fatalf("alias reuse err = %v (report %q); want unhandled-result", err, report)
		}

		src2 := `let r: (f: (String) -> Result<Int, Error>, x: Nope) = (f: text.to-int(_), x: 1)
`
		_, err = Compile("fn-res-sibling.zhex", src2)
		if err == nil {
			t.Fatal("expected unknown-type")
		}
		if report, ok := Report(err); !ok || !strings.Contains(report, `"code":"unknown-type"`) {
			t.Fatalf("fn return Result + unknown sibling err = %v (report %q); want unknown-type", err, report)
		}
	})

	t.Run("deep inline record DAG does not blow up constraintType", func(t *testing.T) {
		var sb strings.Builder
		sb.WriteString("word blow(x0: Int)\n")
		for i := 1; i <= 25; i++ {
			sb.WriteString("    let x")
			sb.WriteString(itoa(i))
			sb.WriteString(" = (a: x")
			sb.WriteString(itoa(i - 1))
			sb.WriteString(", b: x")
			sb.WriteString(itoa(i - 1))
			sb.WriteString(")\n")
		}
		sb.WriteString("    x25\n")
		_, err := Compile("dag.zhex", sb.String())
		if err == nil {
			t.Fatal("expected type inference size guard error for 2^25 field inline record")
		}
	})

	t.Run("formatInlineRecordValue does not recurse on nil record", func(t *testing.T) {
		got := formatInlineRecordValue(value{}, "(a: Int, b: Int)")
		if got == "" {
			t.Fatal("expected non-empty fallback string")
		}
	})

	t.Run("internal constraint names do not leak in diagnostics", func(t *testing.T) {
		src1 := `word f(x)
    let p = (a: x, b: 1)
    p.c
`
		_, err := Compile("leak1.zhex", src1)
		if err == nil || strings.Contains(err.Error(), "@record:") {
			t.Fatalf("err = %v; should fail without leaking @record:", err)
		}
		src2 := `word add(a: Int, b: Int) -> Int
    a + b
word f(x)
    let g = add(x, _)
    let (a, b) = g
    a
`
		_, err = Compile("leak2.zhex", src2)
		if err == nil || strings.Contains(err.Error(), "@function") {
			t.Fatalf("err = %v; should fail without leaking @function", err)
		}
	})

	t.Run("laws stateful let-pattern names inline named record type", func(t *testing.T) {
		src := `word requires(n: Int) -> Bool
    true
word expects(n: Int, result: Int) -> Bool
    true
word target(n: Int) -> Int
    var x = n
    for i in range(0, 2)
        let (a, b) = (a: i, b: x)
        x = a + b
    x
`
		p, err := Compile("law.zhex", src)
		if err != nil {
			t.Fatal(err)
		}
		_, err = p.ExportLeanLaw(Law{Word: "target", Requires: "requires", Expects: "expects"})
		if err == nil || !strings.Contains(err.Error(), "inline named record type") {
			t.Fatalf("err = %v; want inline named record type in destructuring", err)
		}
	})
}
