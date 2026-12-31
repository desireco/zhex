package wasm

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"zhex/internal/lang"
)

func hasCustomSection(data []byte, wantName string) bool {
	if len(data) < 8 {
		return false
	}
	readULEB := func(b []byte) (uint64, int, bool) {
		var val uint64
		var shift uint
		for i, c := range b {
			val |= uint64(c&0x7f) << shift
			if c&0x80 == 0 {
				return val, i + 1, true
			}
			shift += 7
			if shift >= 64 {
				return 0, 0, false
			}
		}
		return 0, 0, false
	}
	pos := 8 // skip magic + version
	for pos < len(data) {
		secID := data[pos]
		pos++
		secLen, n, ok := readULEB(data[pos:])
		if !ok || uint64(len(data)-pos-n) < secLen {
			return false
		}
		pos += n
		body := data[pos : pos+int(secLen)]
		pos += int(secLen)
		if secID != 0 {
			continue
		}
		nameLen, m, ok := readULEB(body)
		if !ok || uint64(len(body)-m) < nameLen {
			return false
		}
		if string(body[m:m+int(nameLen)]) == wantName {
			return true
		}
	}
	return false
}

func TestCompileWithOptionsStripRemovesNameSection(t *testing.T) {
	t.Parallel()
	tool, err := exec.LookPath("wasm-tools")
	if err != nil {
		t.Skip("wasm-tools not installed")
	}
	dir := t.TempDir()
	src := "word greet(name: String) -> String\n    \"Hello, \" + name + \"!\"\nprint(greet(\"Zhex\"))\n"
	unstrippedPath := filepath.Join(dir, "unstripped.wasm")
	strippedPath := filepath.Join(dir, "stripped.wasm")

	if err := Compile("hello.zhex", src, unstrippedPath, nil, lang.WatSkinBrowser); err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if err := CompileWithOptions("hello.zhex", src, strippedPath, nil, lang.WatSkinBrowser, CompileOptions{Strip: true}); err != nil {
		t.Fatalf("CompileWithOptions(Strip): %v", err)
	}

	unstripped, err := os.ReadFile(unstrippedPath)
	if err != nil {
		t.Fatal(err)
	}
	stripped, err := os.ReadFile(strippedPath)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCustomSection(unstripped, "name") {
		t.Fatalf("expected unstripped wasm to keep custom \"name\" section")
	}
	if hasCustomSection(stripped, "name") {
		t.Fatalf("expected stripped wasm to drop custom \"name\" section")
	}
	if len(stripped) >= len(unstripped) {
		t.Fatalf("expected stripped size (%d) < unstripped size (%d)", len(stripped), len(unstripped))
	}
	if out, err := exec.Command(tool, "validate", strippedPath).CombinedOutput(); err != nil {
		t.Fatalf("wasm-tools validate stripped: %v: %s", err, out)
	}
}
