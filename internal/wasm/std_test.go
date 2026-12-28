package wasm

import (
	"path/filepath"
	"testing"

	"zhex/internal/lang"
)

func TestWasmStdAndSiblingSameBoundNameCoexist(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	files := map[string]lang.ModuleSource{
		"helper": {
			Path:   "helper.zhex",
			Source: "use math\nword sibling-min(a: Int, b: Int) -> Int\n    math.min(a, b)\n",
		},
		"math": {
			Path:   "math.zhex",
			Source: "word min(a: Int, b: Int) -> Int\n    a + b\n",
		},
	}
	resolve := func(name string) (lang.ModuleSource, bool) {
		ms, ok := files[name]
		return ms, ok
	}
	source := "use std/math\nuse helper\nprint(math.min(3, 5))\nprint(helper.sibling-min(3, 5))\n"
	wasmPath := filepath.Join(t.TempDir(), "std-sibling.wasm")
	if err := Compile("main.zhex", source, wasmPath, resolve, lang.WatSkinBrowser); err != nil {
		t.Fatalf("Compile: %v", err)
	}
	out, stderr, code := runNode(t, wasmPath)
	if code != 0 || stderr != "" {
		t.Fatalf("wasm run failed: code=%d stderr=%q out=%q", code, stderr, out)
	}
	if want := "3\n8\n"; out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
}
