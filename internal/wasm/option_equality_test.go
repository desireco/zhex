package wasm

import "testing"

func TestWasmOptionEqualityParityBrowserAndWASI(t *testing.T) {
	t.Parallel()
	wasmInlineParity(t, "option-equality", readInlineFixture(t, "option-equality.zhex"))
}
