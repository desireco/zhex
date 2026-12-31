package zhexrt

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
)

// The file words, moved from the interpreter's host functions and
// files.go: the same phases, codes, messages, and reason taxonomy.

// DefaultReadChunkBytes is file.read-chunk's max-bytes default: one
// 64 KiB chunk per call.
const DefaultReadChunkBytes = 65536

// MaxReadChunkBytes is the largest max-bytes file.read-chunk accepts
// (16 MiB): one call allocates one buffer of that size, so the bound keeps
// a chunked loop's working memory finite.
const MaxReadChunkBytes = 16 << 20

// fileMode is a File handle's read mode. A handle is opened in exactly one
// mode and the two never mix on it: line mode (file.open, file.stream)
// reads chomped UTF-8 lines through a bufio reader, byte mode
// (file.open-bytes) reads raw chunks straight from the handle.
type fileMode uint8

const (
	fileModeLine fileMode = iota // the zero value: every existing opener
	fileModeBytes
)

// File is Zhex File: an open reader the program closes; close is
// idempotent and read-after-close fails file-read.
type File struct {
	path   string
	handle *os.File
	reader *bufio.Reader
	closed bool
	mode   fileMode
	// eof is the sticky end of file: once file.read-chunk (byte mode) or
	// file.read-line (line mode) reaches it, every later call of that word
	// on the handle answers None without reading, even if the file grows.
	eof bool
	// readErr is byte mode's recorded read failure: a read that returned
	// no bytes failed the call and left the error here, and a read that
	// returned bytes together with an error handed the bytes out first.
	// Either way every later read reports it.
	readErr error
}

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

func fileErr(pos Pos, code, path, reason, format string, args ...any) *Error {
	return &Error{Pos: pos, Code: code, Message: fmt.Sprintf(format, args...), Details: map[string]string{"path": path, "reason": reason}}
}

// maxBytesInRange reports whether maxBytes lies in 0..limit, the whole
// 128-bit value considered.
func maxBytesInRange(maxBytes Int, limit int64) bool {
	return !maxBytes.Negative() && maxBytes.Fits64() && maxBytes.AsInt64() <= limit
}

// FileRead reads the whole file, validating UTF-8 at the boundary.
func FileRead(pos Pos, path string) Result[string] {
	content, err := os.ReadFile(path)
	if err != nil {
		return Result[string]{Err: fileErr(pos, "file-open", path, osFailureReason(err), "cannot open %q: %v", path, err)}
	}
	if !utf8.Valid(content) {
		return Result[string]{Err: fileErr(pos, "file-utf8", path, "invalid-utf8", "file %q is not valid UTF-8", path)}
	}
	return Ok(unsafe.String(unsafe.SliceData(content), len(content)))
}

// FileReadLossy reads the whole file as text, replacing every invalid
// UTF-8 sequence with U+FFFD under the pinned maximal-subpart rule (the
// rule bytes.to-utf8-lossy decodes by). It never fails file-utf8; a path
// that cannot be read fails file-open exactly like file.read.
func FileReadLossy(pos Pos, path string) Result[string] {
	content, err := os.ReadFile(path)
	if err != nil {
		return Result[string]{Err: fileErr(pos, "file-open", path, osFailureReason(err), "cannot open %q: %v", path, err)}
	}
	return Ok(UTF8DecodeLossy(content))
}

// FileReadBytes reads the whole file as immutable Bytes with no UTF-8
// validation, holding at most maxBytes. The read goes through
// io.LimitReader(handle, max+1) and never through Stat().Size(), so pipes,
// FIFOs, and procfs files that report a zero size are still bounded; a
// file one byte over the bound fails file-read too-large inside the
// Result, with no partial Bytes and nothing truncated. maxBytes is valid
// in 0..MaxBytes and checked before the path is opened.
func FileReadBytes(pos Pos, path string, maxBytes Int) Result[Bytes] {
	if !maxBytesInRange(maxBytes, MaxBytes) {
		return Result[Bytes]{Err: fileErr(pos, "file-read", path, "invalid-argument", "max-bytes must be between 0 and %d, found %s", MaxBytes, Str(maxBytes))}
	}
	limit := maxBytes.AsInt64()
	handle, err := os.Open(path)
	if err != nil {
		return Result[Bytes]{Err: fileErr(pos, "file-open", path, osFailureReason(err), "cannot open %q: %v", path, err)}
	}
	defer handle.Close()
	data, err := io.ReadAll(io.LimitReader(handle, limit+1))
	if err != nil {
		return Result[Bytes]{Err: fileErr(pos, "file-read", path, "read-failed", "reading %q failed: %v", path, err)}
	}
	if int64(len(data)) > limit {
		return Result[Bytes]{Err: fileErr(pos, "file-read", path, "too-large", "file %q exceeds %d bytes", path, limit)}
	}
	return Ok(BytesFromBytes(data))
}

