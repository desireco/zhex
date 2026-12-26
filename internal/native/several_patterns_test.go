package native

import (
	"os"
	"testing"
)

func TestNativeSeveralPatterns(t *testing.T) {
	source, err := os.ReadFile("../wasm/testdata/several-patterns.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "several-patterns", string(source), "")
}
