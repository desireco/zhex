package lang

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func filesSuite(t *testing.T, source string, modules map[string]string) map[string]string {
	t.Helper()
	suite, err := CompileTestFile("store.test.zhex", source, func(name string) (ModuleSource, bool) {
		text, ok := modules[name]
		return ModuleSource{Path: name + ".zhex", Source: text}, ok
	})
	if err != nil {
		t.Fatalf("test file does not compile: %v", err)
	}
	failures := map[string]string{}
	for _, name := range suite.Names() {
		if res := suite.RunTest(name, strings.NewReader(""), nil); res.Err != nil {
			failures[name] = res.Err.Error()
		}
	}
	return failures
}

const filesModule = `word save-note(path: String, body: String)
    file.make-folder(file.directory-of(path), true) try
    file.write(body, path) try

word load-note(path: String) -> String
    file.read(path) try
`

func TestCheckFilesOperationsAndIsolation(t *testing.T) {
	source := `use store

word test-read-write-stream-bytes-and-folders()
    check.files()
    check.clock(instant.parse("2026-05-01T12:00:00Z") try)
    store.save-note("/notes/first.txt", "hello\nworld\n") try
    check.true(file.exists("/notes/first.txt") try)
    check.equal(store.load-note("/notes/first.txt") try, "hello\nworld\n")
    check.equal(file.size("/notes/first.txt") try, 12)
    check.equal(instant.to-string(file.modified("/notes/first.txt") try), "2026-05-01T12:00:00Z")
    check.equal(file.list("/notes") try, ["first.txt"])
    # Append and stream lines.
    file.write("third\n", "/notes/first.txt", true) try
    let seen: List<String> = []
    for line in file.stream("/notes/first.txt")
        list.append(seen, line)
    check.equal(seen, ["hello", "world", "third"])
    # Open line-mode and byte-mode handles.
    let lh = file.open("/notes/first.txt") try
    check.equal(file.read-line(lh) try, Option.Some("hello"))
    file.close(lh)
    let raw = bytes.from-list([0x68, 0x69, 0xff]) try
    file.write-bytes(raw, "/notes/bin.dat") try
    check.equal(file.read-lossy("/notes/bin.dat") try, "hi\uFFFD")
    let got-bytes = file.read-bytes("/notes/bin.dat", 10) try
    check.equal(bytes.length(got-bytes), 3)
    let bh = file.open-bytes("/notes/bin.dat") try
    let chunk = file.read-chunk(bh, 2) try
    check.true(chunk is Option.Some(_))
    file.close(bh)
    # Move, sync, set-mode, write-private, make-folder-private, make-temp-folder, delete, delete-tree.
    file.sync("/notes/first.txt") try
    file.set-mode("/notes/first.txt", 0o600) try
    file.write-private("secret", "/notes/secret.txt") try
    file.make-folder-private("/private/deep", true) try
    let tmp = file.make-temp-folder("case-") try
    check.true(file.exists(tmp) try)
    file.move("/notes/secret.txt", "/notes/moved.txt", false) try
    check.false(file.exists("/notes/secret.txt") try)
    check.true(file.exists("/notes/moved.txt") try)
    file.delete("/notes/moved.txt") try
    check.false(file.exists("/notes/moved.txt") try)
    file.delete-tree("/notes") try
    check.false(file.exists("/notes") try)
    # Advisory locks in memory.
    let l1 = file.lock("/app.lock") try
    let busy = file.lock("/app.lock") catch err
        check.equal(error.code(err), "file-lock")
        check.equal(error.detail(err, "reason"), "busy")
        l1
    file.unlock(l1)
    let l2 = file.lock("/app.lock") try
    file.unlock(l2)
    check.true(file.free-space("/") try > 0)

word test-isolated-from-previous-test()
    check.files()
    check.false(file.exists("/notes/first.txt") try)
    check.false(file.exists("/private/deep") try)
    check.false(file.exists("/app.lock") try)

word test-fail-next-write-one-shot-and-reasons()
    check.files()
    check.fail-next-write("permission-denied")
    var code = ""
    var reason = ""
    var phase = ""
    file.write("a", "/a.txt") catch err
        code = error.code(err)
        reason = error.detail(err, "reason")
        phase = error.detail(err, "phase")
    check.equal(code, "file-write")
    check.equal(reason, "permission-denied")
    check.equal(phase, "write")
    check.false(file.exists("/a.txt") try)
    # The failure was one-shot: the next write succeeds.
    file.write("ok", "/a.txt") try
    check.equal(file.read("/a.txt") try, "ok")
    # Default reason is "other".
    check.fail-next-write()
    var def-reason = ""
    file.write-private("b", "/b.txt") catch err
        def-reason = error.detail(err, "reason")
    check.equal(def-reason, "other")
`
	for name, failure := range filesSuite(t, source, map[string]string{"store": filesModule}) {
		t.Errorf("%s: %s", name, failure)
	}
}

