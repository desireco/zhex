//go:build !unix

package lang

import (
	"os"
	"os/exec"
	"strconv"
)

func processHelperSpawn(mode string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^TestProcessHelper$")
	cmd.Env = append(os.Environ(), "ZHEX_PROC_HELPER=1", "ZHEX_PROC_MODE="+mode)
	if err := cmd.Start(); err != nil {
		os.Exit(3)
	}
	return cmd
}

func processWritePIDFile(path string, pid int) {
	if path == "" {
		return
	}
	_ = os.WriteFile(path, []byte(strconv.Itoa(pid)), 0o600)
}

func processAlive(int) bool { return false }

func processKillPID(pid int) {
	if pid <= 0 {
		return
	}
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}
