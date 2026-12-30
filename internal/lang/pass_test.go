package lang

import (
	"bytes"
	"strings"
	"testing"
)

// pass does nothing (#398); ok() is success without a value.

func TestPassEverywhereAStatementIs(t *testing.T) {
	source := `type C = choice
    A
    B

word nothing()
    pass

word declared() -> Unit
    pass

word go(n: Int, c: C) -> Unit
    if n > 0
        pass
    elif n < 0
        pass
    else
        print("zero")
    match c
        case C.A
            pass
        case C.B
            print("b")
    for i in range(0, 2)
        pass
    for x in [1]
        pass
    var i = 0
    while i < 0
        pass
    file.delete("/nonexistent/zhex-pass") catch
        pass
    print(n)

if true
    pass
pass
nothing()
declared()
go(1, C.A)
go(0, C.B)
`
	if got := runProgram(t, source); got != "1\nzero\nb\n0\n" {
		t.Fatalf("output = %q", got)
	}
}

func TestOkWithoutValue(t *testing.T) {
	for _, tc := range []struct{ name, source, want string }{
		{"declared", "word f(n: Int) -> Result<Unit, Error>\n    if n > 0\n        return ok()\n    print(n)\n    ok()\n\nf(1) try\nf(0) try\n", "0\n"},
		{"inferred-fallible", "word f(s: String) -> Unit\n    let n = text.to-int(s) try\n    if n > 0\n        return ok()\n    print(n)\n    ok()\n\nf(\"1\") try\nf(\"0\") try\n", "0\n"},
		{"catch", "word f() -> Result<Unit, Error>\n    ok()\n\nf() catch\n    print(\"no\")\nprint(1)\n", "1\n"},
		{"unit-tail-err", "word f(s: String) -> Unit\n    let _n = text.to-int(s) try\n    err(error.new(\"x\", \"boom\", {}))\n\nf(\"1\") catch\n    print(\"caught\")\n", "caught\n"},
		{"unit-arm-err", "word f(s: String) -> Unit\n    let n = text.to-int(s) try\n    if n > 0\n        err(error.new(\"x\", \"boom\", {}))\n    else\n        ok()\n\nf(\"1\") catch\n    print(\"caught\")\nf(\"0\") catch\n    print(\"wrong\")\n", "caught\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := runProgram(t, tc.source); got != tc.want {
				t.Fatalf("output = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPassMisuse(t *testing.T) {
	const value = "`pass` does nothing and gives no value; end this branch with a value of type Int"
	for _, tc := range []struct{ name, source, message, hint string }{
		{"if-arm", "word f(b: Bool) -> Int\n    if b\n        1\n    else\n        pass\n\nprint(f(true))\n", "branch result types must match: Int and Unit", value},
		{"binding", "let x = if true\n    pass\nelse\n    2\nprint(x)\n", "branch result types must match: Unit and Int", value},
		{"match-arm", "word f(o: Option<Int>) -> Int\n    match o\n        case Option.Some(n)\n            n\n        case Option.None\n            pass\n\nprint(f(Option.None))\n", "match case result types must match: Int and Unit", value},
		{"catch", "let x = text.to-int(\"1\") catch\n    pass\nprint(x)\n", "catch fallback must have type Int, found Unit", value},
		{"body", "word f() -> Int\n    pass\n\nprint(f())\n", `word "f" return type is Unit; declared Int`, value},
		{"inferred-arm", "word f(b: Bool)\n    if b\n        1\n    else\n        pass\n\nprint(f(true))\n", "incompatible inferred types: Int at line 3 and Unit at line 5", value},
		{"expression", "let x = pass\n", `expected an expression, found "pass"`, "`pass` is a statement and gives no value; write a value here"},
		{"argument", "print(pass)\n", `expected an expression, found "pass"`, "`pass` is a statement and gives no value; write a value here"},
		{"collect", "let xs: List<Int> = collect\n    pass\n", "collect entries must be expressions, not statements", "leave the entry out; an `if` without `else` adds nothing when its condition is false"},
		{"name", "let pass = 1\n", `expected a name, found keyword "pass"`, `"pass" is a keyword; take another name`},
		{"word-name", "word pass()\n    1\n", `expected a name, found keyword "pass"`, `"pass" is a keyword; take another name`},
		{"flow-step", "[1] |> pass\n", `expected a name, found keyword "pass"`, `"pass" is a keyword; take another name`},
		{"ok-missing", "word f() -> Result<Int, Error>\n    ok()\n\nprint(f() try)\n", `ok() has no value; word "f" returns Result<Int, Error>`, "pass the success value, as in ok(value) with a value of type Int"},
		{"ok-pure", "word f() -> Unit\n    ok()\n", "ok requires a Result-returning word", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertDiagnostic(t, tc.source, tc.message, tc.hint)
		})
	}
}

func TestPassInRepl(t *testing.T) {
	var out bytes.Buffer
	s := NewSession(strings.NewReader(""), &out, nil, nil)
	echo, err := s.Enter("pass\n")
	if err != nil || echo != "" || out.Len() != 0 {
		t.Fatalf("pass: %q %q %v", echo, out.String(), err)
	}
	if _, err := s.Enter("return\n"); err == nil || !strings.Contains(err.Error(), "return is only allowed inside a word") {
		t.Fatalf("return at the prompt: %v", err)
	}
}
