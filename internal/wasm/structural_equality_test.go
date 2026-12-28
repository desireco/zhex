package wasm

import (
	"strings"
	"testing"
)

func TestWasmStructuralEqualityParityBrowserAndWASI(t *testing.T) {
	t.Parallel()
	wasmInlineParity(t, "equality", readInlineFixture(t, "equality.zhex"))
}

// A deeply nested value compares the same way on every target (#526).
func TestWasmStructuralEqualityDeepValue(t *testing.T) {
	t.Parallel()
	deep := "1"
	for i := 0; i < 200; i++ {
		deep = "(v: " + deep + ", n: 0)"
	}
	other := strings.Replace(deep, "(v: 1, n: 0)", "(v: 2, n: 0)", 1)
	source := "let deep = " + deep + "\nlet copy = " + deep + "\nlet other = " + other +
		"\nprint(deep == copy)\nprint(deep == other)\n"
	wasmInlineParity(t, "equality-deep", source)
}
