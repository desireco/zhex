package lang

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestFileMakeFolder(t *testing.T) {
	// One level by default; the parent must already exist.
	dir := t.TempDir()
	target := filepath.Join(dir, "work")
	out, err := runFile(t, "print(file.exists(\""+target+"\"))\n"+
		"file.make-folder(\""+target+"\") try\n"+
		"print(file.exists(\""+target+"\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "false\ntrue\n" {
		t.Fatalf("one level: got %q", out)
	}

	// The trailing parents default is false: one level only, missing parent
	// fails inside the Result.
	missing := filepath.Join(dir, "no", "child")
	_, err = runFile(t, "file.make-folder(\""+missing+"\") try\nprint(\"made\")\n")
	code, message := codeOf(t, err)
	if code != "file-make-folder" {
		t.Fatalf("wanted file-make-folder, got %s", code)
	}
	if !strings.Contains(message, missing) || !strings.Contains(message, "no such file or directory") {
		t.Fatalf("message must name the path and the OS error: %q", message)
	}

	// parents: true (positional) creates every missing ancestor.
	deep := filepath.Join(dir, "a", "b", "c")
	out, err = runFile(t, "file.make-folder(\""+deep+"\", true) try\n"+
		"print(file.exists(\""+deep+"\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "true\n" {
		t.Fatalf("parents: got %q", out)
	}

	// parents: true tolerates an already-existing folder, like os.MkdirAll.
	out, err = runFile(t, "file.make-folder(\""+target+"\", true) try\n"+
		"print(\"ok\")\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "ok\n" {
		t.Fatalf("existing with parents: got %q", out)
	}

	// parents: false fails on an existing target with the OS EEXIST error.
	_, err = runFile(t, "file.make-folder(\""+target+"\") try\n")
	if code, _ := codeOf(t, err); code != "file-make-folder" {
		t.Fatalf("existing without parents: wanted file-make-folder, got %s", code)
	}

	// An existing file at the target is a collision under both modes.
	blocked := filepath.Join(dir, "blocked")
	if err := os.WriteFile(blocked, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{
		"file.make-folder(\"" + blocked + "\") try\n",
		"file.make-folder(\"" + blocked + "\", true) try\n",
	} {
		if _, err := runFile(t, source); err == nil {
			t.Fatalf("file collision accepted: %q", source)
		}
	}

	// A flow passes the path as the first argument of a bare step.
	flowTarget := filepath.Join(dir, "flow")
	out, err = runFile(t, "flow \""+flowTarget+"\"\n"+
		"    file.make-folder try\n"+
		"print(file.exists(\""+flowTarget+"\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "true\n" {
		t.Fatalf("flow: got %q", out)
	}
}

// setTempBase points os.TempDir at the test's own temporary folder, so the
// temp folders these tests create live inside it and nothing outside is
// touched.
func setTempBase(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	t.Setenv("TMPDIR", base)
	t.Setenv("TMP", base)
	t.Setenv("TEMP", base)
	return base
}

func TestFileMakeTempFolder(t *testing.T) {
	base := setTempBase(t)
	out, err := runFile(t, `word probe() -> String
    let folder = file.make-temp-folder() try
    defer file.delete-tree(folder) catch problem
        console.err(error.message(problem))
    print(file.exists(folder))
    print(text.starts-with(file.base(folder), "zhex-"))
    print(list.length(file.list(folder) try))
    print(file.directory-of(folder) == `+strconv.Quote(base)+`)
    folder

let folder = probe() try
print(file.exists(folder))
print(text.starts-with(file.base(folder), "zhex-"))
print(file.directory-of(folder) == `+strconv.Quote(base)+`)
`)
	if err != nil {
		t.Fatal(err)
	}
	want := "true\ntrue\n0\ntrue\nfalse\ntrue\ntrue\n"
	if out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}

	out, err = runFile(t, `word probe() -> Unit
    let folder = file.make-temp-folder("my-app-") try
    defer file.delete-tree(folder) catch problem
        console.err(error.message(problem))
    print(text.starts-with(file.base(folder), "my-app-"))
    print(file.directory-of(folder) == `+strconv.Quote(base)+`)

probe() try
`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "true\ntrue\n" {
		t.Fatalf("explicit prefix output = %q", out)
	}

	// A star in the prefix is a letter like any other.
	out, err = runFile(t, "let folder = file.make-temp-folder(\"a*b-\") try\nprint(text.starts-with(file.base(folder), \"a*b-\"))\nfile.delete-tree(folder) try\n")
	if err != nil || out != "true\n" {
		t.Fatalf("prefix with a star: output %q, error %v", out, err)
	}

	// The folder is empty and only this user can read it (mode 0700 on Unix).
	out, err = runFile(t, "let folder = file.make-temp-folder(\"mode-\") try\nprint(folder)\n")
	if err != nil {
		t.Fatal(err)
	}
	folder := strings.TrimSpace(out)
	if !strings.HasPrefix(folder, base+string(filepath.Separator)) {
		t.Fatalf("temp folder %q is not under the test temp base %q", folder, base)
	}
	info, err := os.Stat(folder)
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDir() {
		t.Fatalf("%q is not a folder", folder)
	}
	if goruntime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		t.Fatalf("temp folder mode = %o, want 700", info.Mode().Perm())
	}
	if err := os.Remove(folder); err != nil {
		t.Fatal(err)
	}
}

