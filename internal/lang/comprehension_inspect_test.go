package lang

import (
	"strings"
	"testing"
)

func TestInspectComprehensionBindings(t *testing.T) {
	line := "let doubled = [n * 2 for n in numbers if n > 0]"
	src := "let numbers = [1, 2]\n" + line + "\n"
	info, err := Inspect("/proj/main.zhex", src, nil)
	if err != nil {
		t.Fatal(err)
	}
	useCol := strings.Index(line, "n * 2") + 1
	if h, ok := info.HoverAt(2, useCol); !ok || !strings.Contains(h.Contents, "n: Int") {
		t.Fatalf("hover over element binding: ok=%v %q", ok, h.Contents)
	}
	found := false
	for _, item := range info.CompletionsAt(2, useCol, "") {
		if item.Label == "n" && item.Kind == "variable" {
			found = true
		}
	}
	if !found {
		t.Fatalf("comprehension loop binding missing from same-line completions")
	}
	loc, ok := info.DefinitionAt(2, useCol)
	if !ok || loc.File != "/proj/main.zhex" || loc.Line != 2 {
		t.Fatalf("definition of comprehension binding: ok=%v loc=%+v", ok, loc)
	}
	filterCol := strings.Index(line, "n > 0") + 1
	if h, ok := info.HoverAt(2, filterCol); !ok || !strings.Contains(h.Contents, "n: Int") {
		t.Fatalf("hover over filter binding: ok=%v %q", ok, h.Contents)
	}

	multi := "let pairs = [a + b for a in xs for b in ys]"
	src2 := "let xs = [1]\nlet ys = [2]\n" + multi + "\n"
	info2, err := Inspect("/proj/main.zhex", src2, nil)
	if err != nil {
		t.Fatal(err)
	}
	col := strings.Index(multi, "a + b") + 1
	labels := map[string]bool{}
	for _, item := range info2.CompletionsAt(3, col, "") {
		if item.Kind == "variable" {
			labels[item.Label] = true
		}
	}
	if !labels["a"] || !labels["b"] {
		t.Fatalf("multi-clause comprehension bindings missing: %v", labels)
	}
}
