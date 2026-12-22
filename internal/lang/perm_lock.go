package lang

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"zhex/internal/zhexrt"
)

// The permission and locking words (#340), interpreter side: exact
// permission bits (file-mode), the private write reusing file-write's
// phases, race-free 0o700 folders (file-mode), and advisory locks
// (file-lock) released by file.unlock. The native target compiles to the
// same zhexrt implementations, so messages stay byte-identical.

// osChmod is the permission seam: production uses os.Chmod; tests swap it
// to inject chmod failures.
var osChmod = os.Chmod

// osMkdirPrivate and osLstatPrivate follow the file family's seam pattern.
// Lstat reuses the shared osLstat seam from files.go.

// lockError reports a failed permission or private-folder operation with
// the shared path/reason taxonomy.
func lockError(pos position, code Code, format string, path string, cause error) error {
	d := errorAt(pos, code, format, path, cause).(*diagnostic)
	d.details = map[string]string{"path": path, "reason": osFailureReason(cause)}
	return d
}

// modeError reports an out-of-range mode before any syscall; the details
// carry the path (may be empty — validation precedes the chmod) and reason.
func modeInvalid(pos position, path string, mode zhexrt.Int) error {
	d := errorAt(pos, CodeFileMode, "mode must be between 0 and 0o777, found %s", zhexrt.Str(mode)).(*diagnostic)
	d.details = map[string]string{"path": path, "reason": "invalid-argument"}
	return d
}

// validateMode reports whether mode is a permission-bit value this surface
// accepts: 0 .. 0o777 (setuid/setgid/sticky are out of scope).
func validateMode(mode zhexrt.Int) bool {
	return !mode.Negative() && mode.Fits64() && mode.AsInt64() <= 0o777
}

// setMode chmods the exact permission bits on a file or folder,
// umask-independent; the mode is validated before the syscall.
func setMode(pos position, path string, mode zhexrt.Int) value {
	if !validateMode(mode) {
		return value{result: &inputResult{err: modeInvalid(pos, path, mode)}}
	}
	if err := osChmod(path, os.FileMode(mode.AsInt64())); err != nil {
		return value{result: &inputResult{err: lockError(pos, CodeFileMode, "cannot set the mode of %q: %v", path, err)}}
	}
	return value{result: &inputResult{}}
}

// writePrivate writes contents create-or-truncate at 0o600 from creation
// and chmods 0o600 after open (defeating umask, no 0o644 window). Never
// atomic: callers compose a temp file with file.move(temp, target, true);
// fsync is file.sync (#290). Symlinks are followed like file.write, and the
// chmod applies to the opened target.
func writePrivate(pos position, contents, path string) value {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return value{result: &inputResult{err: fileWriteError(pos, path, "open", err)}}
	}
	if err := f.Chmod(0o600); err != nil {
		_ = osClose(f)
		return value{result: &inputResult{err: fileWriteError(pos, path, "write", err)}}
	}
	n, werr := osWrite(f, []byte(contents))
	if werr == nil && n != len(contents) {
		werr = fmt.Errorf("short write")
	}
	if werr != nil {
		_ = osClose(f)
		return value{result: &inputResult{err: fileWriteError(pos, path, "write", werr)}}
	}
	if err := osClose(f); err != nil {
		return value{result: &inputResult{err: fileWriteError(pos, path, "close", err)}}
	}
	return value{result: &inputResult{}}
}

// makePrivateParents creates every missing ancestor of path at 0o700,
// leaving pre-existing ancestors untouched.
func makePrivateParents(path string) error {
	clean := filepath.Clean(path)
	parent := filepath.Dir(clean)
	if parent == clean {
		return nil // the top of the filesystem has nothing to create
	}
	var missing []string
	for p := parent; ; p = filepath.Dir(p) {
		_, err := os.Stat(p)
		if err == nil {
			break
		}
		if !os.IsNotExist(err) {
			return err
		}
		missing = append(missing, p)
		if d := filepath.Dir(p); d == p {
			break
		}
	}
	for i := len(missing) - 1; i >= 0; i-- {
		p := missing[i]
		if err := osMkdir(p, 0o700); err != nil {
			if os.IsExist(err) {
				continue
			}
			return err
		}
		if err := osChmod(p, 0o700); err != nil {
			return err
		}
	}
	return nil
}

