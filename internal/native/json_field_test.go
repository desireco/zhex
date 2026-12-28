package native

import (
	"os"
	"path/filepath"
	"testing"
)

// TestNativeJSONFields: the json.* field words (#397) agree with the
// interpreter: the shared fixture, ending in an unhandled failure, and the
// code and operation compiled WebAssembly does not carry.
func TestNativeJSONFields(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile(filepath.Join("..", "wasm", "testdata", "json-fields.zhex"))
	if err != nil {
		t.Fatal(err)
	}
	t.Run("fixture", func(t *testing.T) { diffCase(t, "json-fields", string(source), "") })
	t.Run("codes-and-big-numbers", func(t *testing.T) {
		diffCase(t, "json-field-codes", `let doc = json.parse("{\"n\":170141183460469231731687303715884105727,\"m\":-170141183460469231731687303715884105728,\"o\":170141183460469231731687303715884105728,\"s\":1}") try
for name in ["n", "m", "o", "s", "gone"]
    print(json.int(doc, name) catch 0)
word report(doc: Json, name: String) -> Result<Unit, Error>
    let text = json.text(doc, name) try
    print(text)
    ok()
for name in ["s", "gone"]
    report(doc, name) catch problem
        print(error.code(problem) + " " + error.operation(problem) + " " + error.detail(problem, "reason") + " " + error.detail(problem, "field"))
`, "")
	})
}
