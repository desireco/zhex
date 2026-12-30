package lang

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"
)

const oneLineIfProgram = "../wasm/testdata/one-line-if.zhex"

func TestOneLineIf(t *testing.T) {
	source, err := os.ReadFile(oneLineIfProgram)
	if err != nil {
		t.Fatal(err)
	}
	got, err := runTextBlock(t, string(source))
	want := "tickets\ntickets\n2 tickets\n5\nmany\n8\n20\n1\n1\nmany\n0\nmany\nfalse\nmany\n2\n2\n0\n3\nnow\n"
	if err != nil || got != want {
		t.Fatalf("error %v, output %q", err, got)
	}
	formatted, err := FormatSource(string(source))
	if err != nil || formatted != string(source) {
		t.Fatalf("error %v, formatted %q", err, formatted)
	}
	// The formatter spaces then and else, and leaves the block form alone.
	block := "let x = if true\n    1\nelse\n    2\nprint(x)\n"
	if got, err := FormatSource(block); err != nil || got != block {
		t.Fatalf("block form formatted %q, err %v", got, err)
	}
	spaced := "let x = if true  then  1  else  2\n"
	if got, err := FormatSource(spaced); err != nil || got != "let x = if true then 1 else 2\n" {
		t.Fatalf("spacing formatted %q, err %v", got, err)
	}
	// A word parameter default, a record field default, and return take a
	// one-line if value.
	extra := "word emphasis(level: Int = if true then 1 else 0) -> Int\n    level\ntype Note = record\n    text: String = if true then \"note\" else \"none\"\nword early(flag: Bool) -> Int\n    if flag\n        return if flag then 1 else 2\n    0\nprint(int.to-string(emphasis()))\nprint(Note().text)\nprint(int.to-string(early(true)))\nlet piped = if true then 4 else 5 |> int.to-string\nprint(piped)\n"
	got, err = runTextBlock(t, extra)
	if err != nil || got != "1\nnote\n1\n4\n" {
		t.Fatalf("extra: error %v, output %q", err, got)
	}
}

func TestOneLineIfRefused(t *testing.T) {
	cases := []struct{ source, place, message, hint string }{
		{"let x = if true then 1\n", "1:23", `expected else, found "end of line"`, "write both values: if condition then value else value"},
		{"let x = if true then 1 else \"a\"\n", "1:9", "branch result types must match: Int and String", branchMismatchHint},
		{"let x = if true then if false then 1 else 2 else 3\n", "1:22", "an if value cannot nest without parentheses", "parenthesize the inner if value, as in if a then (if b then c else d) else e"},
		{"let x = 1 + if true then 2 else 3\n", "1:13", "an if value cannot stand beside an operator without parentheses", "parenthesize the if value, as in 1 + (if a then b else c)"},
		{"let x = if true then text.to-int(\"1\") try else 0\n", "1:39", "a one-line if value cannot end in try", "write the block form to end a value in try"},
		{"word f() -> Result<Int, Error>\n    if true then fail(\"x\", \"y\") else 0\n", "2:18", "fail cannot leave a word from a one-line if value", "write the block form to leave the word, or handle the failure with a value here"},
		{"let then = 1\n", "1:5", `expected a name, found keyword "then"`, `"then" is a keyword; take another name`},
		{"print(if true then 1)\n", "1:21", `expected else, found ")"`, "write both values: if condition then value else value"},
		{"print(if true 1)\n", "1:15", `expected then, found "1"`, "write a one-line if value: if condition then value else value"},
		{"let x = if true then return 1 else 2\n", "1:22", `expected an expression, found "return"`, "`return` is a statement; write it on its own line"},
	}
	for _, c := range cases {
		_, err := Compile("one-line-if.zhex", c.source)
		if err == nil {
			t.Errorf("accepted %q", c.source)
			continue
		}
		d, ok := err.(*diagnostic)
		if !ok {
			t.Errorf("%q: %v", c.source, err)
			continue
		}
		place := fmt.Sprintf("%d:%d", d.pos.line, d.pos.column)
		if place != c.place || d.message != c.message || d.hint != c.hint {
			t.Errorf("%q:\n got %s %q hint %q\nwant %s %q hint %q", c.source, place, d.message, d.hint, c.place, c.message, c.hint)
		}
	}
}

// The REPL echoes a one-line if value and runs one inside a call.
func TestReplOneLineIf(t *testing.T) {
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	echo, err := session.Enter("if 1 == 1 then 2 else 3\n")
	if err != nil || echo != "2" {
		t.Fatalf("echo %q, err %v", echo, err)
	}
	if _, err := session.Enter("print($\"{2} {if 2 == 1 then \"ticket\" else \"tickets\"}\")\n"); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2 tickets\n" {
		t.Fatalf("repl out %q", out.String())
	}
}

// Both values of a one-line if are searched for names.
func TestInspectOneLineIf(t *testing.T) {
	source := "word tag(n: Int) -> String\n    $\"<{n}>\"\nlet count = 1\nlet mark = if count == 1 then tag(count) else tag(2)\nprint(mark)\n"
	info, err := Inspect("main.zhex", source, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range []struct {
		line, col  int
		want       string
		definition int
	}{
		{4, 16, "count: Int", 3},
		{4, 31, "word tag(n: Int) -> String", 1},
		{4, 35, "count: Int", 3},
		{4, 47, "word tag(n: Int) -> String", 1},
	} {
		hover, ok := info.HoverAt(at.line, at.col)
		if !ok || !strings.Contains(hover.Contents, at.want) {
			t.Errorf("%d:%d: hover %+v, want %q", at.line, at.col, hover, at.want)
		}
		found, ok := info.DefinitionAt(at.line, at.col)
		if !ok || found.Line != at.definition {
			t.Errorf("%d:%d: definition %+v, want line %d", at.line, at.col, found, at.definition)
		}
	}
}