// FileOpen opens path for reading in line mode.
func FileOpen(pos Pos, path string) Result[*File] {
	handle, err := os.Open(path)
	if err != nil {
		return Result[*File]{Err: fileErr(pos, "file-open", path, osFailureReason(err), "cannot open %q: %v", path, err)}
	}
	return Ok(&File{path: path, handle: handle, reader: bufio.NewReader(handle), mode: fileModeLine})
}

// FileOpenBytes opens path for reading in byte mode: the handle
// file.read-chunk reads.
func FileOpenBytes(pos Pos, path string) Result[*File] {
	handle, err := os.Open(path)
	if err != nil {
		return Result[*File]{Err: fileErr(pos, "file-open", path, osFailureReason(err), "cannot open %q: %v", path, err)}
	}
	return Ok(&File{path: path, handle: handle, mode: fileModeBytes})
}

// nextLine returns the next chomped, UTF-8-validated line; ok is false at
// end of file. A closed handle fails closed and a byte-mode handle fails
// wrong-mode, closed first.
func (f *File) nextLine(pos Pos) (string, bool, *Error) {
	if f.closed {
		return "", false, fileErr(pos, "file-read", f.path, "closed", "file %q is closed", f.path)
	}
	if f.mode != fileModeLine {
		return "", false, fileErr(pos, "file-read", f.path, "wrong-mode", "file %q is not open in line mode", f.path)
	}
	raw, rerr := f.reader.ReadString('\n')
	if rerr != nil && rerr != io.EOF {
		return "", false, fileErr(pos, "file-read", f.path, "read-failed", "reading %q failed: %v", f.path, rerr)
	}
	if rerr == io.EOF && len(raw) == 0 {
		return "", false, nil
	}
	line := Chomp(raw)
	if !utf8.ValidString(line) {
		return "", false, fileErr(pos, "file-utf8", f.path, "invalid-utf8", "file %q is not valid UTF-8", f.path)
	}
	return line, true, nil
}

// StreamLine is file.stream's loop body: one chomped line, ok false at
// end of file; failures are hard diagnostics (the stream always closes).
func StreamLine(pos Pos, f *File) (string, bool) {
	line, ok, err := f.nextLine(pos)
	if err != nil {
		panic(err)
	}
	return line, ok
}

// FileReadLineOf is file.read-line on an open file: the next line as Some,
// or None at end of file, which then stays sticky on the handle even if the
// file grows. A closed or byte-mode handle still fails, through nextLine.
func FileReadLineOf(pos Pos, f *File) Result[Option[string]] {
	if f.eof && !f.closed && f.mode == fileModeLine {
		return Ok(None[string]())
	}
	line, ok, err := f.nextLine(pos)
	if err != nil {
		return Result[Option[string]]{Err: err}
	}
	if !ok {
		f.eof = true
		return Ok(None[string]())
	}
	return Ok(Some(line))
}

// readChunk is file.read-chunk's body once the arguments and the mode are
// checked: the next available bytes (1..max, possibly fewer than max — a
// single Read into a max-sized buffer, never waiting to fill one) as
// Some, or None at end of file, which then stays sticky. A full buffer is
// returned as the Bytes value without a copy; a short one is copied to
// its exact size so a small final chunk never retains the whole buffer.
func (f *File) readChunk(pos Pos, max int) Result[Option[Bytes]] {
	if f.readErr != nil {
		return Result[Option[Bytes]]{Err: fileErr(pos, "file-read", f.path, "read-failed", "reading %q failed: %v", f.path, f.readErr)}
	}
	if f.eof {
		return Ok(None[Bytes]())
	}
	buf := make([]byte, max)
	for attempts := 0; ; attempts++ {
		n, err := f.handle.Read(buf)
		if n > 0 {
			switch {
			case err == io.EOF:
				f.eof = true
			case err != nil:
				f.readErr = err // the bytes go out now; the error reports next call
			}
			if n == max {
				return Ok(Some(BytesFromBytes(buf)))
			}
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			return Ok(Some(BytesFromBytes(chunk)))
		}
		if err == io.EOF {
			f.eof = true
			return Ok(None[Bytes]())
		}
		if err != nil {
			f.readErr = err
			return Result[Option[Bytes]]{Err: fileErr(pos, "file-read", f.path, "read-failed", "reading %q failed: %v", f.path, err)}
		}
		// n == 0 with no error: the handle made no progress. Retry a
		// bounded number of times, then report it as the failure it is.
		if attempts >= 100 {
			f.readErr = io.ErrNoProgress
			return Result[Option[Bytes]]{Err: fileErr(pos, "file-read", f.path, "read-failed", "reading %q failed: %v", f.path, io.ErrNoProgress)}
		}
	}
}

