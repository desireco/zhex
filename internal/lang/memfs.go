package lang

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"zhex/internal/zhexrt"
)

// memFS is an isolated, per-test in-memory filesystem enabled by check.files()
// (#555). It mirrors the disk error codes and detail taxonomies without
// touching the host filesystem, uses the test runtime's clock for file.modified,
// and supports one-shot write failures via check.fail-next-write(reason).
type memFS struct {
	nodes           map[string]*memNode
	locks           map[string]*memLockState
	tempSeq         int
	failNextWrite   bool
	failWriteReason string
}

type memNode struct {
	isDir   bool
	data    []byte
	mode    os.FileMode
	modTime time.Time
}

type memLockState struct {
	exclusive bool
	shared    int
}

type memLock struct {
	fs       *memFS
	path     string
	shared   bool
	unlocked bool
}

func (l *memLock) unlock() {
	if l == nil || l.unlocked || l.fs == nil {
		return
	}
	l.unlocked = true
	st := l.fs.locks[l.path]
	if st == nil {
		return
	}
	if l.shared {
		if st.shared > 0 {
			st.shared--
		}
	} else {
		st.exclusive = false
	}
	if !st.exclusive && st.shared == 0 {
		delete(l.fs.locks, l.path)
	}
}

func newMemFS(now time.Time) *memFS {
	utc := now.UTC()
	return &memFS{
		nodes: map[string]*memNode{
			"/":    {isDir: true, mode: 0o755, modTime: utc},
			"/tmp": {isDir: true, mode: 0o755, modTime: utc},
		},
		locks: map[string]*memLockState{},
	}
}

// memPath normalizes a Zhex path onto the in-memory root ("/").
// An empty path stays empty so callers report not-found just like disk.
func memPath(raw string) string {
	if raw == "" {
		return ""
	}
	slashed := strings.ReplaceAll(raw, "\\", "/")
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	return path.Clean(slashed)
}

func memParent(clean string) string {
	if clean == "" || clean == "/" {
		return "/"
	}
	return path.Dir(clean)
}

func (r *runtime) memNow() time.Time {
	return time.Time(r.now()).UTC()
}

func (m *memFS) armFailNextWrite(pos position, reason string) error {
	switch reason {
	case "other", "permission-denied", "not-found":
		m.failNextWrite = true
		m.failWriteReason = reason
		return nil
	default:
		return errorAt(pos, CodeCheckFiles, "check.fail-next-write reason must be \"other\", \"permission-denied\", or \"not-found\", found %q", reason)
	}
}

func (m *memFS) consumeWriteFailure(pos position, rawPath string) error {
	if !m.failNextWrite {
		return nil
	}
	reason := m.failWriteReason
	m.failNextWrite = false
	m.failWriteReason = ""
	var cause error
	switch reason {
	case "permission-denied":
		cause = os.ErrPermission
	case "not-found":
		cause = os.ErrNotExist
	default:
		cause = errors.New("simulated write failure")
	}
	return fileWriteError(pos, rawPath, "write", cause)
}

func (m *memFS) lookup(rawPath string) (*memNode, string, error) {
	clean := memPath(rawPath)
	if clean == "" {
		return nil, "", os.ErrNotExist
	}
	node, ok := m.nodes[clean]
	if !ok {
		return nil, clean, os.ErrNotExist
	}
	return node, clean, nil
}

func (m *memFS) checkParentDir(clean string) error {
	if clean == "" {
		return os.ErrNotExist
	}
	parent := memParent(clean)
	pnode, ok := m.nodes[parent]
	if !ok {
		return os.ErrNotExist
	}
	if !pnode.isDir {
		return syscall.ENOTDIR
	}
	return nil
}

func (m *memFS) readFile(pos position, rawPath string) (string, error) {
	node, _, err := m.lookup(rawPath)
	if err != nil {
		return "", fileOpenError(pos, rawPath, err)
	}
	if node.isDir {
		return "", fileOpenError(pos, rawPath, syscall.EISDIR)
	}
	if !utf8.Valid(node.data) {
		return "", fileReason(errorAt(pos, CodeFileUTF8, "file %q is not valid UTF-8", rawPath), rawPath, "invalid-utf8")
	}
	return string(node.data), nil
}

func (m *memFS) readLossyFile(pos position, rawPath string) (string, error) {
	node, _, err := m.lookup(rawPath)
	if err != nil {
		return "", fileOpenError(pos, rawPath, err)
	}
	if node.isDir {
		return "", fileOpenError(pos, rawPath, syscall.EISDIR)
	}
	return zhexrt.UTF8DecodeLossy(node.data), nil
}

