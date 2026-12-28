package native

import (
	"os"
	"testing"
)

func TestNativeOwnName(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../wasm/testdata/own-name.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "own-name", string(source), "")
}
