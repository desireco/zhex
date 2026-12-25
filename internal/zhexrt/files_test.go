package zhexrt

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

// The top of the filesystem is never a deletion target: a recursive removal
// starting there would take everything it can on the way. Both words refuse
// it as not permitted before the operating system is asked — the same guard
// the interpreter's files.go applies.
func TestFileDeleteRefusesTheFilesystemRoot(t *testing.T) {
	root := string(filepath.Separator)
	reached := false
	origRemove, origRemoveAll := osRemove, osRemoveAll
	refuse := func(string) error {
		reached = true
		return syscall.EACCES
	}
	osRemove, osRemoveAll = refuse, refuse
	defer func() { osRemove, osRemoveAll = origRemove, origRemoveAll }()
	pos := At("f.zhex", 1, 1)
	for _, tc := range []struct {
		name string
		call func() Result[Unit]
		code string
	}{
		{"delete", func() Result[Unit] { return FileDelete(pos, root) }, "file-delete"},
		{"tree", func() Result[Unit] { return FileDeleteTree(pos, root) }, "file-delete"},
		{"tree spelled with a dot", func() Result[Unit] { return FileDeleteTree(pos, root+root+".") }, "file-delete"},
		{"tree above the working folder", func() Result[Unit] { return FileDeleteTree(pos, strings.Repeat(".."+root, 64)) }, "file-delete"},
	} {
		res := tc.call()
		if res.Err == nil || res.Err.Code != tc.code || !strings.HasSuffix(res.Err.Message, "operation not permitted") || res.Err.Details["reason"] != "permission-denied" {
			t.Errorf("%s of the root: %v; want %s ending in operation not permitted with reason permission-denied", tc.name, res.Err, tc.code)
		}
	}
	if reached {
		t.Error("the filesystem root reached the operating system")
	}
}

// file.delete-tree refuses a path whose last part is "." or ".." and a
// plain file named with a trailing separator before anything is removed
// (#444), with the interpreter's message; every path stays inside a
// temporary folder and the removal seam is swapped out.
func TestFileDeleteTreeRefusesLastPartAndTrailingSlash(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "a")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(dir, "ok.txt")
	if err := os.WriteFile(plain, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	reached := false
	origRemoveAll := osRemoveAll
	osRemoveAll = func(string) error {
		reached = true
		return nil
	}
	defer func() { osRemoveAll = origRemoveAll }()
	pos := At("f.zhex", 1, 1)
	for _, path := range []string{folder + "/.", folder + "/..", folder + "/./", folder + "/../"} {
		res := FileDeleteTree(pos, path)
		want := `cannot delete "` + path + `": the last part is "." or ".."; name the folder itself`
		if res.Err == nil || res.Err.Code != "file-delete" || res.Err.Message != want || res.Err.Details["reason"] != "other" {
			t.Errorf("%s: %v; want file-delete with %q", path, res.Err, want)
		}
	}
	slash := plain + "/"
	res := FileDeleteTree(pos, slash)
	want := `cannot delete "` + slash + `": remove ` + slash + `: not a directory`
	if res.Err == nil || res.Err.Code != "file-delete" || res.Err.Message != want || res.Err.Details["reason"] != "other" {
		t.Errorf("plain file with trailing slash: %v; want %q", res.Err, want)
	}
	if reached {
		t.Error("a refused delete-tree reached the operating system")
	}
	if res := FileDeleteTree(pos, folder+"/"); res.Err != nil {
		t.Errorf("folder with trailing slash: %v", res.Err)
	}
}

func TestFileMakeTempFolder(t *testing.T) {
	base := t.TempDir()
	t.Setenv("TMPDIR", base)
	t.Setenv("TMP", base)
	t.Setenv("TEMP", base)
	pos := At("f.zhex", 1, 1)

	res := FileMakeTempFolder(pos, "zhex-")
	if res.Err != nil {
		t.Fatalf("make temp folder: %v", res.Err)
	}
	folder := res.Value
	if !strings.HasPrefix(folder, base+string(filepath.Separator)) || !strings.HasPrefix(filepath.Base(folder), "zhex-") {
		t.Fatalf("temp folder %q is not a zhex- folder under %q", folder, base)
	}
	info, err := os.Stat(folder)
	if err != nil || !info.IsDir() {
		t.Fatalf("temp folder stat: %v %v", info, err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		t.Fatalf("temp folder mode = %o, want 700", info.Mode().Perm())
	}
	entries, err := os.ReadDir(folder)
	if err != nil || len(entries) != 0 {
		t.Fatalf("temp folder entries = %v, err %v", entries, err)
	}
	if del := FileDeleteTree(pos, folder); del.Err != nil {
		t.Fatalf("delete temp folder: %v", del.Err)
	}

	for _, prefix := range []string{"bad/prefix", "a/b/c", "/abs"} {
		bad := FileMakeTempFolder(pos, prefix)
		if bad.Err == nil || bad.Err.Code != "file-make-folder" || bad.Err.Details["reason"] != "invalid-argument" || !strings.Contains(bad.Err.Message, "must not contain") {
			t.Fatalf("prefix %q: %v", prefix, bad.Err)
		}
	}

	empty := FileMakeTempFolder(pos, "")
	if empty.Err != nil {
		t.Fatalf("empty prefix: %v", empty.Err)
	}
	if del := FileDeleteTree(pos, empty.Value); del.Err != nil {
		t.Fatalf("delete empty-prefix folder: %v", del.Err)
	}
}

// TestFileSync pins #290 on the native runtime: FileSync flushes a written
// file (or a folder's directory entries) to durable storage, and a missing
// path fails with the file-sync code and reason not-found.
func TestFileSync(t *testing.T) {
	dir := t.TempDir()
	pos := At("f.zhex", 1, 1)

	// A missing path fails with the reason taxonomy.
	res := FileSync(pos, filepath.Join(dir, "absent.bin"))
	if res.Err == nil || res.Err.Code != "file-sync" || res.Err.Details["reason"] != "not-found" {
		t.Fatalf("missing path: %v; want file-sync with reason not-found", res.Err)
	}

	// A written file syncs.
	path := filepath.Join(dir, "state.txt")
	if err := os.WriteFile(path, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if res := FileSync(pos, path); res.Err != nil {
		t.Fatalf("written file: %v", res.Err)
	}

	// A folder syncs (a documented no-op on Windows).
	if res := FileSync(pos, dir); res.Err != nil {
		t.Fatalf("directory: %v", res.Err)
	}
}
