package lang

import (
	"strings"
	"testing"
)

// assertDiagnostic runs source and requires the stable first line and the
// hint; an empty hint requires that there is none.
func assertDiagnostic(t *testing.T, source, first, hint string) {
	t.Helper()
	got := runError(t, source)
	line, _, _ := strings.Cut(got, "\n")
	if !strings.HasSuffix(line, first) {
		t.Fatalf("first line: want suffix %q, got:\n%s", first, got)
	}
	if hint == "" {
		if strings.Contains(got, "hint:") {
			t.Fatalf("want no hint, got:\n%s", got)
		}
		return
	}
	if !strings.Contains(got, "hint: "+hint+"\n") {
		t.Fatalf("want hint %q, got:\n%s", hint, got)
	}
}

// A declared Result return names the success type a body must end in only
// through ok(...), so the hint names both fixes.
func TestSuccessValueUnderDeclaredResultHints(t *testing.T) {
	const hint = "declare the success type with `-> Int`, or wrap the value with ok(...)"
	assertDiagnostic(t,
		"word f(s: String) -> Result<Int, Error>\n    text.to-int(s) try\n\nprint(f(\"1\") try)\n",
		`word "f" return type is Int; declared Result<Int, Error>`, hint)
	// An omitted annotation elsewhere sends the program through return
	// inference, which reports the same mistake under its own first line.
	const inferred = "word \"f\" declares Result<Int, Error> but ends with Int; declare the success type with `-> Int`, or wrap the value with ok(...)"
	assertDiagnostic(t,
		"word g(x)\n    x + 1\nword f(s: String) -> Result<Int, Error>\n    let n = text.to-int(s) try\n    g(n)\n\nprint(f(\"1\") try)\n",
		"incompatible inferred types", inferred)
	assertDiagnostic(t,
		"word g(x)\n    x + 1\nword f(s: String) -> Result<Int, Error>\n    let n = text.to-int(s) try\n    if n > 0\n        return ok(n)\n    g(n)\n\nprint(f(\"1\") try)\n",
		"incompatible inferred types", inferred)
	// A different type is not this mistake.
	assertDiagnostic(t,
		"word f() -> Result<Int, Error>\n    \"no\"\n\nprint(f() try)\n",
		`word "f" return type is String; declared Result<Int, Error>`, "")
	// Both suggested fixes compile.
	for _, source := range []string{
		"word f(s: String) -> Int\n    text.to-int(s) try\n\nprint(f(\"1\") try)\n",
		"word f(s: String) -> Result<Int, Error>\n    ok(text.to-int(s) try)\n\nprint(f(\"1\") try)\n",
	} {
		if _, err := Compile("t.zhex", source); err != nil {
			t.Fatalf("suggested fix does not compile: %v\n%s", err, source)
		}
	}
}

// return is only available in a word whose result is a Result, so the hint
// names what works where it was written.
func TestEarlyReturnHints(t *testing.T) {
	const first = "return requires the enclosing word's declared Result type"
	assertDiagnostic(t,
		"word f(n: Int) -> Int\n    if n > 0\n        return 1\n    2\n\nprint(f(1))\n",
		first, "end the word with the value instead, using if/else to choose it")
	assertDiagnostic(t,
		"word f(n: Int) -> Unit\n    if n > 0\n        return print(1)\n    print(2)\n\nf(1)\n",
		first, "let the word run to its end instead, using if/else to skip lines")
	assertDiagnostic(t,
		"return 1\n",
		first, "remove `return`; it belongs inside a word with a Result type")
	assertDiagnostic(t,
		"word f(n: Int) -> Result<Int, Error>\n    if n > 0\n        return 1\n    ok(2)\n\nprint(f(1) try)\n",
		first, "wrap the value, as in return ok(value)")
	// The shape the first hint names compiles.
	if _, err := Compile("t.zhex", "word f(n: Int) -> Int\n    if n > 0\n        1\n    else\n        2\n\nprint(f(1))\n"); err != nil {
		t.Fatal(err)
	}
}
