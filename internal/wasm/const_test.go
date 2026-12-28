package wasm

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"zhex/internal/lang"
)

func TestWasmConstsExecution(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	modules := map[string]lang.ModuleSource{
		"cfg": {
			Path: "cfg.zhex",
			Source: `type Point = record
    x: Int
    y: Int

type Mode = choice
    Off
    On(level: Int)

const _SECRET = 100
const ORIGIN = Point(3, 4)
const DEFAULT_MODE = Mode.On(2)

word secret-plus(n: Int) -> Int
    _SECRET + n
`,
		},
	}
	resolve := func(name string) (lang.ModuleSource, bool) {
		m, ok := modules[name]
		return m, ok
	}
	entry := `use cfg

type Inner = record
    label: String
    count: Int

type Outer = record
    inner: Inner
    maybe: Option<Int>
    empty: Option<String>

const A = 1 + 2 * 3
const B = -A + 10
const FLAG = not false and (B < A)
const GREETING = "val=" + A + "!"
const INNER = Inner("hi", 9)
const OUTER = Outer(INNER, Option.Some(42), Option.None)

print(A)
print(B)
if FLAG
    print(GREETING)
print(OUTER.inner.label)
print(OUTER.inner.count)
match OUTER.maybe
    case Option.Some(v)
        print(v)
    case Option.None
        print(0)
match OUTER.empty
    case Option.Some(s)
        print(s)
    case Option.None
        print("empty-none")
print(cfg.ORIGIN.x)
print(cfg.ORIGIN.y)
print(cfg.secret-plus(5))
match cfg.DEFAULT_MODE
    case cfg.Mode.Off
        print("off")
    case cfg.Mode.On(lvl)
        print(lvl)
`
	var wantOut bytes.Buffer
	if err := lang.RunWithModules("entry.zhex", entry, nil, &wantOut, nil, nil, resolve); err != nil {
		t.Fatalf("interpret: %v", err)
	}

	wasmPath := filepath.Join(t.TempDir(), "consts.wasm")
	if err := Compile("entry.zhex", entry, wasmPath, resolve, lang.WatSkinBrowser); err != nil {
		t.Fatalf("Compile: %v", err)
	}
	gotOut, gotErr, code := runNode(t, wasmPath)
	if code != 0 || gotErr != "" {
		t.Fatalf("wasm run failed: code=%d stderr=%q", code, gotErr)
	}
	if gotOut != wantOut.String() {
		t.Fatalf("stdout mismatch:\ngot:  %q\nwant: %q", gotOut, wantOut.String())
	}
}

func TestWasmConstInt64Fence(t *testing.T) {
	t.Parallel()
	wasmPath := filepath.Join(t.TempDir(), "big.wasm")
	err := Compile("big.zhex", "const BIG = 9223372036854775807 + 1\nprint(BIG)\n", wasmPath, nil, lang.WatSkinBrowser)
	if err == nil || !strings.Contains(err.Error(), "integers beyond the signed 64-bit range") {
		t.Fatalf("Compile(BIG) = %v, want 64-bit range fence", err)
	}
}
