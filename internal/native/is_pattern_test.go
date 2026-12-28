package native

import (
	"os"
	"testing"
)

func TestNativeIsPattern(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../wasm/testdata/is-pattern.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "is-pattern", string(source), "")
}
