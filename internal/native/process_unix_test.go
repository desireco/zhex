//go:build unix

package native

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

func nativeProcHelperSpawn(mode string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^TestNativeProcHelper$")
	cmd.Env = append(os.Environ(), "ZHEX_PROC_HELPER=1", "ZHEX_PROC_MODE="+mode)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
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

func nativeProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	return syscall.Kill(pid, 0) == nil
}

func nativeProcessKillPID(pid int) {
	if pid > 0 {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}
