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
