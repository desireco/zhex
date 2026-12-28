package native

import (
	"os"
	"testing"
)

func TestNativeOptionEquality(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../wasm/testdata/option-equality.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "option-equality", string(source), "")
}
