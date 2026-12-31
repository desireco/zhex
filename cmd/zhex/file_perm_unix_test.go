//go:build unix

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// TestRunPrivateFilesEndToEnd: private folder, private write, and set-mode
// compose into a 0o700 folder holding a 0o600 file — under a hostile umask.
func TestRunPrivateFilesEndToEnd(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "app")
	token := filepath.Join(home, "token")
	src := "file.make-folder-private(\"" + home + "\", true) try\n" +
		"file.write-private(\"secret\", \"" + token + "\") try\n" +
		"file.set-mode(\"" + token + "\", 0o600) try\n" +
		"print(\"stored\")\n"
	if syscall.Getuid() == 0 {
		t.Skip("umask is meaningful for non-root")
	}
	umask := syscall.Umask(0o177)
	defer syscall.Umask(umask)
	output, code := runProgramIn(t, dir, src)
	if code != 0 || output != "stored\n" {
		t.Fatalf("end to end: %q code %d", output, code)
	}
	for _, row := range []struct {
		path string
		want os.FileMode
	}{{home, 0o700}, {token, 0o600}} {
		info, err := os.Stat(row.path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != row.want {
			t.Fatalf("%s mode %o, want %o", row.path, got, row.want)
		}
	}
}
