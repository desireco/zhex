package native

import (
	"os"
	"testing"
)

// Texts with values (#518): the program that shows every case prints on the
// native target what the interpreter prints.
func TestNativeTextValues(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../wasm/testdata/text-values.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "text-values", string(source), "")
}

func TestNativeJoinedBlocks(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../wasm/testdata/joined-blocks.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "joined-blocks", string(source), "")
}