// makeFolderPrivate creates a folder at 0o700 race-free: every level this
// call creates is mkdir(0o700) immediately followed by chmod(0o700) — the
// chmod defeats the umask, which can only strip bits from the creation
// mode. parents=true creates missing ancestors at 0o700 and leaves
// pre-existing ancestors untouched; the leaf always ends 0o700 (an existing
// leaf folder is tightened, an existing leaf file fails reason=other).
func makeFolderPrivate(pos position, path string, parents bool) value {
	if parents {
		if err := makePrivateParents(path); err != nil {
			return value{result: &inputResult{err: lockError(pos, CodeFileMode, "cannot create private folder %q: %v", path, err)}}
		}
	}
	if err := osMkdir(path, 0o700); err != nil {
		if parents && os.IsExist(err) {
			// An existing leaf folder with parents=true: tightened so the
			// postcondition "the folder is 0o700" holds. A file at the leaf
			// fails with reason=other.
			if info, serr := osLstat(path); serr == nil && !info.IsDir() {
				return value{result: &inputResult{err: lockError(pos, CodeFileMode, "cannot create private folder %q: %v", path, err)}}
			}
			if cerr := osChmod(path, 0o700); cerr != nil {
				return value{result: &inputResult{err: lockError(pos, CodeFileMode, "cannot create private folder %q: %v", path, cerr)}}
			}
			return value{result: &inputResult{}}
		}
		return value{result: &inputResult{err: lockError(pos, CodeFileMode, "cannot create private folder %q: %v", path, err)}}
	}
	if err := osChmod(path, 0o700); err != nil {
		return value{result: &inputResult{err: lockError(pos, CodeFileMode, "cannot create private folder %q: %v", path, err)}}
	}
	return value{result: &inputResult{}}
}

// lockPollInterval is the blocking wait's tick: one non-blocking attempt
// per tick, checking the cancellation channel between attempts so a
// pending cancellation interrupts within one tick (#337).
const lockPollInterval = 25 * time.Millisecond

// fileLockError reports a failed lock naming the path and reason; the
// operation is the word (set so caught errors report file.lock).
func fileLockError(pos position, path, reason, format string, args ...any) error {
	d := errorAt(pos, CodeFileLock, format, args...).(*diagnostic)
	d.details = map[string]string{"path": path, "reason": reason}
	d.operation = "file.lock"
	return d
}

// openLockFile opens path for locking, creating it at 0o600 when missing.
// Unix adds O_NOFOLLOW so a symlink swapped in after the Lstat check still
// fails; created reports whether this call created the file.
func openLockFile(path string) (*os.File, bool, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL|osNoFollow, 0o600)
	if err == nil {
		return f, true, nil
	}
	if !os.IsExist(err) {
		return nil, false, err
	}
	f, err = os.OpenFile(path, os.O_RDWR|osNoFollow, 0o600)
	if err != nil {
		return nil, false, err
	}
	return f, false, nil
}

// lockFile takes the advisory lock, shared or exclusive, non-blocking or
// polling; a blocking wait consumes a pending cancellation as the cataloged
// cancelled error with operation file.lock (#337).
func lockFile(pos position, path string, shared, blocking bool, cancel *zhexrt.Cancel) value {
	if info, err := osLstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return value{result: &inputResult{err: fileLockError(pos, path, "other", "cannot lock %q: the path is a symbolic link", path)}}
	}
	f, created, err := openLockFile(path)
	if err != nil {
		return value{result: &inputResult{err: fileLockError(pos, path, osFailureReason(err), "cannot lock %q: %v", path, err)}}
	}
	acquired := false
	defer func() {
		if !acquired {
			_ = f.Close()
		}
	}()
	for {
		ok, lerr := zhexrt.TryLock(f, shared)
		if lerr != nil {
			return value{result: &inputResult{err: fileLockError(pos, path, lockReason(lerr), "cannot lock %q: %v", path, lerr)}}
		}
		if ok {
			break
		}
		if !blocking {
			return value{result: &inputResult{err: fileLockError(pos, path, "busy", "cannot lock %q: the file is locked", path)}}
		}
		if cancel != nil {
			select {
			case <-cancel.Wait():
				cancel.Consume()
				return value{result: &inputResult{err: fromRT(zhexrt.CancelledError(rtPos(pos), "file.lock"))}}
			case <-time.After(lockPollInterval):
			}
		} else {
			time.Sleep(lockPollInterval)
		}
	}
	if created {
		if err := f.Chmod(0o600); err != nil {
			return value{result: &inputResult{err: fileLockError(pos, path, osFailureReason(err), "cannot lock %q: %v", path, err)}}
		}
	}
	acquired = true
	return value{result: &inputResult{value: value{lock: &lockValue{path: path, handle: f}}}}
}

// lockReason classifies a lock-syscall failure; contention maps to busy,
// everything else to the shared taxonomy.
func lockReason(cause error) string {
	if zhexrt.IsLockBusy(cause) {
		return "busy"
	}
	return osFailureReason(cause)
}

// unlockLock releases the lock and closes the handle; unlocking again is a
// no-op, so defer file.unlock(lock) composes like defer file.close(f).
func unlockLock(l *lockValue) {
	if l == nil || l.closed {
		return
	}
	l.closed = true
	zhexrt.UnlockHandle(l.handle)
	l.handle.Close()
}
