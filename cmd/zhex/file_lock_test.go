package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func writeZhexProgram(t *testing.T, dir, name, source string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// waitForOutput blocks until the process buffer contains want, bounded.
func waitForOutput(t *testing.T, buf *syncBuffer, want string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(buf.String(), want) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %q in %q", want, buf.String())
}

func runProgram(t *testing.T, source string) (string, int) {
	t.Helper()
	return runProgramIn(t, t.TempDir(), source)
}

// runProgramIn runs source from dir; callers that hold a hostile umask
// must pass a folder created before the umask was set (MkdirTemp's 0700
// would itself be masked).
func runProgramIn(t *testing.T, dir, source string) (string, int) {
	t.Helper()
	path := writeZhexProgram(t, dir, "program.zhex", source)
	var out, diagnostics strings.Builder
	code := run([]string{"run", path}, strings.NewReader(""), &out, &diagnostics)
	return out.String() + diagnostics.String(), code
}

// TestRunLockCrossProcessExclusiveBusy: a holder child process owns the
// lock; a contender run reports file-lock busy; after the holder releases,
// the contender's successor acquires.
func TestRunLockCrossProcessExclusiveBusy(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session.lock")
	release := filepath.Join(dir, "release")
	holderSrc := "let l = file.lock(\"" + path + "\") try\n" +
		"print(\"locked\")\n" +
		"while not file.exists(\"" + release + "\")\n" +
		"    duration.sleep(duration.from-milliseconds(25)) try\n" +
		"file.unlock(l)\n" +
		"print(\"released\")\n"
	holder := writeZhexProgram(t, dir, "holder.zhex", holderSrc)
	p := startCancelProc(t, "run", holder)
	waitForOutput(t, p.out, "locked")

	// The contender (in-process) hits busy.
	contenderSrc := "file.lock(\"" + path + "\") try\n"
	path2 := writeZhexProgram(t, dir, "contender.zhex", contenderSrc)
	var out, diag strings.Builder
	_ = out
	if code := run([]string{"run", path2}, strings.NewReader(""), &out, &diag); code == 0 {
		t.Fatal("contender acquired a held lock")
	} else if !strings.Contains(diag.String(), "the file is locked") {
		t.Fatalf("contender diagnostic %q", diag.String())
	}

	// Release; a fresh acquirer succeeds.
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitForOutput(t, p.out, "released")
	select {
	case <-p.waitDone:
	case <-time.After(5 * time.Second):
		t.Fatal("holder did not exit")
	}
	acq := "let l = file.lock(\"" + path + "\") try\nprint(\"free\")\nfile.unlock(l)\n"
	if output, code := runProgram(t, acq); code != 0 || output != "free\n" {
		t.Fatalf("acquirer: %q code %d", output, code)
	}
}

// TestRunLockBlockingWaitsForRelease: the blocking form waits for the
// holder's release inside one zhex run.
func TestRunLockBlockingWaitsForRelease(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "blocking.lock")
	release := filepath.Join(dir, "release")
	holder := startCancelProc(t, "run", writeZhexProgram(t, dir, "holder.zhex",
		"let l = file.lock(\""+path+"\") try\n"+
			"print(\"locked\")\n"+
			"while not file.exists(\""+release+"\")\n"+
			"    duration.sleep(duration.from-milliseconds(25)) try\n"+
			"file.unlock(l)\n"+
			"print(\"released\")\n"))
	waitForOutput(t, holder.out, "locked")

	waiterDone := make(chan string, 1)
	go func() {
		output, _ := runProgram(t, "let l = file.lock(\""+path+"\", false, true) try\nprint(\"acquired\")\nfile.unlock(l)\n")
		waiterDone <- output
	}()
	time.Sleep(50 * time.Millisecond)
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case output := <-waiterDone:
		if output != "acquired\n" {
			t.Fatalf("blocking waiter output %q", output)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("blocking waiter did not finish")
	}
	waitForOutput(t, holder.out, "released")
}

// TestRunLockProcessExitReleases: a holder child process that exits
// without unlocking (normal exit and console.exit) releases the advisory
// lock with the process.
func TestRunLockProcessExitReleases(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "exit.lock")
	for _, holder := range []string{
		"let l = file.lock(\"" + path + "\") try\nprint(\"locked\")\n",
		"let l = file.lock(\"" + path + "\") try\nprint(\"locked\")\nconsole.exit(0)\n",
	} {
		p := startCancelProc(t, "run", writeZhexProgram(t, dir, "holder.zhex", holder))
		waitForOutput(t, p.out, "locked")
		select {
		case <-p.waitDone:
		case <-time.After(5 * time.Second):
			t.Fatal("holder did not exit")
		}
		if output, code := runProgram(t, "let l = file.lock(\""+path+"\") try\nprint(\"free\")\nfile.unlock(l)\n"); code != 0 || output != "free\n" {
			t.Fatalf("after holder exit: %q code %d", output, code)
		}
	}
}

// TestRunLockSameProcessNonReentrant pins the documented per-open-file
// description rule through the CLI.
func TestRunLockSameProcessNonReentrant(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "reentrant.lock")
	src := "let first = file.lock(\"" + path + "\") try\n" +
		"file.lock(\"" + path + "\") catch e\n" +
		"    print(error.code(e))\n" +
		"    print(error.detail(e, \"reason\"))\n" +
		"    file.lock(\"" + filepath.Join(dir, "scratch.lock") + "\") try\n" +
		"print(\"second refused\")\n" +
		"file.unlock(first)\n"
	output, code := runProgramIn(t, dir, src)
	if code != 0 || output != "file-lock\nbusy\nsecond refused\n" {
		t.Fatalf("non-reentrancy: %q code %d", output, code)
	}
}

// TestRunPrivateFilesEndToEnd: private folder, private write, and set-mode
// compose into a 0o700 folder holding a 0o600 file — under a hostile umask.
func TestRunPrivateFilesEndToEnd(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "app")
	token := filepath.Join(home, "token")
	src := "file.make-folder-private(\"" + home + "\", true) try\n" +
		"file.write-private(\"secret\", \"" + token + "\") try\n" +
		"file.set-mode(\"" + token + "\", 0o600) try\n" +
		"print(\"stored\")\n"
	if syscall.Getuid() == 0 {
		t.Skip("umask is meaningful for non-root")
	}
	umask := syscall.Umask(0o177)
	defer syscall.Umask(umask)
	output, code := runProgramIn(t, dir, src)
	if code != 0 || output != "stored\n" {
		t.Fatalf("end to end: %q code %d", output, code)
	}
	for _, row := range []struct {
		path string
		want os.FileMode
	}{{home, 0o700}, {token, 0o600}} {
		info, err := os.Stat(row.path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != row.want {
			t.Fatalf("%s mode %o, want %o", row.path, got, row.want)
		}
	}
}
