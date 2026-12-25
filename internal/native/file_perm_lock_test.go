package native

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func nativePerm(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

func TestNativeFileSetMode(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(file, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, "sub")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	diffCase(t, "set-mode",
		"file.set-mode(\""+file+"\", 0o600) try\n"+
			"file.set-mode(\""+folder+"\", 0o700) try\n"+
			"print(\"set\")\n"+
			"file.set-mode(\""+file+"\", 0o1000) catch p\n"+
			"    print(error.code(p))\n"+
			"    print(error.detail(p, \"reason\"))\n"+
			"    print(error.message(p))\n"+
			"    print(error.detail(p, \"path\"))\n", "")
	if got := nativePerm(t, file); got != 0o600 {
		t.Fatalf("file mode %o, want 600", got)
	}
	if got := nativePerm(t, folder); got != 0o700 {
		t.Fatalf("folder mode %o, want 700", got)
	}
}

func TestNativeFileWritePrivate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "token.txt")
	diffCase(t, "write-private",
		"file.write-private(\"secret\", \""+path+"\") try\n"+
			"print(\"wrote\")\n"+
			"file.write-private(\"new\", \""+path+"\") try\n"+
			"print(file.read(\""+path+"\") try)\n"+
			"file.write-private(\"x\", \""+filepath.Join(dir, "no", "token")+"\") try\n", "")
	if got := nativePerm(t, path); got != 0o600 {
		t.Fatalf("created mode %o, want 600", got)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "new" {
		t.Fatalf("contents %q err %v", data, err)
	}
}

func TestNativeFileMakeFolderPrivate(t *testing.T) {
	dir := t.TempDir()
	leaf := filepath.Join(dir, "creds")
	deep := filepath.Join(dir, "a", "b")
	diffCase(t, "make-folder-private",
		"file.make-folder-private(\""+leaf+"\", true) try\n"+
			"file.make-folder-private(\""+deep+"\", true) try\n"+
			"print(\"made\")\n"+
			"file.make-folder-private(\""+leaf+"\", true) try\n", "")
	if got := nativePerm(t, leaf); got != 0o700 {
		t.Fatalf("leaf mode %o, want 700", got)
	}
	if got := nativePerm(t, deep); got != 0o700 {
		t.Fatalf("deep mode %o, want 700", got)
	}
}

func TestNativeFileMakeTempFolder(t *testing.T) {
	base := t.TempDir()
	t.Setenv("TMPDIR", base)
	t.Setenv("TMP", base)
	t.Setenv("TEMP", base)
	source := `word probe() -> String
    let folder = file.make-temp-folder("native-tmp-") try
    defer file.delete-tree(folder) catch problem
        console.err(error.message(problem))
    print(file.exists(folder))
    print(text.starts-with(file.base(folder), "native-tmp-"))
    print(list.length(file.list(folder) try))
    print(file.directory-of(folder) == ` + strconv.Quote(base) + `)
    folder

let folder = probe() try
print(file.exists(folder))
file.make-temp-folder("bad/prefix") catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    print(error.operation(problem))
    print(error.message(problem))
    ""
`
	diffCase(t, "make-temp-folder", source, "")
}

func TestNativeFileLock(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session.lock")
	diffCase(t, "lock-vocab",
		"let l = file.lock(\""+path+"\") try\n"+
			"print(\"locked\")\n"+
			"file.unlock(l)\n"+
			"file.unlock(l)\n"+
			"let l2 = file.lock(\""+path+"\") try\n"+
			"print(\"reacquired\")\n"+
			"file.unlock(l2)\n"+
			"let a = file.lock(\""+path+"\", true) try\n"+
			"let b = file.lock(\""+path+"\", true) try\n"+
			"print(\"shared twice\")\n"+
			"file.unlock(a)\n"+
			"file.unlock(b)\n"+
			"let holder = file.lock(\""+path+"\") try\n"+
			"let caught = file.lock(\""+path+"\") catch p\n"+
			"    print(error.code(p))\n"+
			"    print(error.detail(p, \"reason\"))\n"+
			"    print(error.message(p))\n"+
			"    print(error.operation(p))\n"+
			"    file.lock(\""+path+".scratch\") try\n"+
			"file.unlock(caught)\n"+
			"file.unlock(holder)\n", "")
	if got := nativePerm(t, path); got != 0o600 {
		t.Fatalf("lock file mode %o, want 600", got)
	}
}

// holderSource locks the path, prints "locked", waits for a release marker
// file (no pipes: the native read-line reads /dev/stdin), unlocks, and
// exits.
func holderSource(path, release string) string {
	return "let l = file.lock(\"" + path + "\") try\n" +
		"print(\"locked\")\n" +
		"while not file.exists(\"" + release + "\")\n" +
		"    duration.sleep(duration.from-milliseconds(25)) try\n" +
		"file.unlock(l)\n" +
		"print(\"released\")\n"
}

