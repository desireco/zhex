package lang

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"zhex/internal/zhexrt"
)

func TestFileLockExclusiveAndShared(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session.lock")
	// file.lock creates the lock file 0o600 and returns a Lock; unlock is Unit.
	out, err := runFile(t, "let l = file.lock(\""+path+"\") try\n"+
		"file.unlock(l)\n"+
		"print(\"released\")\n")
	if err != nil {
		t.Fatal(err)
	}
	_ = out
	if out != "released\n" {
		t.Fatalf("unlock output %q", out)
	}
	if got := filePerm(t, path); got != 0o600 {
		t.Fatalf("lock file mode %o, want 600", got)
	}
	// The lock file remains on disk after unlock.
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("unlock removed the lock file: %v", err)
	}
	// Shared locks coexist; exclusive contends with busy.
	out, err = runFile(t, "let a = file.lock(\""+path+"\", true) try\n"+
		"let b = file.lock(\""+path+"\", true) try\n"+
		"print(\"shared twice\")\n"+
		"file.unlock(a)\n"+
		"file.unlock(b)\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "shared twice\n" {
		t.Fatalf("shared output %q", out)
	}
	holder := zhexrt.FileLock(zhexrt.Pos{}, path, false, false)
	if holder.Err != nil {
		t.Fatal(holder.Err)
	}
	scratch := filepath.Join(dir, "scratch.lock")
	out, err = runFile(t, "file.lock(\""+path+"\") catch e\n"+
		"    print(error.code(e))\n"+
		"    print(error.detail(e, \"reason\"))\n"+
		"    print(error.message(e))\n"+
		"    file.lock(\""+scratch+"\") try\n")
	_ = scratch
	if err != nil {
		t.Fatal(err)
	}
	if out != "file-lock\nbusy\ncannot lock \""+path+"\": the file is locked\n" {
		t.Fatalf("busy details: %q", out)
	}
	holder.Value.Unlock()
}

func TestFileLockSameProcessNonReentrant(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "reentrant.lock")
	// Two locks on one path in one program contend (per open file
	// description) — the second call fails busy like another process.
	out, err := runFile(t, "let first = file.lock(\""+path+"\") try\n"+
		"file.lock(\""+path+"\") catch e\n"+
		"    print(error.detail(e, \"reason\"))\n"+
		"    file.lock(\""+filepath.Join(dir, "scratch.lock")+"\") try\n"+
		"print(\"second refused\")\n"+
		"file.unlock(first)\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "busy\nsecond refused\n" {
		t.Fatalf("non-reentrancy output %q", out)
	}
}

func TestFileLockBlockingAcquires(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "blocking.lock")
	// A Go-held lock releases after a short wait; the blocking lock waits
	// for it inside the program.
	holder := zhexrt.FileLock(zhexrt.Pos{}, path, false, false)
	if holder.Err != nil {
		t.Fatal(holder.Err)
	}
	go func() {
		time.Sleep(100 * time.Millisecond)
		holder.Value.Unlock()
	}()
	done := make(chan error, 1)
	out := make(chan string, 1)
	go func() {
		o, err := runFile(t, "let l = file.lock(\""+path+"\", false, true) try\nprint(\"acquired\")\nfile.unlock(l)\n")
		out <- o
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("blocking lock did not acquire within 5s")
	}
	if o := <-out; o != "acquired\n" {
		t.Fatalf("output %q", o)
	}
}

func TestFileLockBlockingCancelled(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cancel.lock")
	holder := zhexrt.FileLock(zhexrt.Pos{}, path, false, false)
	if holder.Err != nil {
		t.Fatal(holder.Err)
	}
	cancel := zhexrt.NewCancel()
	opts := RunOptions{Cancel: cancel}
	source := "file.lock(\"" + path + "\", false, true) catch e\n" +
		"    print(error.code(e))\n" +
		"    print(error.operation(e))\n" +
		"    print(error.message(e))\n" +
		"    file.lock(\"" + filepath.Join(dir, "scratch.lock") + "\") try\n" +
		"print(\"caught\")\n"
	done := make(chan error, 1)
	output := &safeBuffer{}
	go func() {
		done <- RunWithModulesOptions("lock.zhex", source, strings.NewReader(""), output, opts, nil)
	}()
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel.Signal()
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("blocking lock did not cancel within 5s")
	}
	want := "cancelled\nfile.lock\nfile.lock was cancelled\ncaught\n"
	if output.String() != want {
		t.Fatalf("cancel output %q, want %q", output.String(), want)
	}
	// The cancelled wait left nothing held; consuming resets the flag so a
	// later turn can be cancelled again.
	holder.Value.Unlock()
	if _, err := runFile(t, "let l = file.lock(\""+path+"\") try\nfile.unlock(l)\nprint(\"ok\")\n"); err != nil {
		t.Fatal(err)
	}
}

