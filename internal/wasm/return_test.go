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
	for _, name := range []string{"return-early", "return-stream", "pass"} {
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
