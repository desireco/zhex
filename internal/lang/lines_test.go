package lang

import (
	"os"
	"strings"
	"testing"
)

// list.is-empty and text.lines (#524). The program with every case is
// internal/wasm/testdata/lines.zhex, which the native and WebAssembly targets
// run too.
func TestLinesAndIsEmpty(t *testing.T) {
	source, err := os.ReadFile("../wasm/testdata/lines.zhex")
	if err != nil {
		t.Fatal(err)
	}
	want := "0 = 0: []\n1 = 1: []\n1 = 1: [a]\n1 = 1: [a]\n2 = 2: [a|b]\n2 = 2: [a|b]\n2 = 2: [a|b]\n3 = 3: [a||b]\n2 = 2: [|]\n1 = 1: []\n" +
		"1 = 1: [a\r]\n1 = 1: [a\rb]\n2 = 2: [a\r|b\r]\n2 = 2: [héllo|δ 卐]\n1\n2\none\ntwo\n2\n3\ntrue\nfalse\ntrue\ngone\n"
	got, err := runTextBlock(t, string(source))
	if err != nil || got != want {
		t.Fatalf("error %v, output %q", err, got)
	}
}

func TestLinesAndIsEmptyRefused(t *testing.T) {
	for source, want := range map[string]string{
		"print(list.is-empty(\"a\"))\n":      "list.is-empty requires a List",
		"print(list.is-empty({\"a\": 1}))\n": "list.is-empty requires a List",
		"print(list.is-empty([1], 2))\n":     "list.is-empty requires 1 argument, found 2",
		"let x = text.lines(1)\n":            "text.lines requires type String, found Int",
		"let x = text.lines(\"a\", \"b\")\n": "text.lines requires 1 argument",
		"var big = \"\\n\"\nfor i in range(0, 20)\n    big = big + big\nprint(list.length(text.lines(big)))\n": "text.lines exceeds element limit",
	} {
		if _, err := runTextBlock(t, source); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", source, err, want)
		}
	}
}
