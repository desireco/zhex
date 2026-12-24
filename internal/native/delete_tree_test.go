package native

import (
	"os"
	"path/filepath"
	"testing"
)

// file.delete-tree in a native binary (#319): a tree, a plain file, a missing
// path, and a link that is removed without its target, all in a temporary
// folder.
func TestNativeDeleteTree(t *testing.T) {
	work := t.TempDir()
	at := func(name string) string { return filepath.Join(work, name) }
	for _, dir := range []string{"target", "tree"} {
		if err := os.Mkdir(at(dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"target/keep.txt", "tree/a.txt", "plain.txt"} {
		if err := os.WriteFile(at(name), []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(at("target"), at("link")); err != nil {
		t.Skipf("symbolic links are not available: %v", err)
	}
	source := ""
	for _, name := range []string{"link/", "tree", "plain.txt", "missing"} {
		source += "file.delete-tree(\"" + work + "/" + name + "\") try\n"
	}
	source += "print(file.exists(\"" + at("target/keep.txt") + "\"))\n"
	out, stderr, code := runBinary(t, compileAndBuild(t, "delete-tree", source), "")
	if code != 0 || stderr != "" || out != "true\n" {
		t.Fatalf("delete-tree: code=%d stdout=%q stderr=%q", code, out, stderr)
	}
	for _, name := range []string{"link", "tree", "plain.txt"} {
		if _, err := os.Lstat(at(name)); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", name, err)
		}
	}
}
