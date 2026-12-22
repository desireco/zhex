package lang

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// withTestUmask sets the process umask for the duration of the test; the
// umask is process-global, so these rows must not run in parallel.
func withTestUmask(t *testing.T, mask int) {
	t.Helper()
	old := syscall.Umask(mask)
	t.Cleanup(func() { syscall.Umask(old) })
}

func filePerm(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

func TestFileSetMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(path, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := runFile(t, "file.set-mode(\""+path+"\", 0o600) try\nprint(\"done\")\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "done\n" {
		t.Fatalf("output %q", out)
	}
	if got := filePerm(t, path); got != 0o600 {
		t.Fatalf("file mode %o, want 600", got)
	}
	// A folder mode too, and 0o400, and the decimal spelling of 0o600.
	folder := filepath.Join(dir, "sub")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	out, err = runFile(t, "file.set-mode(\""+folder+"\", 0o700) try\n"+
		"file.set-mode(\""+path+"\", 384) try\n"+
		"print(\"ok\")\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "ok\n" {
		t.Fatalf("output %q", out)
	}
	if got := filePerm(t, folder); got != 0o700 {
		t.Fatalf("folder mode %o, want 700", got)
	}
	if got := filePerm(t, path); got != 384 {
		t.Fatalf("decimal mode %o, want 600", got)
	}
	// Partial application: the mode hole.
	out, err = runFile(t, "let chmod = file.set-mode(\""+path+"\", _)\nchmod(0o600) try\nprint(\"partial\")\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "partial\n" {
		t.Fatalf("output %q", out)
	}
}

func TestFileSetModeUmaskIndependent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(path, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	withTestUmask(t, 0o177)
	if _, err := runFile(t, "file.set-mode(\""+path+"\", 0o600) try\n"); err != nil {
		t.Fatal(err)
	}
	if got := filePerm(t, path); got != 0o600 {
		t.Fatalf("mode under umask 177: %o, want 600 (chmod is umask-independent)", got)
	}
}

func TestFileSetModeValidation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sentinel.txt")
	if err := os.WriteFile(path, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"-1", "512", "0o1000", "0o7777", "170141183460469231731687303715884105727"} {
		source := "file.set-mode(\"" + path + "\", " + mode + ") try\n"
		_, err := runFile(t, source)
		code, message := codeOf(t, err)
		if code != "file-mode" {
			t.Fatalf("mode %s: wanted file-mode, got %s (%s)", mode, code, message)
		}
		if !strings.Contains(message, "mode must be between 0 and 0o777") {
			t.Fatalf("mode %s: message %q", mode, message)
		}
	}
	// Boundaries 0 and 511 are accepted; the invalid modes never touched the file.
	if got := filePerm(t, path); got != 0o644 {
		t.Fatalf("invalid mode changed the file: %o", got)
	}
	out, err := runFile(t, "file.set-mode(\""+path+"\", 511) try\nfile.set-mode(\""+path+"\", 0) try\nprint(\"ok\")\n")
	if err != nil || out != "ok\n" {
		t.Fatalf("boundaries: %q err %v", out, err)
	}
	// The caught error carries the code, operation, and reason.
	out, err = runFile(t, "file.set-mode(\""+path+"\", 512) catch e\n"+
		"    print(error.code(e))\n"+
		"    print(error.operation(e))\n"+
		"    print(error.detail(e, \"reason\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "file-mode\nfile.set-mode\ninvalid-argument\n" {
		t.Fatalf("caught details: %q", out)
	}
	// Wrong types and arity fail at check time.
	for _, source := range []string{
		"file.set-mode(\"x\") try\n",
		"file.set-mode(1, \"x\") try\n",
		"file.set-mode(\"x\", \"600\") try\n",
	} {
		if _, err := runFile(t, source); err == nil {
			t.Fatalf("accepted %q", source)
		}
	}
}