func (m *memFS) readBytesFile(pos position, rawPath string, maxBytes i128) value {
	if maxBytes.Negative() || !maxBytes.Fits64() || maxBytes.AsInt64() > zhexrt.MaxBytes {
		return value{result: &inputResult{err: fileReadError(pos, rawPath, "invalid-argument", "max-bytes must be between 0 and %d, found %s", zhexrt.MaxBytes, zhexrt.Str(maxBytes))}}
	}
	limit := maxBytes.AsInt64()
	node, _, err := m.lookup(rawPath)
	if err != nil {
		return value{result: &inputResult{err: fileOpenError(pos, rawPath, err)}}
	}
	if node.isDir {
		return value{result: &inputResult{err: fileReadError(pos, rawPath, "read-failed", "reading %q failed: %v", rawPath, syscall.EISDIR)}}
	}
	if int64(len(node.data)) > limit {
		return value{result: &inputResult{err: fileReadError(pos, rawPath, "too-large", "file %q exceeds %d bytes", rawPath, limit)}}
	}
	cp := make([]byte, len(node.data))
	copy(cp, node.data)
	return value{result: &inputResult{value: value{data: cp}}}
}

func (m *memFS) openFile(pos position, rawPath string, mode fileMode) (*fileValue, error) {
	node, _, err := m.lookup(rawPath)
	if err != nil {
		return nil, fileOpenError(pos, rawPath, err)
	}
	if node.isDir {
		return nil, fileOpenError(pos, rawPath, syscall.EISDIR)
	}
	cp := make([]byte, len(node.data))
	copy(cp, node.data)
	r := bytes.NewReader(cp)
	fv := &fileValue{path: rawPath, memReader: r, mode: mode}
	if mode == fileModeLine {
		fv.reader = bufio.NewReader(r)
	}
	return fv, nil
}

