//go:build unix

package native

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
