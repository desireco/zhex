package lang

import (
	"bytes"
	"strings"
	"testing"
)

// return leaves any word early (#406, settling #317); the last line stays
// the normal way to give a result.

func runProgram(t *testing.T, source string) string {
	t.Helper()
	var out bytes.Buffer
	if err := Run("return.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatalf("run: %v\n%s", err, source)
	}
	return out.String()
}

func TestEarlyReturn(t *testing.T) {
	for _, tc := range []struct{ name, source, want string }{
		{"declared", "word sign(n: Int) -> Int\n    if n < 0\n        return -1\n    if n == 0\n        return 0\n    1\n\nprint(sign(-4))\nprint(sign(0))\nprint(sign(9))\n", "-1\n0\n1\n"},
		{"inferred", "word sign(n)\n    if n < 0\n        return \"neg\"\n    \"pos\"\n\nprint(sign(-4))\nprint(sign(9))\n", "neg\npos\n"},
		{"last-line", "word two() -> Int\n    return 2\n\nprint(two())\n", "2\n"},
		{"bare-declared", "word show(n: Int) -> Unit\n    if n > 0\n        return\n    print(n)\n\nshow(1)\nshow(-1)\n", "-1\n"},
		{"bare-inferred", "word show(n: Int)\n    if n > 0\n        return\n    print(n)\n\nshow(1)\nshow(-1)\n", "-1\n"},
		{"bare-last-line", "word show()\n    print(1)\n    return\n\nshow()\n", "1\n"},
		{"both-arms", "word pick(b: Bool)\n    if b\n        return 1\n    else\n        return 2\n\nprint(pick(true) + pick(false))\n", "3\n"},
		{"nested-loops", "word find(want: Int) -> Int\n    for a in range(0, 10)\n        var b = 0\n        while b < 10\n            if a * b == want\n                return a * 10 + b\n            b = b + 1\n    -1\n\nprint(find(12))\nprint(find(97))\n", "26\n-1\n"},
		{"guard-release", "word first(xs: List<Int>) -> Int\n    for x in xs\n        if x > 1\n            return x\n    0\n\nlet xs = [1, 2, 3]\nprint(first(xs))\nlist.append(xs, 4)\nlet m = {\"a\": 1}\nword key(m: Map<String, Int>) -> String\n    for k, v in m\n        return k\n    \"\"\nprint(key(m))\nmap.put(m, \"b\", 2)\nprint(list.length(xs))\n", "2\na\n4\n"},
		{"value-while-guarded", "word grow(xs: List<Int>) -> Int\n    for x in xs\n        return list.length(xs) + x\n    0\n\nprint(grow([5, 6]))\n", "7\n"},
		{"try-in-return-value", "word parse(xs: List<String>) -> Int\n    for x in xs\n        return text.to-int(x) try\n    0\n\nlet xs = [\"4\"]\nprint(parse(xs) try)\nlist.append(xs, \"5\")\nprint(list.length(xs))\n", "4\n2\n"},
		{"match", "type Shape = choice\n    Square(side: Int)\n    Dot\n\nword area(s: Shape)\n    match s\n        case Shape.Square(n)\n            return n * n\n        case Shape.Dot\n            pass\n    0\n\nprint(area(Shape.Square(3)))\nprint(area(Shape.Dot))\n", "9\n0\n"},
		{"match-all-arms", "word name(o: Option<Int>) -> String\n    match o\n        case Option.Some(n)\n            return \"some\"\n        case Option.None\n            return \"none\"\n\nprint(name(Option.Some(1)))\nprint(name(Option.None))\n", "some\nnone\n"},
		{"catch", "word double(s: String) -> Int\n    let n = text.to-int(s) catch\n        return -1\n    n * 2\n\nprint(double(\"4\"))\nprint(double(\"x\"))\n", "8\n-1\n"},
		{"catch-unit", "word show(s: String)\n    let n = text.to-int(s) catch\n        print(\"bad\")\n        return\n    print(n)\n\nshow(\"4\")\nshow(\"x\")\n", "4\nbad\n"},
		{"defer", "word work(n: Int) -> Int\n    var seen = 1\n    defer print(\"first\")\n    defer print(\"second\")\n    if n > 0\n        defer print(\"inner\")\n        return n + seen\n    0\n\nprint(work(2))\n", "inner\nsecond\nfirst\n3\n"},
		{"defer-after-value", "word work() -> Int\n    let xs = [1]\n    defer list.append(xs, 2)\n    return list.length(xs)\n\nprint(work())\n", "1\n"},
		{"recursive", "word count(n)\n    if n == 0\n        return 0\n    count(n - 1) + 1\n\nprint(count(5))\n", "5\n"},
		{"mutual", "word even(n: Int)\n    if n == 0\n        return true\n    odd(n - 1)\n\nword odd(n: Int)\n    if n == 0\n        return false\n    even(n - 1)\n\nprint(even(4))\nprint(odd(4))\n", "true\nfalse\n"},
		{"fallible-success-and-err", "word half(n: Int) -> Int\n    if n == 0\n        return 0\n    if n % 2 == 1\n        return err(error.new(\"odd\", \"odd number\", {}))\n    return ok(n / 2)\n\nprint(half(0) try)\nprint(half(8) try)\nprint(half(3) catch -1)\n", "0\n4\n-1\n"},
		{"fallible-plain-return", "word f(s: String) -> Int\n    let n = text.to-int(s) try\n    if n > 0\n        return 5\n    n\n\nprint(f(\"1\") try)\nprint(f(\"-2\") try)\n", "5\n-2\n"},
		{"fallible-unit", "word f(s: String) -> Unit\n    let n = text.to-int(s) try\n    if n > 0\n        return\n    print(n)\n\nf(\"1\") try\nf(\"-2\") try\n", "-2\n"},
		{"empty-list", "word f(n: Int) -> List<Int>\n    if n > 0\n        return []\n    [n]\n\nprint(list.length(f(1)) + list.length(f(0)))\n", "1\n"},
		{"inferred-param", "word f(x, y) -> Int\n    if x > 0\n        return y\n    0\n\nprint(f(1, 7))\n", "7\n"},
		{"dead-code", "word f() -> Int\n    return 1\n    print(\"never\")\n    2\n\nprint(f())\n", "1\n"},
		{"flow", "word f(n: Int) -> String\n    return n |> int.to-string\n\nprint(f(3))\n", "3\n"},
		{"main", "word main()\n    for i in range(0, 3)\n        if i == 1\n            return\n        print(i)\n", "0\n"},
		{"binding-arm", "word f(n: Int) -> Int\n    let v = if n > 0\n        return 100\n    else\n        n\n    v + 1\n\nprint(f(1))\nprint(f(-1))\n", "100\n0\n"},
		{"while-true-declared", "word first() -> Int\n    var n = 0\n    while true\n        n = n + 1\n        if n > 3\n            return n\n\nprint(first())\n", "4\n"},
		{"while-true-inferred", "word first(n: Int)\n    var i = 0\n    while true\n        i = i + 1\n        if i > n\n            return i\n\nprint(first(2))\n", "3\n"},
		{"while-true-inner-break", "word first() -> Int\n    var n = 0\n    while true\n        n = n + 1\n        var j = 0\n        while true\n            j = j + 1\n            if j > 2\n                break\n        if n > 2\n            return n * 10 + j\n\nprint(first())\n", "33\n"},
		{"while-true-if-arm", "word pick(b: Bool) -> Int\n    if b\n        while true\n            return 7\n    else\n        9\n\nprint(pick(true))\nprint(pick(false))\n", "7\n9\n"},
		{"while-true-match-arm", "word label(o: Option<Int>) -> String\n    match o\n        case Option.Some(n)\n            while true\n                return \"some \" + n\n        case Option.None\n            \"none\"\n\nprint(label(Option.Some(3)))\nprint(label(Option.None))\n", "some 3\nnone\n"},
		{"while-true-catch-handler", "word double(s: String) -> Int\n    let n = text.to-int(s) catch\n        while true\n            return -1\n    n * 2\n\nprint(double(\"4\"))\nprint(double(\"x\"))\n", "8\n-1\n"},
		{"while-true-made-up-tail", "word first() -> Int\n    var n = 0\n    while true\n        n = n + 1\n        if n > 3\n            return n\n    0\n\nprint(first())\n", "4\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := runProgram(t, tc.source); got != tc.want {
				t.Fatalf("output = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestEarlyReturnFileStreamCloses(t *testing.T) {
	path := t.TempDir() + "/lines.txt"
	source := "word head(path: String) -> String\n    for line in file.stream(path)\n        return line\n    \"\"\n\nfile.write(\"a\\nb\\n\", \"" + path + "\") try\nfor i in range(0, 2000)\n    let _x = head(\"" + path + "\")\nprint(head(\"" + path + "\"))\n"
	if got := runProgram(t, source); got != "a\n" {
		t.Fatalf("output = %q", got)
	}
}

func TestEarlyReturnTrace(t *testing.T) {
	source := "word f(n: Int) -> Int\n    for i in range(0, 3)\n        return n\n    0\n\nprint(f(7))\n"
	var out, trace bytes.Buffer
	if err := RunWithTrace("t.zhex", source, strings.NewReader(""), &out, &trace); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(trace.String(), `"event":"word-return","word":"f","value":"7"`) {
		t.Fatalf("trace: %s", trace.String())
	}
}

func TestReturnMisuse(t *testing.T) {
	const resultFirst = "return requires the enclosing word's declared Result type"
	for _, tc := range []struct{ name, source, message, hint string }{
		{"top-level", "return 1\n", "return is only allowed inside a word", "remove `return`; it leaves a word early"},
		{"top-level-bare", "return\n", "return is only allowed inside a word", "remove `return`; it leaves a word early"},
		{"top-level-catch", "let n = text.to-int(\"x\") catch\n    return 1\nprint(n)\n", "return is only allowed inside a word", "remove `return`; it leaves a word early"},
		{"unit-value", "word f(n: Int) -> Unit\n    if n > 0\n        return n\n    print(2)\n\nf(1)\n", `word "f" returns nothing; return cannot carry a value`, "write a bare `return`, or declare the type of the value as the word's result"},
		{"value-bare", "word f(n: Int) -> Int\n    if n > 0\n        return\n    2\n\nprint(f(1))\n", `return needs a value; word "f" returns Int`, "write `return value` with a value of type Int"},
		{"wrong-type", "word f(n: Int) -> Int\n    if n > 0\n        return \"no\"\n    2\n\nprint(f(1))\n", `return gives String, but word "f" returns Int (declared at line 1)`, ""},
		{"unhandled", "word f(s: String) -> Int\n    if true\n        return text.to-int(s)\n    2\n\nprint(f(\"1\"))\n", `return gives Result<Int, Error>, but word "f" returns Int (declared at line 1)`, "handle the Result with try or catch"},
		{"declared-result-plain", "word f(n: Int) -> Result<Int, Error>\n    if n > 0\n        return 1\n    ok(2)\n\nprint(f(1) try)\n", resultFirst, "wrap the value, as in return ok(value)"},
		{"declared-result-bare", "word f(n: Int) -> Result<Int, Error>\n    if n > 0\n        return\n    ok(2)\n\nprint(f(1) try)\n", `return needs a value; word "f" returns Result<Int, Error>`, "write return ok(value) or return err(failure)"},
		{"declared-result-unit-bare", "word f(n: Int) -> Result<Unit, Error>\n    if n > 0\n        return\n    ok()\n\nf(1) try\n", `return needs a value; word "f" returns Result<Unit, Error>`, "write return ok()"},
		{"inferred-two-returns", "word f(n: Int)\n    if n > 0\n        return 1\n    \"no\"\n\nprint(f(1))\n", `word "f" gives Int at line 3 and String at line 4`, "give every return and the last line the same type"},
		{"inferred-bare-value", "word f(n: Int)\n    if n > 0\n        return\n    n\n\nprint(f(1))\n", `word "f" gives no value at line 3 and Int at line 4`, "give every return a value, or declare `-> Unit` and use a bare `return`"},
		{"inferred-value-bare", "word f(n: Int)\n    if n > 1\n        return n\n    if n > 0\n        return\n    n\n\nprint(f(1))\n", `word "f" gives Int at line 3 and no value at line 5`, "give every return a value, or declare `-> Unit` and use a bare `return`"},
		{"inferred-loop-last", "word f(n)\n    for i in range(0, n)\n        return i\n\nprint(f(1))\n", `word "f" gives Int at line 3 and no value at line 2`, "end the word with a value, or declare `-> Unit` and use a bare `return`"},
		{"declared-loop-last", "word f(n: Int) -> Int\n    while true\n        if n < 0\n            break\n        return n\n\nprint(f(1))\n", `word "f" return type is Unit; declared Int`, "the last line is the word's result; end the word with a value after the loop"},
		{"while-true-own-break", "word f() -> Int\n    while true\n        break\n\nprint(f(1))\n", `word "f" return type is Unit; declared Int`, ""},
		{"while-true-break-in-match", "word f(n: Int) -> Int\n    while true\n        match Option.Some(n)\n            case Option.Some(v)\n                if v > 0\n                    break\n            case Option.None\n                pass\n        return n\n\nprint(f(1))\n", `word "f" return type is Unit; declared Int`, "the last line is the word's result; end the word with a value after the loop"},
		{"while-condition-not-literal", "word f(n: Int) -> Int\n    var go = true\n    while go\n        return n\n\nprint(f(1))\n", `word "f" return type is Unit; declared Int`, "the last line is the word's result; end the word with a value after the loop"},
		{"defer", "word f(s: String)\n    defer text.to-int(s) catch\n        return\n    print(1)\n\nf(\"1\")\n", "return is not allowed inside a defer", "let the deferred call finish normally"},
		{"collect", "word f() -> List<Int>\n    let xs = collect\n        return 1\n    xs\n\nprint(f())\n", "collect entries must be expressions, not statements", ""},
		{"collect-catch", "word f() -> Int\n    let xs = collect\n        text.to-int(\"x\") catch\n            return 1\n    list.length(xs)\n\nprint(f())\n", "return cannot leave a word from inside collect", "handle the failure with a value here, or move the return out of the collect block"},
		{"expression", "word f() -> Int\n    let x = return 1\n    x\n\nprint(f())\n", `expected an expression, found "return"`, "`return` is a statement; write it on its own line"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertDiagnostic(t, tc.source, tc.message, tc.hint)
		})
	}
}

// The language server offers both keywords and reads inside a return.
func TestReturnAndPassInEditorServices(t *testing.T) {
	source := "word f(n: Int) -> Int\n    if n > 0\n        return n\n    else\n        pass\n    0\n"
	info, err := Inspect("main.zhex", source, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []string{"retu", "pas"} {
		if items := info.CompletionsAt(5, 9, prefix); len(items) != 1 || items[0].Kind != "keyword" {
			t.Fatalf("completions for %q: %+v", prefix, items)
		}
	}
	hover, ok := info.HoverAt(3, 16)
	if !ok || !strings.Contains(hover.Contents, "n: Int") {
		t.Fatalf("hover inside return: %v %+v", ok, hover)
	}
}
