package lang

import (
	"os"
	"strings"
	"testing"
)

// Texts with values (#518): $"..." and $""". The program that shows every
// case is internal/wasm/testdata/text-values.zhex, which the native and
// WebAssembly targets run too.
const textValuesProgram = "../wasm/testdata/text-values.zhex"

const textValuesOutput = `[zhex]
Hello Ada, from zhex
Hello Ada, you have 519 tickets
Ada
12
123456
Text valuesAda
names: a, b.
A } IN {A STRING}!
outer inner Ada end
{Ada} {} }{
tab	here "quoted" \ Ada

Ada|b|-518|9
a-b
0 and 4
1
héllo δ 卐
[]
{name} stays, {{ too
<{name} "{{
>
half of 6 is 3
failed: 7 is odd
# Text values
"Ada" \n {json: 518}

  deeper X1!
ab
0
one Ada|two
0. 1. 2.
`

func TestTextValues(t *testing.T) {
	source, err := os.ReadFile(textValuesProgram)
	if err != nil {
		t.Fatal(err)
	}
	got, err := runTextBlock(t, string(source))
	if err != nil || got != textValuesOutput {
		t.Fatalf("error %v, output %q", err, got)
	}
	// The formatter moves nothing inside the marks, and a second run has
	// nothing left to do.
	formatted, err := FormatSource(string(source))
	if err != nil || formatted != string(source) {
		t.Fatalf("error %v, formatted %q", err, formatted)
	}
}

func TestTextValuesFormat(t *testing.T) {
	source := "let x=1\nlet a=$\"{ x+1 }  {x}\"+$\"\"\"  # why\n    {x+1}   y\n    \"\"\"+$\"\"\"\n  z=1\n\"\"\"\nlet b=x+1\n"
	want := "let x = 1\nlet a = $\"{ x+1 }  {x}\" + $\"\"\" # why\n    {x+1}   y\n    \"\"\" + $\"\"\"\n  z=1\n\"\"\"\nlet b = x + 1\n"
	got, err := FormatSource(source)
	if err != nil || got != want {
		t.Fatalf("error %v, got %q", err, got)
	}
}

func TestTextValuesRefused(t *testing.T) {
	cases := []struct{ name, src, at, message, hint string }{
		{"Bool", "let ok = true\nprint($\"is {ok}\")\n", "2:13", "a value in a text must have type String or Int, found Bool", "make a String of it first"},
		{"list at the start", "print($\"{[1]} x\")\n", "1:10", "found List<Int>", "make a String of it first"},
		{"Result", "print($\"n {text.to-int(\"4\")}\")\n", "1:12", "found Result<Int, Error>", "add postfix try"},
		{"in a word that is inferred", "word w(b: Bool)\n    $\"{b}\"\nprint(w(true))\n", "2:8", "found Bool", "make a String of it first"},
		{"in a const", "const c = $\"{true}\"\nprint(c)\n", "1:14", "found Bool", "make a String of it first"},
		{"unknown name", "let count = 1\nprint($\"{cont}\")\n", "2:10", `unknown name "cont"`, "count"},
		{"unknown name in a block", "let count = 1\nprint($\"\"\"\n    a\n    b {cont}\n    \"\"\")\n", "4:8", `unknown name "cont"`, "count"},
		{"unknown name in a text in a text", "print($\"a {$\"b {nope}\"}\")\n", "1:17", `unknown name "nope"`, ""},
		{"nothing", "print($\"a {} b\")\n", "1:11", "there is no value between { and }", "write {{}}"},
		{"spaces", "print($\"a {  } b\")\n", "1:11", "there is no value between { and }", "write {{}}"},
		{"closing brace", "print($\"a } b\")\n", "1:11", "} closes no value in this text", "write {{ for { and }} for }"},
		{"closing brace in a block", "print($\"\"\"\n    {{ }\n    \"\"\")\n", "2:8", "} closes no value in this text", "write {{ for { and }} for }"},
		{"open", "print($\"a {b\")\n", "1:11", "the value that begins here has no closing } on this line", "write {{ for a {"},
		{"open in a block", "print($\"\"\"\n    {1\n    }\n    \"\"\")\n", "2:5", "the value that begins here has no closing } on this line", "write {{ for a {"},
		{"comment", "print($\"{1 # one}\")\n", "1:12", "a comment cannot stand in a value", "close the value"},
		{"block in a value", "print($\"{\"\"\"}\")\n", "1:10", "a text block cannot stand in a value", "with let first"},
		{"two values", "print($\"{1 2}\")\n", "1:12", "expected } after the value, found \"2\"", ""},
		{"open parenthesis", "print($\"{(1}\")\n", "1:10", `unclosed delimiter "("`, ""},
		{"tab", "print($\"{1 +\t2}\")\n", "1:13", "tabs are not allowed outside strings", ""},
		{"escaped brace", "print($\"\\{1}\")\n", "1:9", "a brace has no escape with a backslash", "write {{ for {"},
		{"escape", "print($\"{1} \\q\")\n", "1:12", "invalid string escape", ""},
		{"no closing quote", "print($\"a)\n", "1:7", "unterminated string", ""},
		{"after the marks", "print($\"\"\"a\"\"\")\n", "1:7", "a text block must open alone", "use $\"abc\""},
		{"case", "match \"a\"\n    case $\"a\"\n        pass\n    case _\n        pass\n", "2:10", "a case cannot be a text with values", "without $"},
		{"unused", "let x = 1\n$\"{x}\"\n", "2:1", "this value is not used", ""},
		{"dollar alone", "print($x)\n", "1:7", "unexpected character '$'", ""},
	}
	for _, c := range cases {
		_, err := runTextBlock(t, c.src)
		if err == nil {
			t.Errorf("%s: accepted", c.name)
			continue
		}
		if said := err.Error(); !strings.Contains(said, "text-block.zhex:"+c.at+": ") || !strings.Contains(said, c.message) || !strings.Contains(said, c.hint) {
			t.Errorf("%s: want %s %q, hint %q, got:\n%s", c.name, c.at, c.message, c.hint, said)
		}
	}
}