func TestFileMakeTempFolderRefusesSlashPrefix(t *testing.T) {
	base := setTempBase(t)
	out, err := runFile(t, `let folder = file.make-temp-folder("bad/prefix") catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    print(error.operation(problem))
    print(error.message(problem))
    ""
print(folder == "")
`)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 5 || lines[0] != "file-make-folder" || lines[1] != "invalid-argument" || lines[2] != "file.make-temp-folder" || !strings.Contains(lines[3], "must not contain") || lines[4] != "true" {
		t.Fatalf("output = %q", out)
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("refused prefix created entries: %v", entries)
	}
}

func TestFileMakeTempFolderDefaultsAndPartials(t *testing.T) {
	base := setTempBase(t)
	out, err := runFile(t, `word probe() -> Unit
    let mk = file.make-temp-folder _
    let folder = mk("partial-") try
    defer file.delete-tree(folder) catch problem
        console.err(error.message(problem))
    print(text.starts-with(file.base(folder), "partial-"))
    print(file.directory-of(folder) == `+strconv.Quote(base)+`)

word starts-flow(name: String) -> Bool
    text.starts-with(name, "flow-")

probe() try
flow "flow-"
    file.make-temp-folder try
    file.base
    starts-flow
    print
`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "true\ntrue\ntrue\n" {
		t.Fatalf("output = %q", out)
	}
	// The flow step's folder is left; clean it up inside the test base.
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(base, entry.Name())); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFileMakeFolderFailureTaxonomy(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "gone")
	child := filepath.Join(missing, "child")
	_, err := runFile(t, "file.make-folder(\""+child+"\") try\n")
	code, message := codeOf(t, err)
	if code != "file-make-folder" || !strings.Contains(message, "cannot create folder") {
		t.Fatalf("wanted file-make-folder naming the operation, got %s %q", code, message)
	}

	out, err := runFile(t, "let made = file.make-folder(\""+child+"\") catch problem\n"+
		"    print(error.code(problem))\n"+
		"    print(error.detail(problem, \"reason\"))\n"+
		"    print(error.detail(problem, \"path\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "file-make-folder\nnot-found\n"+child+"\n" {
		t.Fatalf("details: got %q", out)
	}

	origMkdir := osMkdir
	osMkdir = func(string, os.FileMode) error {
		return &fs.PathError{Op: "mkdir", Path: "locked", Err: syscall.EACCES}
	}
	defer func() { osMkdir = origMkdir }()
	out, err = runFile(t, "let made = file.make-folder(\"locked\") catch problem\n"+
		"    print(error.detail(problem, \"reason\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "permission-denied\n" {
		t.Fatalf("permission reason: got %q", out)
	}
}

