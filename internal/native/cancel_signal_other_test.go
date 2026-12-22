//go:build !unix

package native

import (
	"os"
	"testing"
)

func termSignal() os.Signal { return os.Interrupt }

func requireTermSignal(t *testing.T) {
	t.Skip("SIGTERM is not delivered on this platform")
}

func requireForceExitSignal(t *testing.T) {
	t.Skip("second-signal default-disposition force exit is only pinned on Unix")
}
