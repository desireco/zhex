//go:build unix

package zhexrt

import (
	"os"
	"syscall"
	"testing"
)

// withUmask sets the process umask for the duration of the test. The test
// binary must not run these rows in parallel (the umask is process-global).
func withUmask(t *testing.T, mask os.FileMode) {
	t.Helper()
	old := syscall.Umask(int(mask))
	t.Cleanup(func() { syscall.Umask(old) })
}
