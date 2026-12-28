package native

import "testing"

// TestNativeReturnInInferredWord pins #277. An inferred Result word's Go
// function returns (value, error) rather than a Result, so `return ok(v)`
// hands over v and `return err(e)` hands over e. The emitter returned the
// Result itself, which did not compile.
func TestNativeReturnInInferredWord(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, source string }{
		{"return-ok", "word f(n: Int) -> Int\n    if n > 0\n        let m = text.to-int(\"7\") try\n        return ok(m)\n    n\nword main()\n    print(f(1) try)\n    print(f(-1) try)\n"},
		{"return-err-caught", "word f(n: Int) -> Int\n    if n < 0\n        return err(error.new(\"negative\", \"bad input\"))\n    n\nword main()\n    let n = f(-1) catch problem\n        print(error.code(problem))\n        0\n    print(n)\n    print(f(1) try)\n"},
		{"return-err-escapes", "word f(n: Int) -> Int\n    if n < 0\n        return err(error.new(\"negative\", \"bad input\"))\n    n\nword main()\n    print(f(-1) try)\n"},
		{"return-ok-unit-word", "word check(n: Int) -> Unit\n    if n < 0\n        return err(error.new(\"negative\", \"bad input\"))\n    print(\"ok\")\nword main()\n    check(1) try\n"},
	} {
		t.Run(tc.name, func(t *testing.T) { diffCase(t, tc.name, tc.source, "") })
	}
}
