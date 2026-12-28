package native

import (
	"os"
	"testing"
)

// list.is-empty and text.lines (#524) print on the native target what the
// interpreter prints.
func TestNativeLinesAndIsEmpty(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../wasm/testdata/lines.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "lines", string(source), "")
}
