//go:build !unix

package zhexrt

import "os"

func helperSignalSelf() { os.Exit(0) }

func processAlive(int) bool { return false }

func killPID(pid int) {
	if pid <= 0 {
		return
	}
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}
