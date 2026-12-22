//go:build windows

package zhexrt

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

// lockKernel32 is stdlib-only via NewLazyDLL, keeping the emitted go.mod
// dependency-free.
var lockKernel32 = syscall.NewLazyDLL("lockKernel32.dll")

var (
	procLockFileEx   = lockKernel32.NewProc("LockFileEx")
	procUnlockFileEx = lockKernel32.NewProc("UnlockFileEx")
)

const (
	lockfileFailImmediately = 0x00000001
	lockfileExclusiveLock   = 0x00000002
	lockfileSharedLock      = 0x00000000
)

// errLockViolation is ERROR_LOCK_VIOLATION, the LockFileEx contention.
var errLockViolation = syscall.Errno(0x00000021)

// isLockBusy reports whether a lock attempt failed because another holder
// holds the lock.
func isLockBusy(cause error) bool {
	return errors.Is(cause, errLockViolation)
}

type overlapped struct {
	internal     uintptr
	internalHigh uintptr
	offset       uint32
	offsetHigh   uint32
	hEvent       uintptr
}

// openLockFile opens path for locking, creating it at 0o600 when missing.
// The Lstat pre-check in FileLock is the only symlink defense here
// (documented best-effort: Windows has no O_NOFOLLOW equivalent).
func openLockFile(path string) (*os.File, bool, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err == nil {
		return f, true, nil
	}
	if !os.IsExist(err) {
		return nil, false, err
	}
	f, err = os.OpenFile(path, os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, err
	}
	return f, false, nil
}

// tryLock performs one non-blocking LockFileEx attempt over the whole
// 0..0xFFFFFFFF byte range; ok is false on contention.
func tryLock(f *os.File, shared bool) (ok bool, err error) {
	flags := uintptr(lockfileFailImmediately | lockfileExclusiveLock)
	if shared {
		flags = uintptr(lockfileFailImmediately | lockfileSharedLock)
	}
	var ov overlapped
	r1, _, callErr := procLockFileEx.Call(
		uintptr(f.Fd()),
		flags,
		0, 0xFFFFFFFF, 0,
		uintptr(unsafe.Pointer(&ov)),
	)
	if r1 == 0 {
		if isLockBusy(callErr) {
			return false, nil
		}
		return false, callErr
	}
	return true, nil
}

// unlockHandle releases the whole-range lock.
func unlockHandle(f *os.File) error {
	var ov overlapped
	r1, _, callErr := procUnlockFileEx.Call(
		uintptr(f.Fd()),
		0, 0xFFFFFFFF, 0,
		uintptr(unsafe.Pointer(&ov)),
	)
	if r1 == 0 {
		return callErr
	}
	return nil
}
