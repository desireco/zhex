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

func TestFileLockRearmsAfterRacedConsume(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	held := FileLock(Pos{}, path, false, false)
	if held.Err != nil {
		t.Fatal(held.Err)
	}
	cancel := NewCancel()
	done := make(chan Result[*Lock], 1)
	go func() {
		done <- FileLockCancel(Pos{}, path, false, true, cancel)
	}()
	time.Sleep(30 * time.Millisecond)
	cancel.Signal()
	cancel.Consume()
	time.Sleep(30 * time.Millisecond)
	LockUnlock(held.Value)
	select {
	case res := <-done:
		if res.Err != nil {
			t.Fatalf("FileLockCancel failed after raced cancel consume: %v", res.Err)
		}
		LockUnlock(res.Value)
	case <-time.After(3 * time.Second):
		t.Fatal("FileLockCancel did not finish after raced cancel consume")
	}
}
