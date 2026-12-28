package native

import (
	"os"
	"testing"
)

func TestNativeConstructorWords(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../wasm/testdata/constructor-words.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "constructor-words", string(source), "")
}
