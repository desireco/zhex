package wasm

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"zhex/internal/lang"
)

// TestWasmImportedRecordTypesParityBrowserAndWASI pins #495: a type in an
// imported file that names another type of its file compiles and runs on both
// WebAssembly skins, matching the interpreter byte for byte.
func TestWasmImportedRecordTypesParityBrowserAndWASI(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	const shapes = `type Leaf = record
    n: Int

type Item = record
    leaf: Leaf

type ListItem = record
    leaves: List<Leaf>

type MapItem = record
    leaves: Map<String, Leaf>

type OptionItem = record
    leaf: Option<Leaf>

type Box = choice
    Empty
    Full(leaf: Leaf)
`
	cases := []struct{ name, entry, want string }{
		{"record-in-record", "use shapes\nprint(shapes.Item(shapes.Leaf(1)).leaf.n)\n", "1\n"},
		{"record-in-list", "use shapes\nlet item = shapes.ListItem([shapes.Leaf(2)])\nprint(item.leaves[0].n)\n", "2\n"},
		{"record-in-map", "use shapes\nlet item = shapes.MapItem({\"k\": shapes.Leaf(3)})\nmatch item.leaves[\"k\"]\n    case Option.Some(leaf)\n        print(leaf.n)\n    case Option.None\n        print(0)\n", "3\n"},
		{"record-in-option", "use shapes\nlet item = shapes.OptionItem(Option.Some(shapes.Leaf(4)))\nmatch item.leaf\n    case Option.Some(leaf)\n        print(leaf.n)\n    case Option.None\n        print(0)\n", "4\n"},
		{"choice-holds-record", "use shapes\nmatch shapes.Box.Full(shapes.Leaf(5))\n    case shapes.Box.Empty\n        print(0)\n    case shapes.Box.Full(leaf)\n        print(leaf.n)\n", "5\n"},
	}
	resolve := func(name string) (lang.ModuleSource, bool) {
		if name == "shapes" {
			return lang.ModuleSource{Path: "shapes.zhex", Source: shapes}, true
		}
		return lang.ModuleSource{}, false
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var interpreted bytes.Buffer
			if err := lang.RunWithModules("main.zhex", tc.entry, strings.NewReader(""), &interpreted, nil, nil, resolve); err != nil {
				t.Fatalf("interpret: %v", err)
			}
			if interpreted.String() != tc.want {
				t.Fatalf("interpreted output = %q, want %q", interpreted.String(), tc.want)
			}

			browser := filepath.Join(t.TempDir(), tc.name+"-browser.wasm")
			if err := Compile("main.zhex", tc.entry, browser, resolve, lang.WatSkinBrowser); err != nil {
				t.Fatalf("Compile browser: %v", err)
			}
			out, stderr, code := runNode(t, browser)
			if code != 0 || stderr != "" || out != interpreted.String() {
				t.Fatalf("browser parity failed: code=%d stderr=%q\ncompiled: %q\ninterpreted: %q", code, stderr, out, interpreted.String())
			}

			wasi := filepath.Join(t.TempDir(), tc.name+"-wasi.wasm")
			if err := Compile("main.zhex", tc.entry, wasi, resolve, lang.WatSkinWASI); err != nil {
				t.Fatalf("Compile wasi: %v", err)
			}
			out, stderr, code = runWasmtime(t, wasi, t.TempDir(), "", nil)
			if code != 0 || stderr != "" || out != interpreted.String() {
				t.Fatalf("wasi parity failed: code=%d stderr=%q\ncompiled: %q\ninterpreted: %q", code, stderr, out, interpreted.String())
			}
		})
	}
}