// FileReadChunk is file.read-chunk on a byte-mode file: Option.Some with
// the next available chunk (1..maxBytes bytes, possibly fewer) or
// Option.None at end of file, sticky on the handle. maxBytes is valid in
// 1..MaxReadChunkBytes and checked before the handle; then closed wins
// over wrong-mode (a line-mode handle).
func FileReadChunk(pos Pos, f *File, maxBytes Int) Result[Option[Bytes]] {
	if !maxBytesInRange(maxBytes, MaxReadChunkBytes) || maxBytes.IsZero() {
		return Result[Option[Bytes]]{Err: fileErr(pos, "file-read", f.path, "invalid-argument", "max-bytes must be between 1 and %d, found %s", MaxReadChunkBytes, Str(maxBytes))}
	}
	if f.closed {
		return Result[Option[Bytes]]{Err: fileErr(pos, "file-read", f.path, "closed", "file %q is closed", f.path)}
	}
	if f.mode != fileModeBytes {
		return Result[Option[Bytes]]{Err: fileErr(pos, "file-read", f.path, "wrong-mode", "file %q is not open in byte mode", f.path)}
	}
	return f.readChunk(pos, int(maxBytes.AsInt64()))
}

// FileClose releases the handle; closing again is a no-op.
func FileClose(f *File) Unit {
	if f.closed {
		return Unit{}
	}
	f.closed = true
	f.handle.Close()
	return Unit{}
}

// StreamOpen is file.stream's opener: failures are hard diagnostics
// carrying the stream's operation name.
func StreamOpen(pos Pos, path string) *File {
	handle, err := os.Open(path)
	if err != nil {
		d := fileErr(pos, "file-open", path, osFailureReason(err), "cannot open %q: %v", path, err)
		d.Operation = "file.stream"
		panic(d)
	}
	return &File{path: path, handle: handle, reader: bufio.NewReader(handle), mode: fileModeLine}
}

// FileWrite writes contents in one open-write-close: create-or-truncate
// by default, or append (creating a missing file) when appendMode is set.
// shortcut: overwrite moves aside, plain os.File calls only — no injected
// failure seam here; the interpreter's tests own that coverage.
func FileWrite(pos Pos, contents, path string, appendMode bool) Result[Unit] {
	flags := os.O_WRONLY | os.O_CREATE
	if appendMode {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags, 0o644)
	if err != nil {
		return Result[Unit]{Err: writeErr(pos, path, "open", err)}
	}
	n, err := f.WriteString(contents)
	if err == nil && n != len(contents) {
		err = io.ErrShortWrite
	}
	if err != nil {
		_ = f.Close()
		return Result[Unit]{Err: writeErr(pos, path, "write", err)}
	}
	if err := f.Close(); err != nil {
		return Result[Unit]{Err: writeErr(pos, path, "close", err)}
	}
	return Ok(Unit{})
}

func writeErr(pos Pos, path, phase string, cause error) *Error {
	var message string
	switch phase {
	case "open":
		message = fmt.Sprintf("cannot open %q for writing: %v", path, cause)
	case "close":
		message = fmt.Sprintf("closing %q failed: %v", path, cause)
	default:
		message = fmt.Sprintf("writing %q failed: %v", path, cause)
	}
	return &Error{Pos: pos, Code: "file-write", Message: message, Details: map[string]string{"path": path, "reason": osFailureReason(cause), "phase": phase}}
}

// FileWriteBytes writes an immutable Bytes value in one open-write-close,
// create-or-truncate or append as FileWrite does (#400). Bytes already
// guarantees the 0..255 domain, so there is no per-call range check.
func FileWriteBytes(pos Pos, data Bytes, path string, appendMode bool) Result[Unit] {
	flags := os.O_WRONLY | os.O_CREATE
	if appendMode {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags, 0o644)
	if err != nil {
		return Result[Unit]{Err: writeErr(pos, path, "open", err)}
	}
	n, err := f.Write(data.data)
	if err == nil && n != len(data.data) {
		err = io.ErrShortWrite
	}
	if err != nil {
		_ = f.Close()
		return Result[Unit]{Err: writeErr(pos, path, "write", err)}
	}
	if err := f.Close(); err != nil {
		return Result[Unit]{Err: writeErr(pos, path, "close", err)}
	}
	return Ok(Unit{})
}

