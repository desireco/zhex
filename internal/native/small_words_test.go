package native

import (
	"os"
	"path/filepath"
	"testing"
)

// TestNativeSmallWords runs the shared #508 table and the three empty-text
// refusals through the native target, byte-for-byte against the interpreter.
func TestNativeSmallWords(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"small-words", "small-words-empty-from", "small-words-empty-to", "small-words-empty-old"} {
		t.Run(name, func(t *testing.T) {
			source, err := os.ReadFile(filepath.Join("..", "wasm", "testdata", name+".zhex"))
			if err != nil {
				t.Fatal(err)
			}
			diffCase(t, name, string(source), "")
		})
	}
}
