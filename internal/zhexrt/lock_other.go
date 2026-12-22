//go:build !unix && !windows

package zhexrt

import (
	"errors"
	"os"
)

// The js/wasip1 stub: advisory locking has no implementation on these
// builds. The user-facing fence is the browser engine boundary and the
// compiled-Wasm emitter (not-available-in-build); this stub only keeps the
// runtime compiling (mirrors freespace_other.go).
var errLockUnsupported = errors.New("advisory locking is not available on this platform")

func isLockBusy(cause error) bool { return false }

func openLockFile(path string) (*os.File, bool, error) {
	return nil, false, errLockUnsupported
}

func tryLock(f *os.File, shared bool) (ok bool, err error) {
	return false, errLockUnsupported
}

func unlockHandle(f *os.File) error {
	return errLockUnsupported
}