func TestFileSetModeFailures(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	out, err := runFile(t, "file.set-mode(\""+missing+"\", 0o600) catch e\n"+
		"    print(error.code(e))\n"+
		"    print(error.detail(e, \"reason\"))\n"+
		"    print(error.detail(e, \"path\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "file-mode\nnot-found\n"+missing+"\n" {
		t.Fatalf("failure details: %q", out)
	}
	// An unhandled failure reports the diagnostic and exits nonzero.
	if err := runFileErr(t, "file.set-mode(\""+missing+"\", 0o600)\n"); err == nil {
		t.Fatal("unhandled failure accepted")
	}
}

func TestFileWritePrivate(t *testing.T) {
	dir := t.TempDir()
	withTestUmask(t, 0o177)
	path := filepath.Join(dir, "token.txt")
	// Contents-first like file.write; created 0o600 under the umask.
	if _, err := runFile(t, "file.write-private(\"secret\", \""+path+"\") try\nprint(\"wrote\")\n"); err != nil {
		t.Fatal(err)
	}
	if got := filePerm(t, path); got != 0o600 {
		t.Fatalf("created mode %o, want 600", got)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "secret" {
		t.Fatalf("contents %q err %v", data, err)
	}
	// An existing wide file is tightened and truncated.
	wide := filepath.Join(dir, "wide.txt")
	if err := os.WriteFile(wide, []byte("old contents"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runFile(t, "file.write-private(\"new\", \""+wide+"\") try\n"); err != nil {
		t.Fatal(err)
	}
	if got := filePerm(t, wide); got != 0o600 {
		t.Fatalf("rewritten mode %o, want 600", got)
	}
	if data, err := os.ReadFile(wide); err != nil || string(data) != "new" {
		t.Fatalf("truncated contents %q err %v", data, err)
	}
	// Empty contents still create the private file.
	empty := filepath.Join(dir, "empty.txt")
	if _, err := runFile(t, "file.write-private(\"\", \""+empty+"\") try\n"); err != nil {
		t.Fatal(err)
	}
	if got := filePerm(t, empty); got != 0o600 {
		t.Fatalf("empty mode %o, want 600", got)
	}
	// Missing parent fails file-write phase open, not-found.
	missing := filepath.Join(dir, "no", "token")
	_, err = runFile(t, "file.write-private(\"x\", \""+missing+"\") try\n")
	code, message := codeOf(t, err)
	if code != "file-write" || !strings.Contains(message, "no such file") {
		t.Fatalf("missing parent: code %s message %q", code, message)
	}
	// Caught, the details name the reason and phase.
	out, err := runFile(t, "file.write-private(\"x\", \""+missing+"\") catch e\n"+
		"    print(error.detail(e, \"reason\"))\n"+
		"    print(error.detail(e, \"phase\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "not-found\nopen\n" {
		t.Fatalf("phase details: %q", out)
	}
	// Partial application over the path hole.
	out, err = runFile(t, "let priv = file.write-private(\"secret\", _)\n"+
		"priv(\""+filepath.Join(dir, "p2.txt")+"\") try\n"+
		"print(\"partial\")\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "partial\n" {
		t.Fatalf("output %q", out)
	}
}

func TestFileMakeFolderPrivate(t *testing.T) {
	dir := t.TempDir()
	withTestUmask(t, 0o177)
	leaf := filepath.Join(dir, "creds")
	if _, err := runFile(t, "file.make-folder-private(\""+leaf+"\") try\nprint(\"made\")\n"); err != nil {
		t.Fatal(err)
	}
	if got := filePerm(t, leaf); got != 0o700 {
		t.Fatalf("one level: mode %o, want 700", got)
	}
	// parents: true creates every missing level at 0o700; pre-existing
	// ancestors stay untouched.
	existing := filepath.Join(dir, "kept")
	if err := os.Mkdir(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	deep := filepath.Join(existing, "a", "b")
	if _, err := runFile(t, "file.make-folder-private(\""+deep+"\", true) try\nprint(\"deep\")\n"); err != nil {
		t.Fatal(err)
	}
	if got := filePerm(t, filepath.Join(existing, "a")); got != 0o700 {
		t.Fatalf("created ancestor mode %o, want 700", got)
	}
	if got := filePerm(t, deep); got != 0o700 {
		t.Fatalf("deep leaf mode %o, want 700", got)
	}
	if got := filePerm(t, existing); got != 0o755 {
		t.Fatalf("pre-existing ancestor mode %o, want 755 (left untouched)", got)
	}
	// An existing leaf folder is tightened with parents: true.
	if err := os.Chmod(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := runFile(t, "file.make-folder-private(\""+deep+"\", true) try\n"); err != nil {
		t.Fatal(err)
	}
	if got := filePerm(t, deep); got != 0o700 {
		t.Fatalf("tightened leaf mode %o, want 700", got)
	}
	// An existing leaf with parents: false fails file-mode other.
	_, err := runFile(t, "file.make-folder-private(\""+leaf+"\") try\n")
	code, _ := codeOf(t, err)
	if code != "file-mode" {
		t.Fatalf("existing leaf: wanted file-mode, got %s", code)
	}
	// A file at the leaf fails other.
	blocked := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocked, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := runFile(t, "file.make-folder-private(\""+blocked+"\", true) catch e\n"+
		"    print(error.detail(e, \"reason\"))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "other\n" {
		t.Fatalf("file leaf reason: %q", out)
	}
	// Missing parent with parents: false fails not-found.
	missing := filepath.Join(dir, "no", "leaf")
	out, err = runFile(t, "file.make-folder-private(\""+missing+"\") catch e\n"+
		"    print(error.code(e))\n"+
		"    print(error.detail(e, \"reason\"))\n"+
		"    print(error.operation(e))\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "file-mode\nnot-found\nfile.make-folder-private\n" {
		t.Fatalf("missing parent details: %q", out)
	}
	// Partial application.
	out, err = runFile(t, "let mk = file.make-folder-private(_, true)\nmk(\""+filepath.Join(dir, "partial")+"\") try\nprint(\"partial\")\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "partial\n" {
		t.Fatalf("output %q", out)
	}
}

func TestFileMakeFolderPrivateDoesNotChangeMakeFolder(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "plain")
	if _, err := runFile(t, "file.make-folder(\""+target+"\") try\n"); err != nil {
		t.Fatal(err)
	}
	// file.make-folder keeps its own code and umask-shaped mode.
	_, err := runFile(t, "file.make-folder(\""+target+"\") try\n")
	if code, _ := codeOf(t, err); code != "file-make-folder" {
		t.Fatalf("existing target: wanted file-make-folder, got %s", code)
	}
}

func TestFilePermContract(t *testing.T) {
	// Results cannot be discarded.
	if err := runFileErr(t, "file.set-mode(\"x\", 0o600)\n"); err == nil {
		t.Fatal("unhandled Result accepted")
	}
	// The five words are host words; try/catch infers Result<Unit, Error>
	// and the Lock word infers Result<Lock, Error>.
	dir := t.TempDir()
	target := filepath.Join(dir, "typed.txt")
	if err := os.WriteFile(target, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	src := "word store(path: String)\n" +
		"    file.set-mode(path, 0o600) try\n" +
		"let r = store(\"" + target + "\") try\n" +
		"print(\"typed\")\n"
	out, err := runFile(t, src)
	if err != nil {
		t.Fatal(err)
	}
	if out != "typed\n" {
		t.Fatalf("output %q", out)
	}
	// file.unlock rejects a non-Lock argument at check time.
	if _, err := runFile(t, "file.unlock(1)\n"); err == nil {
		t.Fatal("file.unlock accepted a non-Lock")
	}
}

func TestLockTypeSurface(t *testing.T) {
	for _, source := range []string{
		"let l = file.lock(\"x\") try\nprint(l)\n",
		"let l = file.lock(\"x\") try\nif l == l\n    print(1)\n",
		"let l = file.lock(\"x\") try\ncheck.equal(l, l)\n",
		"const l: Lock = file.lock(\"x\") try\n",
		"let l = file.lock(\"x\") try\nprint(json.encode(l))\n",
	} {
		if _, err := runFile(t, source); err == nil {
			t.Fatalf("Lock accepted where resources are rejected: %q", source)
		}
	}
	// A Lock-typed parameter composes.
	src := "word release(l: Lock) -> Unit\n" +
		"    file.unlock(l)\n" +
		"print(\"ok\")\n"
	if _, err := runFile(t, src); err != nil {
		t.Fatal(err)
	}
}
