package native

import (
	"os"
	"testing"
)

// text.slice without an end and text.insert out of range (#325) match the
// interpreter.
func TestNativeTextSliceAndInsertRange(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../wasm/testdata/text-slice.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "text-slice", string(source), "")
	diffCase(t, "text-insert-range", "print(text.insert(\"ab\", 3, \"x\"))\n", "")
	diffCase(t, "text-insert-negative", "print(text.insert(\"ab\", -1, \"x\"))\n", "")
}
