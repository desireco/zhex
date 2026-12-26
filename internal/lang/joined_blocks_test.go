package lang

import (
	"os"
	"strings"
	"testing"
)

const joinedBlocksProgram = "../wasm/testdata/joined-blocks.zhex"

func TestJoinedBlocks(t *testing.T) {
	source, err := os.ReadFile(joinedBlocksProgram)
	if err != nil {
		t.Fatal(err)
	}
	got, err := runTextBlock(t, string(source))
	want := "[one two]\n[hello Ada and 2]\n[one\n\ntwo]\n[one\n\n\ntwo]\n[\none two\n]\n[first deeper last]\n[first second]\n[- one - two]\n[before value\nwith a newline after]\n[{literal} Ada]\n[café δ 卐]\n[]\n"
	if err != nil || got != want {
		t.Fatalf("error %v, output %q", err, got)
	}
	formatted, err := FormatSource(string(source))
	if err != nil || formatted != string(source) {
		t.Fatalf("error %v, formatted %q", err, formatted)
	}
}

func TestJoinedBlocksCRLF(t *testing.T) {
	src := "print(\"[\" + \"\"\">\r\n    one\r\n    two\r\n    \"\"\" + \"]\")\r\n"
	got, err := runTextBlock(t, src)
	if err != nil || got != "[one two]\n" {
		t.Fatalf("error %v, output %q", err, got)
	}
}

func TestJoinedBlocksRefused(t *testing.T) {
	for _, src := range []string{"let x = \"\"\">abc\n\"\"\"\n", "let x = \"\"\">abc\"\"\"\n", "let x = $\"\"\">>\n\"\"\"\n", "let x = \"\"\" >\n\"\"\"\n"} {
		if _, err := runTextBlock(t, src); err == nil || !strings.Contains(err.Error(), "a text block must open alone") {
			t.Errorf("accepted %q: %v", src, err)
		}
	}
}

func TestJoinedBlocksRuntimePosition(t *testing.T) {
	for source, at := range map[string]string{
		"let zero = 0\nprint($\"\"\">\n    {1 / zero}\n    \"\"\")\n":                  "3:8",
		"let zero = 0\nprint($\"\"\">\n    one\n      two {1 / zero}  \n    \"\"\")\n": "4:14",
	} {
		_, err := runTextBlock(t, source)
		if err == nil || !strings.Contains(err.Error(), "text-block.zhex:"+at+": division or remainder by zero") {
			t.Errorf("want %s, got %v", at, err)
		}
	}
}

// Values side by side over lines are joined as words are.
func TestJoinedBlockValuesOverLines(t *testing.T) {
	got, err := runTextBlock(t, "let a = \"x\"\nprint($\"\"\">\n    {a}\n      {a}{a}  \n\n    {{{a}}}\n    \"\"\" + \"|\")\n")
	if err != nil || got != "x xx\n\n{x}|\n" {
		t.Fatalf("error %v, output %q", err, got)
	}
}
