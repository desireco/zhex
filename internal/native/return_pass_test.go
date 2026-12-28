package native

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Early return (#406) and pass with ok() (#398) agree with the interpreter:
// the fixtures the WebAssembly gate runs.
func TestNativeReturnPass(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"return-early", "return-stream", "pass", "while-true-return"} {
		source, err := os.ReadFile(filepath.Join("..", "wasm", "testdata", name+".zhex"))
		if err != nil {
			t.Fatal(err)
		}
		// The stream fixture's file goes to a temporary folder.
		program := strings.ReplaceAll(string(source), "lines.txt", filepath.ToSlash(filepath.Join(t.TempDir(), "lines.txt")))
		t.Run(name, func(t *testing.T) { diffCase(t, name, program, "") })
	}
	t.Run("return-releases-guards-under-defer", func(t *testing.T) {
		diffCase(t, "return-guard-defer", `word first(xs: List<Int>) -> Int
    defer print("bye")
    for x in xs
        return x
    0

let xs = [1]
print(first(xs))
list.append(xs, 2)
print(list.length(xs))
`, "")
	})
	t.Run("return-value-still-guarded", func(t *testing.T) {
		diffCase(t, "return-guarded", `word grow(xs: List<Int>) -> Int
    for x in xs
        return list.length(list.append(xs, x))
    0

print(grow([1]))
`, "")
	})
}

// A returned value that calls a word is evaluated before the traversal
// guard is released, so a mutation inside it still fails.
func TestNativeReturnCallStillGuarded(t *testing.T) {
	t.Parallel()
	diffCase(t, "return-guarded-call", `word push(xs: List<Int>) -> Int
    list.append(xs, 9)
    1

word grow(xs: List<Int>) -> Result<Int, Error>
    for x in xs
        return ok(push(xs))
    ok(0)

print(grow([1]) try)
`, "")
}
