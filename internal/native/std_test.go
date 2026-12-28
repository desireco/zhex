package native

import (
	"path/filepath"
	"testing"

	"zhex/internal/lang"
)

func TestNativeStdModule(t *testing.T) {
	t.Parallel()
	diffCase(t, "std-math", "use std/math\nprint(math.min(3, 5))\nprint(math.clamp(12, 0, 10))\n", "")
}

func TestNativeStdAndSiblingSameBoundNameCoexist(t *testing.T) {
	t.Parallel()
	requireGo(t)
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
	outDir := filepath.Join(t.TempDir(), "std-sibling")
	if err := Compile("main.zhex", source, outDir, resolve); err != nil {
		t.Fatalf("Compile: %v", err)
	}
	gotOut, gotErr, code := runBinary(t, filepath.Join(outDir, "std-sibling"), "")
	if code != 0 || gotErr != "" {
		t.Fatalf("native run failed: code=%d stderr=%q out=%q", code, gotErr, gotOut)
	}
	if want := "3\n8\n"; gotOut != want {
		t.Fatalf("got %q, want %q", gotOut, want)
	}
}
