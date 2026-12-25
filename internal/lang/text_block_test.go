package lang

import (
	"bytes"
	"strings"
	"testing"
)

// Text blocks (#507): """ opens a several-line String when nothing but
// spaces or a comment follows it on its line. Nothing inside is escaped and
// the closing line's indentation is stripped from every line.

func runTextBlock(t *testing.T, source string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := Run("text-block.zhex", source, strings.NewReader(""), &out)
	return out.String(), err
}

func TestTextBlockValues(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"ticket example", `let old = """
    word a()
        print("x\n")
    """
print(old)
`, "word a()\n    print(\"x\\n\")\n"},
		{"empty text", "let x = \"\"\"\n\"\"\"\nprint(x == \"\")\n", "true\n"},
		{"one empty line", "let x = \"\"\"\na\n\nb\n\"\"\"\nprint(x == \"a\\n\\nb\")\n", "true\n"},
		{"last line break", "let x = \"\"\"\na\n\n\"\"\"\nprint(x == \"a\\n\")\n", "true\n"},
		{"nothing is escaped", `let x = """
say "hi" # no comment {brace} """ mid-line too
back\slash n stays
"""
print(x)
`, "say \"hi\" # no comment {brace} \"\"\" mid-line too\nback\\slash n stays\n"},
		{"deeper indentation is kept", `let x = """
    four
        eight
"""
print(x)
`, "    four\n        eight\n"},
		{"closing indentation is stripped", `word banner() -> String
    """
    hi
    """
print(banner())
`, "hi\n"},
		{"deeper than the closing indentation stays", `word block() -> String
    """
    four
        eight
    """
print(block())
`, "four\n    eight\n"},
		{"crlf line ends become line breaks", "let x = \"\"\"\r\nfirst\r\nsecond\r\n\"\"\"\r\nprint(x == \"first\\nsecond\")\n", "true\n"},
		{"letters beyond ascii", `let x = """
héllo δ 卐
"""
print(x)
`, "héllo δ 卐\n"},
		{"trailing spaces stay", "let x = \"\"\"\ntail  \n\"\"\"\nprint(x == \"tail  \")\n", "true\n"},
	}
	for _, c := range cases {
		got, err := runTextBlock(t, c.src)
		if err != nil || got != c.want {
			t.Errorf("%s: output %q, error %v; want %q", c.name, got, err, c.want)
		}
	}
}

func TestTextBlockEveryPosition(t *testing.T) {
	source := `const banner = """
=====
"""

word greet(msg: String = """
hi
""")
    print(msg)

type Config = record
    body: String
    name: String

let c = Config(body: """
b
""", name: "n")
print(banner)
greet()
print(c.body)
print(["""
a
""", "z"][0])
let m = {"k": """
m
"""}
match m["k"]
    case Option.Some(text)
        print(text)
    case Option.None
        print("none")
let picked = [x for x in ["""
one
"""]]
print(picked[0])
`
	got, err := runTextBlock(t, source)
	want := "=====\nhi\nb\na\nm\none\n"
	if err != nil || got != want {
		t.Fatalf("output %q, error %v; want %q", got, err, want)
	}
}

func TestTextBlockFlowArgumentAndWordBody(t *testing.T) {
	source := `word shout(text: String) -> String
    text.upper(text)
let upper = shout("""
quiet line
""")
print(upper)
flow """
seeded
"""
    print
let piped = """
  padded  
""" |> text.trim
print(piped)
`
	got, err := runTextBlock(t, source)
	if err != nil || got != "QUIET LINE\nseeded\npadded\n" {
		t.Fatalf("output %q, error %v", got, err)
	}
}

func TestTextBlockDiagnostics(t *testing.T) {
	cases := []struct {
		name     string
		src      string
		wantPos  string
		wantMsg  string
		wantHint []string
	}{
		{"one line with text", "let x = \"\"\"abc\"\"\"\n", "text-block.zhex:1:9:", "text block", []string{`use "abc"`}},
		{"shallower line", "let x = \"\"\"\n    deep\n  shallow\n    \"\"\"\n", "text-block.zhex:3:1:", "less indented", []string{"the 4 spaces", "and this line has 2"}},
		{"tab in the indentation", "let x = \"\"\"\n\tdeep\n    \"\"\"\n", "text-block.zhex:2:1:", "tab", nil},
		{"tab on the closing line", "let x = \"\"\"\n deep\n\t\"\"\"\n", "text-block.zhex:3:1:", "tab", nil},
		{"bad byte in the block", "let x = \"\"\"\nbad \xff\n\"\"\"\n", "text-block.zhex:2:1:", "valid UTF-8", nil},
		{"bad byte behind the block", "let x = \"\"\"\nok\n\"\"\" + \"\xff\"\n", "text-block.zhex:3:1:", "valid UTF-8", nil},
		{"unterminated", "let x = \"\"\"\ntext\n", "text-block.zhex:1:9:", "unterminated text block", []string{"close the block"}},
	}
	for _, c := range cases {
		_, err := runTextBlock(t, c.src)
		if err == nil {
			t.Errorf("%s: no diagnostic; want one", c.name)
			continue
		}
		report := err.Error()
		if !strings.Contains(report, c.wantPos) || !strings.Contains(report, c.wantMsg) {
			t.Errorf("%s: diagnostic %q; want %s with %q", c.name, report, c.wantPos, c.wantMsg)
		}
		for _, want := range c.wantHint {
			hint := ""
			for _, line := range strings.Split(report, "\n") {
				if strings.HasPrefix(line, "hint: ") {
					hint = line
				}
			}
			if !strings.Contains(hint, want) {
				t.Errorf("%s: diagnostic %q; want hint %q", c.name, report, want)
			}
		}
	}
}