func TestFileUnlockIdempotent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "idem.lock")
	out, err := runFile(t, "let l = file.lock(\""+path+"\") try\n"+
		"file.unlock(l)\n"+
		"file.unlock(l)\n"+
		"let again = file.lock(\""+path+"\") try\n"+
		"print(\"reacquired\")\n"+
		"file.unlock(again)\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "reacquired\n" {
		t.Fatalf("output %q", out)
	}
}

func TestFileLockDefaultsAndPartials(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "defaults.lock")
	// Omitted shared/blocking default to false; one- and two-arg forms work.
	out, err := runFile(t, "let l = file.lock(\""+path+"\") try\n"+
		"let s = file.lock(\""+filepath.Join(dir, "s.lock")+"\", true) try\n"+
		"print(\"defaults\")\n"+
		"file.unlock(l)\n"+
		"file.unlock(s)\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "defaults\n" {
		t.Fatalf("output %q", out)
	}
	// Partials over the path hole.
	out, err = runFile(t, "let lockAt = file.lock(_)\n"+
		"let l = lockAt(\""+filepath.Join(dir, "p.lock")+"\") try\n"+
		"print(\"partial\")\n"+
		"file.unlock(l)\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "partial\n" {
		t.Fatalf("output %q", out)
	}
	// Result<Lock, Error> infers through a user word.
	src := "word hold(path: String)\n" +
		"    file.lock(path) try\n" +
		"let l = hold(\"" + filepath.Join(dir, "infer.lock") + "\") try\n" +
		"file.unlock(l)\n" +
		"print(\"inferred\")\n"
	if out, err := runFile(t, src); err != nil || out != "inferred\n" {
		t.Fatalf("output %q err %v", out, err)
	}
}

func TestFileLockSymlinkAndFailures(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.lock")
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.lock")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	out, err := runFile(t, "file.lock(\""+link+"\") catch e\n"+
		"    print(error.code(e))\n"+
		"    print(error.detail(e, \"reason\"))\n"+
		"    print(error.message(e))\n"+
		"    file.lock(\""+filepath.Join(dir, "scratch1.lock")+"\") try\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "file-lock\nother\ncannot lock \""+link+"\": the path is a symbolic link\n" {
		t.Fatalf("symlink output %q", out)
	}
	// The target is untouched and lockable.
	out, err = runFile(t, "let l = file.lock(\""+target+"\") try\nprint(\"ok\")\nfile.unlock(l)\n")
	if err != nil || out != "ok\n" {
		t.Fatalf("target output %q err %v", out, err)
	}
	// Missing parent fails not-found.
	missing := filepath.Join(dir, "no", "x.lock")
	out, err = runFile(t, "file.lock(\""+missing+"\") catch e\n"+
		"    print(error.code(e))\n"+
		"    print(error.detail(e, \"reason\"))\n"+
		"    file.lock(\""+filepath.Join(dir, "scratch2.lock")+"\") try\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "file-lock\nnot-found\n" {
		t.Fatalf("missing parent output %q", out)
	}
}

func TestFileUnlockWithDefer(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "defer.lock")
	// defer file.unlock(lock) releases on a caught failure too.
	out, err := runFile(t, "word hold() -> Result<Unit, Error>\n"+
		"    let l = file.lock(\""+path+"\") try\n"+
		"    defer file.unlock(l)\n"+
		"    return err(error.new(\"fail\", \"deliberate\"))\n"+
		"hold() catch problem\n"+
		"    print(error.code(problem))\n"+
		"print(\"handled\")\n"+
		"let l = file.lock(\""+path+"\") try\n"+
		"print(\"free after defer\")\n"+
		"file.unlock(l)\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "fail\nhandled\nfree after defer\n" {
		t.Fatalf("defer output %q", out)
	}
}

func TestReplLockSession(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "repl.lock")
	var outBuf bytes.Buffer
	s := NewSession(strings.NewReader(""), &outBuf, nil, nil)
	echo := ""
	for _, entry := range []string{
		"let l = file.lock(\"" + path + "\") try\n",
		"l\n",
		"let l2 = file.lock(\"" + path + "\") catch e\n    print(error.code(e))\n    file.lock(\"" + path + ".b\") try\n",
		"file.unlock(l)\n",
		"file.unlock(l2)\n",
	} {
		e, err := s.Enter(entry)
		if err != nil {
			t.Fatalf("entry %q: %v", entry, err)
		}
		echo += e
	}
	out := outBuf.String()
	if !strings.Contains(echo, "lock(") {
		t.Fatalf("Lock echo %q, want lock(\"...\")", echo)
	}
	if !strings.Contains(out, "file-lock") {
		t.Fatalf("session output %q", out)
	}
}

func TestFilePermTraceRendersLock(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "trace.lock")
	var outBuf, traceBuf bytes.Buffer
	_ = outBuf
	source := "let l = file.lock(\"" + path + "\") try\nfile.unlock(l)\n"
	if err := RunWithTrace("trace.zhex", source, strings.NewReader(""), &outBuf, &traceBuf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(traceBuf.String(), `lock(`) {
		t.Fatalf("trace events lack lock rendering: %s", traceBuf.String())
	}
}
