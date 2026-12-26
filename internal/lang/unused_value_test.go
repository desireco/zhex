package lang

import (
	"strings"
	"testing"
)

// TestUnusedValueRefusesEachExpressionKind pins the expression shapes a
// statement may not compute and throw away: literals, names, field and index
// reads, operators, comparisons, records, collections, partials,
// comprehensions, and flows ending in one of them.
func TestUnusedValueRefusesEachExpressionKind(t *testing.T) {
	for _, tc := range []struct {
		name, source, line string
	}{
		{"int literal", "1\nprint(\"ok\")\n", `bad.zhex:1:1: this value is not used`},
		{"bool literal", "true\nprint(\"ok\")\n", `bad.zhex:1:1: this value is not used`},
		{"string literal", "\"hi\"\nprint(\"ok\")\n", `bad.zhex:1:1: this value is not used`},
		{"name", "let x = 1\nx\nprint(\"ok\")\n", `bad.zhex:2:1: this value is not used`},
		{"field", "type P = record\n    x: Int\nlet p = P(1)\np.x\nprint(\"ok\")\n", `bad.zhex:4:1: this value is not used`},
		{"index", "let xs = [1]\nxs[0]\nprint(\"ok\")\n", `bad.zhex:2:1: this value is not used`},
		{"slice", "let xs = [1]\nxs[0:1]\nprint(\"ok\")\n", `bad.zhex:2:1: this value is not used`},
		{"operator", "let n = 1\nn + 2\nprint(\"ok\")\n", `bad.zhex:2:1: this value is not used`},
		{"comparison", "let n = 1\nn < 2\nprint(\"ok\")\n", `bad.zhex:2:1: this value is not used`},
		{"inline record", "(a: 1, b: 2)\nprint(\"ok\")\n", `bad.zhex:1:1: this value is not used`},
		{"nominal record", "type P = record\n    x: Int\nP(1)\nprint(\"ok\")\n", `bad.zhex:3:1: this value is not used`},
		{"list", "[1, 2]\nprint(\"ok\")\n", `bad.zhex:1:1: this value is not used`},
		{"map", "{\"a\": 1}\nprint(\"ok\")\n", `bad.zhex:1:1: this value is not used`},
		{"partial", "int.to-string(_)\nprint(\"ok\")\n", `bad.zhex:1:1: this value is not used`},
		{"comprehension", "[x for x in [1, 2]]\nprint(\"ok\")\n", `bad.zhex:1:1: this value is not used`},
		{"flow ending in a constructor", "type P = record\n    x: Int\nflow 1\n    P\nprint(\"ok\")\n", `bad.zhex:3:1: this value is not used`},
		{"checked index with try", "let xs = [1]\nxs[0] try\nprint(\"ok\")\n", `bad.zhex:2:1: this value is not used`},
		{"index with catch", "let xs = [1]\nxs[0] catch 0\nprint(\"ok\")\n", `bad.zhex:2:1: this value is not used`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := runError(t, tc.source)
			if !strings.HasPrefix(got, tc.line) {
				t.Fatalf("first line: want prefix %q, got:\n%s", tc.line, got)
			}
			if !strings.Contains(got, "hint: "+unusedBindHint+"\n") {
				t.Fatalf("missing bind hint:\n%s", got)
			}
			if !strings.Contains(got, "learn: https://desireco.github.io/zhex/errors.html#unused-value") {
				t.Fatalf("missing learn line:\n%s", got)
			}
		})
	}
}

// TestUnusedValueCaretSpansWholeExpression pins the caret under the whole
// refused expression, not just its first token.
func TestUnusedValueCaretSpansWholeExpression(t *testing.T) {
	got := runError(t, "let n = 1\nn + 2\nprint(\"ok\")\n")
	if !strings.Contains(got, "\n    n + 2\n    ^^^^^\n") {
		t.Fatalf("caret does not span the whole operator expression:\n%s", got)
	}
	got = runError(t, "let xs = [1]\nxs[0]\nprint(\"ok\")\n")
	if !strings.Contains(got, "\n    xs[0]\n    ^^^^^\n") {
		t.Fatalf("caret does not span the whole index expression:\n%s", got)
	}
	got = runError(t, "type P = record\n    x: Int\nP(1)\nprint(\"ok\")\n")
	if !strings.Contains(got, "\n    P(1)\n    ^^^^\n") {
		t.Fatalf("caret does not span the whole record constructor:\n%s", got)
	}
}

