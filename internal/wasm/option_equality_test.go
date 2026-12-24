package wasm

import "testing"

func TestWasmOptionEqualityParityBrowserAndWASI(t *testing.T) {
	wasmInlineParity(t, "option-equality", readInlineFixture(t, "option-equality.zhex"))
}
