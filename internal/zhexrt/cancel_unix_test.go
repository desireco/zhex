//go:build unix

package zhexrt

import (
	"os"
	"syscall"
)

func sendSelfTerminate() error { return syscall.Kill(os.Getpid(), syscall.SIGTERM) }

func unixSignalsAvailable() bool { return true }
