package wasm

import (
	"os"
	"path/filepath"
	"testing"

	"zhex/internal/lang"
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

// The shared path-inspection fixture (#474) runs under the WASI skin in a
// temporary folder and matches the interpreter line for line: path-only
// words ask with path_filestat_get without opening the file, links are
// followed as the interpreter does, and a word that reads still opens the
// file. Root reads everything, so the case is skipped there.
func TestWASIFileInspectPermissionsFixture(t *testing.T) {
	requireTool(t, "wasm-tools")
	if os.Geteuid() == 0 {
		t.Skip("root can read a 000 file, so the permission edge does not exist")
	}
	wantOut, wantCode := interpretFixture(t, m3Case{name: "path-inspect-locked"}, makeLockedPathFixture(t))
	if wantCode != 0 {
		t.Fatalf("interpreter run of path-inspect-locked exited %d: %q", wantCode, wantOut)
	}
	out, stderr, code := runWasmtime(t, compileFixture(t, "path-inspect-locked", lang.WatSkinWASI), makeLockedPathFixture(t), "", nil)
	if code != wantCode || stderr != "" || out != wantOut {
		t.Fatalf("path-inspect-locked: code=%d (want %d) stderr=%q\nwasi stdout:\n%s\ninterpreter stdout:\n%s", code, wantCode, stderr, out, wantOut)
	}
}