// startHolder compiles and starts a holder child, returning the process and
// a reader that yields its stdout once "locked" appears.
func startHolder(t *testing.T, dir, name, path string) (*exec.Cmd, *bufio.Reader) {
	t.Helper()
	binary := compileAndBuild(t, name, holderSource(path, filepath.Join(dir, name+".release")))
	stdout, stdoutW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary)
	cmd.Stdout = stdoutW
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stdoutW.Close()
		cmd.Process.Kill()
		cmd.Wait()
	})
	return cmd, bufio.NewReader(stdout)
}

// waitMarker reads one holder stdout line, bounded.
func waitMarker(t *testing.T, reader *bufio.Reader, want string) string {
	t.Helper()
	line := make(chan string, 1)
	go func() {
		text, _ := reader.ReadString('\n')
		line <- text
	}()
	select {
	case text := <-line:
		if !strings.HasPrefix(text, want) {
			t.Fatalf("holder printed %q, want %q", text, want)
		}
		return text
	case <-time.After(10 * time.Second):
		t.Fatalf("holder never printed %q", want)
		return ""
	}
}

// TestNativeFileLockCrossProcess holds the lock in a holder child process,
// proves a contender child gets busy, and that a blocking waiter acquires
// after release.
func TestNativeFileLockCrossProcess(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cross.lock")
	holder, reader := startHolder(t, dir, "lock-holder", path)
	waitMarker(t, reader, "locked")

	// The contender child hits busy while the holder still owns the lock.
	contender := compileAndBuild(t, "lock-contender", "file.lock(\""+path+"\") try\n")
	var contErr bytes.Buffer
	cont := exec.Command(contender)
	cont.Stderr = &contErr
	if err := cont.Run(); err == nil {
		t.Fatal("contender acquired a held lock")
	} else if !strings.Contains(contErr.String(), "the file is locked") {
		t.Fatalf("contender diagnostic: %q (%v)", contErr.String(), err)
	}

	// A blocking waiter acquires once the holder releases (marker file).
	waiter := compileAndBuild(t, "lock-waiter",
		"let l = file.lock(\""+path+"\", false, true) try\nprint(\"acquired\")\nfile.unlock(l)\n")
	if err := os.WriteFile(filepath.Join(dir, "lock-holder.release"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var waitOut bytes.Buffer
	wait := exec.Command(waiter)
	wait.Stdout = &waitOut
	wait.Stderr = os.Stderr
	if err := wait.Run(); err != nil {
		t.Fatalf("waiter failed: %v (%q)", err, waitOut.String())
	}
	if !strings.Contains(waitOut.String(), "acquired") {
		t.Fatalf("waiter output %q", waitOut.String())
	}
	waitMarker(t, reader, "released")
	_ = holder.Wait()
}

// TestNativeFileLockCrossProcessExitReleases: a holder that exits without
// unlocking releases the advisory lock with the process.
func TestNativeFileLockCrossProcessExitReleases(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "exit.lock")
	holder := compileAndBuild(t, "exit-holder",
		"let l = file.lock(\""+path+"\") try\nprint(\"locked\")\n")
	if out, _, code := runBinary(t, holder, ""); code != 0 || !strings.Contains(out, "locked") {
		t.Fatalf("holder: %q exit %d", out, code)
	}
	diffCase(t, "after-exit", "let l = file.lock(\""+path+"\") try\nprint(\"free\")\nfile.unlock(l)\n", "")
}

// TestNativeFileLockBlockingCancelled: SIGINT interrupts a blocking wait
// with the cataloged cancelled error (#337).
func TestNativeFileLockBlockingCancelled(t *testing.T) {
	if syscall.Getuid() < 0 {
		t.Skip("signal test needs Unix")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "cancel.lock")
	holder, reader := startHolder(t, dir, "cancel-holder", path)
	waitMarker(t, reader, "locked")
	waiter := compileAndBuild(t, "cancel-waiter",
		"file.lock(\""+path+"\", false, true) catch e\n"+
			"    print(error.code(e))\n"+
			"    print(error.operation(e))\n"+
			"    print(error.message(e))\n"+
			"    file.lock(\""+path+".scratch\") try\n")
	var waitOut bytes.Buffer
	wait := exec.Command(waiter)
	wait.Stdout = &waitOut
	if err := wait.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if err := wait.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- wait.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("waiter exited with %v (%q)", err, waitOut.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("waiter did not cancel within 10s")
	}
	if !strings.Contains(waitOut.String(), "cancelled") || !strings.Contains(waitOut.String(), "file.lock was cancelled") {
		t.Fatalf("cancel output %q", waitOut.String())
	}
	if err := os.WriteFile(filepath.Join(dir, "cancel-holder.release"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitMarker(t, reader, "released")
	_ = holder.Wait()
}
