package wasm

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zhex/internal/lang"
)

// TestDifferentialDefaults: the interpreter's defaults programs (#534) —
// word parameter defaults in calls, flows and partials, and record field
// defaults — run unchanged on the interpreter, browser, and WASI targets.
func TestDifferentialDefaults(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	source, err := os.ReadFile(filepath.Join("testdata", "defaults.zhex"))
	if err != nil {
		t.Fatal(err)
	}
	var want bytes.Buffer
	if err := lang.Run("defaults.zhex", string(source), strings.NewReader(""), &want); err != nil {
		t.Fatalf("interpreter: %v", err)
	}
	empty := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, skin := range []lang.WatSkin{lang.WatSkinBrowser, lang.WatSkinWASI} {
		out := filepath.Join(t.TempDir(), "defaults.wasm")
		if err := Compile("defaults.zhex", string(source), out, nil, skin); err != nil {
			t.Fatalf("skin %v: %v", skin, err)
		}
		var stdout, stderr string
		var code int
		if skin == lang.WatSkinBrowser {
			stdout, stderr, code = runNode(t, out)
		} else {
			stdout, stderr, code = runWasmtime(t, out, t.TempDir(), empty, nil)
		}
		if code != 0 || stderr != "" || stdout != want.String() {
			t.Fatalf("skin %v: code=%d stderr=%q\ncompiled:    %q\ninterpreted: %q", skin, code, stderr, stdout, want.String())
		}
	}
}

// TestDifferentialModuleDefaults: a module word's and a module record's
// defaults run in the declaring module on both WebAssembly targets (#534).
func TestDifferentialModuleDefaults(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	modules := map[string]string{
		"math.zhex": "word fallback() -> Int\n    7\nword choose(n: Int = fallback()) -> Int\n    n\ntype Config = record\n    retries: Int = fallback()\n",
	}
	resolve := func(name string) (lang.ModuleSource, bool) {
		source, ok := modules[name+".zhex"]
		return lang.ModuleSource{Path: name + ".zhex", Source: source}, ok
	}
	source := "use math\nword fallback() -> Int\n    99\nprint(math.choose())\nlet config = math.Config()\nprint(config.retries)\n"
	var want bytes.Buffer
	if err := lang.RunWithModules("main.zhex", source, strings.NewReader(""), &want, nil, nil, resolve); err != nil {
		t.Fatalf("interpreter: %v", err)
	}
	empty := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, skin := range []lang.WatSkin{lang.WatSkinBrowser, lang.WatSkinWASI} {
		out := filepath.Join(t.TempDir(), "module-defaults.wasm")
		if err := Compile("main.zhex", source, out, resolve, skin); err != nil {
			t.Fatalf("skin %v: %v", skin, err)
		}
		var stdout, stderr string
		var code int
		if skin == lang.WatSkinBrowser {
			stdout, stderr, code = runNode(t, out)
		} else {
			stdout, stderr, code = runWasmtime(t, out, t.TempDir(), empty, nil)
		}
		if code != 0 || stderr != "" || stdout != want.String() {
			t.Fatalf("skin %v: code=%d stderr=%q\ncompiled:    %q\ninterpreted: %q", skin, code, stderr, stdout, want.String())
		}
	}
}
