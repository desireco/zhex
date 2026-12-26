package lang

import (
	"os"
	"testing"
)

// An assignment to a place takes every right side (#523). The native and
// WebAssembly targets run the same program.
func TestPlaceWrites(t *testing.T) {
	source, err := os.ReadFile("../wasm/testdata/place-writes.zhex")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/place-writes.txt")
	if err != nil {
		t.Fatal(err)
	}
	got, err := runTextBlock(t, string(source))
	if err != nil || got != string(want) {
		t.Fatalf("error %v, output %q", err, got)
	}
	if formatted, err := FormatSource(string(source)); err != nil || formatted != string(source) {
		t.Fatalf("error %v, formatted %q", err, formatted)
	}
}
