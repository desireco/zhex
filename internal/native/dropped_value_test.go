package native

import (
	"strings"
	"testing"
)

// TestNativeDroppedValueAtBlockEnd pins #430. A value nothing reads may end
// a block; Go rejects a bare value as a statement, so the emitter must not
// write a record constructor (or any other non-call) on a line of its own.
func TestNativeDroppedValueAtBlockEnd(t *testing.T) {
	const prelude = `type S = record
    a: Int
type C = choice
    One(n: Int)
    Two

const fixed: S = S(7)

word f(n: Int) -> $T
    if n > 0
        return err(error.new("no", "failed"))
    $V

`
	for _, tc := range []struct{ name, typ, value string }{
		{"record", "S", "S(1)"},
		{"named-record", "S", "S(a: 1)"},
		{"inline-record", "(a: Int, b: Int)", "(a: 1, b: 2)"},
		{"int", "Int", "1"},
		{"string", "String", "\"s\""},
		{"list", "List<Int>", "[1, 2]"},
		{"option", "Option<Int>", "Option.Some(1)"},
		{"json", "Json", "Json.Number(\"1\")"},
		{"choice", "C", "C.One(1)"},
		{"bare-choice", "C", "C.Two"},
		{"const", "S", "fixed"},
		{"field", "Int", "fixed.a"},
		{"sum", "Int", "1 + 2"},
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
			t.Run(form+"/"+tc.name, func(t *testing.T) { diffCase(t, form+"-"+tc.name, source+body, "") })
		}
	}
}