func TestFileDelete(t *testing.T) {
	dir := t.TempDir()

	// A file and an empty folder both delete; os.Remove semantics.
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty")
	if err := os.Mkdir(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := runFile(t, "file.delete(\""+file+"\") try\n"+
		"file.delete(\""+empty+"\") try\n"+
		"print(file.exists(\""+file+"\"))\n"+
		"print(file.exists(\""+empty+"\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "false\nfalse\n" {
		t.Fatalf("file and empty folder: got %q", out)
	}

	// A nonempty folder is the safety default's failure.
	nonempty := makeFolder(t, "nested/", "nested/inner.txt")
	_, err = runFile(t, "file.delete(\""+nonempty+"\") try\n")
	code, message := codeOf(t, err)
	if code != "file-delete" {
		t.Fatalf("nonempty folder: wanted file-delete, got %s", code)
	}
	if !strings.Contains(message, nonempty) || !strings.Contains(message, "not empty") {
		t.Fatalf("message must name the path and the not-empty reason: %q", message)
	}

	// A missing path fails not-found inside the Result.
	missing := filepath.Join(t.TempDir(), "gone")
	out, err = runFile(t, "let gone = file.delete(\""+missing+"\") catch problem\n"+
		"    print(error.code(problem))\n"+
		"    print(error.detail(problem, \"reason\"))\n"+
		"    print(error.detail(problem, \"path\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "file-delete\nnot-found\n"+missing+"\n" {
		t.Fatalf("missing: got %q", out)
	}
}

// file.delete removes a file or an empty folder; file.delete-tree removes a
// folder with everything in it (#319). Every path here is inside a test
// temporary folder.
func TestFileDeleteAndDeleteTree(t *testing.T) {
	work := makeFolder(t, "empty/", "full/", "full/one.txt", "plain.txt",
		"tree/", "tree/a.txt", "tree/nested/", "tree/nested/b.txt", "tree/z.txt")
	at := func(name string) string { return filepath.Join(work, name) }
	gone := func(name string) bool {
		_, err := os.Lstat(at(name))
		return os.IsNotExist(err)
	}
	if _, err := runFile(t, "file.delete(\""+at("empty")+"\") try\n"); err != nil || !gone("empty") {
		t.Fatalf("empty folder: %v", err)
	}
	_, err := runFile(t, "file.delete(\""+at("full")+"\") try\n")
	if code, message := codeOf(t, err); code != "file-delete" || !strings.Contains(message, "not empty") || gone("full/one.txt") {
		t.Fatalf("nonempty folder: %s %q", code, message)
	}
	// A tree, a plain file, and a missing path.
	for _, name := range []string{"tree", "plain.txt", "never-there"} {
		if _, err := runFile(t, "file.delete-tree(\""+at(name)+"\") try\n"); err != nil || !gone(name) {
			t.Fatalf("delete-tree %s: %v", name, err)
		}
	}
}

// delete-tree removes a symbolic link itself and never touches what it points
// to, however the link is spelled, and a link inside the tree the same way.
func TestFileDeleteTreeNeverFollowsLinks(t *testing.T) {
	for _, suffix := range []string{"", string(filepath.Separator)} {
		work := makeFolder(t, "target/", "target/keep.txt", "tree/", "tree/a.txt")
		link := filepath.Join(work, "link")
		if err := os.Symlink(filepath.Join(work, "target"), link); err != nil {
			t.Skipf("symbolic links are not available: %v", err)
		}
		if err := os.Symlink(filepath.Join(work, "target"), filepath.Join(work, "tree", "inside")); err != nil {
			t.Fatal(err)
		}
		source := "file.delete-tree(\"" + link + suffix + "\") try\nfile.delete-tree(\"" + filepath.Join(work, "tree") + "\") try\n"
		if _, err := runFile(t, source); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"link", "tree"} {
			if _, err := os.Lstat(filepath.Join(work, name)); !os.IsNotExist(err) {
				t.Errorf("suffix %q: %s is still there: %v", suffix, name, err)
			}
		}
		if _, err := os.Stat(filepath.Join(work, "target", "keep.txt")); err != nil {
			t.Fatalf("suffix %q: the link's target lost its contents: %v", suffix, err)
		}
	}
}

