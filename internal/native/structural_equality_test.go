package native

import (
	"os"
	"strings"
	"testing"
)

// == and != on records, choices, lists, arrays, sets, maps, Option, and Json
// (#526): native matches the interpreter byte-for-byte.
func TestNativeStructuralEquality(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../wasm/testdata/equality.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "equality", string(source), "")
}

// A deeply nested value compares the same way on every target (#526).
func TestNativeStructuralEqualityDeepValue(t *testing.T) {
	t.Parallel()
	deep := "1"
	for i := 0; i < 200; i++ {
		deep = "(v: " + deep + ", n: 0)"
	}
	other := strings.Replace(deep, "(v: 1, n: 0)", "(v: 2, n: 0)", 1)
	source := "let deep = " + deep + "\nlet copy = " + deep + "\nlet other = " + other +
		"\nprint(deep == copy)\nprint(deep == other)\n"
	diffCase(t, "equality-deep", source, "")
}
