package zhexrt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func lockErr(t *testing.T, path string, shared, blocking bool) *Error {
	t.Helper()
	r := FileLock(Pos{}, path, shared, blocking)
	if r.Err == nil {
		t.Fatal("expected a failed Result, got success")
	}
	return r.Err
}

func lockOk(t *testing.T, path string, shared, blocking bool) *Lock {
	t.Helper()
	r := FileLock(Pos{}, path, shared, blocking)
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	return r.Value
}

func TestLockNonBlockingExclusiveContention(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session.lock")
	first := lockOk(t, path, false, false)
	defer first.Unlock()
	err := lockErr(t, path, false, false)
	if err.Code != "file-lock" {
		t.Fatalf("code %q, want file-lock", err.Code)
	}
	assertDetail(t, err, "reason", "busy")
	if err.Message != "cannot lock \""+path+"\": the file is locked" {
		t.Fatalf("message %q", err.Message)
	}
}

func TestLockSharedAndExclusiveMatrix(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "matrix.lock")

	// shared + shared both succeed.
	a := lockOk(t, path, true, false)
	b := lockOk(t, path, true, false)
	// exclusive conflicts with a held shared lock.
	assertDetail(t, lockErr(t, path, false, false), "reason", "busy")
	// shared conflicts with a held exclusive lock.
	excl := lockOk(t, filepath.Join(dir, "second.lock"), false, false)
	assertDetail(t, lockErr(t, filepath.Join(dir, "second.lock"), true, false), "reason", "busy")
	a.Unlock()
	b.Unlock()
	excl.Unlock()
	// after release, exclusive re-acquires; unlock twice is a no-op.
	excl.Unlock()
	again := lockOk(t, filepath.Join(dir, "second.lock"), false, false)
	again.Unlock()
}

func TestLockCreatesAt0600AndLeavesFileOnDisk(t *testing.T) {
	dir := t.TempDir()
	withUmask(t, 0o177)
	path := filepath.Join(dir, "created.lock")
	l := lockOk(t, path, false, false)
	assertPerm(t, path, 0o600)
	l.Unlock()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("unlock removed the lock file: %v", err)
	}

	// A pre-existing lock file keeps its mode.
	kept := filepath.Join(dir, "kept.lock")
	if err := os.WriteFile(kept, nil, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(kept, 0o640); err != nil {
		t.Fatal(err)
	}
	l2 := lockOk(t, kept, false, false)
	l2.Unlock()
	assertPerm(t, kept, 0o640)
}

func TestLockSymlinkRefused(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.lock")
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.lock")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	err := lockErr(t, link, false, false)
	if err.Code != "file-lock" || err.Details["reason"] != "other" {
		t.Fatalf("code %q reason %q, want file-lock/other", err.Code, err.Details["reason"])
	}
	if !strings.Contains(err.Message, "the path is a symbolic link") {
		t.Fatalf("message %q", err.Message)
	}
	// The target itself is still lockable.
	l := lockOk(t, target, false, false)
	l.Unlock()
}

func TestLockOpenFailureReasons(t *testing.T) {
	dir := t.TempDir()
	err := lockErr(t, filepath.Join(dir, "missing", "x.lock"), false, false)
	if err.Code != "file-lock" || err.Details["reason"] != "not-found" {
		t.Fatalf("code %q reason %q, want file-lock/not-found", err.Code, err.Details["reason"])
	}
	if !strings.Contains(err.Message, "cannot lock") {
		t.Fatalf("message %q", err.Message)
	}
}

func TestLockBlockingAcquiresAfterRelease(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "held.lock")
	holder := lockOk(t, path, false, false)
	go func() {
		time.Sleep(60 * time.Millisecond)
		holder.Unlock()
	}()
	done := make(chan error, 1)
	go func() {
		r := FileLock(Pos{}, path, false, true)
		if r.Err != nil {
			done <- r.Err
		} else {
			done <- nil
		}
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("blocking lock failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("blocking lock did not acquire within 5s")
	}
}

func TestLockBlockingCancelled(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cancel.lock")
	holder := lockOk(t, path, false, false)
	cancel := NewCancel()
	activeCancel = cancel
	t.Cleanup(func() { activeCancel = nil })

	go func() {
		time.Sleep(60 * time.Millisecond)
		cancel.Signal()
	}()
	start := time.Now()
	r := FileLock(Pos{}, path, false, true)
	elapsed := time.Since(start)
	if r.Err == nil {
		t.Fatal("expected the blocking lock to be cancelled")
	}
	if r.Err.Code != "cancelled" || r.Err.Operation != "file.lock" {
		t.Fatalf("code %q operation %q, want cancelled/file.lock", r.Err.Code, r.Err.Operation)
	}
	if r.Err.Message != "file.lock was cancelled" {
		t.Fatalf("message %q", r.Err.Message)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("cancel took %v", elapsed)
	}
	// The cancelled wait left nothing held: exclusive acquires after release.
	holder.Unlock()
	l := lockOk(t, path, false, false)
	l.Unlock()
}