func (m *memFS) writeData(pos position, rawPath string, data []byte, appendMode bool, mode os.FileMode, now time.Time) value {
	if ferr := m.consumeWriteFailure(pos, rawPath); ferr != nil {
		return value{result: &inputResult{err: ferr}}
	}
	clean := memPath(rawPath)
	if err := m.checkParentDir(clean); err != nil {
		return value{result: &inputResult{err: fileWriteError(pos, rawPath, "open", err)}}
	}
	if existing, ok := m.nodes[clean]; ok {
		if existing.isDir {
			return value{result: &inputResult{err: fileWriteError(pos, rawPath, "open", syscall.EISDIR)}}
		}
		if appendMode {
			next := make([]byte, len(existing.data)+len(data))
			copy(next, existing.data)
			copy(next[len(existing.data):], data)
			existing.data = next
		} else {
			cp := make([]byte, len(data))
			copy(cp, data)
			existing.data = cp
		}
		if mode == 0o600 {
			existing.mode = 0o600
		}
		existing.modTime = now
		return value{result: &inputResult{}}
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	m.nodes[clean] = &memNode{isDir: false, data: cp, mode: mode, modTime: now}
	return value{result: &inputResult{}}
}

func (m *memFS) listDir(pos position, rawPath string) value {
	node, clean, err := m.lookup(rawPath)
	if err != nil {
		return value{result: &inputResult{err: inspectError(pos, CodeFileList, "cannot list %q: %v", rawPath, err)}}
	}
	if !node.isDir {
		return value{result: &inputResult{err: inspectError(pos, CodeFileList, "cannot list %q: %v", rawPath, syscall.ENOTDIR)}}
	}
	prefix := clean
	if prefix != "/" {
		prefix += "/"
	}
	var names []string
	for k := range m.nodes {
		if k == clean || !strings.HasPrefix(k, prefix) {
			continue
		}
		rest := strings.TrimPrefix(k, prefix)
		if !strings.Contains(rest, "/") {
			names = append(names, rest)
		}
	}
	sort.Strings(names)
	if len(names) > maxCollectionElements {
		return value{result: &inputResult{err: errorAt(pos, CodeCollectionLimit, "file.list exceeds element limit")}}
	}
	items := make([]value, len(names))
	for i, name := range names {
		items[i] = value{text: name}
	}
	return value{result: &inputResult{value: value{list: &listValue{items: items}}}}
}

func (m *memFS) exists(rawPath string) value {
	_, _, err := m.lookup(rawPath)
	return value{result: &inputResult{value: value{boolean: err == nil}}}
}

func (m *memFS) size(pos position, rawPath string) value {
	node, _, err := m.lookup(rawPath)
	if err != nil {
		return value{result: &inputResult{err: inspectError(pos, CodeFileSize, "cannot get the size of %q: %v", rawPath, err)}}
	}
	var sz int64
	if !node.isDir {
		sz = int64(len(node.data))
	}
	return value{result: &inputResult{value: value{number: zhexrt.I64(sz)}}}
}

func (m *memFS) modified(pos position, rawPath string) value {
	node, _, err := m.lookup(rawPath)
	if err != nil {
		return value{result: &inputResult{err: inspectError(pos, CodeFileModified, "cannot get the modification time of %q: %v", rawPath, err)}}
	}
	return value{result: &inputResult{value: value{moment: node.modTime.UTC()}}}
}

func (m *memFS) freeSpace(pos position, rawPath string) value {
	if _, _, err := m.lookup(rawPath); err != nil {
		return value{result: &inputResult{err: inspectError(pos, CodeFileFreeSpace, "cannot get the free space for %q: %v", rawPath, err)}}
	}
	return value{result: &inputResult{value: value{number: zhexrt.I64(1 << 30)}}}
}

func (m *memFS) makeFolder(pos position, rawPath string, parents bool, mode os.FileMode, errCode Code, fmtMsg string, now time.Time) value {
	clean := memPath(rawPath)
	if clean == "" {
		return value{result: &inputResult{err: inspectError(pos, errCode, fmtMsg, rawPath, os.ErrNotExist)}}
	}
	if !parents {
		if _, exists := m.nodes[clean]; exists {
			return value{result: &inputResult{err: inspectError(pos, errCode, fmtMsg, rawPath, os.ErrExist)}}
		}
		if err := m.checkParentDir(clean); err != nil {
			return value{result: &inputResult{err: inspectError(pos, errCode, fmtMsg, rawPath, err)}}
		}
		m.nodes[clean] = &memNode{isDir: true, mode: mode, modTime: now}
		return value{result: &inputResult{}}
	}
	if existing, ok := m.nodes[clean]; ok {
		if !existing.isDir {
			return value{result: &inputResult{err: inspectError(pos, errCode, fmtMsg, rawPath, syscall.ENOTDIR)}}
		}
		if mode == 0o700 {
			existing.mode = 0o700
		}
		return value{result: &inputResult{}}
	}
	parts := strings.Split(strings.TrimPrefix(clean, "/"), "/")
	cur := ""
	for _, seg := range parts {
		if seg == "" {
			continue
		}
		cur += "/" + seg
		if existing, ok := m.nodes[cur]; ok {
			if !existing.isDir {
				return value{result: &inputResult{err: inspectError(pos, errCode, fmtMsg, rawPath, syscall.ENOTDIR)}}
			}
			continue
		}
		m.nodes[cur] = &memNode{isDir: true, mode: mode, modTime: now}
	}
	return value{result: &inputResult{}}
}

func (m *memFS) makeTempFolder(pos position, prefix string, now time.Time) value {
	if strings.ContainsAny(prefix, `/\`) {
		return value{result: &inputResult{err: inspectError(pos, CodeFileMakeFolder, "cannot create temp folder with prefix %q: %v", prefix, errors.New("prefix contains path separator"))}}
	}
	if _, ok := m.nodes["/tmp"]; !ok {
		m.nodes["/tmp"] = &memNode{isDir: true, mode: 0o755, modTime: now}
	}
	m.tempSeq++
	dir := fmt.Sprintf("/tmp/%s%d", prefix, m.tempSeq)
	m.nodes[dir] = &memNode{isDir: true, mode: 0o700, modTime: now}
	return value{result: &inputResult{value: value{text: dir}}}
}

func (m *memFS) hasChildren(clean string) bool {
	prefix := clean
	if prefix != "/" {
		prefix += "/"
	}
	for k := range m.nodes {
		if k != clean && strings.HasPrefix(k, prefix) {
			return true
		}
	}
	return false
}

func (m *memFS) deletePath(pos position, rawPath string) value {
	clean := memPath(rawPath)
	if clean == "/" {
		return value{result: &inputResult{err: inspectError(pos, CodeFileDelete, "cannot delete %q: %v", rawPath, syscall.EPERM)}}
	}
	node, _, err := m.lookup(rawPath)
	if err != nil {
		return value{result: &inputResult{err: inspectError(pos, CodeFileDelete, "cannot delete %q: %v", rawPath, err)}}
	}
	if node.isDir && m.hasChildren(clean) {
		return value{result: &inputResult{err: inspectError(pos, CodeFileDelete, "cannot delete %q: %v", rawPath, syscall.ENOTEMPTY)}}
	}
	delete(m.nodes, clean)
	return value{result: &inputResult{}}
}

func (m *memFS) deleteTree(pos position, rawPath string) value {
	clean := memPath(rawPath)
	if clean == "/" {
		return value{result: &inputResult{err: inspectError(pos, CodeFileDelete, "cannot delete %q: %v", rawPath, syscall.EPERM)}}
	}
	if rawPath != "" && deleteLastPartDot(rawPath) {
		err := fileReason(errorAt(pos, CodeFileDelete, "cannot delete %q: %s", rawPath, deleteTreeLastPart), rawPath, "other")
		return value{result: &inputResult{err: err}}
	}
	if hasTrailingSeparator(rawPath) {
		if node, ok := m.nodes[clean]; ok && !node.isDir {
			err := &fs.PathError{Op: "remove", Path: rawPath, Err: syscall.ENOTDIR}
			return value{result: &inputResult{err: inspectError(pos, CodeFileDelete, "cannot delete %q: %v", rawPath, err)}}
		}
	}
	if clean == "" {
		return value{result: &inputResult{}}
	}
	prefix := clean + "/"
	for k := range m.nodes {
		if k == clean || strings.HasPrefix(k, prefix) {
			delete(m.nodes, k)
		}
	}
	return value{result: &inputResult{}}
}

func (m *memFS) movePath(pos position, source, target string, overwrite bool) value {
	srcClean := memPath(source)
	dstClean := memPath(target)
	if existing, ok := m.nodes[dstClean]; ok {
		if existing.isDir {
			return value{result: &inputResult{err: moveError(pos, source, target, "other", "cannot move %q to %q: the target is a folder", source, target)}}
		}
		if !overwrite {
			return value{result: &inputResult{err: moveError(pos, source, target, "other", "cannot move %q to %q: the target exists", source, target)}}
		}
	}
	srcNode, ok := m.nodes[srcClean]
	if !ok {
		return value{result: &inputResult{err: moveError(pos, source, target, "not-found", "cannot move %q to %q: %v", source, target, os.ErrNotExist)}}
	}
	if err := m.checkParentDir(dstClean); err != nil {
		return value{result: &inputResult{err: moveError(pos, source, target, osFailureReason(err), "cannot move %q to %q: %v", source, target, err)}}
	}
	if srcClean == dstClean {
		return value{result: &inputResult{}}
	}
	if !srcNode.isDir {
		m.nodes[dstClean] = srcNode
		delete(m.nodes, srcClean)
		return value{result: &inputResult{}}
	}
	// Moving a folder moves every descendant path underneath it.
	if strings.HasPrefix(dstClean, srcClean+"/") {
		return value{result: &inputResult{err: moveError(pos, source, target, "other", "cannot move %q to %q: target is inside source", source, target)}}
	}
	prefix := srcClean + "/"
	moved := map[string]*memNode{}
	for k, n := range m.nodes {
		if k == srcClean {
			moved[dstClean] = n
			delete(m.nodes, k)
		} else if strings.HasPrefix(k, prefix) {
			moved[dstClean+strings.TrimPrefix(k, srcClean)] = n
			delete(m.nodes, k)
		}
	}
	for k, n := range moved {
		m.nodes[k] = n
	}
	return value{result: &inputResult{}}
}

func (m *memFS) syncPath(pos position, rawPath string) value {
	if _, _, err := m.lookup(rawPath); err != nil {
		return value{result: &inputResult{err: syncError(pos, rawPath, err)}}
	}
	return value{result: &inputResult{}}
}

func (m *memFS) setMode(pos position, rawPath string, mode zhexrt.Int) value {
	if !validateMode(mode) {
		return value{result: &inputResult{err: modeInvalid(pos, rawPath, mode)}}
	}
	node, _, err := m.lookup(rawPath)
	if err != nil {
		return value{result: &inputResult{err: lockError(pos, CodeFileMode, "cannot set the mode of %q: %v", rawPath, err)}}
	}
	node.mode = os.FileMode(mode.AsInt64())
	return value{result: &inputResult{}}
}

func (m *memFS) lockFile(pos position, rawPath string, shared bool, now time.Time) value {
	clean := memPath(rawPath)
	if err := m.checkParentDir(clean); err != nil {
		return value{result: &inputResult{err: lockError(pos, CodeFileLock, "cannot lock %q: %v", rawPath, err)}}
	}
	if existing, ok := m.nodes[clean]; ok {
		if existing.isDir {
			return value{result: &inputResult{err: lockError(pos, CodeFileLock, "cannot lock %q: %v", rawPath, syscall.EISDIR)}}
		}
	} else {
		m.nodes[clean] = &memNode{isDir: false, mode: 0o600, modTime: now}
	}
	st := m.locks[clean]
	if st != nil {
		if st.exclusive || (!shared && st.shared > 0) {
			d := errorAt(pos, CodeFileLock, "cannot lock %q: lock is held", rawPath).(*diagnostic)
			d.details = map[string]string{"path": rawPath, "reason": "busy"}
			return value{result: &inputResult{err: d}}
		}
	} else {
		st = &memLockState{}
		m.locks[clean] = st
	}
	if shared {
		st.shared++
	} else {
		st.exclusive = true
	}
	return value{result: &inputResult{value: value{memLock: &memLock{fs: m, path: clean, shared: shared}}}}
}
