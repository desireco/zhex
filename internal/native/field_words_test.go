package native

import (
	"os"
	"testing"
)

func TestNativeFieldWords(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../wasm/testdata/field-words.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "field-words", string(source), "")
}
