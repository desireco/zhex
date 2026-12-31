package lang

import (
	"strings"
	"testing"
)

func runError(t *testing.T, source string) string {
	t.Helper()
	err := Run("bad.zhex", source, strings.NewReader(""), &strings.Builder{})
	if err == nil {
		t.Fatal("expected an error")
	}
	return err.Error()
}

func TestDiagnosticsShowExcerptCaretAndHyphenHint(t *testing.T) {
	got := runError(t, "let a = 3\nlet b = 4\nprint(a-b)\n")
	if !strings.HasPrefix(got, `bad.zhex:3:7: unknown name "a-b"`) {
		t.Fatalf("first line changed: %q", got)
	}
	if !strings.Contains(got, "\n    print(a-b)\n") {
		t.Fatalf("missing excerpt: %q", got)
	}
	if !strings.Contains(got, "\n          ^^^\nhint:") {
		t.Fatalf("caret does not span a-b: %q", got)
	}
	if !strings.Contains(got, `hint: "a-b" is one name`) || !strings.Contains(got, `write "a - b" with spaces`) {
		t.Fatalf("missing hyphen hint: %q", got)
	}
}

// TestDiagnosticsEndWithLearnURL pins the additive learn line: every text
// diagnostic for a catalog code ends with its errors-page URL after the
// hint, and an application error.new code renders none.
func TestDiagnosticsEndWithLearnURL(t *testing.T) {
	const base = "https://desireco.github.io/zhex/errors.html"
	for _, tc := range []struct{ name, source, code string }{
		{"checker", "print(a-b)\n", "unknown-name"},
		{"runtime", "print(1 / 0)\n", "division-zero"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := runError(t, tc.source)
			if !strings.HasSuffix(got, "\nlearn: "+base+"#"+tc.code) {
				t.Fatalf("missing learn line: %q", got)
			}
		})
	}
	checker := runError(t, "print(a-b)\n")
	if hint, learn := strings.Index(checker, "\nhint: "), strings.Index(checker, "\nlearn: "); learn < hint {
		t.Fatalf("learn line must follow the hint: %q", checker)
	}
	app := runError(t, "word failing() -> Result<Int, Error>\n    return err(error.new(\"app-code\", \"boom\"))\nlet n = failing() try\nprint(n)\n")
	if !strings.HasPrefix(app, "bad.zhex:2:16: boom") || strings.Contains(app, "learn:") {
		t.Fatalf("application code must render no learn line: %q", app)
	}
}

func TestDiagnosticsSuggestCloseNamesAndWords(t *testing.T) {
	if got := runError(t, "let fibo = 3\nprint(fib)\n"); !strings.Contains(got, `did you mean "fibo"?`) {
		t.Fatalf("missing name suggestion: %q", got)
	}
	if got := runError(t, "prnt(\"x\")\n"); !strings.Contains(got, `did you mean "print"?`) {
		t.Fatalf("missing word suggestion: %q", got)
	}
}

// The #316 retirement: the stack vocabulary fails the ordinary unknown
// checks with stable first lines — there is no replacement word, so no
// did-you-mean names one.
func TestDiagnosticsForRetiredStackVocabulary(t *testing.T) {
	if got := runError(t, "let xs = [1]\nprint(stack.pop(xs))\n"); !strings.HasPrefix(got, `bad.zhex:2:7: unknown word "stack.pop"`) {
		t.Fatalf("first line changed: %q", got)
	}
	if got := runError(t, "let s: Stack<Int> = [1]\nprint(1)\n"); !strings.HasPrefix(got, `bad.zhex:1:1: unknown type "Stack<Int>"`) {
		t.Fatalf("first line changed: %q", got)
	}
}