func TestTextBlockUnterminatedIsIncomplete(t *testing.T) {
	_, err := Compile("text-block.zhex", "let x = \"\"\"\ntext\n")
	if err == nil {
		t.Fatal("no diagnostic for an unterminated text block")
	}
	if !IsIncomplete(err) {
		t.Fatalf("IsIncomplete(%v) is false; the REPL must wait for the block's end", err)
	}
	if _, open := DelimiterIndent("let x = \"\"\"\ntext\n", err); !open {
		t.Fatal("DelimiterIndent does not report the open text block")
	}
}

func TestTextBlockPositionsBehindTheBlock(t *testing.T) {
	source := "let x = \"\"\"\nt\n\"\"\" + true\n"
	_, err := Compile("text-block.zhex", source)
	if err == nil {
		t.Fatal("no diagnostic for a block beside a Bool")
	}
	if !strings.Contains(err.Error(), "text-block.zhex:3:5:") {
		t.Fatalf("diagnostic %q; want line 3 column 5, behind the closing marks", err)
	}
	report, ok := Report(err)
	if !ok || !strings.Contains(report, `"code":"operand-types"`) {
		t.Fatalf("report %q; want operand-types", report)
	}
}

func TestTextBlockDoesNotDisturbPlainStrings(t *testing.T) {
	if _, err := Compile("text-block.zhex", "print(\"\" \"\")\n"); err == nil {
		t.Fatal("adjacent empty strings were accepted")
	}
	for src, want := range map[string]string{
		"print(\"\")\n":  "\n",
		"print(\"a\")\n": "a\n",
	} {
		got, err := runTextBlock(t, src)
		if err != nil || got != want {
			t.Errorf("%q: output %q, error %v; want %q", src, got, err, want)
		}
	}
}

func TestTextBlockInDoctestIsRefused(t *testing.T) {
	source := "## Returns a block.\n## > \"\"\"\n## one\nword next(n: Int) -> Int\n    n + 1\n"
	failures := RunDoctests("text-block.zhex", source, strings.NewReader(""), &bytes.Buffer{}, nil)
	if len(failures) != 1 {
		t.Fatalf("failures %v; want one refused doctest", failures)
	}
	if !strings.Contains(failures[0].Error(), "unterminated text block") {
		t.Fatalf("failure %v; want the unterminated text block diagnostic", failures[0])
	}
}

func TestTextBlockSessionEntry(t *testing.T) {
	var out bytes.Buffer
	s := NewSession(strings.NewReader(""), &out, nil, nil)
	if _, err := s.Enter("let x = \"\"\"\nfirst\n\nlast\n\"\"\"\nprint(x)\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enter("word banner() -> String\n    \"\"\"\n    two\n    \"\"\"\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enter("print(banner())\n"); err != nil {
		t.Fatal(err)
	}
	if out.String() != "first\n\nlast\ntwo\n" {
		t.Fatalf("output %q", out.String())
	}
}

// The formatter passes a block's lines through verbatim and may move the
// whole block with its indentation, so every block's text stays the same.
func TestTextBlockFormatKeepsTheText(t *testing.T) {
	sources := []string{
		"let x = \"\"\"\nfirst\n\nlast\n\"\"\"\nprint(x)\n",
		"let x = \"\"\"\n\"\"\"\nprint(x)\n",
		"word body() -> String\n    \"\"\"\n    hi\n    \"\"\"\nprint(body())\n",
		"let x = \"\"\"  # comment on the opener\nhi\n\"\"\"\nprint(x)\n",
		"let x = \"\"\"\n  say \"\"\" in the middle stays\n\"\"\"\nprint(x)\n",
		"let x = \"\"\"\n\ttab and trailing  \n\"\"\"\nprint(x)\n",
		"word wrap(text: String) -> String\n    \"\"\"\n    <a>\n    \"\"\" + text + \"\"\"\n    </a>\n    \"\"\"\nprint(wrap(\"t\"))\n",
	}
	for _, src := range sources {
		var before bytes.Buffer
		if err := Run("text-block.zhex", src, strings.NewReader(""), &before); err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		formatted, err := Format("text-block.zhex", src)
		if err != nil {
			t.Fatalf("%q: format %v", src, err)
		}
		again, err := Format("text-block.zhex", formatted)
		if err != nil || again != formatted {
			t.Fatalf("%q: format is not idempotent: %q, %q, %v", src, formatted, again, err)
		}
		var after bytes.Buffer
		if err := Run("text-block.zhex", formatted, strings.NewReader(""), &after); err != nil {
			t.Fatalf("%q: formatted source no longer runs: %v\n%s", src, err, formatted)
		}
		if after.String() != before.String() {
			t.Fatalf("%q: formatting changed the value: %q, want %q\n%s", src, after.String(), before.String(), formatted)
		}
	}
}