// TestUnusedValueAllowsCallsAndUnitExpressions pins what stays allowed:
// calls whatever they return, calls behind try or catch, Unit expressions
// such as indexed assignment, and pass.
func TestUnusedValueAllowsCallsAndUnitExpressions(t *testing.T) {
	for _, tc := range []struct{ name, source string }{
		{"call returning value", "text.upper(\"x\")\nprint(\"ok\")\n"},
		{"mutation call", "let xs = [1]\nlist.append(xs, 2)\nprint(\"ok\")\n"},
		{"call with try", "let xs = [1]\nlist.append(xs, 2) try\nprint(\"ok\")\n"},
		{"call with catch", "let xs = [1]\nlist.append(xs, 2) catch (xs)\nprint(\"ok\")\n"},
		{"call with catch block", "file.delete(\"/nonexistent/zhex-unused\") catch\n    pass\nprint(\"ok\")\n"},
		{"flow ending in a call", "flow \"x\"\n    text.upper\nprint(\"ok\")\n"},
		{"one-line flow ending in a call", "\"x\" |> text.upper\nprint(\"ok\")\n"},
		{"index write", "let xs = [1]\nxs[0] = 2\nprint(\"ok\")\n"},
		{"pass", "pass\nprint(\"ok\")\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Compile("ok.zhex", tc.source); err != nil {
				t.Fatalf("rejected: %v", err)
			}
		})
	}
}

// TestUnusedValueInWordBodies pins refusal inside a word and the hint that
// names return when the word answers a value of that type.
func TestUnusedValueInWordBodies(t *testing.T) {
	got := runError(t, "word turns(n: Int) -> String\n    if n == 1\n        \"1 turn\"\n    n + \" turns\"\n\nprint(turns(1))\n")
	if !strings.HasPrefix(got, `bad.zhex:3:9: this value is not used`) {
		t.Fatalf("wrong first line:\n%s", got)
	}
	if !strings.Contains(got, "\n            \"1 turn\"\n            ^^^^^^^^\n") {
		t.Fatalf("caret does not span the arm expression:\n%s", got)
	}
	if !strings.Contains(got, "hint: "+unusedReturnHint+"\n") {
		t.Fatalf("missing return hint:\n%s", got)
	}
	// A declared Result word answers its success type too.
	got = runError(t, "word f() -> Result<Int, Error>\n    1 + 1\n    ok(2)\nprint(f() try)\n")
	if !strings.Contains(got, "hint: "+unusedReturnHint+"\n") {
		t.Fatalf("wrong hint for Result word success type:\n%s", got)
	}
	// A word answering a different type gets the bind hint instead.
	got = runError(t, "word f() -> Int\n    \"unused\"\n    2\nprint(f())\n")
	if !strings.Contains(got, "hint: "+unusedBindHint+"\n") {
		t.Fatalf("wrong hint for mismatched word type:\n%s", got)
	}
	// The last line of a value word is its answer and stays allowed.
	if _, err := Compile("ok.zhex", "word f() -> Int\n    1 + 1\nprint(f())\n"); err != nil {
		t.Fatalf("word tail rejected: %v", err)
	}
	// The last line of a -> Unit word is an ordinary line and is refused.
	got = runError(t, "word f() -> Unit\n    1 + 1\nf()\n")
	if !strings.HasPrefix(got, "bad.zhex:2:5: this value is not used") {
		t.Fatalf("Unit word tail not refused:\n%s", got)
	}
}

// TestUnusedValuePlaces pins loops, if and match arms, catch handlers that
// give no value, top-level lines, and bindings.
func TestUnusedValuePlaces(t *testing.T) {
	for _, tc := range []struct {
		name, source, line, hint string
	}{
		{"loop body", "for n in range(0, 2)\n    n + 1\nprint(\"ok\")\n", `bad.zhex:2:5: this value is not used`, unusedBindHint},
		{"while body", "var n = 0\nwhile n < 2\n    \"x\"\n    n = n + 1\nprint(\"ok\")\n", `bad.zhex:3:5: this value is not used`, unusedBindHint},
		{"if arm", "if true\n    \"x\"\nprint(\"ok\")\n", `bad.zhex:2:5: this value is not used`, unusedBindHint},
		{"if else arm", "if false\n    print(\"a\")\nelse\n    1 + 1\nprint(\"ok\")\n", `bad.zhex:4:5: this value is not used`, unusedBindHint},
		{"match arm", "type C = choice\n    A\n    B\nmatch C.A\n    case C.A\n        1 + 1\n    case C.B\n        print(\"b\")\n", `bad.zhex:6:9: this value is not used`, unusedBindHint},
		{"catch handler that gives no value", "word failing() -> Result<Unit, Error>\n    err(error.new(\"x\", \"boom\"))\nfailing() catch\n    1 + 1\n", `bad.zhex:4:5: this value is not used`, unusedBindHint},
		{"top of file", "1 + 1\nprint(\"ok\")\n", `bad.zhex:1:1: this value is not used`, unusedBindHint},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := runError(t, tc.source)
			if !strings.HasPrefix(got, tc.line) {
				t.Fatalf("first line: want prefix %q, got:\n%s", tc.line, got)
			}
			if !strings.Contains(got, "hint: "+tc.hint+"\n") {
				t.Fatalf("wrong hint:\n%s", got)
			}
		})
	}
	// Bindings, collect entries, and word tails use their values and stay allowed.
	for _, source := range []string{
		"let x = 1 + 1\nprint(x)\n",
		"var x = 1\nx = 1 + 1\nprint(x)\n",
		"let xs = collect\n    for n in [0, 1]\n        n + 1\nprint(xs[0])\n",
		"word f() -> List<Int>\n    collect\n        for n in [0, 1]\n            n + 1\nprint(list.length(f()))\n",
	} {
		if _, err := Compile("ok.zhex", source); err != nil {
			t.Fatalf("used value rejected: %v\n%s", err, source)
		}
	}
}

