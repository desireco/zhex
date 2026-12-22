//go:build unix

package zhexrt

import (
	"os"
	"syscall"
)

func helperSignalSelf() {
	_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	return syscall.Kill(pid, 0) == nil
}

func killPID(pid int) {
	if pid > 0 {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}
