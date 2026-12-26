package lang

import (
	"bytes"
	"strings"
	"testing"
)

// fail(code, message) is the short form of return err(error.new(code,
// message)) (#521): it leaves the enclosing word with that error, at the
// fail call's own place.

func TestFailLeavesWord(t *testing.T) {
	for _, tc := range []struct{ name, source, want string }{
		{"if-arm", "word half(n: Int) -> Int\n" +
			"    if n % 2 != 0\n" +
			"        fail(\"odd\", $\"{n} is odd\")\n" +
			"    n / 2\n\n" +
			"print(half(4) try)\n" +
			"let h = half(3) catch problem\n" +
			"    print(error.code(problem) + \": \" + error.message(problem))\n" +
			"    0\n" +
			"print(h)\n", "2\nodd: 3 is odd\n0\n"},
		{"match-arm", "type Choice = choice\n    Yes(n: Int)\n    No\n\n" +
			"word unwrap(c: Choice) -> Int\n" +
			"    match c\n" +
			"        case Choice.Yes(n)\n            n\n" +
			"        case Choice.No\n            fail(\"no-value\", \"there is no value\")\n\n" +
			"print(unwrap(Choice.Yes(7)) try)\n" +
			"let v = unwrap(Choice.No) catch problem\n" +
			"    print(error.code(problem) + \": \" + error.message(problem))\n" +
			"    -1\n" +
			"print(v)\n", "7\nno-value: there is no value\n-1\n"},
		{"catch-handler", "word double(s: String) -> Int\n" +
			"    let n = text.to-int(s) catch problem\n" +
			"        fail(\"bad-int\", \"not a number: \" + error.message(problem))\n" +
			"    n * 2\n\n" +
			"print(double(\"4\") try)\n" +
			"let d = double(\"x\") catch problem\n" +
			"    print(error.code(problem))\n" +
			"    -1\n" +
			"print(d)\n", "8\nbad-int\n-1\n"},
		{"loop-body", "word count-positive(xs: List<Int>) -> Int\n" +
			"    for x in xs\n" +
			"        if x < 0\n            fail(\"negative\", \"negative item\")\n" +
			"    list.length(xs)\n\n" +
			"print(count-positive([1, 2]) try)\n" +
			"let c = count-positive([1, -2]) catch problem\n" +
			"    print(error.code(problem))\n" +
			"    -1\n" +
			"print(c)\n", "2\nnegative\n-1\n"},
		{"after-loop", "word find(xs: List<Int>, want: Int) -> Int\n" +
			"    for x in xs\n" +
			"        if x == want\n            return x\n" +
			"    fail(\"missing\", \"not in the list\")\n\n" +
			"print(find([1, 2, 3], 2) try)\n" +
			"let f = find([1, 2, 3], 9) catch problem\n" +
			"    print(error.code(problem))\n" +
			"    -1\n" +
			"print(f)\n", "2\nmissing\n-1\n"},
		{"last-line", "word describe(n: Int) -> String\n" +
			"    if n >= 0\n        return \"non-negative\"\n" +
			"    fail(\"negative\", \"n is negative\")\n\n" +
			"print(describe(3) try)\n" +
			"let d = describe(-2) catch problem\n" +
			"    print(error.message(problem))\n" +
			"    \"fallback\"\n" +
			"print(d)\n", "non-negative\nn is negative\nfallback\n"},
		{"defer-runs", "word work(n: Int) -> Int\n" +
			"    defer print(\"cleanup\")\n" +
			"    if n < 0\n        fail(\"neg\", \"must not be negative\")\n" +
			"    n\n\n" +
			"print(work(5) try)\n" +
			"let w = work(-1) catch problem\n" +
			"    print(error.code(problem))\n" +
			"    0\n" +
			"print(w)\n", "cleanup\n5\ncleanup\nneg\n0\n"},
		{"inferred-word", "word half(n)\n" +
			"    if n % 2 != 0\n        fail(\"odd\", \"odd\")\n" +
			"    n / 2\n\n" +
			"print(half(8) try)\n" +
			"let h = half(3) catch problem\n" +
			"    print(error.code(problem))\n" +
			"    0\n" +
			"print(h)\n", "4\nodd\n0\n"},
		{"explicit-result-word", "word check(n: Int) -> Result<Int, Error>\n" +
			"    if n < 0\n        fail(\"neg\", \"negative\")\n" +
			"    ok(n)\n\n" +
			"print(check(4) try)\n" +
			"let c = check(-1) catch problem\n" +
			"    print(error.code(problem))\n" +
			"    0\n" +
			"print(c)\n", "4\nneg\n0\n"},
		{"unit-word", "word check(n: Int) -> Unit\n" +
			"    if n < 0\n        fail(\"neg\", \"negative\")\n" +
			"    print(\"ok\")\n\n" +
			"check(1) try\n" +
			"check(-1) catch problem\n    print(error.code(problem))\n", "ok\nneg\n"},
		{"flow-step", "word f() -> Int\n" +
			"    flow \"bad-code\"\n        fail \"the message\"\n    0\n\n" +
			"let v = f() catch problem\n    print(error.code(problem) + \": \" + error.message(problem))\n    -1\nprint(v)\n", "bad-code: the message\n-1\n"},
		{"short-form", "word half(n: Int) -> Int\n" +
			"    if n % 2 != 0\n        fail \"odd\", \"odd\"\n" +
			"    n / 2\n\n" +
			"print(half(4) try)\n" +
			"let h = half(3) catch problem\n    print(error.code(problem))\n    0\nprint(h)\n", "2\nodd\n0\n"},
		{"dead-line-after-fail", "word f() -> Int\n" +
			"    fail(\"stop\", \"stopped here\")\n" +
			"    print(\"never\")\n    3\n\n" +
			"let v = f() catch problem\n" +
			"    print(error.code(problem))\n" +
			"    0\n" +
			"print(v)\n", "stop\n0\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := runProgram(t, tc.source); got != tc.want {
				t.Fatalf("output = %q, want %q\nsource:\n%s", got, tc.want, tc.source)
			}
		})
	}
}

