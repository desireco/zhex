package zhexrt

import (
	"os"
	"time"
)

// The advisory-lock words (#340): file.lock / file.unlock over a lock file
// created if missing at 0o600. Locks are advisory, per open file
// description — non-reentrant within one process — and released by
// Unlock (idempotent) or process exit. Lock files remain on disk after
// unlock; advisory locks do not unlink files.

// lockPollInterval is the blocking wait's tick: one non-blocking attempt
// per tick, checking the cancellation channel between attempts so a
// pending cancellation interrupts within one tick (#337).
const lockPollInterval = 25 * time.Millisecond

// Lock is Zhex Lock: a held advisory lock on an open lock-file descriptor
// (the File/Buffer resource precedent).
type Lock struct {
	path   string
	handle *os.File
	closed bool
}

// fileLockErr builds a file-lock diagnostic carrying the path and reason.
func fileLockErr(pos Pos, path, reason, format string, args ...any) *Error {
	err := fileErr(pos, "file-lock", path, reason, format, args...)
	err.Operation = "file.lock"
	return err
}

// FileLock is file.lock: advisory lock on the lock file at path, created if
// missing at 0o600 (umask-defeated). shared=true holds a shared lock,
// shared=false an exclusive one. blocking=true retries a non-blocking
// attempt every lockPollInterval, consuming a pending cancellation as the
// cataloged cancelled error with operation file.lock; blocking=false fails
// with reason=busy on contention.
func FileLock(pos Pos, path string, shared, blocking bool) Result[*Lock] {
	return FileLockCancel(pos, path, shared, blocking, activeCancel)
}

// FileLockCancel is FileLock over an explicit cancellation state: the
// interpreter passes its own; nil waits plainly.
func FileLockCancel(pos Pos, path string, shared, blocking bool, cancel *Cancel) Result[*Lock] {
	// Symlink refusal: deterministic on every platform, with O_NOFOLLOW as
	// the backstop on Unix for a symlink swapped in after this check.
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return Result[*Lock]{Err: fileLockErr(pos, path, "other", "cannot lock %q: the path is a symbolic link", path)}
	}
	f, created, err := openLockFile(path)
	if err != nil {
		return Result[*Lock]{Err: fileLockErr(pos, path, osFailureReason(err), "cannot lock %q: %v", path, err)}
	}
	acquired := false
	defer func() {
		if !acquired {
			_ = f.Close()
		}
	}()
	for {
		ok, lerr := tryLock(f, shared)
		if lerr != nil {
			return Result[*Lock]{Err: fileLockErr(pos, path, lockReason(lerr), "cannot lock %q: %v", path, lerr)}
		}
		if ok {
			break
		}
		if !blocking {
			return Result[*Lock]{Err: fileLockErr(pos, path, "busy", "cannot lock %q: the file is locked", path)}
		}
		if cancel != nil {
			timer := time.NewTimer(lockPollInterval)
			select {
			case <-cancel.Wait():
				timer.Stop()
				if cancel.Consume() {
					return CancelledResult[*Lock](pos, "file.lock")
				}
			case <-timer.C:
			}
		} else {
			time.Sleep(lockPollInterval)
		}
	}
	if created {
		if err := f.Chmod(0o600); err != nil {
			return Result[*Lock]{Err: fileLockErr(pos, path, osFailureReason(err), "cannot lock %q: %v", path, err)}
		}
	}
	acquired = true
	return Ok(&Lock{path: path, handle: f})
}

// LockUnlock is file.unlock: unlock and close; unlocking again is a no-op.
func LockUnlock(l *Lock) Unit {
	if l == nil || l.closed {
		return Unit{}
	}
	l.closed = true
	_ = unlockHandle(l.handle)
	_ = l.handle.Close()
	return Unit{}
}

// Path is the lock file's path, for traces and echoes.
func (l *Lock) Path() string { return l.path }

// Unlock releases the held lock; idempotent.
func (l *Lock) Unlock() Unit { return LockUnlock(l) }

// lockReason classifies a lock-syscall failure; contention maps to busy,
// everything else to the shared taxonomy.
func lockReason(cause error) string {
	if isLockBusy(cause) {
		return "busy"
	}
	return osFailureReason(cause)
}
