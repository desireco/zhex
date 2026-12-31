package lang

import (
	"bufio"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"
	"unsafe"

	"zhex/internal/zhexrt"
)

// fileMode is a File handle's read mode. A handle is opened in exactly one
// mode and the two never mix on it: line mode (file.open, file.stream)
// reads chomped UTF-8 lines through a bufio reader, byte mode
// (file.open-bytes) reads raw chunks straight from the handle.
type fileMode uint8

const (
	fileModeLine fileMode = iota // the zero value: the existing openers
	fileModeBytes
)

// openFile opens path for reading in line mode, reporting failures as
// file-open.
func openFile(pos position, path string) (*fileValue, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fileOpenError(pos, path, err)
	}
	return &fileValue{path: path, handle: f, reader: bufio.NewReader(f), mode: fileModeLine}, nil
}

// openBytesFile opens path for reading in byte mode — the handle
// file.read-chunk reads — with openFile's file-open failures.
func openBytesFile(pos position, path string) (*fileValue, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fileOpenError(pos, path, err)
	}
	return &fileValue{path: path, handle: f, mode: fileModeBytes}, nil
}

// fileReadError is a file-read failure carrying the path and the read-side
// reason taxonomy.
func fileReadError(pos position, path, reason, format string, args ...any) error {
	return fileReason(errorAt(pos, CodeFileRead, format, args...), path, reason)
}

func fileOpenError(pos position, path string, cause error) error {
	d := errorAt(pos, CodeFileOpen, "cannot open %q: %v", path, cause).(*diagnostic)
	d.details = map[string]string{"path": path, "reason": osFailureReason(cause)}
	return d
}

func fileReason(err error, path, reason string) error {
	if d, ok := err.(*diagnostic); ok {
		d.details = map[string]string{"path": path, "reason": reason}
	}
	return err
}

// osWrite and osClose are the write-side host seam: production uses the real
// os.File methods; tests swap them to inject write failures, short writes,
// and close failures.
var osWrite = (*os.File).Write
var osClose = (*os.File).Close

// osStat, osLstat, osReadDir, and osFreeSpace are the inspect-side host seam:
// production uses the real os functions; tests swap them to inject stat,
// listing, and free-space failures.
var (
	osStat      = os.Stat
	osLstat     = os.Lstat
	osReadDir   = os.ReadDir
	osFreeSpace = freeSpaceBytes
)

// joinPath follows filepath.Join except that an absolute child replaces the
// base (the Python PurePath rule), the safer composition for untrusted parts.
func joinPath(base, child string) string {
	if filepath.IsAbs(child) {
		return filepath.Clean(child)
	}
	return filepath.Join(base, child)
}

// osMkdir, osMkdirAll, osRemove, osRemoveAll, osRename, and osReplaceRename
// are the destructive-side host seam: production uses the real os functions
// (osReplaceRename adds the platform's replace-on-rename); tests swap them to
// inject permission, cross-device, and partial-removal failures.
var (
	osMkdir         = os.Mkdir
	osMkdirAll      = os.MkdirAll
	osRemove        = os.Remove
	osRemoveAll     = os.RemoveAll
	osRename        = os.Rename
	osReplaceRename = replaceRename
)

// osFailureReason classifies an operating-system failure with the read-side
// taxonomy shared by file-open and file-write.
func osFailureReason(cause error) string {
	switch {
	case os.IsNotExist(cause):
		return "not-found"
	case os.IsPermission(cause):
		return "permission-denied"
	default:
		return "other"
	}
}

// inspectError reports a failed path inspection with the operation's code;
// the details carry the path and the reason taxonomy.
func inspectError(pos position, code Code, format string, path string, cause error) error {
	d := errorAt(pos, code, format, path, cause).(*diagnostic)
	d.details = map[string]string{"path": path, "reason": osFailureReason(cause)}
	return d
}

// writeTextFile writes contents to path in one internal open-write-close:
// create-or-truncate by default, or append (creating a missing file) when
// appendMode is set. No writable File escapes, a failure may leave a partial
// or truncated file, created files use mode 0644 before umask, and the write
// path follows symlinks.
func writeTextFile(pos position, contents, path string, appendMode bool) value {
	return writeFileData(pos, path, []byte(contents), appendMode)
}

// writeBytesFile writes an immutable Bytes value in one internal
// open-write-close, create-or-truncate or append as writeTextFile does (#400).
// Bytes already guarantees the 0..255 domain, so there is no per-call range
// check.
func writeBytesFile(pos position, data []byte, path string, appendMode bool) value {
	return writeFileData(pos, path, data, appendMode)
}

