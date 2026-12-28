package native

import (
	"os"
	"testing"
)

func TestNativeConstWords(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../wasm/testdata/const-words.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "const-words", string(source), "")
}