// FileList lists bare entry names, sorted, dot entries included.
func FileList(pos Pos, folder string) Result[*List[string]] {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return Result[*List[string]]{Err: inspectErr(pos, "file-list", "cannot list %q: %v", folder, err)}
	}
	if len(entries) > MaxElements {
		return Result[*List[string]]{Err: &Error{Pos: pos, Code: "collection-limit", Message: "file.list exceeds element limit"}}
	}
	items := make([]string, len(entries))
	for i, entry := range entries {
		items[i] = entry.Name()
	}
	return Ok(&List[string]{Items: items})
}

func inspectErr(pos Pos, code, format string, path string, cause error) *Error {
	return &Error{Pos: pos, Code: code, Message: fmt.Sprintf(format, path, cause), Details: map[string]string{"path": path, "reason": osFailureReason(cause)}}
}

// FileExists is the checked form (the plain Bool form reads .Value with
// the same Result).
func FileExists(pos Pos, path string) Result[bool] {
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return Ok(false)
		}
		return Result[bool]{Err: inspectErr(pos, "file-exists", "cannot check %q: %v", path, err)}
	}
	return Ok(true)
}

// FileSize reports regular-file bytes; directories are 0.
func FileSize(pos Pos, path string) Result[Int] {
	info, err := os.Stat(path)
	if err != nil {
		return Result[Int]{Err: inspectErr(pos, "file-size", "cannot get the size of %q: %v", path, err)}
	}
	var size int64
	if !info.IsDir() {
		size = info.Size()
	}
	return Ok(I64(size))
}

// FileModified reports when the path was last changed; links are followed
// and a folder reports its own last-change time.
func FileModified(pos Pos, path string) Result[Instant] {
	info, err := os.Stat(path)
	if err != nil {
		return Result[Instant]{Err: inspectErr(pos, "file-modified", "cannot get the modification time of %q: %v", path, err)}
	}
	return Ok(Instant(info.ModTime().UTC()))
}

// The pure lexical path words.
func FileJoin(base, child string) string {
	if filepath.IsAbs(child) {
		return filepath.Clean(child)
	}
	return filepath.Join(base, child)
}

func FileBase(path string) string        { return filepath.Base(path) }
func FileExtension(path string) string   { return filepath.Ext(path) }
func FileDirectoryOf(path string) string { return filepath.Dir(path) }

// The destructive words.
func FileMakeFolder(pos Pos, path string, parents bool) Result[Unit] {
	var err error
	if parents {
		err = os.MkdirAll(path, 0o755)
	} else {
		err = os.Mkdir(path, 0o755)
	}
	if err != nil {
		return Result[Unit]{Err: inspectErr(pos, "file-make-folder", "cannot create folder %q: %v", path, err)}
	}
	return Ok(Unit{})
}

// FileMakeTempFolder is file.make-temp-folder: a new, empty folder that only
// the current user can read (os.MkdirTemp creates it at 0o700) in the system's
// temporary directory, with a name starting with prefix. A prefix containing a
// path separator or NUL is refused before anything is created.
func FileMakeTempFolder(pos Pos, prefix string) Result[string] {
	if strings.ContainsRune(prefix, '/') || (filepath.Separator != '/' && strings.ContainsRune(prefix, filepath.Separator)) || strings.ContainsRune(prefix, 0) {
		return Result[string]{Err: fileErr(pos, "file-make-folder", "", "invalid-argument", "file.make-temp-folder prefix %q must not contain a path separator or NUL", prefix)}
	}
	// The random part goes where the last * is: at the end, whatever the
	// prefix holds.
	path, err := os.MkdirTemp("", prefix+"*")
	if err != nil {
		return Result[string]{Err: fileErr(pos, "file-make-folder", "", osFailureReason(err), "cannot create temporary folder: %v", err)}
	}
	return Ok(path)
}

// osRemove and osRemoveAll are the destructive-side seam: production uses the
// real os functions; tests swap them to keep the filesystem out of a refusal
// test.
var (
	osRemove    = os.Remove
	osRemoveAll = os.RemoveAll
)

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

