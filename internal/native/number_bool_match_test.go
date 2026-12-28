package native

import (
	"os"
	"testing"
)

func TestNativeIntBoolMatch(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../wasm/testdata/number-bool-match.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "number-bool-match", string(source), "")
}
