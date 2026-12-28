package native

import (
	"bytes"
	"path/filepath"
	"testing"

	"zhex/internal/lang"
)

func TestNativeConstsPrimitivesRecordsChoicesAndInt128(t *testing.T) {
	t.Parallel()
	diffCase(t, "consts-rich", `type Inner = record
    label: String
    count: Int

type Outer = record
    inner: Inner
    maybe: Option<Int>
    empty: Option<String>

type Shape = choice
    Empty
    Box(outer: Outer)

const A = 1 + 2 * 3
const B = -A + 10
const FLAG = not false and (B < A)
const GREETING = "val=" + A + "!"
const BIG = 9223372036854775807 + 1
const INNER = Inner("hi", 9)
const OUTER = Outer(INNER, Option.Some(42), Option.None)
const SHAPE = Shape.Box(OUTER)

print(A)
print(B)
if FLAG
    print(GREETING)
print(BIG)
print(OUTER.inner.label)
print(OUTER.inner.count)
print((OUTER).inner.count)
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
match SHAPE
    case Shape.Empty
        print("empty")
    case Shape.Box(o)
        print(o.inner.label)
`, "")
}

func TestNativeConstsModules(t *testing.T) {
	t.Parallel()
	requireGo(t)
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

	outDir := filepath.Join(t.TempDir(), "constmod")
	if err := Compile("entry.zhex", entry, outDir, resolve); err != nil {
		t.Fatalf("compile: %v", err)
	}
	gotOut, gotErr, code := runBinary(t, filepath.Join(outDir, "constmod"), "")
	if code != 0 || gotErr != "" {
		t.Fatalf("native run failed: code=%d stderr=%q", code, gotErr)
	}
	if gotOut != wantOut.String() {
		t.Fatalf("stdout mismatch:\ngot:  %q\nwant: %q", gotOut, wantOut.String())
	}
}
