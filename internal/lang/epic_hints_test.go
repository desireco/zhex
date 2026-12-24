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

func shippedHint(module string) string {
	return "`" + module + "` is a shipped standard module; add `use std/" + module + "`"
}

// Every public word, record, choice, and const of every shipped module,
// written without its import, names the import.
func TestUnimportedStdModuleHints(t *testing.T) {
	modules := StdModuleNames()
	if len(modules) == 0 {
		t.Fatal("no standard modules")
	}
	for _, module := range modules {
		source, _ := StdModule(module)
		parsed, err := parse(source.Path, source.Source)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range parsed.words {
			if strings.HasPrefix(w.name, "_") {
				continue
			}
			name := module + "." + w.name
			assertDiagnostic(t, "print("+name+"())\n", `unknown word "`+name+`"`, shippedHint(module))
		}
		for _, record := range parsed.records {
			if strings.HasPrefix(record.name, "_") {
				continue
			}
			name := module + "." + record.name
			assertDiagnostic(t, "word f(v: List<"+name+">) -> Int\n    1\nprint(1)\n",
				`unknown type "List<`+name+`>"`, shippedHint(module))
		}
	}
}

func TestUnimportedStdModuleHintPaths(t *testing.T) {
	hint := shippedHint("http")
	for _, source := range []string{
		"let r = http.Request(\"GET\", \"u\")\n",
		"let f = http.fetch(_)\n",
		// The return-inference pass reports the same hint.
		"word f(x)\n    http.fetch(x)\nprint(f(1))\n",
	} {
		got := runError(t, source)
		if !strings.Contains(got, "hint: "+hint+"\n") {
			t.Fatalf("want %q for %q, got:\n%s", hint, source, got)
		}
	}
	assertDiagnostic(t, "print(math.limit)\n", `unknown name "math.limit"`, shippedHint("math"))
	// A local value, an imported module, or a closer spelling explains the
	// name better than a missing import.
	assertDiagnostic(t, "let http = 1\nhttp.fetch()\n", `unknown word "http.fetch"`, "")
	assertDiagnostic(t, "word f(http: Int) -> Int\n    http.fetch()\nprint(f(1))\n", `unknown word "http.fetch"`, "")
	assertDiagnostic(t, "use std/math\nprint(math.zzzzzz(1))\n", `unknown word "math.zzzzzz"`, "")
	got := runError(t, "print(jsonrpc.encode(1))\n")
	if !strings.Contains(got, "shipped standard module") && !strings.Contains(got, "did you mean") {
		t.Fatalf("no hint:\n%s", got)
	}
}

func useHint(module string) string {
	return "`" + module + "` is a shipped standard module; write `use std/" + module + "`"
}

// A plain use of a shipped module's name points at the std/ spelling.
func TestPlainUseOfStdNameHints(t *testing.T) {
	missing := func(string) (ModuleSource, bool) { return ModuleSource{}, false }
	for _, module := range StdModuleNames() {
		_, err := CompileModules("t.zhex", "use "+module+"\n", missing)
		if err == nil || !strings.Contains(err.Error(), "hint: "+useHint(module)) {
			t.Fatalf("use %s: %v", module, err)
		}
	}
	// The REPL resolves against the working directory with its own message.
	_, err := NewSession(strings.NewReader(""), &strings.Builder{}, nil, missing).Enter("use http")
	if err == nil || !strings.Contains(err.Error(), "hint: "+useHint("http")) {
		t.Fatalf("repl use http: %v", err)
	}
}