// writeFileData is the shared open-write-close of the two write words,
// with file.write's phase taxonomy and mode rules.
func writeFileData(pos position, path string, data []byte, appendMode bool) value {
	flags := os.O_WRONLY | os.O_CREATE
	if appendMode {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags, 0o644)
	if err != nil {
		return resultVal(&inputResult{err: fileWriteError(pos, path, "open", err)})
	}
	n, err := osWrite(f, data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	if err != nil {
		_ = osClose(f)
		return resultVal(&inputResult{err: fileWriteError(pos, path, "write", err)})
	}
	if err := osClose(f); err != nil {
		return resultVal(&inputResult{err: fileWriteError(pos, path, "close", err)})
	}
	return resultVal(&inputResult{})
}

// fileWriteError maps a failed write phase to file-write with the read-side
// reason taxonomy (not-found, permission-denied, other) and the phase.
func fileWriteError(pos position, path, phase string, cause error) error {
	var message string
	switch phase {
	case "open":
		message = fmt.Sprintf("cannot open %q for writing: %v", path, cause)
	case "close":
		message = fmt.Sprintf("closing %q failed: %v", path, cause)
	default:
		message = fmt.Sprintf("writing %q failed: %v", path, cause)
	}
	d := errorAt(pos, CodeFileWrite, "%s", message).(*diagnostic)
	d.details = map[string]string{"path": path, "reason": osFailureReason(cause), "phase": phase}
	return d
}

// createFolder creates one folder level, or every missing ancestor when
// parents is set; os.MkdirAll tolerates an already-existing folder while a
// plain os.Mkdir fails on any existing target.
func createFolder(pos position, path string, parents bool) value {
	var err error
	if parents {
		err = osMkdirAll(path, 0o755)
	} else {
		err = osMkdir(path, 0o755)
	}
	if err != nil {
		return resultVal(&inputResult{err: inspectError(pos, CodeFileMakeFolder, "cannot create folder %q: %v", path, err)})
	}
	return resultVal(&inputResult{})
}

// filesystemRoot reports whether path names the top of the filesystem: the
// root directory on Unix, a drive or share root on Windows. The top is never
// a deletion target — a recursive removal starting there would take
// everything it can on the way — so the deletion words refuse it as not
// permitted before the operating system is asked.
func filesystemRoot(path string) bool {
	clean := filepath.Clean(path)
	if clean == string(filepath.Separator) {
		return true
	}
	if volume := filepath.VolumeName(clean); volume != "" && strings.TrimSuffix(clean, string(filepath.Separator)) == volume {
		return true
	}
	return resolvesToRoot(path)
}

// resolvesToRoot catches the spellings only the operating system can
// resolve, such as enough ".." steps from the working directory, or ".."
// after a symbolic link. A link to the top is not the top: removing it
// removes the link alone.
func resolvesToRoot(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return false
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	top, err := os.Stat(filepath.VolumeName(abs) + string(filepath.Separator))
	return err == nil && os.SameFile(info, top)
}

// deletePath removes a file or an empty folder, os.Remove semantics: a
// nonempty folder fails and nothing is removed.
func deletePath(pos position, path string) value {
	var err error
	switch {
	case filesystemRoot(path):
		err = syscall.EPERM
	default:
		err = osRemove(path)
	}
	if err != nil {
		return resultVal(&inputResult{err: inspectError(pos, CodeFileDelete, "cannot delete %q: %v", path, err)})
	}
	return resultVal(&inputResult{})
}

// deleteTreeLastPart is the refusal of a recursive removal whose path's last
// part is "." or "..": the call would act on the folder named before it, so
// the caller names that folder itself (#444). Every target carries this one
// message, before anything is removed.
const deleteTreeLastPart = `the last part is "." or ".."; name the folder itself`

// deleteTree removes a file, or a folder with everything in it,
// best-effort: os.RemoveAll may delete part of the tree before the first
// failure, and earlier effects stand — no transaction promise. A symbolic
// link is removed itself and never followed, and a missing path is nothing
// to remove. A path whose last part is "." or "..", and a plain file named
// with a trailing separator, are refused before anything is removed.
func deleteTree(pos position, path string) value {
	switch {
	case filesystemRoot(path):
		err := syscall.EPERM
		return resultVal(&inputResult{err: inspectError(pos, CodeFileDelete, "cannot delete %q: %v", path, err)})
	case path != "" && deleteLastPartDot(path):
		err := fileReason(errorAt(pos, CodeFileDelete, "cannot delete %q: %s", path, deleteTreeLastPart), path, "other")
		return resultVal(&inputResult{err: err})
	case trailingSeparatorFile(path):
		err := &fs.PathError{Op: "remove", Path: path, Err: syscall.ENOTDIR}
		return resultVal(&inputResult{err: inspectError(pos, CodeFileDelete, "cannot delete %q: %v", path, err)})
	}
	if err := osRemoveAll(path); err != nil {
		return resultVal(&inputResult{err: inspectError(pos, CodeFileDelete, "cannot delete %q: %v", path, err)})
	}
	return resultVal(&inputResult{})
}

// deleteLastPartDot reports whether path's final part is "." or "..",
// trailing separators ignored.
func deleteLastPartDot(path string) bool {
	base := filepath.Base(path)
	return base == "." || base == ".."
}

// trailingSeparatorFile reports whether path names a plain file with a
// trailing separator ("ok.txt/", and "\" too on Windows): a folder named
// that way is removed as usual, a plain file is not a directory, as
// file.delete reports.
func trailingSeparatorFile(path string) bool {
	if !hasTrailingSeparator(path) {
		return false
	}
	info, err := osStat(trimTrailingSeparators(path))
	return err == nil && info.Mode().IsRegular()
}

// hasTrailingSeparator reports whether path ends in a separator: "/", and
// "\" on Windows, as os.IsPathSeparator knows them.
func hasTrailingSeparator(path string) bool {
	return path != "" && os.IsPathSeparator(path[len(path)-1])
}

// trimTrailingSeparators drops every trailing separator.
func trimTrailingSeparators(path string) string {
	for len(path) > 0 && os.IsPathSeparator(path[len(path)-1]) {
		path = path[:len(path)-1]
	}
	return path
}

// moveError reports a failed move naming both paths, with the shared reason
// taxonomy in its details.
func moveError(pos position, source, target, reason, format string, args ...any) error {
	d := errorAt(pos, CodeFileMove, format, args...).(*diagnostic)
	d.details = map[string]string{"path": source, "target": target, "reason": reason}
	return d
}

// movePath renames source to target, covering files and folders. overwrite
// replaces an existing file only; a folder target is refused in both modes
// so every platform reports one contract. Overwrite routes through
// osReplaceRename because a Windows rename refuses an existing target;
// POSIX rename already replaces. Cross-device moves fail with the
// platform's error — no copy fallback — and the gap between the target
// check and the rename is a documented check-then-act window: a target that
// appears in between is left to rename itself.
func movePath(pos position, source, target string, overwrite bool) value {
	if info, err := osLstat(target); err == nil {
		if info.IsDir() {
			return resultVal(&inputResult{err: moveError(pos, source, target, "other", "cannot move %q to %q: the target is a folder", source, target)})
		}
		if !overwrite {
			return resultVal(&inputResult{err: moveError(pos, source, target, "other", "cannot move %q to %q: the target exists", source, target)})
		}
	} else if !os.IsNotExist(err) {
		return resultVal(&inputResult{err: moveError(pos, source, target, osFailureReason(err), "cannot move %q to %q: %v", source, target, err)})
	}
	rename := osRename
	if overwrite {
		rename = osReplaceRename
	}
	if err := rename(source, target); err != nil {
		return resultVal(&inputResult{err: moveError(pos, source, target, osFailureReason(err), "cannot move %q to %q: %v", source, target, err)})
	}
	return resultVal(&inputResult{})
}

// syncError reports a failed sync with the shared reason taxonomy in its
// details.
func syncError(pos position, path string, cause error) error {
	d := errorAt(pos, CodeFileSync, "cannot sync %q: %v", path, cause).(*diagnostic)
	d.details = map[string]string{"path": path, "reason": osFailureReason(cause)}
	return d
}

// syncPath flushes a written file's bytes — or a folder's directory
// entries — to durable storage, so a commit that writes, syncs, renames,
// and syncs the parent folder survives both process crashes and power
// loss (#290). Unix opens the file or directory and calls Sync; Windows
// syncs a regular file and treats a directory sync as a documented no-op
// (the #290 portability contract).
func syncPath(pos position, path string) value {
	if err := syncPathToDisk(path); err != nil {
		return resultVal(&inputResult{err: syncError(pos, path, err)})
	}
	return resultVal(&inputResult{})
}

// readFile reads the whole file, validating UTF-8 at the boundary.
func readFile(pos position, path string) (string, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return "", fileOpenError(pos, path, err)
	}
	if !utf8.Valid(content) {
		return "", fileReason(errorAt(pos, CodeFileUTF8, "file %q is not valid UTF-8", path), path, "invalid-utf8")
	}
	return unsafe.String(unsafe.SliceData(content), len(content)), nil
}

