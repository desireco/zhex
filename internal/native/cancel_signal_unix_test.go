//go:build unix

package native

import (
	"os"
	"syscall"
	"testing"
)

func termSignal() os.Signal { return syscall.SIGTERM }

func requireTermSignal(t *testing.T) {}

func requireForceExitSignal(t *testing.T) {}
