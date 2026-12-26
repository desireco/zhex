package lang

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func sharedProgram(t *testing.T, name, want string) {
	t.Helper()
	source, err := os.ReadFile("../wasm/testdata/" + name + ".zhex")
	if err != nil {
		t.Fatal(err)
	}
	got, err := runTextBlock(t, string(source))
	if err != nil || strings.ReplaceAll(got, "\n", "|") != want {
		t.Fatalf("error %v, output %q", err, strings.ReplaceAll(got, "\n", "|"))
	}
	if formatted, err := FormatSource(string(source)); err != nil || formatted != string(source) {
		t.Fatalf("error %v, formatted %q", err, formatted)
	}
	if warnings := unreadWarningsOf(t, string(source)); len(warnings) != 0 {
		t.Fatalf("warnings %v", warnings)
	}
}

// Words as values: a map's fallback, a partial of a held word, three
// parameters and more (#537, #543).
func TestWordValues(t *testing.T) {
	sharedProgram(t, "word-values", "11|2|6|123|5|text-to-int 10|0|hey!|123|a1zz|n3|a1zz|101|axc|")
}

// A word called straight out of a list, a record or a call (#540).
func TestCalledValues(t *testing.T) {
	sharedProgram(t, "called-values", "4|19|8|say twice|102|say twice|104|pick|arg 4|8|pick|5|11|maker|12|9|say hi|hello|pick|arg 3|body|say end|42|t|8|12|10|5|12|text-to-int 45|-1|")
}

const calledHead = "type Op = record\n    run: (Int) -> Int\n    size: Int\nword double(n: Int) -> Int\n    n * 2\nword risky(n: Int) -> Int\n    text.to-int(\"x\") try\nlet op = Op(double, 3)\nlet fs = [double]\n"

func TestCalledValuesPlaces(t *testing.T) {
	for _, tc := range []struct{ line, want string }{
		{"let g = op.run(_)\nprint(g(2))", "4\n"},
		{"let y = op.run 3\nprint(y)", "6\n"},
		{"word z(o, n: Int)\n    o.run(n)\nprint(z(op, 4))", "8\n"},
		{"if fs[0](1) == 2\n    print($\"v {op.run(2)} {fs[0](1)}\")", "v 4 2\n"},
		{"let k = [risky]\nprint(k[0](1) catch 9)", "9\n"},
		{"let k = [risky]\nword w(ks: List<(Int) -> Result<Int, Error>>) -> Int\n    ks[0](1) try\nprint(w(k) catch 8)", "8\n"},
		{"word pass-on(ks: List<((Int) -> Int) -> Int>) -> Int\n    ks[0](double)\nword use-three(f: (Int) -> Int) -> Int\n    f(3)\nprint(pass-on([use-three]))", "6\n"},
		// A namespace keeps its meaning beside a local of its name.
		{"let text = \" a \"\nprint(text.trim(text))", "a\n"},
		// A field is called also where the local has the name of a namespace
		// or a module, and inference alone knows its type.
		{"for check in [op]\n    print(check.run(1))\nlet http = op\nprint(http.run(2))", "2\n4\n"},
		// A field called with is called through a name.
		{"type T = record\n    with: (Int) -> Int\nlet t = T(double)\nlet call = t.with\nprint(call(2))", "4\n"},
	} {
		var out bytes.Buffer
		err := Run("ok.zhex", calledHead+tc.line+"\n", strings.NewReader(""), &out)
		if err != nil || out.String() != tc.want {
			t.Errorf("%s\nerror %v, output %q", tc.line, err, out.String())
		}
	}
}

func TestCalledValuesRefused(t *testing.T) {
	for _, tc := range []struct{ line, at, message, hint string }{
		{"print([1, 2][0](3))", "10:7", "[1, 2][0] has type Int, and only a word can be called", ""},
		{"op.size(3)", "10:1", "op.size has type Int, and only a word can be called", ""},
		{"double(2)(3)", "10:1", "double(2) has type Int, and only a word can be called", ""},
		{"let m = {\"a\": double}\nprint(m[\"a\"](3))", "11:7", "m[\"a\"] has type Option<(Int) -> Int>", "take the word out first, as in let f = m[\"a\"] catch ..."},
		{"op.rum(3)", "10:1", "type Op has no field \"rum\"", "did you mean \"run\"?"},
		{"op.run(n: 3)", "10:8", "op.run is a function value, whose type has no parameter names", ""},
		{"op.run(\"a\")", "10:1", "argument 1 of op.run requires type Int, found String", ""},
		{"op.run()", "10:1", "op.run requires 1 argument, found 0", ""},
		{"fs[0](1, 2)", "10:1", "fs[0] requires 1 argument, found 2", ""},
		{"let f = fs[0]\nf()", "11:1", "f requires 1 argument, found 0", ""},
		{"let text = \"a\"\nprint(text.uper(text))", "11:7", "unknown word \"text.uper\"", "did you mean \"text.upper\"?"},
		// A parenthesis that begins a line is a line of its own.
		{"let f = fs[0]\n(3)", "11:2", "this value is not used", ""},
	} {
		var out bytes.Buffer
		err := Run("bad.zhex", calledHead+tc.line+"\n", strings.NewReader(""), &out)
		if err == nil || !strings.Contains(err.Error(), "bad.zhex:"+tc.at+": ") || !strings.Contains(err.Error(), tc.message) || !strings.Contains(err.Error(), tc.hint) {
			t.Errorf("%s: wanted %q at %s, got %v", tc.line, tc.message, tc.at, err)
		}
	}
}

func TestCalledValuesInTools(t *testing.T) {
	info, err := Inspect("app.zhex", calledHead+"print(op.run(4) + fs[0](1))\n", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range []struct {
		column int
		want   string
	}{{10, "op.run: (Int) -> Int"}, {19, "fs: List<(Int) -> Int>"}} {
		if hover, ok := info.HoverAt(10, at.column); !ok || !strings.Contains(hover.Contents, at.want) {
			t.Errorf("column %d: hover %+v, %v", at.column, hover, ok)
		}
	}
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	for _, entry := range []struct{ source, want string }{
		{"word hi(n: Int) -> Int\n    n + 1", ""}, {"let fs = [hi]", ""}, {"fs[0](1)", "2"}, {"let p = (run: hi, n: 1)", ""}, {"p.run(5)", "6"},
	} {
		if value, err := session.Enter(entry.source); err != nil || value != entry.want {
			t.Fatalf("%q: %q, %v", entry.source, value, err)
		}
	}
}
