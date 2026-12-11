package lang

import (
	"io/fs"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestGoSourceIsFormatted: two files once reached main unformatted and
// nothing in the bar noticed. gofmt is the one formatting every Go file
// follows, so the bar lists any file it would change.
func TestGoSourceIsFormatted(t *testing.T) {
	gofmt, err := exec.LookPath("gofmt")
	if err != nil {
		t.Skip("gofmt is not on PATH")
	}
	var files []string
	err = filepath.WalkDir(filepath.Join("..", ".."), func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			if strings.HasSuffix(path, ".go") {
				files = append(files, path)
			}
			return nil
		}
		switch entry.Name() {
		case ".git", ".lake", ".astro", "node_modules", "_site", "dist", "performance":
			// dependencies, build output, and the nested benchmark module
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no Go files found; the repository root moved")
	}
	out, err := exec.Command(gofmt, append([]string{"-l"}, files...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("gofmt: %v\n%s", err, out)
	}
	if listed := strings.TrimSpace(string(out)); listed != "" {
		t.Fatalf("gofmt would change these files:\n%s", listed)
	}
}
