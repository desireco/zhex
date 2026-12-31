//go:build !unix

package native

import "testing"

func nativeWaitDead(t *testing.T, _ int) {
	t.Helper()
	t.Skip("process-group signal check is Unix-only")
}
