package native

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// TestNativeValueShow runs the shared #530 table through the native
// target, byte-for-byte against the interpreter.
func TestNativeValueShow(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile(filepath.Join("..", "wasm", "testdata", "value-show.zhex"))
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "value-show", string(source), "")
}

// TestNativeValueShowOpaqueKinds pins the resource kinds that need a
// filesystem on the native target: a File and a Lock are named with
// no path in them, in a temp folder made for this test.
func TestNativeValueShowOpaqueKinds(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "show.txt")
	if err := os.WriteFile(path, []byte("contents"), 0o644); err != nil {
		t.Fatal(err)
	}
	source := fmt.Sprintf(`
let handle = file.open(%s) try
print(value.show(handle))
file.close(handle)
let lock = file.lock(%s) try
print(value.show(lock))
file.unlock(lock)
print(value.show(date.new(2026, 12, 26)))
print(value.show(zoned.new(date.new(2026, 12, 26), time.new(10, 30, 0), timezone.load("UTC") try)))
`, strconv.Quote(path), strconv.Quote(path+".lock"))
	diffCase(t, "value-show-opaque", source, "")
}