// readLossyFile is file.read-lossy: the whole file as text with every
// invalid UTF-8 sequence replaced by U+FFFD under #350's pinned
// maximal-subpart rule (zhexrt.UTF8DecodeLossy). It never fails
// file-utf8; a path that cannot be read fails file-open exactly like
// readFile.
func readLossyFile(pos position, path string) (string, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return "", fileOpenError(pos, path, err)
	}
	return zhexrt.UTF8DecodeLossy(content), nil
}

// readBytesFile is file.read-bytes: the whole file as one immutable Bytes
// value with no UTF-8 validation, holding at most maxBytes. The read goes
// through io.LimitReader(handle, max+1) and never through Stat().Size(),
// so pipes, FIFOs, and procfs files that report a zero size stay bounded.
// maxBytes is valid in 0..zhexrt.MaxBytes (invalid-argument, checked
// before the path is opened); a directory opens but fails read-failed on
// the read, and a file over the bound fails too-large with no partial
// Bytes. The same body as zhexrt.FileReadBytes.
func readBytesFile(pos position, path string, maxBytes i128) value {
	if maxBytes.Negative() || !maxBytes.Fits64() || maxBytes.AsInt64() > zhexrt.MaxBytes {
		return resultVal(&inputResult{err: fileReadError(pos, path, "invalid-argument", "max-bytes must be between 0 and %d, found %s", zhexrt.MaxBytes, zhexrt.Str(maxBytes))})
	}
	limit := maxBytes.AsInt64()
	f, err := os.Open(path)
	if err != nil {
		return resultVal(&inputResult{err: fileOpenError(pos, path, err)})
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return resultVal(&inputResult{err: fileReadError(pos, path, "read-failed", "reading %q failed: %v", path, err)})
	}
	if int64(len(data)) > limit {
		return resultVal(&inputResult{err: fileReadError(pos, path, "too-large", "file %q exceeds %d bytes", path, limit)})
	}
	return resultVal(&inputResult{value: bytesVal(data)})
}

