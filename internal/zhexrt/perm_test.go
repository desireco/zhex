package zhexrt

import (
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func mustErr(t *testing.T, r Result[Unit]) *Error {
	t.Helper()
	if r.Err == nil {
		t.Fatal("expected a failed Result, got success")
	}
	return r.Err
}

func assertDetail(t *testing.T, err *Error, key, want string) {
	t.Helper()
	if got := err.Details[key]; got != want {
		t.Fatalf("detail %q = %q, want %q", key, got, want)
	}
}

func writeTempFile(t *testing.T, dir, name, contents string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func assertPerm(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Fatalf("%s has mode %o, want %o", path, got, want)
	}
}

// withUmask sets the process umask for the duration of the test. The test
// binary must not run these rows in parallel (the umask is process-global).
func withUmask(t *testing.T, mask os.FileMode) {
	t.Helper()
	old := syscall.Umask(int(mask))
	t.Cleanup(func() { syscall.Umask(old) })
}

func TestSetModeExactBitsOnFileAndFolder(t *testing.T) {
	dir := t.TempDir()
	file := writeTempFile(t, dir, "secret.txt", "data")
	folder := filepath.Join(dir, "sub")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		path string
		mode Int
		want os.FileMode
	}{
		{file, I64(0o600), 0o600},
		{file, I64(0o400), 0o400},
		{folder, I64(0o700), 0o700},
		{file, I64(0), 0},
	} {
		if r := FileSetMode(Pos{}, row.path, row.mode); r.Err != nil {
			t.Fatalf("FileSetMode(%s, %s): %v", row.path, Str(row.mode), r.Err)
		}
		assertPerm(t, row.path, row.want)
	}
}

func TestSetModeUmaskIndependent(t *testing.T) {
	dir := t.TempDir()
	file := writeTempFile(t, dir, "secret.txt", "data")
	withUmask(t, 0o077)
	if r := FileSetMode(Pos{}, file, I64(0o600)); r.Err != nil {
		t.Fatal(r.Err)
	}
	assertPerm(t, file, 0o600)
}

func TestSetModeValidatesRangeBeforeSyscall(t *testing.T) {
	dir := t.TempDir()
	sentinel := writeTempFile(t, dir, "sentinel.txt", "keep")
	info, err := os.Stat(sentinel)
	if err != nil {
		t.Fatal(err)
	}
	before := info.Mode().Perm()
	huge := FromBig(new(big.Int).Lsh(big.NewInt(1), 100))
	for _, mode := range []Int{I64(-1), I64(512), I64(0o1000), I64(0o7777), huge} {
		err := mustErr(t, FileSetMode(Pos{}, sentinel, mode))
		if err.Code != "file-mode" {
			t.Fatalf("mode %s: code %q, want file-mode", Str(mode), err.Code)
		}
		assertDetail(t, err, "reason", "invalid-argument")
		if !strings.Contains(err.Message, "mode must be between 0 and 0o777") {
			t.Fatalf("mode %s: message %q", Str(mode), err.Message)
		}
	}
	after, err := os.Stat(sentinel)
	if err != nil {
		t.Fatal(err)
	}
	if after.Mode().Perm() != before {
		t.Fatalf("an invalid mode changed %s from %o to %o", sentinel, before, after.Mode().Perm())
	}
	if r := FileSetMode(Pos{}, sentinel, I64(511)); r.Err != nil {
		t.Fatalf("boundary 511: %v", r.Err)
	}
	if r := FileSetMode(Pos{}, sentinel, I64(0)); r.Err != nil {
		t.Fatalf("boundary 0: %v", r.Err)
	}
}

func TestSetModeFailureReasons(t *testing.T) {
	dir := t.TempDir()
	err := mustErr(t, FileSetMode(Pos{}, filepath.Join(dir, "missing"), I64(0o600)))
	if err.Code != "file-mode" {
		t.Fatalf("code %q, want file-mode", err.Code)
	}
	assertDetail(t, err, "reason", "not-found")
	if !strings.Contains(err.Message, "cannot set the mode of") {
		t.Fatalf("message %q", err.Message)
	}
	if err.Operation != "" && err.Operation != "file.set-mode" {
		t.Fatalf("operation %q", err.Operation)
	}
}

