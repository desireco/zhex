//go:build unix

package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"testing"
)

func termSignal() os.Signal { return syscall.SIGTERM }

func requireTermSignal(t *testing.T) {}

func requireForceExitSignal(t *testing.T) {}

// requireSignaledWith pins Unix force-exit: the process terminates by the
// signal (WaitStatus.Signaled), which a shell reports as 128+signal (130 for
// SIGINT, 143 for SIGTERM).
func requireSignaledWith(t *testing.T, err error, sig os.Signal) {
	t.Helper()
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("want signaled exit, got %v", err)
	}
	status, ok := exit.ProcessState.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() {
		t.Fatalf("want signaled exit, got %v (code %d)", exit.ProcessState, exit.ExitCode())
	}
	want, _ := sig.(syscall.Signal)
	if status.Signal() != want {
		t.Fatalf("terminated by %v, want %v", status.Signal(), want)
	}
}
