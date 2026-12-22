package zhexrt

import (
	"fmt"
	"os"
	"path/filepath"
)

// The permission words (#340): exact permission bits, umask-independent,
// race-free private creation. Settled codes: file-mode owns mode setting
// and private-folder creation; file.write-private reuses file-write.

// validateMode reports whether mode is a permission-bit value this surface
// accepts: 0 .. 0o777 (setuid/setgid/sticky are out of scope).
func validateMode(pos Pos, mode Int) *Error {
	if mode.Negative() || !mode.Fits64() || mode.AsInt64() > 0o777 {
		return fileErr(pos, "file-mode", "", "invalid-argument", "mode must be between 0 and 0o777, found %s", Str(mode))
	}
	return nil
}

// FileSetMode is file.set-mode: chmod the exact permission bits on a file
// or folder, umask-independent. The mode is validated before the syscall.
func FileSetMode(pos Pos, path string, mode Int) Result[Unit] {
	if err := validateMode(pos, mode); err != nil {
		err.Details["path"] = path
		return Result[Unit]{Err: err}
	}
	if err := os.Chmod(path, os.FileMode(mode.AsInt64())); err != nil {
		return Result[Unit]{Err: fileErr(pos, "file-mode", path, osFailureReason(err), "cannot set the mode of %q: %v", path, err)}
	}
	return Ok(Unit{})
}

// FileWritePrivate is file.write-private: contents-first create-or-truncate
// write opened at 0o600 and chmodded 0o600, so the file never exists with
// group/other bits regardless of umask. Never atomic — callers compose a
// temp file with FileMove; fsync is FileSync (#290). Symlinks are followed
// like FileWrite, and the chmod applies to the opened target.
func FileWritePrivate(pos Pos, contents, path string) Result[Unit] {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return Result[Unit]{Err: writeErr(pos, path, "open", err)}
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return Result[Unit]{Err: writeErr(pos, path, "write", err)}
	}
	data := []byte(contents)
	n, werr := f.Write(data)
	if werr == nil && n != len(data) {
		werr = fmt.Errorf("short write")
	}
	if werr != nil {
		_ = f.Close()
		return Result[Unit]{Err: writeErr(pos, path, "write", werr)}
	}
	if err := f.Close(); err != nil {
		return Result[Unit]{Err: writeErr(pos, path, "close", err)}
	}
	return Ok(Unit{})
}

// FileMakeFolderPrivate is file.make-folder-private: race-free 0o700 folder
// creation. Every level this call creates is Mkdir(0o700) immediately
// followed by Chmod(0o700) — the chmod defeats the umask, which can only
// strip bits from the creation mode. parents=true creates missing ancestors
// at 0o700 and leaves pre-existing ancestors untouched; the leaf always
// ends 0o700 (an existing leaf folder is tightened, an existing leaf file
// fails reason=other).
func FileMakeFolderPrivate(pos Pos, path string, parents bool) Result[Unit] {
	if parents {
		if err := makePrivateParents(path); err != nil {
			return Result[Unit]{Err: fileErr(pos, "file-mode", path, osFailureReason(err), "cannot create private folder %q: %v", path, err)}
		}
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		if parents && os.IsExist(err) {
			// An existing leaf folder with parents=true: tightened so the
			// postcondition "the folder is 0o700" holds. A file at the leaf
			// fails with reason=other.
			if info, serr := os.Lstat(path); serr == nil && !info.IsDir() {
				return Result[Unit]{Err: fileErr(pos, "file-mode", path, "other", "cannot create private folder %q: %v", path, err)}
			}
			if cerr := os.Chmod(path, 0o700); cerr != nil {
				return Result[Unit]{Err: fileErr(pos, "file-mode", path, osFailureReason(cerr), "cannot create private folder %q: %v", path, cerr)}
			}
			return Ok(Unit{})
		}
		return Result[Unit]{Err: fileErr(pos, "file-mode", path, osFailureReason(err), "cannot create private folder %q: %v", path, err)}
	}
	if err := os.Chmod(path, 0o700); err != nil {
		return Result[Unit]{Err: fileErr(pos, "file-mode", path, osFailureReason(err), "cannot create private folder %q: %v", path, err)}
	}
	return Ok(Unit{})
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
		if err := os.Mkdir(p, 0o700); err != nil {
			if os.IsExist(err) {
				continue
			}
			return err
		}
		if err := os.Chmod(p, 0o700); err != nil {
			return err
		}
	}
	return nil
}
