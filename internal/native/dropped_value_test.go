package native

import (
	"strings"
	"testing"
)

// TestNativeDroppedValueAtBlockEnd pins #430. A call whose value nothing
// reads may end a block; Go rejects a bare value as a statement, so the
// emitter must not write a call returning a value on a line of its own as a
// bare expression. Non-call values on ordinary lines are refused by the
// checker (#475); the helpers keep each result type reachable through a call.
func TestNativeDroppedValueAtBlockEnd(t *testing.T) {
	t.Parallel()
	const prelude = `type S = record
    a: Int
type C = choice
    One(n: Int)
    Two

const fixed: S = S(7)

word make-s() -> S
    S(1)

word make-s-named() -> S
    S(a: 1)

word make-inline() -> (a: Int, b: Int)
    (a: 1, b: 2)

word make-list() -> List<Int>
    [1, 2]

word make-option() -> Option<Int>
    Option.Some(1)

word make-json() -> Json
    Json.Number("1")

word make-choice() -> C
    C.One(1)

word make-bare-choice() -> C
    C.Two

word make-const() -> S
    fixed

word make-field() -> Int
    fixed.a

word make-sum() -> Int
    1 + 2

word f(n: Int) -> $T
    if n > 0
        return err(error.new("no", "failed"))
    $V

`
	for _, tc := range []struct{ name, typ, value string }{
		{"record", "S", "make-s()"},
		{"named-record", "S", "make-s-named()"},
		{"inline-record", "(a: Int, b: Int)", "make-inline()"},
		{"int", "Int", "text.length(\"x\")"},
		{"string", "String", "text.upper(\"s\")"},
		{"list", "List<Int>", "make-list()"},
		{"option", "Option<Int>", "make-option()"},
		{"json", "Json", "make-json()"},
		{"choice", "C", "make-choice()"},
		{"bare-choice", "C", "make-bare-choice()"},
		{"const", "S", "make-const()"},
		{"field", "Int", "make-field()"},
		{"sum", "Int", "make-sum()"},
	} {
		source := strings.NewReplacer("$T", tc.typ, "$V", tc.value).Replace(prelude)
		handler := "word go-on() -> Unit\n    defer f(1) catch problem\n        print(\"handled\")\n"
		tail := "    print(\"x\")\n\ngo-on()\n"
		for form, body := range map[string]string{
			"defer":    handler + "        " + tc.value + "\n" + tail,
			"defer-if": handler + "        if true\n            " + tc.value + "\n        else\n            " + tc.value + "\n" + tail,
			"defer-match": handler + "        match C.Two\n            case C.Two\n                " +
				tc.value + "\n            case _\n                " + tc.value + "\n" + tail,
			// The same values on a line of their own, and ending a statement block.
			"line": "word go-on() -> Unit\n    " + tc.value + "\n    print(\"x\")\n    if true\n        " + tc.value + "\n    " + tc.value + "\n\ngo-on()\n",
			"top":  tc.value + "\nprint(\"x\")\n" + tc.value + "\n",
		} {
			t.Run(form+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				diffCase(t, form+"-"+tc.name, source+body, "")
			})
		}
	}
}