func TestCheckFilesEveryErrorCodeMatchesDisk(t *testing.T) {
	source := `word test-all-error-codes()
    check.files()
    # file-open (not-found and directory)
    var c = ""
    var r = ""
    file.read("/missing.txt") catch err
        c = error.code(err)
        r = error.detail(err, "reason")
        ""
    check.equal(c, "file-open")
    check.equal(r, "not-found")
    file.make-folder("/dir") try
    file.read("/dir") catch err
        c = error.code(err)
        r = error.detail(err, "reason")
        ""
    check.equal(c, "file-open")
    check.equal(r, "other")
    # file-utf8
    file.write-bytes(bytes.from-list([0xff, 0xfe]) try, "/bad.txt") try
    file.read("/bad.txt") catch err
        c = error.code(err)
        r = error.detail(err, "reason")
        ""
    check.equal(c, "file-utf8")
    check.equal(r, "invalid-utf8")
    # file-read (too-large and invalid-argument)
    file.read-bytes("/bad.txt", 1) catch err
        c = error.code(err)
        r = error.detail(err, "reason")
        bytes.empty()
    check.equal(c, "file-read")
    check.equal(r, "too-large")
    file.read-bytes("/bad.txt", -1) catch err
        c = error.code(err)
        r = error.detail(err, "reason")
        bytes.empty()
    check.equal(c, "file-read")
    check.equal(r, "invalid-argument")
    # file-write (missing parent)
    file.write("x", "/nope/a.txt") catch err
        c = error.code(err)
        r = error.detail(err, "reason")
    check.equal(c, "file-write")
    check.equal(r, "not-found")
    # file-list (not-found and not a directory)
    file.list("/missing-dir") catch err
        c = error.code(err)
        r = error.detail(err, "reason")
        []
    check.equal(c, "file-list")
    check.equal(r, "not-found")
    file.list("/bad.txt") catch err
        c = error.code(err)
        r = error.detail(err, "reason")
        []
    check.equal(c, "file-list")
    check.equal(r, "other")
    # file-size, file-modified, file-free-space, file-sync (not-found)
    file.size("/missing") catch err
        c = error.code(err)
        0
    check.equal(c, "file-size")
    file.modified("/missing") catch err
        c = error.code(err)
        instant.now()
    check.equal(c, "file-modified")
    file.free-space("/missing") catch err
        c = error.code(err)
        0
    check.equal(c, "file-free-space")
    file.sync("/missing") catch err
        c = error.code(err)
    check.equal(c, "file-sync")
    # file-make-folder (exists and missing parent)
    file.make-folder("/dir") catch err
        c = error.code(err)
    check.equal(c, "file-make-folder")
    file.make-folder("/no-parent/child") catch err
        c = error.code(err)
        r = error.detail(err, "reason")
    check.equal(c, "file-make-folder")
    check.equal(r, "not-found")
    # file-delete (root, missing, non-empty folder) and file-delete-tree (root, dot)
    file.delete("/") catch err
        c = error.code(err)
        r = error.detail(err, "reason")
    check.equal(c, "file-delete")
    check.equal(r, "permission-denied")
    file.write("hi", "/dir/inside.txt") try
    file.delete("/dir") catch err
        c = error.code(err)
        r = error.detail(err, "reason")
    check.equal(c, "file-delete")
    check.equal(r, "other")
    file.delete-tree("/dir/.") catch err
        c = error.code(err)
    check.equal(c, "file-delete")
    # file-move (target exists without overwrite, target is folder, source missing)
    file.write("a", "/a.txt") try
    file.write("b", "/b.txt") try
    file.move("/a.txt", "/b.txt", false) catch err
        c = error.code(err)
    check.equal(c, "file-move")
    file.move("/a.txt", "/dir", true) catch err
        c = error.code(err)
    check.equal(c, "file-move")
    file.move("/missing", "/c.txt", true) catch err
        c = error.code(err)
        r = error.detail(err, "reason")
    check.equal(c, "file-move")
    check.equal(r, "not-found")
    # file-mode (invalid mode and missing file)
    file.set-mode("/a.txt", 0o1000) catch err
        c = error.code(err)
        r = error.detail(err, "reason")
    check.equal(c, "file-mode")
    check.equal(r, "invalid-argument")
    file.set-mode("/missing", 0o600) catch err
        c = error.code(err)
        r = error.detail(err, "reason")
    check.equal(c, "file-mode")
    check.equal(r, "not-found")
`
	for name, failure := range filesSuite(t, source, nil) {
		t.Errorf("%s: %s", name, failure)
	}
}

