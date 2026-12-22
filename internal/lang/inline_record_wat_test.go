package lang

import (
	"strings"
	"testing"
)

func TestWatInlineRecordStructDedupAndEquality(t *testing.T) {
	resolve := mapResolver(map[string]string{
		"a.zhex": "word one() -> (rows: Int, cols: Int)\n    (rows: 2, cols: 1)\n",
		"b.zhex": "word two() -> (cols: Int, rows: Int)\n    (cols: 3, rows: 4)\n",
	})
	entry := "use a\nuse b\nlet p = (cols: a.one().cols, rows: b.two().rows)\nprint(p == (rows: 4, cols: 1))\n"
	first, err := CompileWat("entry.zhex", entry, resolve, WatSkinBrowser)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(first, "(type $zt_inline_"); got != 1 {
		t.Fatalf("inline type count = %d, want 1:\n%s", got, first)
	}
	if !strings.Contains(first, "(func $zf_inline_eq_") || !strings.Contains(first, "call $zf_inline_eq_") {
		t.Fatalf("missing equality helper:\n%s", first)
	}
	for i := 0; i < 10; i++ {
		again, err := CompileWat("entry.zhex", entry, resolve, WatSkinBrowser)
		if err != nil {
			t.Fatal(err)
		}
		if again != first {
			t.Fatal("inline record WAT emission is not deterministic")
		}
	}
	plain, err := CompileWat("plain.zhex", "print(1)\n", nil, WatSkinBrowser)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain, "$zt_inline_") || strings.Contains(plain, "$zf_inline_") {
		t.Fatalf("program without inline records emitted inline helpers:\n%s", plain)
	}
}

func TestWatInlineRecordPrintAndDestructuring(t *testing.T) {
	src := `word size() -> (cols: Int, rows: Int)
    (cols: 80, rows: 24)
let s = size()
let (cols: w, rows: h) = s
print(s)
print((a: "x", b: true, inner: (n: 1, s: "q")))
print(w + h)
`
	wat, err := CompileWat("test.zhex", src, nil, WatSkinBrowser)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"$zf_inline_print_",
		"call $zhex_print_line",
		"call $zhex_quote",
		"call $zhex_int_to_string",
		"struct.get $zt_inline_",
		"struct.new $zt_inline_",
	} {
		if !strings.Contains(wat, want) {
			t.Fatalf("WAT misses %q:\n%s", want, wat)
		}
	}
}

func TestWatInlineRecordConst(t *testing.T) {
	src := `const size: (cols: Int, rows: Int) = (rows: 24, cols: 80)
const area: Int = size.cols * size.rows
print(size)
print(area)
`
	wat, err := CompileWat("test.zhex", src, nil, WatSkinBrowser)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(wat, "struct.new $zt_inline_") || !strings.Contains(wat, "i64.const 80") || !strings.Contains(wat, "i64.const 1920") {
		t.Fatalf("const inline record not folded:\n%s", wat)
	}
}