// file.delete-tree refuses a path whose last part is "." or "..", and a
// plain file named with a trailing separator, before anything is removed
// (#444). Every path here is inside a test temporary folder.
func TestFileDeleteTreeRefusesLastPartDotAndTrailingSlash(t *testing.T) {
	work := t.TempDir()
	folder := filepath.Join(work, "t", "a")
	keep := filepath.Join(folder, "b", "keep.txt")
	if err := os.MkdirAll(filepath.Dir(keep), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keep, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(work, "ok.txt")
	if err := os.WriteFile(plain, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{folder + "/.", folder + "/..", folder + "/./", folder + "/../"} {
		want := "cannot delete \"" + path + "\": the last part is \".\" or \"..\"; name the folder itself"
		out, err := runFile(t, "let gone = file.delete-tree(\""+path+"\") catch problem\n"+
			"    print(error.code(problem))\n"+
			"    print(error.detail(problem, \"reason\"))\n"+
			"    print(error.message(problem))\n")
		if err != nil {
			t.Fatal(err)
		}
		if wantOut := "file-delete\nother\n" + want + "\n"; out != wantOut {
			t.Errorf("%s: got %q, want %q", path, out, wantOut)
		}
		if _, statErr := os.Stat(keep); statErr != nil {
			t.Fatalf("%s: the refused call removed part of the tree: %v", path, statErr)
		}
	}

	// A plain file named with a trailing separator is not a directory, as
	// file.delete reports; nothing is removed.
	slash := plain + "/"
	_, err := runFile(t, "file.delete-tree(\""+slash+"\") try\n")
	code, message := codeOf(t, err)
	if code != "file-delete" || message != `cannot delete "`+slash+`": remove `+slash+`: not a directory` {
		t.Fatalf("plain file with trailing slash: %s %q", code, message)
	}
	if _, statErr := os.Stat(plain); statErr != nil {
		t.Fatalf("the refused call removed the plain file: %v", statErr)
	}

	// A folder named with a trailing separator is deleted as before.
	if _, err := runFile(t, "file.delete-tree(\""+filepath.Join(folder, "b")+"/\") try\n"); err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(filepath.Join(folder, "b")); !os.IsNotExist(statErr) {
		t.Fatalf("folder with trailing slash survived: %v", statErr)
	}
}

// A plain file named with a trailing separator is refused as not a
// directory even when its mode forbids reading it: the kind is asked for
// with a stat, which never opens the file (#444). Root reads everything,
// so the case is skipped there.
func TestFileDeleteTreeRefusesLockedPlainFileWithTrailingSlash(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read a 000 file, so the permission edge does not exist")
	}
	work := t.TempDir()
	locked := filepath.Join(work, "locked.txt")
	if err := os.WriteFile(locked, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(locked, 0o600)
	slash := locked + "/"
	out, err := runFile(t, "let gone = file.delete-tree(\""+slash+"\") catch problem\n"+
		"    print(error.code(problem))\n"+
		"    print(error.message(problem))\n")
	if err != nil {
		t.Fatal(err)
	}
	if want := "file-delete\ncannot delete \"" + slash + "\": remove " + slash + ": not a directory\n"; out != want {
		t.Fatalf("locked plain file with trailing slash: got %q, want %q", out, want)
	}
	if _, statErr := os.Lstat(locked); statErr != nil {
		t.Fatalf("the refused call removed the locked file: %v", statErr)
	}
}

// A refused delete-tree asks nothing of the operating system: the last-part
// and trailing-slash checks run before the removal call.
func TestFileDeleteTreeRefusalsNeverReachTheOperatingSystem(t *testing.T) {
	work := t.TempDir()
	if err := os.Mkdir(filepath.Join(work, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "ok.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	reached := false
	origRemoveAll := osRemoveAll
	osRemoveAll = func(string) error {
		reached = true
		return nil
	}
	defer func() { osRemoveAll = origRemoveAll }()
	for _, path := range []string{
		filepath.Join(work, "a") + "/.",
		filepath.Join(work, "a") + "/..",
		filepath.Join(work, "a") + "/./",
		filepath.Join(work, "a") + "/../",
		filepath.Join(work, "ok.txt") + "/",
	} {
		out, err := runFile(t, "let gone = file.delete-tree(\""+path+"\") catch problem\n    print(error.code(problem))\n")
		if err != nil {
			t.Fatal(err)
		}
		if out != "file-delete\n" {
			t.Errorf("%s: got %q, want file-delete", path, out)
		}
	}
	if reached {
		t.Error("a refused delete-tree reached the operating system")
	}
}

// TestFileDeleteTreeBestEffort pins the documented best-effort contract:
// RemoveAll may delete part of the tree before the first failure, and the
// failure reports file-delete with the reason taxonomy.
func TestFileDeleteTreeBestEffort(t *testing.T) {
	work := makeFolder(t, "work/", "work/a.txt", "work/b.txt", "work/sub/", "work/sub/c.txt")
	target := filepath.Join(work, "work")

	origRemoveAll := osRemoveAll
	osRemoveAll = func(path string) error {
		// Best-effort depth-first: one entry is gone before the failure.
		_ = os.Remove(filepath.Join(path, "a.txt"))
		return &fs.PathError{Op: "remove", Path: path, Err: syscall.EACCES}
	}
	defer func() { osRemoveAll = origRemoveAll }()

	out, err := runFile(t, "let gone = file.delete-tree(\""+target+"\") catch problem\n"+
		"    print(error.code(problem))\n"+
		"    print(error.operation(problem))\n"+
		"    print(error.detail(problem, \"reason\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "file-delete\nfile.delete-tree\npermission-denied\n" {
		t.Fatalf("first failure: got %q", out)
	}
	if _, statErr := os.Stat(filepath.Join(target, "a.txt")); !os.IsNotExist(statErr) {
		t.Fatalf("partial deletion must be observable: a.txt stat %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(target, "b.txt")); statErr != nil {
		t.Fatalf("earlier effects stand, b.txt must remain: %v", statErr)
	}
}

func TestFileDeleteFolderIsRetired(t *testing.T) {
	for _, source := range []string{
		"file.delete-folder(\"x\", true) try\n",
		"let gone = file.delete-folder(\"x\") catch problem\n    1\n",
	} {
		got := runError(t, source)
		for _, want := range []string{`unknown word "file.delete-folder"`, "hint: use file.delete(path) for a file or an empty folder, or file.delete-tree(path) to remove a folder with everything in it"} {
			if !strings.Contains(got, want) {
				t.Errorf("source %q: diagnostic missing %q: %s", source, want, got)
			}
		}
	}
}

func TestFileMove(t *testing.T) {
	dir := t.TempDir()

	// A file moves and lands readable under the new name.
	source := filepath.Join(dir, "draft.txt")
	target := filepath.Join(dir, "report.txt")
	if err := os.WriteFile(source, []byte("body"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := runFile(t, "file.move(\""+source+"\", \""+target+"\") try\n"+
		"print(file.read(\""+target+"\") try)\n"+
		"print(file.exists(\""+source+"\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "body\nfalse\n" {
		t.Fatalf("file move: got %q", out)
	}

	// A folder moves with its contents; rename(2) covers both kinds.
	folder := t.TempDir()
	from := filepath.Join(folder, "pack")
	into := filepath.Join(folder, "archived")
	if err := os.Mkdir(from, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(from, "data.txt"), []byte("kept"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err = runFile(t, "file.move(\""+from+"\", \""+into+"\") try\n"+
		"print(file.read(\""+filepath.Join(into, "data.txt")+"\") try)\n"+
		"print(file.exists(\""+from+"\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "kept\nfalse\n" {
		t.Fatalf("folder move: got %q", out)
	}

	// A flow passes the source as the first argument; the step adds the
	// target.
	flowSource := filepath.Join(dir, "flow.txt")
	flowTarget := filepath.Join(dir, "flow-moved.txt")
	if err := os.WriteFile(flowSource, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err = runFile(t, "flow \""+flowSource+"\"\n"+
		"    file.move(\""+flowTarget+"\") try\n"+
		"print(file.exists(\""+flowTarget+"\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "true\n" {
		t.Fatalf("flow move: got %q", out)
	}

	// A missing source fails not-found inside the Result.
	missing := filepath.Join(t.TempDir(), "gone.txt")
	_, err = runFile(t, "file.move(\""+missing+"\", \""+filepath.Join(t.TempDir(), "t.txt")+"\") try\n")
	code, message := codeOf(t, err)
	if code != "file-move" {
		t.Fatalf("missing source: wanted file-move, got %s", code)
	}
	if !strings.Contains(message, missing) || !strings.Contains(message, "no such file or directory") {
		t.Fatalf("message must name the source and the OS error: %q", message)
	}
}

func TestFileMoveOverwriteContracts(t *testing.T) {
	dir := t.TempDir()

	// overwrite: false (the default) refuses an existing target and leaves
	// both files in place.
	source := filepath.Join(dir, "new.txt")
	target := filepath.Join(dir, "old.txt")
	if err := os.WriteFile(source, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := runFile(t, "let moved = file.move(\""+source+"\", \""+target+"\") catch problem\n"+
		"    print(error.code(problem))\n"+
		"    print(error.detail(problem, \"reason\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "file-move\nother\n" {
		t.Fatalf("existing target default: got %q", out)
	}
	if readDisk(t, target) != "old" {
		t.Fatalf("refused move must leave the target: %q", readDisk(t, target))
	}
	if readDisk(t, source) != "new" {
		t.Fatalf("refused move must leave the source: %q", readDisk(t, source))
	}

	// overwrite: true replaces an existing file.
	out, err = runFile(t, "file.move(\""+source+"\", \""+target+"\", true) try\n"+
		"print(file.read(\""+target+"\") try)\n"+
		"print(file.exists(\""+source+"\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "new\nfalse\n" {
		t.Fatalf("overwrite file: got %q", out)
	}

	// An existing folder target fails under both overwrite values: overwrite
	// replaces files only, and the source stays in place.
	for _, mode := range []string{
		"file.move(\"%s\", \"%s\") catch problem\n    print(\"refused\")\n",
		"file.move(\"%s\", \"%s\", true) catch problem\n    print(\"refused\")\n",
	} {
		s := filepath.Join(dir, "s.txt")
		folderTarget := filepath.Join(dir, "folder-target")
		if err := os.WriteFile(s, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(folderTarget, 0o755); err != nil {
			t.Fatal(err)
		}
		source := strings.Replace(mode, "%s", s, 1)
		source = strings.Replace(source, "%s", folderTarget, 1)
		out, err = runFile(t, source)
		if err != nil {
			t.Fatal(err)
		}
		if out != "refused\n" {
			t.Fatalf("folder target must be refused, got %q", out)
		}
		if readDisk(t, s) != "x" {
			t.Fatalf("folder-target refusal must leave the source: %q", readDisk(t, s))
		}
		if _, statErr := os.Stat(folderTarget); statErr != nil {
			t.Fatalf("folder target must survive: %v", statErr)
		}
	}

	// A broken symlink target must still be refused when overwrite is false.
	brokenSymlink := filepath.Join(dir, "broken.link")
	if err := os.Symlink(filepath.Join(dir, "missing.txt"), brokenSymlink); err == nil {
		s := filepath.Join(dir, "src_symlink.txt")
		if err := os.WriteFile(s, []byte("keep"), 0o644); err != nil {
			t.Fatal(err)
		}
		out, err := runFile(t, "let moved = file.move(\""+s+"\", \""+brokenSymlink+"\") catch problem\n"+
			"    print(error.code(problem))\n"+
			"    print(error.detail(problem, \"reason\"))\n")
		if err != nil {
			t.Fatal(err)
		}
		if out != "file-move\nother\n" {
			t.Fatalf("broken symlink target must be refused: got %q", out)
		}
	}
}

// TestFileMoveReplaceSeam pins the routing that honors overwrite on Windows:
// overwrite true must reach the rename through osReplaceRename (MoveFileEx
// with MOVEFILE_REPLACE_EXISTING there; os.Rename on Unix, where rename(2)
// already replaces), while the omitted default stays on osRename.
func TestFileMoveReplaceSeam(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "s.txt")
	target := filepath.Join(dir, "t.txt")
	if err := os.WriteFile(source, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}

	origReplace := osReplaceRename
	osReplaceRename = func(oldname, newname string) error {
		return &os.LinkError{Op: "rename", Old: oldname, New: newname, Err: syscall.EXDEV}
	}
	defer func() { osReplaceRename = origReplace }()

	out, err := runFile(t, "let moved = file.move(\""+source+"\", \""+target+"\", true) catch problem\n"+
		"    print(error.code(problem))\n"+
		"    print(error.detail(problem, \"reason\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "file-move\nother\n" {
		t.Fatalf("overwrite must fail through the replace seam: got %q", out)
	}
	if readDisk(t, source) != "x" {
		t.Fatalf("injected failure must leave the source: %q", readDisk(t, source))
	}

	// The omitted default never touches the replace seam: it stays on osRename.
	out, err = runFile(t, "let moved = file.move(\""+source+"\", \""+target+"\") catch problem\n"+
		"    print(\"refused\")\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "refused\n" {
		t.Fatalf("default must stay on osRename: got %q", out)
	}
}

func TestFileMoveFailureTaxonomy(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "s.txt")
	target := filepath.Join(dir, "t.txt")
	if err := os.WriteFile(source, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Cross-device moves fail with the platform's error: no copy fallback.
	origRename := osRename
	osRename = func(oldname, newname string) error {
		return &os.LinkError{Op: "rename", Old: oldname, New: newname, Err: syscall.EXDEV}
	}
	defer func() { osRename = origRename }()
	out, err := runFile(t, "let moved = file.move(\""+source+"\", \""+target+"\") catch problem\n"+
		"    print(error.code(problem))\n"+
		"    print(error.detail(problem, \"reason\"))\n"+
		"    print(error.detail(problem, \"target\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "file-move\nother\n"+target+"\n" {
		t.Fatalf("cross-device: got %q", out)
	}
	if readDisk(t, source) != "x" {
		t.Fatalf("cross-device refusal must leave the source: %q", readDisk(t, source))
	}

	// A rename the platform refuses classifies by the shared taxonomy.
	osRename = func(oldname, newname string) error {
		return &os.LinkError{Op: "rename", Old: oldname, New: newname, Err: syscall.EACCES}
	}
	out, err = runFile(t, "let moved = file.move(\""+source+"\", \""+target+"\") catch problem\n"+
		"    print(error.detail(problem, \"reason\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "permission-denied\n" {
		t.Fatalf("permission reason: got %q", out)
	}
}

// TestFileOpsWordSignatures pins the inferred effective signature and the
// propagation of the Error family through try, like file.write's.
func TestFileOpsWordSignatures(t *testing.T) {
	dir := t.TempDir()
	source := "word ensure(folder: String)\n" +
		"    file.make-folder(folder, true) try\n" +
		"ensure(\"" + filepath.Join(dir, "w") + "\") try\n" +
		"print(\"ready\")\n"
	var out strings.Builder
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "ready\n" {
		t.Fatalf("got %q", out.String())
	}

	var session strings.Builder
	s := NewSession(strings.NewReader(""), &session, nil, nil)
	if _, err := s.Enter("word ensure(folder: String)\n    file.make-folder(folder, true) try\n\n"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(s.Words(), "\n"), "ensure(folder: String) -> Result<Unit, Error>") {
		t.Fatalf("words %v", s.Words())
	}

}

func TestFileOpsDefaultsAndPartials(t *testing.T) {
	dir := t.TempDir()

	// Omitted mode defaults are false: one level, nonrecursive, no overwrite.
	nested := filepath.Join(dir, "a", "b")
	if _, err := runFile(t, "file.make-folder(\""+nested+"\") try\n"); err == nil {
		t.Fatal("omitted parents default must stay false")
	}
	leaf := filepath.Join(dir, "leaf")
	occupied := filepath.Join(leaf, "x.txt")
	out, err := runFile(t, "file.make-folder(\""+leaf+"\", true) try\n"+
		"file.write(\"x\", \""+occupied+"\") try\n"+
		"let gone = file.delete(\""+leaf+"\") catch problem\n"+
		"    print(\"kept by default\")\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "kept by default\n" {
		t.Fatalf("nonempty delete: got %q", out)
	}

	// A partial keeps the omitted default deferred across invocations.
	deferred := filepath.Join(dir, "deferred.txt")
	collision := filepath.Join(dir, "collision.txt")
	if err := os.WriteFile(collision, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	source := "let mover = file.move _, \"" + collision + "\"\n" +
		"let refused = mover(\"" + deferred + "\") catch problem\n" +
		"    print(\"refused\")\n"
	out, err = runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if out != "refused\n" {
		t.Fatalf("deferred overwrite default: got %q", out)
	}

	// A captured mode argument applies on every invocation.
	if err := os.WriteFile(deferred, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	source = "let replacer = file.move _, \"" + collision + "\", true\n" +
		"replacer(\"" + deferred + "\") try\n" +
		"print(file.read(\"" + collision + "\") try)\n"
	out, err = runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if out != "new\n" {
		t.Fatalf("captured overwrite: got %q", out)
	}
}

// TestBuiltinTrailingDefaultArity pins every trailing-default entry against
// the checker's parameter count: the argument-count diagnostic names the
// checked minimum and maximum, and both must match the eval-time table. A
// drift would otherwise append defaults from a negative index and panic.
func TestBuiltinTrailingDefaultArity(t *testing.T) {
	for _, word := range []string{"file.write", "file.make-folder", "file.move", "file.read-bytes", "file.read-chunk"} {
		d := builtinTrailingDefaults[word]
		if len(d.values) == 0 {
			t.Fatalf("%s: trailing-default entry carries no values", word)
		}
		want := fmt.Sprintf("%s requires %d to %d arguments, found 0", word, d.arity-len(d.values), d.arity)
		if got := runError(t, word+"() try\n"); !strings.Contains(got, want) {
			t.Errorf("%s: checker/table arity drift: wanted %q, got %q", word, want, got)
		}
	}
}

func TestFileOpsCallDiagnostics(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct{ source, want string }{
		{"file.make-folder() try\n", "file.make-folder requires 1 to 2 arguments, found 0"},
		{"file.make-folder(\"a\", true, 1) try\n", "file.make-folder requires 1 to 2 arguments, found 3"},
		{"file.make-folder(1) try\n", "argument 1 of file.make-folder requires type String, found Int"},
		{"file.make-folder(\"a\", 1) try\n", "argument 2 of file.make-folder requires type Bool, found Int"},
		{"file.delete(\"a\", \"b\") try\n", "file.delete requires 1 argument, found 2"},
		{"file.delete(1) try\n", "argument 1 of file.delete requires type String, found Int"},
		{"file.delete-tree() try\n", "file.delete-tree requires 1 argument, found 0"},
		{"file.delete-tree(\"a\", true) try\n", "file.delete-tree requires 1 argument, found 2"},
		{"file.move(\"a\") try\n", "file.move requires 2 to 3 arguments, found 1"},
		{"file.move(\"a\", \"b\", true, 4) try\n", "file.move requires 2 to 3 arguments, found 4"},
		{"file.move(1, \"b\") try\n", "argument 1 of file.move requires type String, found Int"},
		{"file.move(\"a\", 2) try\n", "argument 2 of file.move requires type String, found Int"},
		{"file.move(\"a\", \"b\", 3) try\n", "argument 3 of file.move requires type Bool, found Int"},
		{"file.make-folder(\"" + dir + "\")\n", "Result must be handled or propagated"},
		{"file.delete(\"" + filepath.Join(dir, "x") + "\")\n", "Result must be handled or propagated"},
		{"file.delete-tree(\"" + filepath.Join(dir, "x") + "\")\n", "Result must be handled or propagated"},
		{"file.move(\"a\", \"b\")\n", "Result must be handled or propagated"},
	} {
		if got := runError(t, tc.source); !strings.Contains(got, tc.want) {
			t.Errorf("source %q: wanted %q, got %q", tc.source, tc.want, got)
		}
	}
}

// The top of the filesystem is never a deletion target: a recursive removal
// starting there would take everything it can on the way. Both words refuse
// it as not permitted before the operating system is asked.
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
	for _, tc := range []struct{ call, code string }{
		{"file.delete(\"" + root + "\")", "file-delete"},
		{"file.delete-tree(\"" + root + "\")", "file-delete"},
		{"file.delete-tree(\"" + root + root + ".\")", "file-delete"},
		// ".." steps that only the operating system resolves to the top.
		{"file.delete-tree(\"" + strings.Repeat(".."+root, 64) + "\")", "file-delete"},
	} {
		out, err := runFile(t, "let gone = "+tc.call+" catch problem\n    print(error.code(problem) + \" \" + error.detail(problem, \"reason\"))\n")
		if err != nil {
			t.Fatal(err)
		}
		if out != tc.code+" permission-denied\n" {
			t.Errorf("%s: got %q, want %q", tc.call, out, tc.code+" permission-denied\\n")
		}
	}
	if reached {
		t.Error("the filesystem root reached the operating system")
	}
}

// TestFileSync pins #290: file.sync flushes a written file's bytes — or a
// folder's directory entries — to durable storage. A missing path fails
// file-sync with reason not-found, a written file and a folder both sync,
// and the 4-line atomic durable commit leaves a readable state.
func TestFileSync(t *testing.T) {
	dir := t.TempDir()

	// A missing path fails inside the Result with the standard reason.
	missing := filepath.Join(dir, "absent.bin")
	out, err := runFile(t, "let r = file.sync(\""+missing+"\") catch problem\n"+
		"    print(error.code(problem) + \" \" + error.detail(problem, \"reason\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "file-sync not-found\n" {
		t.Fatalf("missing path: got %q", out)
	}

	// A written file syncs and stays readable.
	path := filepath.Join(dir, "state.json")
	out, err = runFile(t, "file.write(\"{\\\"n\\\": 1}\", \""+path+"\") try\n"+
		"file.sync(\""+path+"\") try\n"+
		"print(file.read(\""+path+"\") try)\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "{\"n\": 1}\n" {
		t.Fatalf("written file: got %q", out)
	}

	// A folder's directory entries sync cross-platform per the portability
	// contract (a documented no-op on Windows).
	out, err = runFile(t, "file.sync(\""+dir+"\") try\nprint(\"synced\")\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "synced\n" {
		t.Fatalf("directory: got %q", out)
	}

	// The 4-line atomic durable commit: write, sync, rename, sync the
	// parent — the final state is readable and the temporary is gone.
	tmp := filepath.Join(dir, "state.json.tmp")
	out, err = runFile(t,
		"file.write(\"v1\", \""+tmp+"\") try\n"+
			"file.sync(\""+tmp+"\") try\n"+
			"file.move(\""+tmp+"\", \""+path+"\", true) try\n"+
			"file.sync(\""+filepath.Dir(path)+"\") try\n"+
			"print(file.read(\""+path+"\") try)\n"+
			"print(file.exists(\""+tmp+"\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "v1\nfalse\n" {
		t.Fatalf("durable commit: got %q", out)
	}
}
