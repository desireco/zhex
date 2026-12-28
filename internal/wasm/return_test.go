package wasm

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zhex/internal/lang"
)

// TestDifferentialReturnPass: early return (#406) and pass with ok() (#398)
// agree with the interpreter under both skins.
func TestDifferentialReturnPass(t *testing.T) {
	requireTool(t, "wasm-tools")
	for _, name := range []string{"return-early", "return-stream", "pass", "while-true-return"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join("testdata", name+".zhex")
			source, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			// The interpreter runs in its own folder, so a fixture's files
			// land there; the compiled runs confine theirs with their root.
			var want bytes.Buffer
			t.Run("interpreted", func(t *testing.T) {
				t.Chdir(t.TempDir())
				if err := lang.Run(name+".zhex", string(source), strings.NewReader(""), &want); err != nil {
					t.Fatal(err)
				}
			})
			empty := filepath.Join(t.TempDir(), "stdin")
			if err := os.WriteFile(empty, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			browser := compileFixture(t, name, lang.WatSkinBrowser)
			out, stderr, code := runNode(t, browser, "--root", t.TempDir(), "--stdin", empty)
			if code != 0 || out != want.String() {
				t.Fatalf("browser: code=%d stderr=%q\ninterpreted: %q\ncompiled:    %q", code, stderr, want.String(), out)
			}
			wasi := compileFixture(t, name, lang.WatSkinWASI)
			out, stderr, code = runWasmtime(t, wasi, t.TempDir(), empty, nil)
			if code != 0 || out != want.String() {
				t.Fatalf("wasi: code=%d stderr=%q\ninterpreted: %q\ncompiled:    %q", code, stderr, want.String(), out)
			}
		})
	}
}

// A returned value is evaluated while traversal guards are still held, as in
// the interpreter.
func TestReturnValueStaysGuarded(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	source := "word push(xs: List<Int>) -> Int\n    list.append(xs, 9)\n    1\n\nword grow(xs: List<Int>) -> Result<Int, Error>\n    for x in xs\n        return ok(push(xs))\n    ok(0)\n\nprint(grow([1]) try)\n"
	for _, skin := range []lang.WatSkin{lang.WatSkinBrowser, lang.WatSkinWASI} {
		out := filepath.Join(t.TempDir(), "guarded.wasm")
		if err := Compile("guarded.zhex", source, out, nil, skin); err != nil {
			t.Fatal(err)
		}
		var stdout, stderr string
		var code int
		if skin == lang.WatSkinBrowser {
			stdout, stderr, code = runNode(t, out)
		} else {
			stdin := filepath.Join(t.TempDir(), "stdin")
			if err := os.WriteFile(stdin, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			stdout, stderr, code = runWasmtime(t, out, t.TempDir(), stdin, nil)
		}
		if code == 0 || stdout != "" || !strings.Contains(stderr, "collection is being iterated") {
			t.Fatalf("skin %v: code=%d stdout=%q stderr=%q", skin, code, stdout, stderr)
		}
	}
}
