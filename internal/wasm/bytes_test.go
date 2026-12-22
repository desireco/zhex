package wasm

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"zhex/internal/lang"
)

func TestWasmBytes(t *testing.T) {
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

func TestWasmBytesDiagnostics(t *testing.T) {
	requireTool(t, "wasm-tools")
	cases := []struct{ name, source, stderr string }{
		{"bytes-at-oob", "let b = bytes.from-list([1, 2]) try\nprint(bytes.at(b, 5))\n", "runtime error: byte index is out of range\n"},
		{"bytes-to-list-limit", "var big = \"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\"\nfor i in range(1, 16)\n    big = big + big\nlet b = bytes.from-utf8(big)\nprint(list.length(bytes.to-list(b)))\n", "runtime error: bytes.to-list exceeds element limit\n"},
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
