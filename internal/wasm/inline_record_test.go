package wasm

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"zhex/internal/lang"
)

func wasmInlineParity(t *testing.T, name, source string) {
	t.Helper()
	requireTool(t, "wasm-tools")
	var want bytes.Buffer
	if err := lang.Run(name+".zhex", source, nil, &want); err != nil {
		t.Fatalf("interpret: %v", err)
	}
	browser := filepath.Join(t.TempDir(), name+"-browser.wasm")
	if err := Compile(name+".zhex", source, browser, nil, lang.WatSkinBrowser); err != nil {
		t.Fatalf("Compile browser: %v", err)
	}
	out, stderr, code := runNode(t, browser)
	if code != 0 || stderr != "" || out != want.String() {
		t.Fatalf("browser parity failed: code=%d stderr=%q\ncompiled: %q\ninterpreted: %q", code, stderr, out, want.String())
	}
	if _, err := os.Stat(browser); err != nil {
		t.Fatal(err)
	}
	wasi := filepath.Join(t.TempDir(), name+"-wasi.wasm")
	if err := Compile(name+".zhex", source, wasi, nil, lang.WatSkinWASI); err != nil {
		t.Fatalf("Compile wasi: %v", err)
	}
	root := t.TempDir()
	out, stderr, code = runWasmtime(t, wasi, root, "", nil)
	if code != 0 || stderr != "" || out != want.String() {
		t.Fatalf("wasi parity failed: code=%d stderr=%q\ncompiled: %q\ninterpreted: %q", code, stderr, out, want.String())
	}
}

func readInlineFixture(t *testing.T, name string) string {
	t.Helper()
	source, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(source)
}

func TestWasmInlineRecordParityBrowserAndWASI(t *testing.T) {
	t.Parallel()
	wasmInlineParity(t, "inline-records", readInlineFixture(t, "inline-records.zhex"))
}

func TestWasmInlineRecordEqualityPrintAndConst(t *testing.T) {
	t.Parallel()
	wasmInlineParity(t, "inline-record-const", readInlineFixture(t, "inline-record-const.zhex"))
}

func TestWasmInlineRecordDestructuringAndInference(t *testing.T) {
	t.Parallel()
	source := `word pair(s)
    s
word area(s)
    s.cols * s.rows
let (x: a, y: b) = pair((y: 4, x: 3))
print(a * b)
let f: ((cols: Int, rows: Int)) -> Int = area(_)
print(f((cols: 8, rows: 9)))
let p = (cols: 1, rows: 2)
let (cols, rows) = p
print(cols + rows)
`
	wasmInlineParity(t, "inline-record-infer", source)
}