// The error fail produces is the long form's error, placed at the fail call.
func TestFailErrorMatchesLongForm(t *testing.T) {
	show := "word half(n: Int) -> Int\n" +
		"    if n % 2 != 0\n" +
		"        ERR_LINE\n" +
		"    n / 2\n\n" +
		"let h = half(3) catch problem\n" +
		"    print(error.code(problem))\n" +
		"    print(error.message(problem))\n" +
		"    print(error.operation(problem))\n" +
		"    print(error.file(problem) + \":\" + error.line(problem) + \":\" + error.column(problem))\n" +
		"    0\n" +
		"print(h)\n"
	short := strings.Replace(show, "ERR_LINE", "fail(\"odd\", $\"{n} is odd\")", 1)
	long := strings.Replace(show, "ERR_LINE", "return err(error.new(\"odd\", $\"{n} is odd\"))", 1)
	if got, want := runProgram(t, short), "odd\n3 is odd\nerror.new\nreturn.zhex:3:9\n0\n"; got != want {
		t.Fatalf("fail:\n got %q\nwant %q", got, want)
	}
	if got, want := runProgram(t, long), "odd\n3 is odd\nerror.new\nreturn.zhex:3:20\n0\n"; got != want {
		t.Fatalf("long form:\n got %q\nwant %q", got, want)
	}
}

// At the top level fail is an unhandled error: earlier output stands, the
// rest never runs, and the run reports the error at the fail call.
func TestFailAtTopLevel(t *testing.T) {
	for _, tc := range []struct{ name, source, out, first string }{
		{"plain", "print(\"before\")\nfail(\"top\", \"top-level failure\")\nprint(\"after\")\n", "before\n", "top.zhex:2:1: top-level failure"},
		{"in-if", "print(\"before\")\nif true\n    fail(\"top\", \"top-level failure\")\nprint(\"after\")\n", "before\n", "top.zhex:3:5: top-level failure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			err := Run("top.zhex", tc.source, strings.NewReader(""), &out)
			if err == nil {
				t.Fatalf("run succeeded, want the fail error; output %q", out.String())
			}
			if got := out.String(); got != tc.out {
				t.Fatalf("output = %q, want %q", got, tc.out)
			}
			line, _, _ := strings.Cut(err.Error(), "\n")
			if line != tc.first {
				t.Fatalf("first line = %q, want %q\nfull error:\n%s", line, tc.first, err)
			}
			if strings.Contains(err.Error(), "learn:") {
				t.Fatalf("an application code renders no learn line:\n%s", err)
			}
		})
	}
}

