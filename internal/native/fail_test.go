package native

import "testing"

// TestNativeFailWord pins #521 on the native target: fail(code, message)
// leaves the word with err(error.new(code, message)) at the fail call, in
// arms, handlers, loops, and tails, with defers run — byte-identical to
// the interpreter, including the unhandled top-level diagnostic.
func TestNativeFailWord(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, source string }{
		{"if-arm", "word half(n: Int) -> Int\n" +
			"    if n % 2 != 0\n        fail(\"odd\", $\"{n} is odd\")\n    n / 2\n" +
			"word main()\n    print(half(4) try)\n    let h = half(3) catch problem\n        print(error.code(problem) + \": \" + error.message(problem))\n        print(error.operation(problem))\n        0\n    print(h)\n"},
		{"match-arm", "type Choice = choice\n    Yes(n: Int)\n    No\n" +
			"word unwrap(c: Choice) -> Int\n    match c\n        case Choice.Yes(n)\n            n\n        case Choice.No\n            fail(\"no-value\", \"there is no value\")\n" +
			"word main()\n    print(unwrap(Choice.Yes(7)) try)\n    let v = unwrap(Choice.No) catch problem\n        print(error.code(problem))\n        -1\n    print(v)\n"},
		{"catch-handler", "word double(s: String) -> Int\n" +
			"    let n = text.to-int(s) catch problem\n        fail(\"bad-int\", \"not a number: \" + error.message(problem))\n    n * 2\n" +
			"word main()\n    print(double(\"4\") try)\n    let d = double(\"x\") catch problem\n        print(error.code(problem))\n        -1\n    print(d)\n"},
		{"loop-and-defer", "word work(xs: List<Int>) -> Int\n    defer print(\"cleanup\")\n    for x in xs\n        if x < 0\n            fail(\"negative\", \"negative item\")\n    list.length(xs)\n" +
			"word main()\n    print(work([1, 2]) try)\n    let c = work([1, -2]) catch problem\n        print(error.code(problem))\n        -1\n    print(c)\n"},
		{"last-line", "word describe(n: Int) -> String\n    if n >= 0\n        return \"non-negative\"\n    fail(\"negative\", \"n is negative\")\n" +
			"word main()\n    print(describe(3) try)\n    let d = describe(-2) catch problem\n        print(error.message(problem))\n        \"fallback\"\n    print(d)\n"},
		{"explicit-result", "word check(n: Int) -> Result<Int, Error>\n    if n < 0\n        fail(\"neg\", \"negative\")\n    ok(n)\n" +
			"word main()\n    print(check(4) try)\n    let c = check(-1) catch problem\n        print(error.code(problem))\n        0\n    print(c)\n"},
		{"inferred", "word half(n)\n    if n % 2 != 0\n        fail(\"odd\", \"odd\")\n    n / 2\n" +
			"word main()\n    print(half(8) try)\n    let h = half(3) catch problem\n        print(error.code(problem))\n        0\n    print(h)\n"},
		{"top-level", "print(\"before\")\nfail(\"top\", \"top-level failure\")\nprint(\"after\")\n"},
		{"top-level-in-word", "word main()\n    print(\"before\")\n    fail(\"top\", \"top-level failure\")\n    print(\"after\")\n"},
	} {
		t.Run(tc.name, func(t *testing.T) { diffCase(t, tc.name, tc.source, "") })
	}
}