// TestUnusedValueInReplAndDoctest pins that the REPL echo reads the last
// entry's value, an earlier unused line is refused, and a doctest stays
// untouched because its example is echoed.
func TestUnusedValueInReplAndDoctest(t *testing.T) {
	var out strings.Builder
	s := NewSession(strings.NewReader(""), &out, nil, nil)
	if echo, err := s.Enter("1 + 1\n"); err != nil || echo != "2" {
		t.Fatalf("REPL echo: %q, %v", echo, err)
	}
	_, err := s.Enter("1 + 1\nprint(\"x\")\n")
	if err == nil || !strings.Contains(err.Error(), "repl:1:1: this value is not used") {
		t.Fatalf("REPL earlier line: %v", err)
	}
	if err == nil || !strings.Contains(err.Error(), "hint: "+unusedBindHint) {
		t.Fatalf("REPL hint: %v", err)
	}
	if _, err := Compile("ok.zhex", "## > 1 + 1\n## 2\nword f() -> Int\n    1\nprint(f())\n"); err != nil {
		t.Fatalf("doctest file rejected: %v", err)
	}
}

// TestUnusedValueInModulesAndReplUse pins that an imported module is checked
// for unused values too, both on the first run and when the REPL adopts it.
func TestUnusedValueInModulesAndReplUse(t *testing.T) {
	mod := "word f() -> Int\n    1 + 1\n    2\n"
	_, err := CompileModules("main.zhex", "use bad\nprint(bad.f())\n", mapResolver(map[string]string{"bad.zhex": mod}))
	if err == nil || !strings.Contains(err.Error(), "this value is not used") {
		t.Fatalf("module compile: %v", err)
	}
	var out strings.Builder
	s := NewSession(strings.NewReader(""), &out, nil, mapResolver(map[string]string{"bad.zhex": mod}))
	if _, err := s.Enter("use bad\n"); err == nil || !strings.Contains(err.Error(), "this value is not used") {
		t.Fatalf("REPL use: %v", err)
	}
}

// TestUnusedValueInInspectAndReport pins the editor's checked view and the
// JSON report: code, line, column, span, and hint.
func TestUnusedValueInInspectAndReport(t *testing.T) {
	source := "word f(n: Int) -> Int\n    1 + 1\n    n\n"
	_, err := Inspect("/proj/main.zhex", source, nil)
	info, ok := UnwrapDiagnostic(err)
	if !ok {
		t.Fatalf("Inspect did not return a diagnostic: %v", err)
	}
	if info.Code != "unused-value" || info.Line != 2 || info.Column != 5 ||
		info.SpanStartColumn != 5 || info.SpanEndColumn != 10 ||
		info.Hint != unusedReturnHint {
		t.Fatalf("unexpected editor diagnostic: %+v", info)
	}
	report, ok := Report(err)
	if !ok || !strings.Contains(report, `"code":"unused-value"`) ||
		!strings.Contains(report, `"span_start_column":5`) ||
		!strings.Contains(report, `"span_end_column":10`) {
		t.Fatalf("unexpected report: %s", report)
	}
}

// TestUnusedValueDoesNotHideOtherErrors pins that a normal checker error is
// reported instead of an earlier unused value.
func TestUnusedValueDoesNotHideOtherErrors(t *testing.T) {
	got := runError(t, "word f() -> Int\n    1 + 1\n    missing\n")
	if !strings.Contains(got, `unknown name "missing"`) {
		t.Fatalf("unknown name hidden by unused value:\n%s", got)
	}
	got = runError(t, "word f() -> Int\n    1 + 1\n    \"x\"\n")
	if !strings.Contains(got, `word "f" return type is String; declared Int`) {
		t.Fatalf("word result hidden by unused value:\n%s", got)
	}
}
