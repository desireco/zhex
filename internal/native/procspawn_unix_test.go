//go:build unix

package native

import (
	"os"
	"syscall"
	"testing"
	"time"
)

func nativeWaitDead(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if syscall.Kill(pid, 0) != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	if p, perr := os.FindProcess(pid); perr == nil {
		_ = p.Kill()
		_, _ = p.Wait()
	}
	t.Fatalf("grandchild %d is still alive", pid)
}
