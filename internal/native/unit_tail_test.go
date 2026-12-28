package native

import "testing"

// TestNativeUnitTailDropsValue pins #276. A Unit word reads nothing, so a
// call that can fail may stand for its effect — on its own line and as the
// last statement of an arm. The try makes the word an inferred Result
// word; the emitter used to read `result` (the Result type) instead of the
// success type, took the body as value-carrying, and assigned the dropped
// Int to the Unit result, which did not compile.
func TestNativeUnitTailDropsValue(t *testing.T) {
	t.Parallel()
	const fallible = "word f() -> Int\n    let n = text.to-int(\"1\") try\n    n\n"
	for _, tc := range []struct{ name, source string }{
		{"tail-arm", fallible + "word main() -> Unit\n    if true\n        f() try\n    else\n        print(\"else\")\n"},
		{"tail-arm-else-taken", fallible + "word main() -> Unit\n    if false\n        f() try\n    else\n        print(\"else\")\n"},
		{"tail-line", fallible + "word main() -> Unit\n    f() try\n"},
		{"ordinary-word", fallible + "word go() -> Unit\n    f() try\nword main()\n    go() try\n    print(\"done\")\n"},
	} {
		t.Run(tc.name, func(t *testing.T) { diffCase(t, tc.name, tc.source, "") })
	}
	// the dropped call still fails like the interpreter when its try escapes
	t.Run("failure-propagates", func(t *testing.T) {
		diffCase(t, "unit-tail-fails",
			"word f() -> Int\n    let n = text.to-int(\"x\") try\n    n\nword go() -> Unit\n    f() try\nword main()\n    go() try\n    print(\"done\")\n", "")
	})
}