// An error while the program runs points at the value, too.
func TestTextValuesRuntimePosition(t *testing.T) {
	_, err := runTextBlock(t, "let zero = 0\nprint($\"\"\"\n    fine\n    {1 / zero}\n    \"\"\")\n")
	if err == nil || !strings.Contains(err.Error(), "text-block.zhex:4:8: division or remainder by zero") {
		t.Fatalf("got %v", err)
	}
}

// WebAssembly has no defaults yet, so the shared program leaves them out.
func TestTextValuesInDefaults(t *testing.T) {
	got, err := runTextBlock(t, "const project = \"zhex\"\ntype Note = record\n    line: String = $\"from {project}\"\nword greet(line: String = $\"by {project}\")\n    print(line)\ngreet()\nprint(Note().line)\n")
	if err != nil || got != "by zhex\nfrom zhex\n" {
		t.Fatalf("error %v, output %q", err, got)
	}
}

// Words in a text are worked out from left to right, each once.
func TestTextValuesOrder(t *testing.T) {
	got, err := runTextBlock(t, "word say(n: Int) -> Int\n    print(n)\n    n\nprint($\"{say(1)}{say(2)} {say(3)}{say(4)}-{say(5)}\")\n")
	if err != nil || got != "1\n2\n3\n4\n5\n12 34-5\n" {
		t.Fatalf("error %v, output %q", err, got)
	}
}

// Far more values than the nesting limit has levels; and texts in texts stop
// at that limit.
func TestTextValuesLimits(t *testing.T) {
	got, err := runTextBlock(t, "let x = 7\nprint($\""+strings.Repeat("{x},", 3000)+"\")\n")
	if err != nil || got != strings.Repeat("7,", 3000)+"\n" {
		t.Fatalf("error %v, %d bytes", err, len(got))
	}
	_, err = runTextBlock(t, "print("+strings.Repeat("$\"{", 400)+"1"+strings.Repeat("}\"", 400)+")\n")
	if err == nil || !strings.Contains(err.Error(), "nesting limit exceeded") {
		t.Fatalf("got %v", err)
	}
}

func TestTextValuesUnfinishedBlockIsIncomplete(t *testing.T) {
	_, err := lex("", "let x = $\"\"\"\n    {a}\n")
	if !IsIncomplete(err) {
		t.Fatalf("got %v", err)
	}
}

// Hover and definition find the names that stand in a text.
func TestInspectTextValues(t *testing.T) {
	source := "word tag(n: Int) -> String\n    $\"<{n}>\"\nlet count = 1\nprint($\"a {count} b {tag(count)} c\")\nlet later = $\"\"\"\n    x {tag(2)}\n    \"\"\"\nprint(later)\n"
	info, err := Inspect("main.zhex", source, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range []struct {
		line, col  int
		want       string
		definition int
	}{{2, 9, "n: Int", 1}, {4, 12, "count: Int", 3}, {4, 22, "word tag(n: Int) -> String", 1}, {4, 26, "count: Int", 3}, {6, 8, "word tag(n: Int) -> String", 1}} {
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
