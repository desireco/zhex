//go:build !unix

package zhexrt

import (
	"os"
	"testing"
)

func withUmask(t *testing.T, _ os.FileMode) {
	t.Helper()
	t.Skip("POSIX umask is Unix-only")
}
