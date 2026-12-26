package native

import (
	"os"
	"testing"
)

func TestNativeCalledValues(t *testing.T) {
	source, err := os.ReadFile("../wasm/testdata/called-values.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "called-values", string(source), "")
}
