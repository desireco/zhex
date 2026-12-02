package lang

import (
	"strings"
	"testing"
)

func TestConstBackendsPrimitivesAndExpressions(t *testing.T) {
	source := `const A = 1 + 2 * 3
const B = -A + 10
const FLAG = not false and (B < A)
const GREETING = "val=" + A + "!"

print(A)
print(B)
if FLAG
    print(GREETING)
`
	goSrc, err := CompileNativeSource("const.zhex", source, nil)
	if err != nil {
		t.Fatalf("CompileNativeSource: %v", err)
	}
	for _, want := range []string{
		"zhexrt.I64(7)",
		"zhexrt.I64(3)",
		"if true {",
		`"val=7!"`,
	} {
		if !strings.Contains(goSrc, want) {
			t.Errorf("native Go missing %q:\n%s", want, goSrc)
		}
	}

	watSrc, err := CompileWat("const.zhex", source, nil, WatSkinBrowser)
	if err != nil {
		t.Fatalf("CompileWat: %v", err)
	}
	for _, want := range []string{
		"i64.const 7",
		"i64.const 3",
		"i32.const 1",
		"array.new_fixed $zhex_string 6",
	} {
		if !strings.Contains(watSrc, want) {
			t.Errorf("WAT missing %q", want)
		}
	}
}

func TestConstBackendsModulesAndPrivate(t *testing.T) {
	modules := map[string]ModuleSource{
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
	resolve := func(name string) (ModuleSource, bool) {
		m, ok := modules[name]
		return m, ok
	}

	// Entry file never constructs cfg.Point or cfg.Mode directly; only
	// references them via module constants (including a field read).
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
	goSrc, err := CompileNativeSource("entry.zhex", entry, resolve)
	if err != nil {
		t.Fatalf("CompileNativeSource: %v", err)
	}
	for _, want := range []string{
		"type cfg_Point struct {",
		"type cfg_Mode struct {",
		"(&cfg_Point{x: zhexrt.I64(3), y: zhexrt.I64(4)}).x",
		"&cfg_Mode{tag: 1, On_level: zhexrt.I64(2)}",
		"zhexrt.I64(100)",
	} {
		if !strings.Contains(goSrc, want) {
			t.Errorf("native Go missing %q:\n%s", want, goSrc)
		}
	}

	watSrc, err := CompileWat("entry.zhex", entry, resolve, WatSkinBrowser)
	if err != nil {
		t.Fatalf("CompileWat: %v", err)
	}
	for _, want := range []string{
		"(type $zt_cfg_qPoint (struct",
		"(type $zt_cfg_qMode_Off (struct",
		"(type $zt_cfg_qMode_On (struct",
		"struct.new $zt_cfg_qPoint",
		"struct.get $zt_cfg_qPoint $f0",
		"struct.new $zt_cfg_qMode_On",
		"i64.const 100",
	} {
		if !strings.Contains(watSrc, want) {
			t.Errorf("WAT missing %q", want)
		}
	}

	// Private constant referenced from outside must fail in both backends.
	privEntry := "use cfg\nprint(cfg._SECRET)\n"
	if _, err := CompileNativeSource("priv.zhex", privEntry, resolve); err == nil || !strings.Contains(err.Error(), "private to module") {
		t.Errorf("native private const: got %v, want private-use error", err)
	}
	if _, err := CompileWat("priv.zhex", privEntry, resolve, WatSkinBrowser); err == nil || !strings.Contains(err.Error(), "private to module") {
		t.Errorf("wat private const: got %v, want private-use error", err)
	}
}

func TestConstBackendsRecordsChoicesAndOptions(t *testing.T) {
	source := `type Inner = record
    label: String
    count: Int

type Outer = record
    inner: Inner
    maybe: Option<Int>
    empty: Option<String>

type Shape = choice
    Empty
    Box(outer: Outer)

const INNER = Inner("hi", 9)
const OUTER = Outer(INNER, Option.Some(42), Option.None)
const SHAPE = Shape.Box(OUTER)
const NONE_INT: Option<Int> = Option.None

print(OUTER.inner.label)
print(OUTER.inner.count)
match OUTER.maybe
    case Option.Some(v)
        print(v)
    case Option.None
        print(0)
match NONE_INT
    case Option.Some(v)
        print(v)
    case Option.None
        print("none")
match SHAPE
    case Shape.Empty
        print("empty")
    case Shape.Box(o)
        print(o.inner.label)
`
	goSrc, err := CompileNativeSource("rich.zhex", source, nil)
	if err != nil {
		t.Fatalf("CompileNativeSource: %v", err)
	}
	for _, want := range []string{
		"zhexrt.Some(zhexrt.I64(42))",
		"zhexrt.None[string]()",
		"zhexrt.None[zhexrt.Int]()",
		"&Shape{tag: 1, Box_outer: &Outer{",
	} {
		if !strings.Contains(goSrc, want) {
			t.Errorf("native Go missing %q:\n%s", want, goSrc)
		}
	}

	watSrc, err := CompileWat("rich.zhex", source, nil, WatSkinBrowser)
	if err != nil {
		t.Fatalf("CompileWat: %v", err)
	}
	for _, want := range []string{
		"struct.new $zhex_some_i64",
		"struct.new $zhex_none",
		"struct.new $zt_Inner",
		"struct.new $zt_Outer",
		"struct.new $zt_Shape_Box",
	} {
		if !strings.Contains(watSrc, want) {
			t.Errorf("WAT missing %q", want)
		}
	}
}

func TestConstBackendsInt128VsWasm64Fence(t *testing.T) {
	// 2^63 overflows signed 64-bit, but fits comfortably in Zhex's 128-bit Int.
	bigSource := `const BIG = 9223372036854775807 + 1
print(BIG)
`
	goSrc, err := CompileNativeSource("big.zhex", bigSource, nil)
	if err != nil {
		t.Fatalf("CompileNativeSource(BIG): %v", err)
	}
	if !strings.Contains(goSrc, "zhexrt.Int{Lo: 9223372036854775808, Hi: 0}") {
		t.Errorf("native Go did not emit 128-bit zhexrt.Int literal:\n%s", goSrc)
	}

	_, err = CompileWat("big.zhex", bigSource, nil, WatSkinBrowser)
	if err == nil {
		t.Fatal("CompileWat(BIG) succeeded; expected 64-bit range fence")
	}
	if !strings.Contains(err.Error(), "not available in this build") || !strings.Contains(err.Error(), "integers beyond the signed 64-bit range") {
		t.Errorf("CompileWat(BIG) err = %v, want 64-bit range fence", err)
	}

	// Also verify a 128-bit constant inside a record field is fenced in Wasm.
	bigRecordSource := `type Pair = record
    big: Int
    small: Int

const P = Pair(9223372036854775807 + 1, 5)
print(P.small)
`
	if _, err := CompileNativeSource("bigrec.zhex", bigRecordSource, nil); err != nil {
		t.Fatalf("CompileNativeSource(bigrec): %v", err)
	}
	_, err = CompileWat("bigrec.zhex", bigRecordSource, nil, WatSkinBrowser)
	if err == nil || !strings.Contains(err.Error(), "integers beyond the signed 64-bit range") {
		t.Errorf("CompileWat(bigrec) err = %v, want 64-bit range fence", err)
	}
}
