package wasm

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zhex/internal/lang"
)

// TestDifferentialJSONFields: the json.* field words (#397) agree with the
// interpreter under both skins, messages and details included. The fixture's
// last line is an unhandled failure. Compiled Int is 64-bit, so the four
// wider numbers are the one place the targets differ.
func TestDifferentialJSONFields(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	source, err := os.ReadFile(filepath.Join("testdata", "json-fields.zhex"))
	if err != nil {
		t.Fatal(err)
	}
	var want bytes.Buffer
	failure := lang.Run("json-fields.zhex", string(source), strings.NewReader(""), &want)
	const unhandled = `missing JSON field "secret"`
	if failure == nil || !strings.Contains(failure.Error(), unhandled) {
		t.Fatalf("interpreter failure: %v", failure)
	}
	wide := want.String()
	for name, number := range map[string]string{"over": "9223372036854775808", "under": "-9223372036854775809"} {
		wide = strings.Replace(wide, "int: "+number+"\n", `int: JSON field "`+name+`" is a number, not an integer in Int range | wrong-type | `+name+"\n", 1)
	}
	empty := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, skin := range []lang.WatSkin{lang.WatSkinBrowser, lang.WatSkinWASI} {
		out := filepath.Join(t.TempDir(), "fields.wasm")
		if err := Compile("json-fields.zhex", string(source), out, nil, skin); err != nil {
			t.Fatal(err)
		}
		var stdout, stderr string
		var code int
		if skin == lang.WatSkinBrowser {
			stdout, stderr, code = runNode(t, out)
		} else {
			stdout, stderr, code = runWasmtime(t, out, t.TempDir(), empty, nil)
		}
		if code == 0 || stdout != wide || !strings.Contains(stderr, unhandled) {
			t.Fatalf("skin %v: code=%d stderr=%q\ninterpreted: %q\ncompiled:    %q", skin, code, stderr, wide, stdout)
		}
	}
}
