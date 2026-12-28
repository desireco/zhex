package wasm

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zhex/internal/lang"
)

// TestDifferentialSmallWords: the #508 shared table runs unchanged on the
// interpreter, browser, and WASI targets.
func TestDifferentialSmallWords(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	source, err := os.ReadFile(filepath.Join("testdata", "small-words.zhex"))
	if err != nil {
		t.Fatal(err)
	}
	var want bytes.Buffer
	if err := lang.Run("small-words.zhex", string(source), strings.NewReader(""), &want); err != nil {
		t.Fatalf("interpreter: %v", err)
	}
	empty := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, skin := range []lang.WatSkin{lang.WatSkinBrowser, lang.WatSkinWASI} {
		out := filepath.Join(t.TempDir(), "small-words.wasm")
		if err := Compile("small-words.zhex", string(source), out, nil, skin); err != nil {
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
