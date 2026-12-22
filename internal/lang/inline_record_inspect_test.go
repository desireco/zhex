package lang

import (
	"strings"
	"testing"
)

func TestInspectInlineRecordHoverSignaturesBindingsAndFields(t *testing.T) {
	src := strings.Join([]string{
		"const size-c: (cols: Int, rows: Int) = (cols: 80, rows: 24)",
		"",
		"word show(s: (cols: Int, rows: Int)) -> Int",
		"    s.cols",
		"",
		"word size() -> (cols: Int, rows: Int)",
		"    (cols: 80, rows: 24)",
		"",
		"let s = size()",
		"let n = s.cols",
		"print(size().rows)",
		"",
	}, "\n")
	info, err := Inspect("/proj/main.zhex", src, nil)
	if err != nil {
		t.Fatal(err)
	}
	if h, ok := info.HoverAt(1, 8); !ok || !strings.Contains(h.Contents, "const size-c: (cols: Int, rows: Int) = (cols: 80, rows: 24)") {
		t.Errorf("const hover: ok=%v %q", ok, h.Contents)
	}
	if h, ok := info.HoverAt(3, 6); !ok || !strings.Contains(h.Contents, "word show(s: (cols: Int, rows: Int)) -> Int") {
		t.Errorf("word hover: ok=%v %q", ok, h.Contents)
	}
	if h, ok := info.HoverAt(3, 11); !ok || !strings.Contains(h.Contents, "s: (cols: Int, rows: Int)") {
		t.Errorf("param hover: ok=%v %q", ok, h.Contents)
	}
	if h, ok := info.HoverAt(6, 6); !ok || !strings.Contains(h.Contents, "word size() -> (cols: Int, rows: Int)") {
		t.Errorf("word size hover: ok=%v %q", ok, h.Contents)
	}
	if h, ok := info.HoverAt(9, 5); !ok || !strings.Contains(h.Contents, "s: (cols: Int, rows: Int)") {
		t.Errorf("binding hover: ok=%v %q", ok, h.Contents)
	}
	if h, ok := info.HoverAt(10, 9); !ok || !strings.Contains(h.Contents, "s.cols: Int") {
		t.Errorf("field read hover: ok=%v %q", ok, h.Contents)
	}
	if h, ok := info.HoverAt(11, 15); !ok || !strings.Contains(h.Contents, "rows: Int") {
		t.Errorf("postfix field hover: ok=%v %q", ok, h.Contents)
	}
	if h, ok := info.HoverAt(7, 6); !ok || !strings.Contains(h.Contents, "(cols: Int, rows: Int)") {
		t.Errorf("literal hover: ok=%v %q", ok, h.Contents)
	}
}

func TestInspectInlineRecordFieldCompletions(t *testing.T) {
	src := strings.Join([]string{
		"word size() -> (cols: Int, rows: Int)",
		"    (cols: 80, rows: 24)",
		"let s = size()",
		"let n = s.cols",
		"type Point = record",
		"    x: Int",
		"    y: Int",
		"let p = Point(x: 1, y: 2)",
		"let m = p.x",
		"",
	}, "\n")
	info, err := Inspect("/proj/main.zhex", src, nil)
	if err != nil {
		t.Fatal(err)
	}
	items := info.CompletionsAt(4, 10, "s.")
	byLabel := map[string]CompletionItemInfo{}
	for _, item := range items {
		byLabel[item.Label] = item
	}
	for _, want := range []string{"cols", "rows"} {
		item, ok := byLabel[want]
		if !ok || item.Kind != "field" || item.Detail != "Int" {
			t.Errorf("s. completion %q = %+v (all %+v)", want, item, items)
		}
	}
	nominal := info.CompletionsAt(9, 10, "p.")
	labels := map[string]CompletionItemInfo{}
	for _, item := range nominal {
		labels[item.Label] = item
	}
	for _, want := range []string{"x", "y"} {
		if item, ok := labels[want]; !ok || item.Kind != "field" {
			t.Errorf("p. completion %q = %+v", want, item)
		}
	}
}

func TestInspectInlineRecordDestructuringBindings(t *testing.T) {
	src := strings.Join([]string{
		"word size() -> (cols: Int, rows: Int)",
		"    (cols: 80, rows: 24)",
		"let (cols: w, rows: h) = size()",
		"let total = w + h",
		"print(total)",
		"",
	}, "\n")
	info, err := Inspect("/proj/main.zhex", src, nil)
	if err != nil {
		t.Fatal(err)
	}
	if h, ok := info.HoverAt(3, 12); !ok || !strings.Contains(h.Contents, "w: Int") {
		t.Errorf("binding w hover: ok=%v %q", ok, h.Contents)
	}
	if h, ok := info.HoverAt(3, 21); !ok || !strings.Contains(h.Contents, "h: Int") {
		t.Errorf("binding h hover: ok=%v %q", ok, h.Contents)
	}
	if h, ok := info.HoverAt(4, 13); !ok || !strings.Contains(h.Contents, "w: Int") {
		t.Errorf("w reference hover: ok=%v %q", ok, h.Contents)
	}
	if loc, ok := info.DefinitionAt(4, 13); !ok || loc.Line != 3 || loc.Column != 12 {
		t.Errorf("w definition: ok=%v loc=%+v", ok, loc)
	}
	if loc, ok := info.DefinitionAt(4, 17); !ok || loc.Line != 3 || loc.Column != 21 {
		t.Errorf("h definition: ok=%v loc=%+v", ok, loc)
	}
	labels := map[string]bool{}
	for _, item := range info.CompletionsAt(4, 1, "") {
		labels[item.Label] = true
	}
	if !labels["w"] || !labels["h"] {
		t.Errorf("completions missing destructured bindings: %+v", labels)
	}
}

func TestInspectInlineRecordSymbolsDetail(t *testing.T) {
	src := strings.Join([]string{
		"const size-c: (cols: Int, rows: Int) = (cols: 80, rows: 24)",
		"word size() -> (rows: Int, cols: Int)",
		"    (cols: 80, rows: 24)",
		"",
	}, "\n")
	info, err := Inspect("/proj/main.zhex", src, nil)
	if err != nil {
		t.Fatal(err)
	}
	syms := info.Symbols()
	if len(syms) != 2 {
		t.Fatalf("symbols = %+v", syms)
	}
	if syms[0].Kind != "constant" || syms[0].Detail != "(cols: Int, rows: Int)" {
		t.Errorf("const symbol = %+v", syms[0])
	}
	if syms[1].Kind != "function" || syms[1].Detail != "() -> (cols: Int, rows: Int)" {
		t.Errorf("word symbol = %+v", syms[1])
	}
}
