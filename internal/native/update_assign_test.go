package native

import (
	"os"
	"testing"
)

func TestNativeUpdateAssign(t *testing.T) {
	source, err := os.ReadFile("../wasm/testdata/update-assign.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "update-assign", string(source), "")
}