func TestWritePrivateCreatesAt0600AndChmods(t *testing.T) {
	dir := t.TempDir()
	withUmask(t, 0o177)
	path := filepath.Join(dir, "token.txt")
	if r := FileWritePrivate(Pos{}, "secret", path); r.Err != nil {
		t.Fatal(r.Err)
	}
	assertPerm(t, path, 0o600)
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "secret" {
		t.Fatalf("contents %q, err %v", data, err)
	}
	// An existing wider file is tightened and truncated.
	wide := writeTempFile(t, dir, "wide.txt", "old contents that are longer")
	if err := os.Chmod(wide, 0o644); err != nil {
		t.Fatal(err)
	}
	if r := FileWritePrivate(Pos{}, "new", wide); r.Err != nil {
		t.Fatal(r.Err)
	}
	assertPerm(t, wide, 0o600)
	data, err = os.ReadFile(wide)
	if err != nil || string(data) != "new" {
		t.Fatalf("truncated contents %q, err %v", data, err)
	}
	// Empty contents still create the private file.
	empty := filepath.Join(dir, "empty.txt")
	if r := FileWritePrivate(Pos{}, "", empty); r.Err != nil {
		t.Fatal(r.Err)
	}
	assertPerm(t, empty, 0o600)
}

func TestWritePrivateFailurePhases(t *testing.T) {
	dir := t.TempDir()
	err := mustErr(t, FileWritePrivate(Pos{}, "secret", filepath.Join(dir, "missing", "token")))
	if err.Code != "file-write" {
		t.Fatalf("code %q, want file-write", err.Code)
	}
	assertDetail(t, err, "phase", "open")
	assertDetail(t, err, "reason", "not-found")
}

func TestMakeFolderPrivateRaceFreeAndParents(t *testing.T) {
	dir := t.TempDir()
	withUmask(t, 0o177)

	// One level: race-free 0o700.
	leaf := filepath.Join(dir, "creds")
	if r := FileMakeFolderPrivate(Pos{}, leaf, false); r.Err != nil {
		t.Fatal(r.Err)
	}
	assertPerm(t, leaf, 0o700)

	// parents=true: every created level is 0o700; pre-existing ancestors stay.
	existing := filepath.Join(dir, "kept")
	if err := os.Mkdir(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	deep := filepath.Join(existing, "a", "b")
	if r := FileMakeFolderPrivate(Pos{}, deep, true); r.Err != nil {
		t.Fatal(r.Err)
	}
	assertPerm(t, filepath.Join(existing, "a"), 0o700)
	assertPerm(t, deep, 0o700)
	assertPerm(t, existing, 0o755) // untouched

	// An existing leaf folder is tightened to 0o700.
	if err := os.Chmod(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if r := FileMakeFolderPrivate(Pos{}, deep, true); r.Err != nil {
		t.Fatal(r.Err)
	}
	assertPerm(t, deep, 0o700)
}

func TestMakeFolderPrivateFailureReasons(t *testing.T) {
	dir := t.TempDir()
	// Existing leaf with parents=false fails.
	existing := filepath.Join(dir, "here")
	if err := os.Mkdir(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	err := mustErr(t, FileMakeFolderPrivate(Pos{}, existing, false))
	if err.Code != "file-mode" || err.Details["reason"] != "other" {
		t.Fatalf("code %q reason %q, want file-mode/other", err.Code, err.Details["reason"])
	}
	// A file at the leaf fails as other.
	file := writeTempFile(t, dir, "blocker", "")
	if err := FileMakeFolderPrivate(Pos{}, file, true); err.Err == nil {
		t.Fatal("expected failure creating over a file")
	} else if err.Err.Details["reason"] != "other" {
		t.Fatalf("reason %q, want other", err.Err.Details["reason"])
	}
	// Missing parent with parents=false fails not-found.
	err = mustErr(t, FileMakeFolderPrivate(Pos{}, filepath.Join(dir, "nope", "leaf"), false))
	if err.Details["reason"] != "not-found" {
		t.Fatalf("reason %q, want not-found", err.Details["reason"])
	}
}
