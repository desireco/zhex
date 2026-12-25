package lang

import (
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// makeFolder creates a real temp folder with the named entries: names ending
// in "/" become folders, everything else a file. It returns the folder path.
func makeFolder(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range names {
		if strings.HasSuffix(name, "/") {
			if err := os.Mkdir(filepath.Join(dir, strings.TrimSuffix(name, "/")), 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func statDenied(name string) error {
	return &fs.PathError{Op: "stat", Path: name, Err: syscall.EACCES}
}

func TestFileList(t *testing.T) {
	// os.ReadDir order is lexical byte order: dot first, digits before
	// letters, uppercase before lowercase, multibyte code points last.
	dir := makeFolder(t, "b.txt", "A.txt", "10.txt", "2.txt", "zé.txt", ".hidden", "nested/")
	out, err := runFile(t, "let names = file.list(\""+dir+"\") try\nprint(text.join(names, \"|\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	want := ".hidden|10.txt|2.txt|A.txt|b.txt|nested|zé.txt\n"
	if out != want {
		t.Fatalf("got %q, want %q", out, want)
	}

	// An empty folder lists as an empty list.
	empty := t.TempDir()
	out, err = runFile(t, "print(list.length(file.list(\""+empty+"\") try))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "0\n" {
		t.Fatalf("empty folder: got %q", out)
	}

	// Each call returns a fresh list.
	out, err = runFile(t, "let a = file.list(\""+dir+"\") try\n"+
		"let b = file.list(\""+dir+"\") try\n"+
		"list.append(a, \"late\")\n"+
		"print(list.length(a))\nprint(list.length(b))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "8\n7\n" {
		t.Fatalf("fresh lists: got %q", out)
	}

	// The names are Strings and compose with the text words.
	out, err = runFile(t, "let names = file.list(\""+dir+"\") try\nprint(text.upper(names[0]))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != ".HIDDEN\n" {
		t.Fatalf("element type: got %q", out)
	}

	// A flow passes the folder as the data-first argument.
	out, err = runFile(t, "flow \""+dir+"\"\n    file.list try\n    list.length\n    print\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "7\n" {
		t.Fatalf("flow: got %q", out)
	}
}

func TestFileListFailureTaxonomy(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-folder")
	_, err := runFile(t, "let names = file.list(\""+missing+"\") try\nprint(list.length(names))\n")
	code, message := codeOf(t, err)
	if code != "file-list" {
		t.Fatalf("wanted file-list, got %s", code)
	}
	if !strings.Contains(message, missing) || !strings.Contains(message, "no such file or directory") {
		t.Fatalf("message must name the path and the OS error: %q", message)
	}

	// A file passed as the folder argument fails with the OS reason; ENOTDIR
	// is neither not-found nor permission, so the reason is other.
	path := writeFile(t, "x")
	out, err := runFile(t, "let names = file.list(\""+path+"\") catch problem\n"+
		"    print(error.code(problem))\n"+
		"    print(error.detail(problem, \"reason\"))\n"+
		"    text.split(\"\", \"\")\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "file-list\nother\n" {
		t.Fatalf("file as folder: got %q", out)
	}

	// A permission failure classifies as permission-denied.
	origReadDir := osReadDir
	osReadDir = func(string) ([]os.DirEntry, error) { return nil, statDenied("locked") }
	defer func() { osReadDir = origReadDir }()
	out, err = runFile(t, "let names = file.list(\""+filepath.Join(t.TempDir(), "locked")+"\") catch problem\n"+
		"    print(error.detail(problem, \"reason\"))\n"+
		"    text.split(\"\", \"\")\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "permission-denied\n" {
		t.Fatalf("permission reason: got %q", out)
	}
}

// TestFileListElementLimit pins the shared collection limit: a listing beyond
// the runtime element limit fails inside the Result before materializing.
func TestFileListElementLimit(t *testing.T) {
	origReadDir := osReadDir
	osReadDir = func(string) ([]os.DirEntry, error) {
		return make([]os.DirEntry, maxCollectionElements+1), nil
	}
	defer func() { osReadDir = origReadDir }()
	out, err := runFile(t, "let names = file.list(\"huge\") catch problem\n"+
		"    print(error.code(problem))\n"+
		"    text.split(\"\", \"\")\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "collection-limit\n" {
		t.Fatalf("element limit: got %q", out)
	}
	_, err = runFile(t, "let names = file.list(\"huge\") try\nprint(list.length(names))\n")
	if code, message := codeOf(t, err); code != "collection-limit" || !strings.Contains(message, "file.list exceeds element limit") {
		t.Fatalf("wrong limit failure: %s %q", code, message)
	}
}

func TestFileExists(t *testing.T) {
	dir := makeFolder(t, "a.txt")
	path := filepath.Join(dir, "a.txt")

	// Plain Bool: true for file and folder, false for missing — no Result.
	out, err := runFile(t, "print(file.exists(\""+path+"\"))\n"+
		"print(file.exists(\""+dir+"\"))\n"+
		"print(file.exists(\""+filepath.Join(dir, "missing")+"\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "true\ntrue\nfalse\n" {
		t.Fatalf("got %q", out)
	}

	// The plain value is a Bool: usable as a condition and a flow step.
	out, err = runFile(t, "if file.exists(\""+path+"\")\n    print(\"there\")\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "there\n" {
		t.Fatalf("condition: got %q", out)
	}
	out, err = runFile(t, "flow \""+path+"\"\n    file.exists\n    print\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "true\n" {
		t.Fatalf("flow: got %q", out)
	}

	// The checked form is still a Result: missing stays the answer false.
	out, err = runFile(t, "print(file.exists(\""+filepath.Join(dir, "missing")+"\") try)\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "false\n" {
		t.Fatalf("checked missing: got %q", out)
	}
}

func TestFileExistsCheckedVersusPlain(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "locked")

	// Any stat failure beyond not-found is a runtime diagnostic in the plain
	// form, and a caught Error in the checked form.
	origStat := osStat
	osStat = func(string) (fs.FileInfo, error) { return nil, statDenied(path) }
	defer func() { osStat = origStat }()

	_, err := runFile(t, "print(file.exists(\""+path+"\"))\n")
	code, message := codeOf(t, err)
	if code != "file-exists" {
		t.Fatalf("wanted file-exists, got %s", code)
	}
	if !strings.Contains(message, path) {
		t.Fatalf("message must name the path: %q", message)
	}

	out, err := runFile(t, "let ok = file.exists(\""+path+"\") catch problem\n"+
		"    print(error.code(problem))\n"+
		"    print(error.detail(problem, \"reason\"))\n"+
		"    true\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "file-exists\npermission-denied\n" {
		t.Fatalf("checked form: got %q", out)
	}

	// try propagates the Error family to the enclosing word.
	_, err = runFile(t, "word has(p: String)\n    file.exists(p) try\nhas(\""+path+"\") try\n")
	if code, _ := codeOf(t, err); code != "file-exists" {
		t.Fatalf("propagation: wanted file-exists, got %s", code)
	}
}

func TestFileExistsWordSignatures(t *testing.T) {
	// A plain exists keeps a word pure: the success type is Bool.
	source := "word has(p: String)\n    file.exists(p)\nprint(has(\"no-such-zhex-path\"))\n"
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if out != "false\n" {
		t.Fatalf("pure word: got %q", out)
	}

	// An escaping try infers the effective Result<Bool, Error> signature.
	var session strings.Builder
	s := NewSession(strings.NewReader(""), &session, nil, nil)
	if _, err := s.Enter("word has(p: String)\n    file.exists(p) try\n\n"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(s.Words(), "\n"), "has(p: String) -> Result<Bool, Error>") {
		t.Fatalf("words %v", s.Words())
	}
}

func TestFileSize(t *testing.T) {
	dir := makeFolder(t)
	empty := writeFile(t, "")
	multibyte := writeFile(t, "héllo 🌍\n") // bytes, not code points

	out, err := runFile(t, "print(file.size(\""+empty+"\") try)\n"+
		"print(file.size(\""+multibyte+"\") try)\n"+
		"print(file.size(\""+dir+"\") try)\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "0\n12\n0\n" {
		t.Fatalf("got %q", out)
	}

	// The flow seed is the path.
	out, err = runFile(t, "flow \""+multibyte+"\"\n    file.size try\n    print\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "12\n" {
		t.Fatalf("flow: got %q", out)
	}

	missing := filepath.Join(t.TempDir(), "missing.txt")
	_, err = runFile(t, "print(file.size(\""+missing+"\") try)\n")
	code, message := codeOf(t, err)
	if code != "file-size" {
		t.Fatalf("wanted file-size, got %s", code)
	}
	if !strings.Contains(message, missing) || !strings.Contains(message, "no such file or directory") {
		t.Fatalf("message must name the path and the OS error: %q", message)
	}

	out, err = runFile(t, "let n = file.size(\""+missing+"\") catch problem\n"+
		"    print(error.detail(problem, \"reason\"))\n"+
		"    0\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "not-found\n" {
		t.Fatalf("reason: got %q", out)
	}

	origStat := osStat
	osStat = func(string) (fs.FileInfo, error) { return nil, statDenied("locked") }
	defer func() { osStat = origStat }()
	out, err = runFile(t, "let n = file.size(\"locked\") catch problem\n"+
		"    print(error.detail(problem, \"reason\"))\n"+
		"    0\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "permission-denied\n" {
		t.Fatalf("permission reason: got %q", out)
	}
}

func TestFileModified(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	first := time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)
	if err := os.Chtimes(path, first, first); err != nil {
		t.Fatal(err)
	}
	out, err := runFile(t, "print(instant.to-string(file.modified(\""+path+"\") try))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "2024-05-06T07:08:09Z\n" {
		t.Fatalf("file modified: got %q", out)
	}

	// A later change reads back as the new time.
	second := first.Add(2 * time.Hour)
	if err := os.Chtimes(path, second, second); err != nil {
		t.Fatal(err)
	}
	out, err = runFile(t, "print(instant.to-string(file.modified(\""+path+"\") try))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "2024-05-06T09:08:09Z\n" {
		t.Fatalf("updated modified: got %q", out)
	}

	// The flow seed is the path.
	out, err = runFile(t, "flow \""+path+"\"\n    file.modified try\n    instant.to-string\n    print\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "2024-05-06T09:08:09Z\n" {
		t.Fatalf("flow: got %q", out)
	}

	// Unlike file.size, which reports 0 for a folder, file.modified reports
	// the folder's own last-change time.
	folder := filepath.Join(dir, "folder")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	folderAt := time.Date(2023, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(folder, folderAt, folderAt); err != nil {
		t.Fatal(err)
	}
	out, err = runFile(t, "print(instant.to-string(file.modified(\""+folder+"\") try))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "2023-01-02T03:04:05Z\n" {
		t.Fatalf("folder modified: got %q", out)
	}

	// Symbolic links are followed like file.size.
	link := filepath.Join(dir, "link")
	if err := os.Symlink(path, link); err == nil {
		out, err = runFile(t, "print(instant.to-string(file.modified(\""+link+"\") try))\n")
		if err != nil {
			t.Fatal(err)
		}
		if out != "2024-05-06T09:08:09Z\n" {
			t.Fatalf("link modified: got %q", out)
		}
		broken := filepath.Join(dir, "broken")
		if err := os.Symlink(filepath.Join(dir, "missing.txt"), broken); err == nil {
			out, err = runFile(t, "let t = file.modified(\""+broken+"\") catch problem\n"+
				"    print(error.code(problem))\n"+
				"    print(error.detail(problem, \"reason\"))\n"+
				"    instant.parse(\"2024-01-01T00:00:00Z\") try\n")
			if err != nil {
				t.Fatal(err)
			}
			if out != "file-modified\nnot-found\n" {
				t.Fatalf("broken link: got %q", out)
			}
		}
	}

	// A missing path behaves as with file.size: file-modified, not-found,
	// naming the path and the operating system's reason.
	missing := filepath.Join(dir, "missing.txt")
	_, err = runFile(t, "print(instant.to-string(file.modified(\""+missing+"\") try))\n")
	code, message := codeOf(t, err)
	if code != "file-modified" {
		t.Fatalf("wanted file-modified, got %s", code)
	}
	if !strings.Contains(message, missing) || !strings.Contains(message, "no such file or directory") {
		t.Fatalf("message must name the path and the OS error: %q", message)
	}
	out, err = runFile(t, "let t = file.modified(\""+missing+"\") catch problem\n"+
		"    print(error.code(problem))\n"+
		"    print(error.detail(problem, \"reason\"))\n"+
		"    print(error.detail(problem, \"path\"))\n"+
		"    instant.parse(\"2024-01-01T00:00:00Z\") try\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "file-modified\nnot-found\n"+missing+"\n" {
		t.Fatalf("missing details: got %q", out)
	}

	origStat := osStat
	osStat = func(string) (fs.FileInfo, error) { return nil, statDenied("locked") }
	defer func() { osStat = origStat }()
	out, err = runFile(t, "let t = file.modified(\"locked\") catch problem\n"+
		"    print(error.detail(problem, \"reason\"))\n"+
		"    instant.parse(\"2024-01-01T00:00:00Z\") try\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "permission-denied\n" {
		t.Fatalf("permission reason: got %q", out)
	}
}

// makeLockedPathFixture builds the shared path-inspection tree: an unreadable
// file and folder, readable entries, links to a file, a folder, and nowhere,
// and a plain file used for a path below it. The shared fixture is
// ../wasm/testdata/path-inspect-locked.zhex.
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

// The shared path-inspection fixture (#474): path-only words ask without
// opening a file, so an unreadable file and folder, links, a missing path,
// and a path below a plain file answer as the interpreter does; a word that
// reads still opens the file, and a folder one may not enter keeps the
// interpreter's error. Root reads everything, so the case is skipped there.
func TestFileInspectPermissionsFixture(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read a 000 file, so the permission edge does not exist")
	}
	source, err := os.ReadFile("../wasm/testdata/path-inspect-locked.zhex")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(makeLockedPathFixture(t))
	out, err := runFile(t, string(source))
	if err != nil {
		t.Fatal(err)
	}
	want := `locked file exists=true
locked dir exists=true
open file exists=true
open dir exists=true
link file exists=true
link dir exists=true
broken link exists=false
missing exists=false
locked file size=7
locked dir size=0
open file size=6
open dir size=0
link file size=6
link dir size=0
broken link size error=file-size/not-found cannot get the size of "link-broken": stat link-broken: no such file or directory
missing size error=file-size/not-found cannot get the size of "missing.txt": stat missing.txt: no such file or directory
below plain size error=file-size/other cannot get the size of "open.txt/below": stat open.txt/below: not a directory
below locked dir size error=file-size/permission-denied cannot get the size of "locked-dir/inside.txt": stat locked-dir/inside.txt: permission denied
locked dir list error=file-list/permission-denied cannot list "locked-dir": open locked-dir: permission denied
locked dir inside list error=file-list/permission-denied cannot list "locked-dir/inside.txt": open locked-dir/inside.txt: permission denied
open dir list=child.txt
link dir list=child.txt
link file list error=file-list/other cannot list "link-file": open link-file: not a directory
broken link list error=file-list/not-found cannot list "link-broken": open link-broken: no such file or directory
missing list error=file-list/not-found cannot list "missing.txt": open missing.txt: no such file or directory
below plain list error=file-list/other cannot list "open.txt/below": open open.txt/below: not a directory
locked file read error=file-open/permission-denied cannot open "locked.txt": open locked.txt: permission denied
locked dir read error=file-open/permission-denied cannot open "locked-dir": open locked-dir: permission denied
locked dir inside read error=file-open/permission-denied cannot open "locked-dir/inside.txt": open locked-dir/inside.txt: permission denied
open file read=hello

link file read=hello

link dir read error=file-open/other cannot open "link-dir": read link-dir: is a directory
broken link read error=file-open/not-found cannot open "link-broken": open link-broken: no such file or directory
missing read error=file-open/not-found cannot open "missing.txt": open missing.txt: no such file or directory
below plain read error=file-open/other cannot open "open.txt/below": open open.txt/below: not a directory
locked dir parents mkdir ok
locked dir plain mkdir error=file-make-folder/other cannot create folder "locked-dir": mkdir locked-dir: file exists
link dir parents mkdir ok
below locked dir mkdir error=file-make-folder/permission-denied cannot create folder "locked-dir/new": mkdir locked-dir/new: permission denied
below locked dir parents mkdir error=file-make-folder/permission-denied cannot create folder "locked-dir/new": mkdir locked-dir/new: permission denied
onto locked file move error=file-move/other cannot move "open.txt" to "locked.txt": the target exists
onto locked dir move error=file-move/other cannot move "open.txt" to "locked-dir": the target is a folder
`
	if out != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
}

// The WASI host's recursive removal opens folders without following links
// (#474): unlink can refuse a link in a shared folder, and the walk must fail
// there rather than empty the folder the link points to.
func TestWASIRecursiveRemovalNeverFollowsLinks(t *testing.T) {
	start := strings.Index(watWasiCore, "(func $wasi_rmrf")
	if start < 0 {
		t.Fatal("no $wasi_rmrf in the WASI host")
	}
	body := watWasiCore[start:]
	body = body[:strings.Index(body, "\n(func ")+1]
	if n := strings.Count(body, "$wasi.path_open"); n != 1 {
		t.Fatalf("$wasi_rmrf opens %d times, want 1", n)
	}
	if !strings.Contains(body, "(call $wasi.path_open (i32.const 3) (i32.const 0) ") {
		t.Fatal("$wasi_rmrf must open with lookupflags 0, so that it never follows a link")
	}
}

func TestFileFreeSpace(t *testing.T) {
	dir := makeFolder(t, "a.txt")

	// Any existing path answers the bytes available on its volume: a folder
	// and a file on the same volume agree. statfs moves whenever anything
	// writes to the volume — under a full suite other packages' tests build
	// while this one runs — so the two readings agree within one percent: a
	// wrong answer for one kind of path (a file's own size, or the volume's
	// total) misses that bound by far more than writes landing between two
	// adjacent reads can move it.
	out, err := runFile(t, "print(file.free-space(\""+dir+"\") try)\n"+
		"print(file.free-space(\""+filepath.Join(dir, "a.txt")+"\") try)\n")
	if err != nil {
		t.Fatal(err)
	}
	readings := strings.Split(strings.TrimSpace(out), "\n")
	if len(readings) != 2 {
		t.Fatalf("want a reading per path, got %q", out)
	}
	free := make([]int64, len(readings))
	for i, reading := range readings {
		n, err := strconv.ParseInt(reading, 10, 64)
		if err != nil || n <= 0 {
			t.Fatalf("reading %d is %q, want the bytes available on the volume", i+1, reading)
		}
		free[i] = n
	}
	larger, gap := max(free[0], free[1]), max(free[0]-free[1], free[1]-free[0])
	if gap > larger/100 {
		t.Fatalf("a folder and a file on the same volume read %d and %d bytes free, %d apart", free[0], free[1], gap)
	}

	missing := filepath.Join(t.TempDir(), "missing")
	_, err = runFile(t, "print(file.free-space(\""+missing+"\") try)\n")
	code, message := codeOf(t, err)
	if code != "file-free-space" {
		t.Fatalf("wanted file-free-space, got %s", code)
	}
	if !strings.Contains(message, missing) {
		t.Fatalf("message must name the path: %q", message)
	}

	out, err = runFile(t, "let n = file.free-space(\""+missing+"\") catch problem\n"+
		"    print(error.detail(problem, \"reason\"))\n"+
		"    0\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "not-found\n" {
		t.Fatalf("reason: got %q", out)
	}

	origFree := osFreeSpace
	osFreeSpace = func(string) (int64, error) { return 0, statDenied("locked") }
	defer func() { osFreeSpace = origFree }()
	out, err = runFile(t, "let n = file.free-space(\"locked\") catch problem\n"+
		"    print(error.detail(problem, \"reason\"))\n"+
		"    0\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "permission-denied\n" {
		t.Fatalf("permission reason: got %q", out)
	}
}

// TestFileListInfersResultWord pins the inferred effective signature, like
// file.write's.
func TestFileListInfersResultWord(t *testing.T) {
	dir := makeFolder(t, "a.txt", "b.txt")
	source := "word names(folder: String)\n" +
		"    file.list(folder) try\n" +
		"let names = names(\"" + dir + "\") try\n" +
		"print(list.length(names))\n"
	var out strings.Builder
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\n" {
		t.Fatalf("got %q", out.String())
	}

	var session strings.Builder
	s := NewSession(strings.NewReader(""), &session, nil, nil)
	if _, err := s.Enter("word names(folder: String)\n    file.list(folder) try\n\n"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(s.Words(), "\n"), "names(folder: String) -> Result<List<String>, Error>") {
		t.Fatalf("words %v", s.Words())
	}
}

// TestFileModifiedInfersResultWord pins the inferred effective signature.
func TestFileModifiedInfersResultWord(t *testing.T) {
	var session strings.Builder
	s := NewSession(strings.NewReader(""), &session, nil, nil)
	if _, err := s.Enter("word changed(p: String)\n    file.modified(p) try\n\n"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(s.Words(), "\n"), "changed(p: String) -> Result<Instant, Error>") {
		t.Fatalf("words %v", s.Words())
	}
}

func TestFileInspectCallDiagnostics(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct{ source, want string }{
		{"print(file.list(\"x\", \"y\") try)\n", "file.list requires 1 argument, found 2"},
		{"print(file.list(1) try)\n", "argument 1 of file.list requires type String, found Int"},
		{"print(file.exists(1))\n", "argument 1 of file.exists requires type String, found Int"},
		{"print(file.exists())\n", "file.exists requires 1 argument, found 0"},
		{"print(file.size(1) try)\n", "argument 1 of file.size requires type String, found Int"},
		{"print(file.modified(1) try)\n", "argument 1 of file.modified requires type String, found Int"},
		{"print(file.modified() try)\n", "file.modified requires 1 argument, found 0"},
		{"print(file.free-space(1) try)\n", "argument 1 of file.free-space requires type String, found Int"},
		{"file.list(\"" + dir + "\")\n", "Result must be handled or propagated"},
		{"file.size(\"" + dir + "\")\n", "Result must be handled or propagated"},
		{"file.modified(\"" + dir + "\")\n", "Result must be handled or propagated"},
		{"file.free-space(\"" + dir + "\")\n", "Result must be handled or propagated"},
	} {
		if got := runError(t, tc.source); !strings.Contains(got, tc.want) {
			t.Errorf("source %q: wanted %q, got %q", tc.source, tc.want, got)
		}
	}
}
