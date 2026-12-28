package native

import (
	"os"
	"testing"
)

func TestNativeWordValues(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../wasm/testdata/word-values.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "word-values", string(source), "")
}
