package lang

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFileWriteBytes pins the migrated byte surface: a Bytes value lands on
// disk byte-for-byte (including bytes no UTF-8 text write can produce), and
// an empty Bytes writes an empty file.
func TestFileWriteBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bytes.bin")
	out, err := runFile(t, "let b = bytes.from-list([0, 255, 65, 128, 10]) try\nfile.write-bytes(\""+path+"\", b) try\nprint(\"made\")\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "made\n" {
		t.Fatalf("got %q", out)
	}
	got, rerr := os.ReadFile(path)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if want := []byte{0, 255, 65, 128, 10}; string(got) != string(want) {
		t.Fatalf("wrote %v, want %v", got, want)
	}

	empty := filepath.Join(t.TempDir(), "empty.bin")
	if _, err := runFile(t, "file.write-bytes(\""+empty+"\", bytes.empty()) try\n"); err != nil {
		t.Fatal(err)
	}
	info, serr := os.Stat(empty)
	if serr != nil {
		t.Fatal(serr)
	}
	if info.Size() != 0 {
		t.Fatalf("empty bytes wrote %d bytes", info.Size())
	}

	// A second write truncates: no append mode on the lean surface.
	if _, err := runFile(t, "file.write-bytes(\""+path+"\", bytes.from-utf8(\"x\")) try\n"); err != nil {
		t.Fatal(err)
	}
	got, rerr = os.ReadFile(path)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if len(got) != 1 || got[0] != 'x' {
		t.Fatalf("rewrite left %v, want [x]", got)
	}
}

// TestFileWriteBytesRejectsList pins the migration: the old List<Int> byte
// surface is gone; out-of-range values fail in bytes.from-list, and passing
// a List or String to file.write-bytes is an argument-type error.
func TestFileWriteBytesRejectsList(t *testing.T) {
	for _, tc := range []struct{ name, source, code, contains string }{
		{"list literal", "file.write-bytes(\"p\", [1]) try\n", "argument-type", "argument 2 of file.write-bytes requires type Bytes, found List<Int>"},
		{"list binding", "let xs = [1]\nfile.write-bytes(\"p\", xs) try\n", "argument-type", "requires type Bytes, found List<Int>"},
		{"string", "file.write-bytes(\"p\", \"hi\") try\n", "argument-type", "requires type Bytes, found String"},
		{"missing arg", "file.write-bytes(\"p\") try\n", "argument-count", "requires 2 arguments, found 1"},
		{"extra arg", "file.write-bytes(\"p\", bytes.empty(), bytes.empty()) try\n", "argument-count", "requires 2 arguments, found 3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := runFile(t, tc.source)
			if err == nil {
				t.Fatalf("expected %s", tc.code)
			}
			code, message := codeOf(t, err)
			if code != tc.code || !strings.Contains(message, tc.contains) {
				t.Fatalf("got code %s message %q, want %s containing %q", code, message, tc.code, tc.contains)
			}
		})
	}
	// Out-of-range values now fail at construction with bytes-range and
	// never touch the file.
	path := filepath.Join(t.TempDir(), "out.bin")
	out, err := runFile(t, "let b = bytes.from-list([65, 256]) catch p\n    print(error.code(p))\n    bytes.empty()\nfile.write-bytes(\""+path+"\", b) try\nprint(b)\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "bytes-range\nbytes(0)\n" {
		t.Fatalf("got %q", out)
	}
	got, rerr := os.ReadFile(path)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if len(got) != 0 {
		t.Fatalf("wrote %v, want empty", got)
	}
}

// TestFileWriteBytesFailures mirrors file.write's OS-failure contract: a
// missing parent directory fails file-write inside the Result.
func TestFileWriteBytesFailures(t *testing.T) {
	dir := t.TempDir()
	for _, source := range []string{
		"file.write-bytes(\"" + filepath.Join(dir, "no-such-dir", "x.bin") + "\", bytes.from-utf8(\"x\")) try\n",
	} {
		_, err := runFile(t, source)
		code, _ := codeOf(t, err)
		if code != "file-write" {
			t.Fatalf("wanted file-write, got %s", code)
		}
	}
}

// TestFileWriteBytesContract pins the family contract: the Result must be
// handled, arguments are typed, a propagating word infers the Error
// family, and a partial with a hole stays callable.
func TestFileWriteBytesContract(t *testing.T) {
	dir := t.TempDir()

	if _, err := runFile(t, "file.write-bytes(\""+filepath.Join(dir, "x.bin")+"\", bytes.empty())\n"); err == nil || !strings.Contains(err.Error(), "unhandled-result") {
		t.Fatalf("bare call must be rejected, got %v", err)
	}
	// A word whose write escapes infers Result<Unit, Error>.
	var session strings.Builder
	s := NewSession(strings.NewReader(""), &session, nil, nil)
	if _, err := s.Enter("word save(path: String)\n    file.write-bytes(path, bytes.from-utf8(\"hi\")) try\n\n"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(s.Words(), "\n"), "save(path: String) -> Result<Unit, Error>") {
		t.Fatalf("words %v", s.Words())
	}

	// A partial with the path as its hole writes the captured bytes.
	captured := filepath.Join(dir, "captured.bin")
	out, err := runFile(t, "let put = file.write-bytes _, bytes.from-utf8(\"hi\")\n"+
		"put(\""+captured+"\") try\n"+
		"print(int.to-string(file.size(\""+captured+"\") try))\n"+
		"print(file.read(\""+captured+"\") try)\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "2\nhi\n" {
		t.Fatalf("got %q", out)
	}
}
