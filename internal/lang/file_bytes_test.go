package lang

import (
	"crypto/sha256"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestFileWriteBytes pins the migrated byte surface: a Bytes value lands on
// disk byte-for-byte (including bytes no UTF-8 text write can produce), and
// an empty Bytes writes an empty file.
func TestFileWriteBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bytes.bin")
	out, err := runFile(t, "let b = bytes.from-list([0, 255, 65, 128, 10]) try\nfile.write-bytes(b, \""+path+"\") try\nprint(\"made\")\n")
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
	if _, err := runFile(t, "file.write-bytes(bytes.empty(), \""+empty+"\") try\n"); err != nil {
		t.Fatal(err)
	}
	info, serr := os.Stat(empty)
	if serr != nil {
		t.Fatal(serr)
	}
	if info.Size() != 0 {
		t.Fatalf("empty bytes wrote %d bytes", info.Size())
	}

	// A second write truncates: append is off unless asked for.
	if _, err := runFile(t, "file.write-bytes(bytes.from-utf8(\"x\"), \""+path+"\") try\n"); err != nil {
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
		{"list literal", "file.write-bytes([1], \"p\") try\n", "argument-type", "argument 1 of file.write-bytes requires type Bytes, found List<Int>"},
		{"list binding", "let xs = [1]\nfile.write-bytes(xs, \"p\") try\n", "argument-type", "requires type Bytes, found List<Int>"},
		{"string", "file.write-bytes(\"hi\", \"p\") try\n", "argument-type", "requires type Bytes, found String"},
		{"missing arg", "file.write-bytes(bytes.empty()) try\n", "argument-count", "requires 2 to 3 arguments, found 1"},
		{"extra arg", "file.write-bytes(bytes.empty(), \"p\", true, true) try\n", "argument-count", "requires 2 to 3 arguments, found 4"},
		{"append type", "file.write-bytes(bytes.empty(), \"p\", 1) try\n", "argument-type", "argument 3 of file.write-bytes requires type Bool, found Int"},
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
	out, err := runFile(t, "let b = bytes.from-list([65, 256]) catch p\n    print(error.code(p))\n    bytes.empty()\nfile.write-bytes(b, \""+path+"\") try\nprint(b)\n")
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
		"file.write-bytes(bytes.from-utf8(\"x\"), \"" + filepath.Join(dir, "no-such-dir", "x.bin") + "\") try\n",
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

	if _, err := runFile(t, "file.write-bytes(bytes.empty(), \""+filepath.Join(dir, "x.bin")+"\")\n"); err == nil || !strings.Contains(err.Error(), "unhandled-result") {
		t.Fatalf("bare call must be rejected, got %v", err)
	}
	// A word whose write escapes infers Result<Unit, Error>.
	var session strings.Builder
	s := NewSession(strings.NewReader(""), &session, nil, nil)
	if _, err := s.Enter("word save(path: String)\n    file.write-bytes(bytes.from-utf8(\"hi\"), path) try\n\n"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(s.Words(), "\n"), "save(path: String) -> Result<Unit, Error>") {
		t.Fatalf("words %v", s.Words())
	}

	// A partial with the path as its hole writes the captured bytes.
	captured := filepath.Join(dir, "captured.bin")
	out, err := runFile(t, "let put = file.write-bytes bytes.from-utf8(\"hi\"), _\n"+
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

// TestFileWriteBytesDataFirst pins #399's order, data before path as on
// file.write: the old path-first call is a type error whose hint states the
// new order, in a direct call, a partial, and a flow.
func TestFileWriteBytesDataFirst(t *testing.T) {
	const hint = "file.write-bytes takes the data first: file.write-bytes(data, path)"
	for name, tc := range map[string]struct{ source, message string }{
		"direct":  {"file.write-bytes(\"p\", bytes.empty()) try\n", "argument 1 of file.write-bytes requires type Bytes, found String"},
		"append":  {"file.write-bytes(\"p\", bytes.empty(), true) try\n", "argument 1 of file.write-bytes requires type Bytes, found String"},
		"partial": {"let put = file.write-bytes _, bytes.empty()\nput(\"p\") try\n", "argument 2 of file.write-bytes requires type String, found Bytes"},
		"flow":    {"flow \"p\"\n    file.write-bytes(bytes.empty()) try\n", "argument 1 of file.write-bytes requires type Bytes, found String"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := runFile(t, tc.source)
			if err == nil || !strings.Contains(err.Error(), tc.message) || !strings.Contains(err.Error(), hint) {
				t.Fatalf("error = %v, want %q with hint %q", err, tc.message, hint)
			}
		})
	}
}

// TestFileWriteBytesAppend pins #400: the trailing append means what it
// means on file.write. False (or omitted) creates or replaces; true adds to
// the end and creates a missing file.
func TestFileWriteBytesAppend(t *testing.T) {
	const low, high = "bytes.from-list([0, 255]) try", "bytes.from-list([128, 0, 255]) try"
	for name, tc := range map[string]struct {
		existing []byte // nil: no file
		call     string
		want     []byte
	}{
		"append to missing":       {nil, "file.write-bytes(" + low + ", PATH, true) try", []byte{0, 255}},
		"append to empty":         {[]byte{}, "file.write-bytes(" + low + ", PATH, true) try", []byte{0, 255}},
		"append to existing":      {[]byte{255, 0}, "file.write-bytes(" + high + ", PATH, true) try", []byte{255, 0, 128, 0, 255}},
		"explicit false replaces": {[]byte("old"), "file.write-bytes(" + low + ", PATH, false) try", []byte{0, 255}},
		"explicit false creates":  {nil, "file.write-bytes(" + low + ", PATH, false) try", []byte{0, 255}},
		"empty data appended":     {[]byte("old"), "file.write-bytes(bytes.empty(), PATH, true) try", []byte("old")},
		"empty data creates":      {nil, "file.write-bytes(bytes.empty(), PATH, true) try", []byte{}},
		"partial keeps default":   {[]byte("old"), "let put = file.write-bytes " + low + ", _\nput(PATH) try", []byte{0, 255}},
		"partial captures append": {[]byte("a"), "let put = file.write-bytes _, PATH, true\nput(" + low + ") try\nput(" + low + ") try", []byte{'a', 0, 255, 0, 255}},
		"partial hole for append": {[]byte("a"), "let put = file.write-bytes " + low + ", PATH, _\nput(true) try", []byte{'a', 0, 255}},
		"flow":                    {[]byte("a"), "flow " + low + "\n    file.write-bytes(PATH, true) try", []byte{'a', 0, 255}},
		"deferred append":         {[]byte("a"), "word go(path: String)\n    let data = " + low + "\n    defer file.write-bytes(data, path, true) catch p\n        print(error.code(p))\n    print(\"body\")\n\ngo(PATH) try", []byte{'a', 0, 255}},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "f.bin")
			if tc.existing != nil {
				if err := os.WriteFile(path, tc.existing, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			source := strings.ReplaceAll(tc.call, "PATH", "\""+path+"\"")
			if _, err := runFile(t, source+"\n"); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != string(tc.want) {
				t.Fatalf("wrote %v, want %v", got, tc.want)
			}
		})
	}
}

// TestFileWriteBytesFailuresMatchFileWrite pins that both write words
// report the same message, reason, and phase, appending or not.
func TestFileWriteBytesFailuresMatchFileWrite(t *testing.T) {
	dir := t.TempDir()
	for name, path := range map[string]string{
		"missing parent": filepath.Join(dir, "no-such-dir", "x"),
		"a folder":       dir,
	} {
		for _, appendFlag := range []string{"false", "true"} {
			t.Run(name+" append="+appendFlag, func(t *testing.T) {
				report := func(call string) string {
					out, err := runFile(t, "let r = "+call+" catch p\n    print(error.code(p))\n    print(error.message(p))\n    print(error.detail(p, \"reason\"))\n    print(error.detail(p, \"phase\"))\n")
					if err != nil {
						t.Fatal(err)
					}
					return out
				}
				text := report("file.write(\"x\", \"" + path + "\", " + appendFlag + ")")
				data := report("file.write-bytes(bytes.from-utf8(\"x\"), \"" + path + "\", " + appendFlag + ")")
				if data != text || !strings.HasPrefix(data, "file-write\n") {
					t.Fatalf("write-bytes reports %q, file.write reports %q", data, text)
				}
			})
		}
	}
}

// TestFileWriteBytesCopiesPastTheCap is #400's point: a file larger than the
// 64 MiB Bytes cap copies in pieces, each appended as it is read.
func TestFileWriteBytesCopiesPastTheCap(t *testing.T) {
	if testing.Short() {
		t.Skip("writes over 64 MiB")
	}
	dir := t.TempDir()
	source, target := filepath.Join(dir, "source.bin"), filepath.Join(dir, "copy.bin")
	data := make([]byte, 65<<20+123)
	rand.New(rand.NewSource(400)).Read(data)
	if err := os.WriteFile(source, data, 0o600); err != nil {
		t.Fatal(err)
	}
	program := "word copy(source: String, target: String)\n" +
		"    let input = file.open-bytes(source) try\n" +
		"    defer file.close(input)\n" +
		"    file.write-bytes(bytes.empty(), target) try\n" +
		"    var more = true\n" +
		"    while more\n" +
		"        match file.read-chunk(input) try\n" +
		"            case Option.Some(chunk)\n" +
		"                file.write-bytes(chunk, target, true) try\n" +
		"            case Option.None\n" +
		"                more = false\n" +
		"\ncopy(\"" + source + "\", \"" + target + "\") try\n"
	start := time.Now()
	if _, err := runFile(t, program); err != nil {
		t.Fatal(err)
	}
	t.Logf("copied %d bytes in 64 KiB pieces in %v", len(data), time.Since(start))
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(data) || sha256.Sum256(got) != sha256.Sum256(data) {
		t.Fatalf("copy differs: %d bytes, want %d", len(got), len(data))
	}
}
