package native

import (
	"os"
	"testing"
)

// catch on an Option (#520) does on the native target what the interpreter
// does.
func TestNativeOptionCatch(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../wasm/testdata/option-catch.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "option-catch", string(source), "")
}
