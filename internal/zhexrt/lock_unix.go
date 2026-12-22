//go:build unix

package zhexrt

import (
	"errors"
	"os"
	"syscall"
)

// isLockBusy reports whether a lock attempt failed because another holder
// holds the lock (EWOULDBLOCK or EACCES, the documented flock contentions).
func isLockBusy(cause error) bool {
	return errors.Is(cause, syscall.EWOULDBLOCK) || errors.Is(cause, syscall.EACCES)
}

// openLockFile opens path for locking, creating it at 0o600 when missing.
// Unix adds O_NOFOLLOW so a symlink swapped in after the Lstat check still
// fails; created reports whether this call created the file (only then is
// the 0o600 chmod applied).
func openLockFile(path string) (*os.File, bool, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err == nil {
		return f, true, nil
	}
	if !os.IsExist(err) {
		return nil, false, err
	}
	f, err = os.OpenFile(path, os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, false, err
	}
	return f, false, nil
}

// tryLock performs one non-blocking flock attempt; ok is false on
// contention.
func tryLock(f *os.File, shared bool) (ok bool, err error) {
	how := syscall.LOCK_EX
	if shared {
		how = syscall.LOCK_SH
	}
	how |= syscall.LOCK_NB
	if err := syscall.Flock(int(f.Fd()), how); err != nil {
		if isLockBusy(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// unlockHandle releases the advisory lock.
func unlockHandle(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}
