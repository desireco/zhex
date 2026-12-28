package wasm

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zhex/internal/lang"
)

func TestWasmBytes(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	sourceBytes, err := os.ReadFile(filepath.Join("testdata", "bytes.zhex"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(sourceBytes)
	var wantOut bytes.Buffer
	if err := lang.Run("bytes.zhex", source, nil, &wantOut); err != nil {
		t.Fatalf("interpret: %v", err)
	}
	wasmPath := filepath.Join(t.TempDir(), "bytes.wasm")
	if err := Compile("bytes.zhex", source, wasmPath, nil, lang.WatSkinBrowser); err != nil {
		t.Fatalf("Compile: %v", err)
	}
	gotOut, gotErr, code := runNode(t, wasmPath)
	if code != 0 || gotErr != "" {
		t.Fatalf("wasm run failed: code=%d stderr=%q\nstdout=%q", code, gotErr, gotOut)
	}
	if gotOut != wantOut.String() {
		t.Fatalf("stdout mismatch:\ngot:\n%s\nwant:\n%s", gotOut, wantOut.String())
	}
}

func TestWasmBytesFileWrite(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	source := `let b = bytes.from-list([0, 255, 65, 128]) try
file.write-bytes(b, "raw.bin") try
print(file.size("raw.bin") try)
let bad = file.read("raw.bin") catch p
    print(error.message(p))
    "bad"
print(bad)
file.write-bytes(bytes.empty(), "raw.bin") try
print(file.size("raw.bin") try)
let put = file.write-bytes bytes.from-utf8("hi"), _
put("text.bin") try
print(file.read("text.bin") try)
`
	wasmPath := filepath.Join(t.TempDir(), "bytes-file.wasm")
	if err := Compile("bytes-file.zhex", source, wasmPath, nil, lang.WatSkinBrowser); err != nil {
		t.Fatalf("Compile: %v", err)
	}
	out, stderr, code := runNode(t, wasmPath)
	if code != 0 || stderr != "" {
		t.Fatalf("wasm run failed: code=%d stderr=%q out=%q", code, stderr, out)
	}
	want := "4\nfile \"raw.bin\" is not valid UTF-8\nbad\n0\nhi\n"
	if out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
}

// TestWasmBytesFileAppendOnDisk checks the WASI module's real files byte
// for byte; the browser skin's virtual files are only visible to the program.
func TestWasmBytesFileAppendOnDisk(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	root := t.TempDir()
	stdin := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(stdin, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := runWasmtime(t, compileFixture(t, "write-bytes-append", lang.WatSkinWASI), root, stdin, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("wasi run failed: code=%d stderr=%q out=%q", code, stderr, out)
	}
	for name, want := range map[string]string{
		"raw.bin":      "\x00\xff\x80\x00\xff\x80",
		"deferred.bin": "\x00\xff\x80\x00\xff\x80",
		"replaced.bin": "\x00\xff\x80",
		"partial.bin":  "two!",
	} {
		got, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Fatalf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestWasmBytesDiagnostics(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	cases := []struct{ name, source, stderr string }{
		{"bytes-at-oob", "let b = bytes.from-list([1, 2]) try\nprint(bytes.at(b, 5))\n", "runtime error: byte index is out of range\n"},
		{"bytes-to-list-limit", "var big = \"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\"\nfor i in range(1, 16)\n    big = big + big\nlet b = bytes.from-utf8(big)\nprint(list.length(bytes.to-list(b)))\n", "runtime error: bytes.to-list exceeds element limit\n"},
		{"text-lines-limit", "var big = \"\\n\"\nfor i in range(0, 20)\n    big = big + big\nprint(list.length(text.lines(big)))\n", "runtime error: text.lines exceeds element limit\n"},
		{"bytes-concat-cap", "var chunk = bytes.from-utf8(\"a\")\nfor i in range(0, 25)\n    chunk = bytes.concat([chunk, chunk]) try\nlet bigger = bytes.concat([chunk, bytes.from-utf8(\"a\")]) try\nlet c = bytes.concat([bigger, bigger])\nprint(c)\n", "runtime error: bytes exceeds 64 MiB limit\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wasmPath := filepath.Join(t.TempDir(), tc.name+".wasm")
			if err := Compile(tc.name+".zhex", tc.source, wasmPath, nil, lang.WatSkinBrowser); err != nil {
				t.Fatalf("Compile: %v", err)
			}
			_, stderr, code := runNode(t, wasmPath)
			if code != 1 || stderr != tc.stderr {
				t.Fatalf("code=%d stderr=%q, want 1 and %q", code, stderr, tc.stderr)
			}
		})
	}
}

func TestWasmConstBytesExceedsV8ArrayNewFixedCap(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	payload := "A" + strings.Repeat("b", 12000) + "Z"
	source := "const BIG = bytes.from-utf8(\"" + payload + "\")\n" +
		"print(bytes.length(BIG))\n" +
		"print(bytes.at(BIG, 0))\n" +
		"print(bytes.at(BIG, -1))\n" +
		"print(BIG[0:2] == bytes.from-utf8(\"Ab\"))\n"
	wasmPath := filepath.Join(t.TempDir(), "big-const-bytes.wasm")
	if err := Compile("big-const-bytes.zhex", source, wasmPath, nil, lang.WatSkinBrowser); err != nil {
		t.Fatalf("Compile: %v", err)
	}
	out, stderr, code := runNode(t, wasmPath)
	if code != 0 || stderr != "" {
		t.Fatalf("wasm run failed: code=%d stderr=%q out=%q", code, stderr, out)
	}
	want := "12002\n65\n90\ntrue\n"
	if out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
}
