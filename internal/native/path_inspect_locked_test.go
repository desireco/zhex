package native

import (
	"os"
	"path/filepath"
	"testing"
)

// makeLockedPathFixture builds the shared path-inspection tree (#474): an
// unreadable file and folder, readable entries, links to a file, a folder,
// and nowhere, and a plain file used for a path below it.
func makeLockedPathFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, folder := range []string{"locked-dir", "open-dir"} {
		if err := os.Mkdir(filepath.Join(dir, folder), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range map[string]string{
		"locked.txt":            "locked\n",
		"locked-dir/inside.txt": "inside\n",
		"open.txt":              "hello\n",
		"open-dir/child.txt":    "child\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{
		"link-file":   "open.txt",
		"link-dir":    "open-dir",
		"link-broken": "missing.txt",
	} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Skipf("symbolic links are not available: %v", err)
		}
	}
	lockedFile := filepath.Join(dir, "locked.txt")
	lockedDir := filepath.Join(dir, "locked-dir")
	if err := os.Chmod(lockedFile, 0o000); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(lockedDir, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		os.Chmod(lockedDir, 0o755)
		os.Chmod(lockedFile, 0o600)
	})
	return dir
}

// The shared path-inspection fixture (#474) runs natively in a temporary
// folder and matches the interpreter line for line. Root reads everything,
// so the case is skipped there.
func TestNativeFileInspectPermissionsFixture(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read a 000 file, so the permission edge does not exist")
	}
	source, err := os.ReadFile(filepath.Join("..", "wasm", "testdata", "path-inspect-locked.zhex"))
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(makeLockedPathFixture(t))
	diffCase(t, "path-inspect-locked", string(source), "")
}
