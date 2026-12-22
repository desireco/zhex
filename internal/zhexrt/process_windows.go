//go:build windows

package zhexrt

import (
	"os/exec"
	"strconv"
	"sync"
	"syscall"
)

// kernel32 is the shared kernel32 handle terminal_windows.go opens; the
// job-object procs hang off it the same way the terminal procs do.
var (
	procCreateJobObjectW         = kernel32.NewProc("CreateJobObjectW")
	procAssignProcessToJobObject = kernel32.NewProc("AssignProcessToJobObject")
	procTerminateJobObject       = kernel32.NewProc("TerminateJobObject")
	procCloseHandle              = kernel32.NewProc("CloseHandle")
)

var processJobs sync.Map

// configureProcessGroup is a no-op on Windows: a Job Object is assigned
// after the process exists (attachProcessGroup).
func configureProcessGroup(*exec.Cmd) {}

func attachProcessGroup(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	job, _, _ := procCreateJobObjectW.Call(0, 0)
	if job == 0 {
		return
	}
	handle, err := syscall.OpenProcess(0x1F0FFF, false, uint32(cmd.Process.Pid))
	if err != nil {
		procCloseHandle.Call(job)
		return
	}
	ok, _, _ := procAssignProcessToJobObject.Call(job, uintptr(handle))
	procCloseHandle.Call(uintptr(handle))
	if ok == 0 {
		procCloseHandle.Call(job)
		return
	}
	processJobs.Store(cmd.Process.Pid, job)
}

func releaseProcessGroup(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	if value, ok := processJobs.LoadAndDelete(cmd.Process.Pid); ok {
		procCloseHandle.Call(value.(uintptr))
	}
}

func killProcessGroup(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if value, ok := processJobs.Load(pid); ok {
		procTerminateJobObject.Call(value.(uintptr), 1)
		_ = cmd.Process.Kill()
		return
	}
	// No job object: taskkill /T /F walks the child tree, then the direct
	// kill guarantees the child itself is gone.
	_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)).Run()
	_ = cmd.Process.Kill()
}

func openerCommand(raw string) (string, []string, bool) {
	return "rundll32", []string{"url.dll,FileProtocolHandler", raw}, true
}
