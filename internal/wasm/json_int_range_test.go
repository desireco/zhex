package wasm

import (
	"path/filepath"
	"testing"

	"zhex/internal/lang"
)

// Below the smallest Int, the compiled typed decoder used to wrap to a
// positive number instead of failing (#397).
func TestCompiledJSONIntBelowRange(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	source := "for text in [\"-9223372036854775808\", \"-9223372036854775809\", \"-9999999999999999999\"]\n    print(json.decode(text, 0) catch 1)\n"
	out := filepath.Join(t.TempDir(), "below.wasm")
	if err := Compile("below.zhex", source, out, nil, lang.WatSkinBrowser); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code := runNode(t, out)
	if code != 0 || stdout != "-9223372036854775808\n1\n1\n" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}
