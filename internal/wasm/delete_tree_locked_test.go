package wasm

import (
	"os"
	"path/filepath"
	"testing"

	"zhex/internal/lang"
)

// A plain file named with a trailing slash is refused as not a directory
// even when its mode forbids opening it for reading (#444): the kind is
// asked for without opening the file. Root reads everything, so the case is
// skipped there.
func TestWASIDeleteTreeRefusesLockedPlainFileWithTrailingSlash(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	if os.Geteuid() == 0 {
		t.Skip("root can read a 000 file, so the permission edge does not exist")
	}
	root := t.TempDir()
	locked := filepath.Join(root, "locked.txt")
	if err := os.WriteFile(locked, []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(locked, 0o600)
	want := "file-delete\ncannot delete \"locked.txt/\": remove locked.txt/: not a directory\n"
	out, stderr, code := runWasmtime(t, compileFixture(t, "delete-tree-locked", lang.WatSkinWASI), root, "", nil)
	if code != 0 || stderr != "" || out != want {
		t.Fatalf("delete-tree locked: code=%d stdout=%q stderr=%q, want %q", code, out, stderr, want)
	}
	if _, err := os.Lstat(locked); err != nil {
		t.Fatalf("the locked file was removed: %v", err)
	}
}
