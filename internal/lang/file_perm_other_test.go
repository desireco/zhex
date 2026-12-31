//go:build !unix

package lang

import "testing"

func withTestUmask(t *testing.T, _ int) {
	t.Helper()
	t.Skip("POSIX umask is not available on this platform")
}
