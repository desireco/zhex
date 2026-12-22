package lang

import (
	"strings"
	"testing"
)

func TestNativeInlineRecordEmitsDedupedStructs(t *testing.T) {
	resolve := mapResolver(map[string]string{
		"a.zhex": "word one() -> (rows: Int, cols: Int)\n    (rows: 2, cols: 1)\n",
		"b.zhex": "word two() -> (cols: Int, rows: Int)\n    (cols: 3, rows: 4)\n",
	})
	entry := "use a\nuse b\nprint(a.one().cols + b.two().rows)\n"
	first, err := CompileNativeSource("entry.zhex", entry, resolve)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(first, "// inline (cols: Int, rows: Int)"); got != 1 {
		t.Fatalf("inline struct count = %d, want 1:\n%s", got, first)
	}
	for i := 0; i < 10; i++ {
		again, err := CompileNativeSource("entry.zhex", entry, resolve)
		if err != nil {
			t.Fatal(err)
		}
		if again != first {
			t.Fatal("inline record emission is not deterministic")
		}
	}
	plain, err := compileNative(t, "print(1)\n")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain, "// inline ") {
		t.Fatalf("program without inline records emitted an inline struct:\n%s", plain)
	}
}

func TestNativeInlineRecordEmitsEqualityPrintAndDestructuring(t *testing.T) {
	src := `word size() -> (cols: Int, rows: Int)
    (cols: 80, rows: 24)
let s = size()
let (cols: w, rows: h) = s
print(s)
print((a: "x", b: true))
print(s == (rows: 24, cols: 80))
print(w + h)
const origin: (x: Int, y: Int) = (y: 2, x: 1)
print(origin)
`
	goSrc, err := compileNative(t, src)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"type ",
		"zhexrt.Print(",
		"zhexrt.Quote(",
		"zhexrt.BoolString(",
		"zhexrt.Str(",
		" && ",
		"const",
	} {
		if !strings.Contains(goSrc, want) {
			t.Fatalf("emitted Go misses %q:\n%s", want, goSrc)
		}
	}
	if strings.Contains(goSrc, "not available in this build") {
		t.Fatalf("unexpected fence:\n%s", goSrc)
	}
}
