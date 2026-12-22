//go:build unix

package zhexrt

import (
	"os/exec"
	"runtime"
	"syscall"
)

// configureProcessGroup puts the child in a new session and process group
// (pgid = pid), so timeout and cancellation can kill the whole group and a
// detached grandchild survives a normal exit.
func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

// attachProcessGroup is a no-op on Unix: Setsid already ran at fork time.
func attachProcessGroup(*exec.Cmd) {}

func releaseProcessGroup(*exec.Cmd) {}

// killProcessGroup kills the child's process group, falling back to the
// child alone if the group is already gone.
func killProcessGroup(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
		_ = cmd.Process.Kill()
	}
}

func openerCommand(raw string) (string, []string, bool) {
	if runtime.GOOS == "darwin" {
		return "open", []string{raw}, true
	}
	return "xdg-open", []string{raw}, true
}