// A REPL entry's fail is that entry's unhandled error; the session carries
// on, and a word whose body fails keeps its fallible signature.
func TestFailInSession(t *testing.T) {
	var out bytes.Buffer
	s := NewSession(strings.NewReader(""), &out, nil, nil)
	if _, err := s.Enter("fail(\"top\", \"entry failure\")\n"); err == nil || !strings.Contains(err.Error(), "entry failure") {
		t.Fatalf("top-level entry fail: %v", err)
	}
	if _, err := s.Enter("word half(n: Int) -> Int\n    if n % 2 != 0\n        fail(\"odd\", \"odd\")\n    n / 2\n"); err != nil {
		t.Fatalf("define half: %v", err)
	}
	if _, err := s.Enter("let h = half(3) catch problem\n    print(error.code(problem))\n    0\n"); err != nil {
		t.Fatalf("caught fail entry: %v", err)
	}
	if _, err := s.Enter("print(\"after\")\n"); err != nil {
		t.Fatalf("session after fail: %v", err)
	}
	if out.String() != "odd\nafter\n" {
		t.Fatalf("session output = %q, want the caught code then the after line", out.String())
	}
}

func TestFailMisuse(t *testing.T) {
	const collectHint = "handle the failure with a value here, or move the fail out of the collect block"
	for _, tc := range []struct{ name, source, message, hint string }{
		{"collect", "word f() -> List<Int>\n    let xs = collect\n        fail(\"x\", \"y\")\n    xs\n\nprint(f())\n",
			"fail cannot leave a word from inside collect", collectHint},
		{"collect-catch", "word f() -> Int\n    let xs = collect\n        text.to-int(\"x\") catch\n            fail(\"x\", \"y\")\n    list.length(xs)\n\nprint(f())\n",
			"fail cannot leave a word from inside collect", collectHint},
		{"defer", "word f() -> Int\n    defer fail(\"x\", \"y\")\n    1\n\nprint(f())\n",
			"fail is not allowed inside a defer", "let the deferred call finish normally"},
		{"defer-catch", "word f(s: String) -> Int\n    defer text.to-int(s) catch\n        fail(\"x\", \"y\")\n    1\n\nprint(f(\"1\"))\n",
			"fail is not allowed inside a defer", "let the deferred call finish normally"},
		{"one-argument", "word f() -> Int\n    fail(\"only\")\n    1\n\nprint(f())\n",
			"fail requires 2 arguments, found 1", ""},
		{"three-arguments", "fail(\"a\", \"b\", \"c\")\n",
			"fail requires 2 arguments, found 3", ""},
		{"int-message", "word f() -> Int\n    fail(\"x\", 42)\n    1\n\nprint(f())\n",
			"argument 2 of fail requires type String, found Int", ""},
		{"int-code", "word f() -> Int\n    fail(42, \"y\")\n    1\n\nprint(f())\n",
			"argument 1 of fail requires type String, found Int", ""},
		{"own-word", "word fail(code: String, message: String) -> Unit\n    print(message)\n",
			`word "fail" is already defined`, ""},
		{"partial", "word f() -> Int\n    let g = fail(_, \"boom\")\n    1\n\nprint(f())\n",
			"fail cannot be partially applied", ""},
		{"unhandled-inferred", "word half(n)\n    if n % 2 != 0\n        fail(\"odd\", \"odd\")\n    n / 2\n\nhalf(8)\n",
			"Result must be handled or propagated", "use try or catch"},
		{"unhandled-declared", "word half(n: Int) -> Int\n    if n % 2 != 0\n        fail(\"odd\", \"odd\")\n    n / 2\n\nhalf(8)\n",
			"Result must be handled or propagated", "use try or catch"},
		{"line-after-fail-checked", "word f() -> Int\n    fail(\"x\", \"y\")\n    \"no\"\n\nprint(f())\n",
			"word \"f\" return type is String; declared Int", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertDiagnostic(t, tc.source, tc.message, tc.hint)
		})
	}
}
