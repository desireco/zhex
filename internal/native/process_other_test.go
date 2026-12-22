//go:build !unix

package native

import (
	"os"
	"os/exec"
	"strconv"
)

func nativeProcHelperSpawn(mode string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^TestNativeProcHelper$")
	cmd.Env = append(os.Environ(), "ZHEX_PROC_HELPER=1", "ZHEX_PROC_MODE="+mode)
	if err := cmd.Start(); err != nil {
		os.Exit(3)
	}
	return cmd
}

func nativeProcWritePIDFile(path string, pid int) {
	if path == "" {
		return
	}
	_ = os.WriteFile(path, []byte(strconv.Itoa(pid)), 0o600)
}

func nativeProcessAlive(int) bool { return false }

func nativeProcessKillPID(pid int) {
	if pid <= 0 {
		return
	}
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}
