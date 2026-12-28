package native

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNativeFileModified(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, "folder")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	folderAt := time.Date(2023, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(folder, folderAt, folderAt); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing.txt")
	diffCase(t, "file-modified",
		"print(instant.to-string(file.modified(\""+path+"\") try))\n"+
			"print(instant.to-string(file.modified(\""+folder+"\") try))\n"+
			"let t = file.modified(\""+missing+"\") catch problem\n"+
			"    print(error.code(problem))\n"+
			"    print(error.detail(problem, \"reason\"))\n"+
			"    print(error.detail(problem, \"path\"))\n"+
			"    instant.parse(\"2024-01-01T00:00:00Z\") try\n"+
			"print(instant.to-string(t))\n", "")
}