func FileDelete(pos Pos, path string) Result[Unit] {
	var err error
	switch {
	case filesystemRoot(path):
		err = syscall.EPERM
	default:
		err = osRemove(path)
	}
	if err != nil {
		return Result[Unit]{Err: inspectErr(pos, "file-delete", "cannot delete %q: %v", path, err)}
	}
	return Ok(Unit{})
}

// deleteTreeLastPart is the refusal of a recursive removal whose path ends
// in "." or "..": such a path names the folder before it, so a caller that
// means that folder names it itself (#444). Every target carries this one
// message, before anything is removed.
const deleteTreeLastPart = `the last part is "." or ".."; name the folder itself`

// FileDeleteTree is file.delete-tree: a file, or a folder with everything
// in it, a symbolic link removed itself and a missing path nothing to
// remove (deleteTree in internal/lang/files.go). A path whose last part is
// "." or "..", and a plain file named with a trailing separator, are
// refused before anything is removed.
func FileDeleteTree(pos Pos, path string) Result[Unit] {
	switch {
	case filesystemRoot(path):
		return Result[Unit]{Err: inspectErr(pos, "file-delete", "cannot delete %q: %v", path, syscall.EPERM)}
	case path != "" && deleteTreeLastPartDot(path):
		return Result[Unit]{Err: fileErr(pos, "file-delete", path, "other", "cannot delete %q: %s", path, deleteTreeLastPart)}
	case deleteTreeTrailingSeparatorFile(path):
		err := &fs.PathError{Op: "remove", Path: path, Err: syscall.ENOTDIR}
		return Result[Unit]{Err: inspectErr(pos, "file-delete", "cannot delete %q: %v", path, err)}
	}
	if err := osRemoveAll(path); err != nil {
		return Result[Unit]{Err: inspectErr(pos, "file-delete", "cannot delete %q: %v", path, err)}
	}
	return Ok(Unit{})
}

// deleteTreeLastPartDot reports whether path's final part is "." or "..",
// trailing separators ignored.
func deleteTreeLastPartDot(path string) bool {
	base := filepath.Base(path)
	return base == "." || base == ".."
}

// deleteTreeTrailingSeparatorFile reports whether path names a plain file
// with a trailing separator ("ok.txt/", and "\" too on Windows): a folder
// named that way is removed as usual, a plain file is not a directory, as
// file.delete reports.
func deleteTreeTrailingSeparatorFile(path string) bool {
	if !hasTrailingSeparator(path) {
		return false
	}
	info, err := os.Stat(trimTrailingSeparators(path))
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

// FileSync flushes a written file's bytes — or a folder's directory
// entries — to durable storage (the native mirror of syncPath in
// internal/lang/files.go, using Go stdlib os.File.Sync).
func FileSync(pos Pos, path string) Result[Unit] {
	if err := syncToDisk(path); err != nil {
		return Result[Unit]{Err: &Error{Pos: pos, Code: "file-sync", Message: fmt.Sprintf("cannot sync %q: %v", path, err), Details: map[string]string{"path": path, "reason": osFailureReason(err)}}}
	}
	return Ok(Unit{})
}

func moveErr(pos Pos, source, target, reason, format string, args ...any) *Error {
	return &Error{Pos: pos, Code: "file-move", Message: fmt.Sprintf(format, args...), Details: map[string]string{"path": source, "target": target, "reason": reason}}
}

// FileMove renames source to target, files and folders. overwrite
// replaces an existing file only; a folder target is refused. Overwrite
// routes through replaceRename because a Windows rename refuses an
// existing target (movePath in internal/lang/files.go).
func FileMove(pos Pos, source, target string, overwrite bool) Result[Unit] {
	if info, err := os.Lstat(target); err == nil {
		if info.IsDir() {
			return Result[Unit]{Err: moveErr(pos, source, target, "other", "cannot move %q to %q: the target is a folder", source, target)}
		}
		if !overwrite {
			return Result[Unit]{Err: moveErr(pos, source, target, "other", "cannot move %q to %q: the target exists", source, target)}
		}
	} else if !os.IsNotExist(err) {
		return Result[Unit]{Err: moveErr(pos, source, target, osFailureReason(err), "cannot move %q to %q: %v", source, target, err)}
	}
	rename := os.Rename
	if overwrite {
		rename = replaceRename
	}
	if err := rename(source, target); err != nil {
		return Result[Unit]{Err: moveErr(pos, source, target, osFailureReason(err), "cannot move %q to %q: %v", source, target, err)}
	}
	return Ok(Unit{})
}
