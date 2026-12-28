package native

import (
	"os"
	"testing"
)

func TestNativeConstCollections(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../wasm/testdata/const-collections.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "const-collections", string(source), "")
}
