package zhexrt

import (
	"path/filepath"
	"testing"
	"time"
)

// A cancelled blocking lock consumes the signal, so the next interruptible
// word runs and a second Ctrl-C does not force an exit.
func TestFileLockCancellationIsConsumed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	held := FileLock(Pos{}, path, false, false)
	if held.Err != nil {
		t.Fatal(held.Err)
	}
	defer LockUnlock(held.Value)
	saved := activeCancel
	activeCancel = NewCancel()
	defer func() { activeCancel = saved }()
	go func() {
		time.Sleep(50 * time.Millisecond)
		activeCancel.Signal()
	}()
	res := FileLock(Pos{}, path, false, true)
	if res.Err == nil || res.Err.Code != CodeCancelled || res.Err.Operation != "file.lock" {
		t.Fatalf("got %v, want cancelled file.lock", res.Err)
	}
	if activeCancel.Pending() {
		t.Fatal("cancellation must be consumed")
	}
}
