package native

import (
	"os"
	"testing"
)

// One-line if values (#525): the program that shows every case prints on the
// native target what the interpreter prints.
func TestNativeOneLineIf(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../wasm/testdata/one-line-if.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "one-line-if", string(source), "")
	diffCase(t, "one-line-if-defaults", "word emphasis(level: Int = if true then 1 else 0) -> Int\n    level\ntype Note = record\n    text: String = if true then \"note\" else \"none\"\nprint(int.to-string(emphasis()))\nprint(Note().text)\n", "")
}
