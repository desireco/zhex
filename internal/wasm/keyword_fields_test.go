package wasm

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zhex/internal/lang"
)

// TestDifferentialKeywordFields: fields named by keywords (#397) agree with
// the interpreter under both skins.
func TestDifferentialKeywordFields(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	source, err := os.ReadFile(filepath.Join("testdata", "keyword-fields.zhex"))
	if err != nil {
		t.Fatal(err)
	}
	var want bytes.Buffer
	if err := lang.Run("keyword-fields.zhex", string(source), strings.NewReader(""), &want); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, skin := range []lang.WatSkin{lang.WatSkinBrowser, lang.WatSkinWASI} {
		out := filepath.Join(t.TempDir(), "keywords.wasm")
		if err := Compile("keyword-fields.zhex", string(source), out, nil, skin); err != nil {
			t.Fatal(err)
		}
		var stdout, stderr string
		var code int
		if skin == lang.WatSkinBrowser {
			stdout, stderr, code = runNode(t, out)
		} else {
			stdout, stderr, code = runWasmtime(t, out, t.TempDir(), empty, nil)
		}
		if code != 0 || stdout != want.String() {
			t.Fatalf("skin %v: code=%d stderr=%q\ninterpreted: %q\ncompiled:    %q", skin, code, stderr, want.String(), stdout)
		}
	}
}