// Newline, indent, dedent, and end-of-file tokens carry empty text, so the
// found side of an expected-message names them plainly instead of printing
// found "".
func TestDiagnosticsNameEndOfLineAndEndOfFile(t *testing.T) {
	for _, tc := range []struct {
		name, source, want string
	}{
		{"newline after binding", "let x =\n", `bad.zhex:1:8: expected an expression, found "end of line"`},
		{"newline instead of a name", "let\nx = 1\n", `expected name, found "end of line"`},
		{"newline instead of =", "let x\n1\n", `expected =, found "end of line"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := runError(t, tc.source)
			if !strings.Contains(got, tc.want) {
				t.Fatalf("wanted %q, got %q", tc.want, got)
			}
			if strings.Contains(got, `found ""`) {
				t.Fatalf("empty found text leaked: %q", got)
			}
		})
	}
	// The lexer ends every line with a newline token, so the eof, indent,
	// and dedent renderings are pinned at the mapping itself.
	for _, tc := range []struct {
		kind, want string
	}{
		{"newline", "end of line"},
		{"indent", "end of line"},
		{"dedent", "end of line"},
		{"eof", "end of file"},
	} {
		if got := foundText(token{kind: tc.kind}); got != tc.want {
			t.Fatalf("foundText(%q) = %q, want %q", tc.kind, got, tc.want)
		}
	}
	if got := foundText(token{kind: "name", text: "range"}); got != "range" {
		t.Fatalf("named tokens keep their text: %q", got)
	}
}

func TestDiagnosticsSuggestTryForResultOperands(t *testing.T) {
	got := runError(t, "let n = text.to-int(\"1\") try\nprint(n + text.to-int(\"2\"))\n")
	if !strings.Contains(got, "incompatible operand types Int and Result<Int, Error>") {
		t.Fatalf("wrong diagnostic: %q", got)
	}
	if !strings.Contains(got, "add postfix try") {
		t.Fatalf("missing try hint: %q", got)
	}
	// Every Result type earns the hint, whatever operation produced it.
	for _, source := range []string{"print(file.open(\"x\"))\n", "print(console.arg(0))\n"} {
		if got := runError(t, source); !strings.Contains(got, "add postfix try") {
			t.Fatalf("missing try hint for %q: %q", source, got)
		}
	}
}

// TestEveryResultTypeUnwrapsRendersAndHints pins the one Result mapping from
// three sides: resultInner maps each Result const to its success type,
// postfix try accepts it, traceValue renders it, and the try hint fires —
// a new const inherits all three by construction and cannot skip an arm.
func TestEveryResultTypeUnwrapsRendersAndHints(t *testing.T) {
	for _, tc := range []struct {
		typ      valueType
		producer string // empty when no host word returns the type yet
		inner    valueType
	}{
		{intResultType, "", intType},
		{stringResultType, "let x = read-line(\"\") try\n", stringType},
		{intParseResultType, "let x = text.to-int(\"1\") try\n", intType},
		{stringBufferResultType, "let x = buffer.line(buffer.new(), 0) try\n", stringType},
		{bufferBufferResultType, "let x = buffer.set-line(buffer.new(), 0, \"a\") try\n", bufferType},
		{stringFileResultType, "let x = file.read(\"/x\") try\n", stringType},
		{fileResultType, "let x = file.open(\"/x\") try\n", fileType},
	} {
		t.Run(string(tc.typ), func(t *testing.T) {
			if inner, ok := resultInner(tc.typ); !ok || inner != tc.inner {
				t.Fatalf("resultInner(%s) = (%s, %v), want (%s, true)", tc.typ, inner, ok, tc.inner)
			}
			if tryHint(tc.typ) == "" {
				t.Fatalf("try hint must fire for %s", tc.typ)
			}
			success := value{}
			switch tc.inner {
			case bufferType:
				success = bufferVal(&bufferValue{})
			case fileType:
				success = fileVal(&fileValue{})
			}
			if got := traceValue(resultVal(&inputResult{value: success}), tc.typ); !strings.HasPrefix(got, "ok(") {
				t.Fatalf("success render for %s: %q", tc.typ, got)
			}
			failure := resultVal(&inputResult{err: errorAt(position{}, CodeUnsupportedCode, "boom")})
			if got := traceValue(failure, tc.typ); got != `err("boom")` {
				t.Fatalf("failure render for %s: %q", tc.typ, got)
			}
			if tc.producer != "" {
				if _, err := Compile("ok.zhex", tc.producer); err != nil {
					t.Fatalf("try must accept %s: %v", tc.typ, err)
				}
			}
		})
	}
}

// TestProvenanceNarration pins the "; <name> comes from <origin>" suffix:
// when the checker knows where a mismatched value was defined, the message
// says so. Direct calls keep the origin on-screen, so no narration.
func TestProvenanceNarration(t *testing.T) {
	cases := []struct {
		name   string
		source string
		prefix string
	}{
		{"word result", "word double(n: Int) -> Int\n    n + n\nlet d = double(2)\nprint(d + true)\n",
			`bad.zhex:4:9: operator "+" has incompatible operand types Int and Bool; d comes from double`},
		{"assignment", "let m = text.length(\"text\")\nvar a = \"hi\"\na = m\n", `bad.zhex:3:1: assignment type Int does not match String; m comes from text.length`},
		{"argument", "let m = text.length(\"text\")\nprint(text.upper(m))\n", `bad.zhex:2:7: argument 1 of text.upper requires type String, found Int; m comes from text.length`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := runError(t, tc.source)
			if !strings.HasPrefix(got, tc.prefix) {
				t.Fatalf("missing narration: %q", got)
			}
		})
	}
	if got := runError(t, "print(text.to-int(\"1\") + 2)\n"); strings.Contains(got, "comes from") {
		t.Fatalf("direct call must not narrate: %q", got)
	}
	// Assignment refreshes the origin: narration tracks the CURRENT value.
	if got := runError(t, "var a = read-line(\"x\") try\na = \"hello\"\nprint(a == 1)\n"); strings.Contains(got, "comes from") {
		t.Fatalf("reassigned-to-literal must not narrate: %q", got)
	}
	if got := runError(t, "word double(n: Int) -> Int\n    n + n\nvar a = double(2)\na = text.to-int(\"2\") try\nprint(a == \"x\")\n"); !strings.Contains(got, "a comes from text.to-int") {
		t.Fatalf("reassignment must narrate the new origin: %q", got)
	}
}
func TestRuntimeDiagnosticsShowExcerpt(t *testing.T) {
	got := runError(t, "print(1 / 0)\n")
	if !strings.HasPrefix(got, "bad.zhex:1:") || !strings.Contains(got, "division or remainder by zero") {
		t.Fatalf("wrong runtime diagnostic: %q", got)
	}
	if !strings.Contains(got, "\n    print(1 / 0)\n") || !strings.Contains(got, "^") {
		t.Fatalf("missing excerpt or caret: %q", got)
	}
}

// TestCaretSpansWholeExpressions pins the multi-caret rungs: the caret
// underlines the whole offending expression while the first line keeps
// reporting the start column.
func TestCaretSpansWholeExpressions(t *testing.T) {
	cases := []struct {
		name                string
		source              string
		wantFirstLinePrefix string
		wantCaretLine       string
	}{
		{"binary", "print(1 - \"a\")\n",
			`bad.zhex:1:9: operator "-" has incompatible operand types Int and String`,
			"\n          ^^^^^^^"},
		{"argument", "print(int.to-string(\"x\"))\n",
			`bad.zhex:1:7: argument 1 of int.to-string requires type Int, found String`,
			"\n                        ^^^"},
		{"unary", "print(not 1)\n",
			`bad.zhex:1:7: operator "not" requires type Bool, found Int`,
			"\n          ^^^^^"},
		{"condition", "if read-line(\"x\")\n    print(1)\n",
			`bad.zhex:1:4: condition must have type Bool, found Result<String, Error>`,
			"\n       ^^^^^^^^^^^^^^"},
		{"try input", "let x = 1 try\nprint(x)\n",
			`bad.zhex:1:11: try requires a Result, found Int`,
			"\n            ^^^^^"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := runError(t, tc.source)
			if !strings.HasPrefix(got, tc.wantFirstLinePrefix) {
				t.Fatalf("first line changed: %q", got)
			}
			if !strings.Contains(got, tc.wantCaretLine+"\nhint:") && !strings.Contains(got, tc.wantCaretLine+"\nlearn:") && !strings.HasSuffix(got, tc.wantCaretLine) {
				t.Fatalf("missing caret rung %q: %q", tc.wantCaretLine, got)
			}
		})
	}
}

// TestStringContextStaysStrictBeyondInt pins the boundary of the
// string-context Int exception: Bool, collections, and String-required word
// arguments keep their exact diagnostics in the same positions.
func TestStringContextStaysStrictBeyondInt(t *testing.T) {
	cases := []struct{ name, source, want string }{
		{"text plus bool", "print(\"a\" + true)\n", `bad.zhex:1:11: operator "+" has incompatible operand types String and Bool`},
		{"bool plus text", "print(true + \"a\")\n", `bad.zhex:1:12: operator "+" has incompatible operand types Bool and String`},
		{"bool plus bool", "print(true + true)\n", `bad.zhex:1:12: addition requires type Int or String`},
		{"list plus text", "print([1] + \"a\")\n", `bad.zhex:1:11: operator "+" has incompatible operand types List<Int> and String`},
		{"result operand still strict", "print(text.to-int(\"1\") + 2)\n", `bad.zhex:1:24: operator "+" has incompatible operand types Result<Int, Error> and Int`},
		{"print still rejects List<Int>", "print([1, 2])\n", `bad.zhex:1:1: print does not support type List<Int>`},
		{"word argument still requires String", "word greet(name: String) -> String\n    name\nprint greet(7)\n", `bad.zhex:3:7: argument 1 of greet requires type String, found Int`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runError(t, tc.source); !strings.HasPrefix(got, tc.want) {
				t.Fatalf("got %q, want prefix %q", got, tc.want)
			}
		})
	}
}

func TestResultTypeParsingHandlesNestedGenericCommas(t *testing.T) {
	typ := valueType("Result<Map<String, Int>, Error>")
	if inner, ok := resultInner(typ); !ok || inner != "Map<String, Int>" {
		t.Fatalf("inner %q, ok %t", inner, ok)
	}
	if family := resultFamily(typ); family != "Error" {
		t.Fatalf("family %q", family)
	}
}

func TestUnknownPrintNameSuggestsCallSyntax(t *testing.T) {
	got := runError(t, "print1+1\n")
	if !strings.HasPrefix(got, `bad.zhex:1:1: unknown name "print1"`) || !strings.Contains(got, "write print(expression)") {
		t.Fatalf("missing call syntax hint: %s", got)
	}
}

func TestBareCallsAndRequiredArguments(t *testing.T) {
	var out strings.Builder
	source := "word bye() -> Unit\n    print(1)\nbye()\nprint 1 + 1\n"
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil || out.String() != "1\n2\n" {
		t.Fatalf("output %q error %v", out.String(), err)
	}
	for _, source := range []string{"word greet(name: String) -> Unit\n    print(name)\ngreet()\n", "text.lower()\n"} {
		if got := runError(t, source); !strings.Contains(got, "requires 1 argument") {
			t.Errorf("unexpected diagnostic: %s", got)
		}
	}
	if _, err := Compile("test.zhex", "instant.now()\n"); err != nil {
		t.Fatal(err)
	}
}

func TestBareNamesNeverSuggestThemselves(t *testing.T) {
	for _, tc := range []struct{ source, name string }{
		{"type Config = record\n    n: Int\nConfig\n", "Config"},
		{"file.stream\n", "file.stream"},
	} {
		got := runError(t, tc.source)
		if strings.Contains(got, `did you mean "`+tc.name+`"`) {
			t.Errorf("self-suggestion: %s", got)
		}
	}
}