func chompBytes(raw []byte) []byte {
	if n := len(raw); n > 0 && raw[n-1] == '\n' {
		raw = raw[:n-1]
		if n = len(raw); n > 0 && raw[n-1] == '\r' {
			raw = raw[:n-1]
		}
	}
	return raw
}

func validUTF8Bytes(b []byte) bool {
	for i, c := range b {
		if c >= utf8.RuneSelf {
			return utf8.Valid(b[i:])
		}
	}
	return true
}

// nextLine returns the next chomped, UTF-8-validated line; ok is false at
// end of file, which the for-in loop treats as normal exhaustion. A closed
// handle fails closed and a byte-mode handle fails wrong-mode, closed
// first.
func (f *fileValue) nextLine(pos position) (line string, ok bool, err error) {
	if f.closed {
		return "", false, fileReadError(pos, f.path, "closed", "file %q is closed", f.path)
	}
	if f.mode != fileModeLine {
		return "", false, fileReadError(pos, f.path, "wrong-mode", "file %q is not open in line mode", f.path)
	}
	raw, rerr := f.reader.ReadSlice('\n')
	if rerr == nil {
		raw = chompBytes(raw)
		if !validUTF8Bytes(raw) {
			return "", false, fileReason(errorAt(pos, CodeFileUTF8, "file %q is not valid UTF-8", f.path), f.path, "invalid-utf8")
		}
		return string(raw), true, nil
	}
	if rerr == io.EOF {
		if len(raw) == 0 {
			return "", false, nil
		}
		raw = chompBytes(raw)
		if !validUTF8Bytes(raw) {
			return "", false, fileReason(errorAt(pos, CodeFileUTF8, "file %q is not valid UTF-8", f.path), f.path, "invalid-utf8")
		}
		return string(raw), true, nil
	}
	if rerr != bufio.ErrBufferFull {
		return "", false, fileReason(errorAt(pos, CodeFileRead, "reading %q failed: %v", f.path, rerr), f.path, "read-failed")
	}
	buf := append([]byte(nil), raw...)
	for rerr == bufio.ErrBufferFull {
		raw, rerr = f.reader.ReadSlice('\n')
		buf = append(buf, raw...)
	}
	if rerr != nil && rerr != io.EOF {
		return "", false, fileReason(errorAt(pos, CodeFileRead, "reading %q failed: %v", f.path, rerr), f.path, "read-failed")
	}
	buf = chompBytes(buf)
	if !validUTF8Bytes(buf) {
		return "", false, fileReason(errorAt(pos, CodeFileUTF8, "file %q is not valid UTF-8", f.path), f.path, "invalid-utf8")
	}
	return unsafe.String(unsafe.SliceData(buf), len(buf)), true, nil
}

