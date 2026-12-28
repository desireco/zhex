package native

import (
	"os"
	"testing"
)

func TestNativeNestedPatterns(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../wasm/testdata/nested-patterns.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "nested-patterns", string(source), "")
}
