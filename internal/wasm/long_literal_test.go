package wasm

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zhex/internal/lang"
)

// A literal past V8's 10,000-element cap on array.new_fixed still loads and
// gives the same text and elements on both compiled skins (#412).
func TestCompiledLongLiterals(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	text := func(runes int) string {
		alphabet := []rune("abé中😀 xyz.")
		out := make([]rune, runes)
		for i := range out {
			out[i] = alphabet[i%len(alphabet)]
		}
		return string(out)
	}
	list := func(n int, element string) string {
		return "[" + strings.TrimSuffix(strings.Repeat(element+", ", n), ", ") + "]"
	}
	var programs []struct{ name, source string }
	add := func(name, source string) {
		programs = append(programs, struct{ name, source string }{name, source})
	}
	for name, n := range map[string]int{"10000": 10_000, "10001": 10_001, "200000": 200_000} {
		s := text(n)
		add("string-"+name, "let s = \""+s+"\"\nprint(text.length(s))\nprint(s)\n")
		add("const-"+name, "const s = \""+s+"\"\ntype R = record\n    body: String\nprint(R(s).body)\nprint(s == \""+s+"\")\n")
	}
	// Lists stop just past the cap: wasmtime is slow to compile one
	// function holding many references.
	for name, n := range map[string]int{"10000": 10_000, "10001": 10_001} {
		add("ints-"+name, "let xs = "+list(n-1, "7")[:len(list(n-1, "7"))-1]+", 9]\nprint(list.length(xs))\nprint(xs[0] + xs[-1])\n")
		if n > 10_000 {
			add("strings-"+name, "let xs = "+list(n, "\"é\"")+"\nprint(list.length(xs))\nprint(xs[0] + xs[-1])\n")
		}
		add("bools-"+name, "let xs = "+list(n, "true")+"\nprint(list.length(xs))\nprint(xs[-1])\n")
	}
	for _, program := range programs {
		t.Run(program.name, func(t *testing.T) {
			var want bytes.Buffer
			if err := lang.Run("long.zhex", program.source, strings.NewReader(""), &want); err != nil {
				t.Fatalf("interpret: %.300v", err)
			}
			dir := t.TempDir()
			for _, skin := range []lang.WatSkin{lang.WatSkinBrowser, lang.WatSkinWASI} {
				module := filepath.Join(dir, "long.wasm")
				if err := Compile("long.zhex", program.source, module, nil, skin); err != nil {
					t.Fatalf("compile: %.300v", err)
				}
				var out, stderr string
				var code int
				if skin == lang.WatSkinWASI {
					root := filepath.Join(dir, "root")
					if err := os.MkdirAll(root, 0o755); err != nil {
						t.Fatal(err)
					}
					out, stderr, code = runWasmtime(t, module, root, "", nil)
				} else {
					out, stderr, code = runNode(t, module)
				}
				if code != 0 || stderr != "" || out != want.String() {
					t.Fatalf("skin %v: code=%d stderr=%.300q output %d bytes, want %d", skin, code, stderr, len(out), want.Len())
				}
			}
		})
	}
}
