package native

import (
	"os"
	"testing"
)

func TestNativePassedWords(t *testing.T) {
	source, err := os.ReadFile("../wasm/testdata/passed-words.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "passed-words", string(source), "")
}
