//go:build unix

package lang

import (
	"syscall"
	"testing"
)

// withTestUmask sets the process umask for the duration of the test; the
// umask is process-global, so these rows must not run in parallel.
func withTestUmask(t *testing.T, mask int) {
	t.Helper()
	old := syscall.Umask(mask)
	t.Cleanup(func() { syscall.Umask(old) })
}
