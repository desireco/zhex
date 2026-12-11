package zhexrt

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// The top of the filesystem is never a deletion target: a recursive removal
// starting there would take everything it can on the way. Both words refuse
// it as not permitted before the operating system is asked — the same guard
// the interpreter's files.go applies.
func TestFileDeleteRefusesTheFilesystemRoot(t *testing.T) {
	root := string(filepath.Separator)
	reached := false
	origRemove, origRemoveAll := osRemove, osRemoveAll
	refuse := func(string) error {
		reached = true
		return syscall.EACCES
	}
	osRemove, osRemoveAll = refuse, refuse
	defer func() { osRemove, osRemoveAll = origRemove, origRemoveAll }()
	pos := At("f.zhex", 1, 1)
	for _, tc := range []struct {
		name string
		call func() Result[Unit]
		code string
	}{
		{"delete", func() Result[Unit] { return FileDelete(pos, root) }, "file-delete"},
		{"folder", func() Result[Unit] { return FileDeleteFolder(pos, root, false) }, "file-delete-folder"},
		{"folder spelled with a dot", func() Result[Unit] { return FileDeleteFolder(pos, root+root+".", true) }, "file-delete-folder"},
		{"folder tree", func() Result[Unit] { return FileDeleteFolder(pos, root, true) }, "file-delete-folder"},
	} {
		res := tc.call()
		if res.Err == nil || res.Err.Code != tc.code || !strings.HasSuffix(res.Err.Message, "operation not permitted") || res.Err.Details["reason"] != "permission-denied" {
			t.Errorf("%s of the root: %v; want %s ending in operation not permitted with reason permission-denied", tc.name, res.Err, tc.code)
		}
	}
	if reached {
		t.Error("the filesystem root reached the operating system")
	}
}