func TestCheckFilesRefusesProcAndDoesNotTouchDisk(t *testing.T) {
	dir := t.TempDir()
	realPath := filepath.Join(dir, "real.txt")
	source := `word _try-spawn() -> String
    let no-env: Map<String, String> = {}
    let _p = proc.spawn(["echo", "hi"], ".", false, no-env, "discard") catch err
        return error.code(err) + ":" + error.message(err)
    "spawned"

word test-proc-refused-in-memory()
    check.files()
    file.make-folder(` + `"` + dir + `"` + `, true) try
    file.write("ghost", ` + `"` + realPath + `"` + `) try
    let spawn-res = _try-spawn()
    check.true(text.starts-with(spawn-res, "check-files:"), spawn-res)
    check.true(text.contains(spawn-res, "in-memory"), spawn-res)
    let no-env: Map<String, String> = {}
    var run-code = ""
    proc.run(["echo", "hi"], ".", 1000, "", 1000, false, false, no-env) catch err
        run-code = error.code(err)
        Json.Null
    check.equal(run-code, "check-files")
    var url-code = ""
    proc.open-url("https://example.com") catch err
        url-code = error.code(err)
    check.equal(url-code, "check-files")
`
	for name, failure := range filesSuite(t, source, nil) {
		t.Errorf("%s: %s", name, failure)
	}
	if _, err := os.Stat(realPath); !os.IsNotExist(err) {
		t.Fatalf("in-memory write touched real disk at %s", realPath)
	}
}

func TestCheckFilesOnlyInTestFilesAndRefusedForms(t *testing.T) {
	for _, line := range []string{"check.files()\n", "check.fail-next-write()\n"} {
		_, err := CompileModules("app.zhex", line, nil)
		if err == nil || !strings.Contains(err.Error(), "stands only in a *.test.zhex file") {
			t.Errorf("%q in app.zhex: got %v", line, err)
		}
	}
	for source, want := range map[string]string{
		"check.files(1)\n":                   "argument",
		"let f = check.files\n":              "check.files",
		"let f = check.fail-next-write(_)\n": "cannot be partially applied",
		"check.fail-next-write(1)\n":         "String",
	} {
		_, err := CompileModules("a.test.zhex", source, nil)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", source, err, want)
		}
	}
	// Calling check.fail-next-write without check.files() fails clearly.
	failure := filesSuite(t, "word test-no-memfs()\n    check.fail-next-write()\n", nil)["test-no-memfs"]
	if !strings.Contains(failure, "requires check.files()") {
		t.Fatalf("expected requires check.files() failure, got %q", failure)
	}
}

func TestCheckFilesLockTraceDoesNotPanic(t *testing.T) {
	source := `word test-lock-trace()
    check.files()
    let l = file.lock("/a.lock") try
    file.unlock(l)
`
	suite, err := CompileTestFile("lock_trace.test.zhex", source, nil)
	if err != nil {
		t.Fatal(err)
	}
	var trace strings.Builder
	res := suite.RunTest("test-lock-trace", strings.NewReader(""), &trace)
	if res.Err != nil {
		t.Fatalf("unexpected error tracing memfs lock: %v", res.Err)
	}
	if !strings.Contains(trace.String(), `lock(\"/a.lock\")`) {
		t.Fatalf("expected memfs lock in trace output, got:\n%s", trace.String())
	}
}
