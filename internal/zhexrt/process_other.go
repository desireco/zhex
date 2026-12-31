//go:build !unix && !windows && !js

package zhexrt

import "os/exec"

func configureProcessGroup(*exec.Cmd) {}

func attachProcessGroup(*exec.Cmd) {}

func releaseProcessGroup(*exec.Cmd) {}

func killProcessGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func openerCommand(string) (string, []string, bool) {
	return "", nil, false
}
