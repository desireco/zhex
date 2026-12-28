package native

import (
	"os"
	"testing"
)

// An assignment to a place takes every right side (#523) on the native target
// as in the interpreter.
func TestNativePlaceWrites(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../wasm/testdata/place-writes.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "place-writes", string(source), "")
}
