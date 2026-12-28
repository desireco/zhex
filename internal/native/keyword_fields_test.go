package native

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestNativeKeywordFields: fields named by keywords (#397), and by Go's own
// keywords, compile to struct fields that do not collide.
func TestNativeKeywordFields(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile(filepath.Join("..", "wasm", "testdata", "keyword-fields.zhex"))
	if err != nil {
		t.Fatal(err)
	}
	// Native has no typed JSON yet, so those lines stay out.
	var lines []string
	for _, line := range strings.Split(string(source), "\n") {
		if strings.Contains(line, "json.") || strings.Contains(line, "decoded") || strings.Contains(line, "xml") || strings.HasPrefix(line, "let c ") || strings.HasPrefix(line, "print(c.") {
			continue
		}
		lines = append(lines, line)
	}
	diffCase(t, "keyword-fields", strings.Join(lines, "\n"), "")
}
