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
	t.Parallel()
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

// The shared delete-tree edge fixture (#444): a path whose last part is "."
// or "..", a plain file named with a trailing slash, and a folder named with
// a trailing slash, run natively in a temporary folder and compared with the
// interpreter line for line.
func TestNativeDeleteTreeEdge(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "wasm", "testdata", "delete-tree-edge.zhex"))
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	diffCase(t, "delete-tree-edge", string(source), "")
}

// A plain file named with a trailing slash is refused as not a directory
// even when its mode forbids reading it (#444): the kind is asked for with a
// stat, which never opens the file. The shared WASI fixture runs here too,
// in a temporary folder; root reads everything, so the case is skipped
// there.
func TestNativeDeleteTreeLockedPlainFileWithTrailingSlash(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read a 000 file, so the permission edge does not exist")
	}
	source, err := os.ReadFile(filepath.Join("..", "wasm", "testdata", "delete-tree-locked.zhex"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	locked := filepath.Join(dir, "locked.txt")
	if err := os.WriteFile(locked, []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(locked, 0o600)
	t.Chdir(dir)
	diffCase(t, "delete-tree-locked", string(source), "")
	if _, err := os.Lstat(locked); err != nil {
		t.Fatalf("the locked file was removed: %v", err)
	}
}