// readChunk is file.read-chunk on a byte-mode handle: Option.Some with the
// next available bytes (1..maxBytes, possibly fewer — a single Read into a
// max-sized buffer, never waiting to fill one) or Option.None at end of
// file, which then stays sticky on the handle. maxBytes is valid in
// 1..zhexrt.MaxReadChunkBytes and checked first; then closed wins over
// wrong-mode (a line-mode handle). The same body as zhexrt.FileReadChunk,
// so the native target agrees byte for byte.
func (f *fileValue) readChunk(pos position, maxBytes i128) value {
	if maxBytes.Negative() || !maxBytes.Fits64() || maxBytes.IsZero() || maxBytes.AsInt64() > zhexrt.MaxReadChunkBytes {
		return resultVal(&inputResult{err: fileReadError(pos, f.path, "invalid-argument", "max-bytes must be between 1 and %d, found %s", zhexrt.MaxReadChunkBytes, zhexrt.Str(maxBytes))})
	}
	if f.closed {
		return resultVal(&inputResult{err: fileReadError(pos, f.path, "closed", "file %q is closed", f.path)})
	}
	if f.mode != fileModeBytes {
		return resultVal(&inputResult{err: fileReadError(pos, f.path, "wrong-mode", "file %q is not open in byte mode", f.path)})
	}
	if f.readErr != nil {
		return resultVal(&inputResult{err: fileReadError(pos, f.path, "read-failed", "reading %q failed: %v", f.path, f.readErr)})
	}
	if f.eof {
		return resultVal(&inputResult{value: choiceVal(&choiceValue{name: "Option.None", variant: 0})})
	}
	buf := make([]byte, int(maxBytes.AsInt64()))
	var src io.Reader = f.handle
	if f.memReader != nil {
		src = f.memReader
	}
	for attempts := 0; ; attempts++ {
		n, rerr := src.Read(buf)
		if n > 0 {
			switch {
			case rerr == io.EOF:
				f.eof = true
			case rerr != nil:
				f.readErr = rerr // the bytes go out now; the error reports next call
			}
			// A full buffer is the Bytes value itself; a short one is
			// copied to its exact size so a small final chunk never
			// retains the whole buffer.
			if n < len(buf) {
				chunk := make([]byte, n)
				copy(chunk, buf[:n])
				buf = chunk
			}
			return resultVal(&inputResult{value: choiceVal(&choiceValue{name: "Option.Some", variant: 1, fields: []value{bytesVal(buf[:n])}})})
		}
		if rerr == io.EOF {
			f.eof = true
			return resultVal(&inputResult{value: choiceVal(&choiceValue{name: "Option.None", variant: 0})})
		}
		if rerr != nil {
			f.readErr = rerr
			return resultVal(&inputResult{err: fileReadError(pos, f.path, "read-failed", "reading %q failed: %v", f.path, rerr)})
		}
		// No bytes and no error: the handle made no progress. Retry a
		// bounded number of times, then report it as the failure it is.
		if attempts >= 100 {
			f.readErr = io.ErrNoProgress
			return resultVal(&inputResult{err: fileReadError(pos, f.path, "read-failed", "reading %q failed: %v", f.path, io.ErrNoProgress)})
		}
	}
}

// readLine is file.read-line: Option.Some with the next line, or Option.None
// at end of file, which then stays sticky on the handle even if the file
// grows. A closed or byte-mode handle still fails, through nextLine. The same
// body as zhexrt.FileReadLineOf.
func (f *fileValue) readLine(pos position) value {
	none := resultVal(&inputResult{value: choiceVal(&choiceValue{name: "Option.None", variant: 0})})
	if f.eof && !f.closed && f.mode == fileModeLine {
		return none
	}
	line, ok, err := f.nextLine(pos)
	if err != nil {
		return resultVal(&inputResult{err: err})
	}
	if !ok {
		f.eof = true
		return none
	}
	return resultVal(&inputResult{value: choiceVal(&choiceValue{name: "Option.Some", variant: 1, fields: []value{{text: line}}})})
}

// close releases the handle; closing again is a no-op.
func (f *fileValue) close() {
	if f.closed {
		return
	}
	f.closed = true
	if f.handle != nil {
		f.handle.Close()
	}
}
