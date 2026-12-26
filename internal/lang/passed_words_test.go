package lang

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// A word's bare name stands for the word where a value is passed on (#538, #539).
func TestPassedWords(t *testing.T) {
	source, err := os.ReadFile("../wasm/testdata/passed-words.zhex")
	if err != nil {
		t.Fatal(err)
	}
	got, err := runTextBlock(t, string(source))
	want := "hello\nhello\nhello\nhello\n16\n0\n[2, 4]\n[\"C!\"]\nab\n0\n8\n17\nhello\nhello\n7\nX\n6\n1\nhello\nwait\n10\nhello\n"
	if err != nil || got != want {
		t.Fatalf("error %v, output %q", err, got)
	}
	if formatted, err := FormatSource(string(source)); err != nil || formatted != string(source) {
		t.Fatalf("error %v, formatted %q", err, formatted)
	}
	if warnings := unreadWarningsOf(t, string(source)); len(warnings) != 0 {
		t.Fatalf("warnings %v", warnings)
	}
}

const passedHead = "word hello()\n    print(\"hi\")\n\nword double(n: Int) -> Int\n    n * 2\n\nword call-it(f: () -> Unit)\n    f()\n\n"

func TestPassedWordsPlaces(t *testing.T) {
	for _, tc := range []struct{ line, want string }{
		{"let p = (run: double, n: 1)\nlet r = p.run\nprint(r(4))", "8\n"},
		{"let m: Map<String, (Int) -> Int> = {\"a\": double}\nlet r = m[\"a\"] catch double(_)\nprint(r(4))", "8\n"},
		{"for f in [double for _n in [1]]\n    print(f(9))", "18\n"},
		{"let u = collect\n    double\nprint(list.length(u))", "1\n"},
		{"var h: (Int) -> Int = double\nh = int.popcount\nprint(h(7))", "3\n"},
		{"print(value.show(list.map([[1], [1, 2]], list.length)))", "[1, 2]\n"},
		{"match Option.Some(double)\n    case Option.Some(f)\n        print(f(1))\n    case Option.None\n        pass", "2\n"},
		{"print(list.zip-with([\"a\"], [3], text.pad-left)[0])", "  a\n"},
		{"print(list.sort-with([1, 2], int.or)[0])", "1\n"},
		{"let counts = [console.args-count]\nlet count = counts[0]\nprint(count())", "0\n"},
		{"defer call-it(hello)\nprint(\"first\")", "first\nhi\n"},
		// A local name wins over a word of the same name.
		{"word f(double: Int)\n    print(double)\nf(3)", "3\n"},
		{"word g(double: (Int) -> Int) -> List<Int>\n    list.map([1], double)\nprint(g(int.popcount)[0])", "1\n"},
		// A String called text has no field, so text.trim is the word.
		{"word trims(text: String) -> List<String>\n    text.split(text, \",\") |> list.map(text.trim)\nprint(trims(\" a\")[0])", "a\n"},
		{"type T = record\n    trim: (String) -> String\nword own(text: T) -> List<String>\n    list.map([\"a\"], text.trim)\nprint(own(T(text.upper))[0])", "A\n"},
		// Where nothing is passed on, the bare name calls, as before.
		{"hello\nlet h = hello\ncall-it(hello)", "hi\nhi\nhi\n"},
		// A word that gives a word is called where that word is asked for.
		{"word later() -> () -> Unit\n    hello\nlet f: () -> Unit = later\nf()", "hi\n"},
		{"word later()\n    double(_)\nlet f: (Int) -> Int = later\nprint(f(2))", "4\n"},
		// A word that can fail fails when it is called, not when it is passed.
		{"word risky(s: String) -> Int\n    text.to-int(s) try\nword safe(f: (String) -> Result<Int, Error>) -> Int\n    f(\"x\") catch 5\nprint(safe(risky) + safe(text.to-int))", "10\n"},
	} {
		var out bytes.Buffer
		err := Run("ok.zhex", passedHead+tc.line+"\n", strings.NewReader(""), &out)
		if err != nil || out.String() != tc.want {
			t.Errorf("%s\nerror %v, output %q", tc.line, err, out.String())
		}
	}
}

func TestPassedWordsRefused(t *testing.T) {
	const kept = "a bare name in a binding calls the word; write double(_) to keep the word itself"
	for _, tc := range []struct{ line, at, message, hint string }{
		{"let f = double", "10:9", "double requires 1 argument, found 0", kept},
		{"let f = text.replace", "10:9", "text.replace requires 3 arguments, found 0", "write text.replace(_, _, _) to keep"},
		{"print(double)", "10:7", "double is a word, and a value of type String belongs here", "call double(...)"},
		{"print(hello)", "10:7", "hello is a word, and a value of type String belongs here", "call hello()"},
		{"print(text.upper(hello))", "10:18", "hello is a word, and a value of type String belongs here", "call hello()"},
		{"print(1 + double)", "10:11", "double is a word, and a value belongs here", "call double(...), or write double(_) for the word itself"},
		{"let e = [list.length]", "10:10", "nothing tells which types list.length takes here", "let f: (List<Int>) -> Int = list.length"},
		{"print(list.length(list.map([1], range)))", "10:33", "range cannot be passed on as a value", "write a word that calls range"},
		{"print(list.length(list.map([1], fail)))", "10:33", "fail cannot be passed on as a value", ""},
		{"print(list.length(list.map([1], dooble)))", "10:33", "unknown name \"dooble\"", "did you mean \"double\"?"},
		{"let text = \"a\"\nlet n = list.map([text], text.trim)", "11:26", "type String has no field \"trim\"", "text is a local name here; write text.trim(_) for the word"},
		{"let g: (Int) -> Int = hello", "10:1", "() -> Unit at line 10 and (Int) -> Int", ""},
		{"call-it(double)", "10:1", "(Int) -> Int", ""},
	} {
		var out bytes.Buffer
		err := Run("bad.zhex", passedHead+tc.line+"\n", strings.NewReader(""), &out)
		if err == nil || !strings.Contains(err.Error(), "bad.zhex:"+tc.at+": ") || !strings.Contains(err.Error(), tc.message) || !strings.Contains(err.Error(), tc.hint) {
			t.Errorf("%s: wanted %q at %s, got %v", tc.line, tc.message, tc.at, err)
		}
	}
}

func TestPassedWordsOfModules(t *testing.T) {
	const module = "word shout(s: String) -> String\n    text.upper(s)\n\nword _half(n: Int) -> Int\n    n / 2\n\nword each(f, xs: List<Int>)\n    for x in xs\n        f(x)\n\nword halves(xs: List<Int>, f: (Int) -> Int = _half) -> List<Int>\n    list.map(xs, f)\n"
	run := func(source string) (string, error) {
		resolve := func(name string) (ModuleSource, bool) {
			return ModuleSource{Path: "m.zhex", Source: module}, name == "m"
		}
		var out bytes.Buffer
		err := RunWithModules("app.zhex", source, strings.NewReader(""), &out, nil, nil, resolve)
		return out.String(), err
	}
	got, err := run("use m\nword show(n: Int)\n    print(n)\nprint(list.map([\"a\"], m.shout)[0])\nm.each(show, m.halves([4, 6]))\n")
	if err != nil || got != "A\n2\n3\n" {
		t.Errorf("error %v, output %q", err, got)
	}
	if _, err := run("use m\nlet x = list.map([1], m._half)\n"); err == nil || !strings.Contains(err.Error(), "\"_half\" is private to module \"m\"") {
		t.Errorf("error %v", err)
	}
}

func TestPassedWordsInTools(t *testing.T) {
	info, err := Inspect("app.zhex", passedHead+"call-it(hello)\n", nil)
	if err != nil {
		t.Fatal(err)
	}
	if hover, ok := info.HoverAt(10, 10); !ok || !strings.Contains(hover.Contents, "hello()") {
		t.Errorf("hover %+v, %v", hover, ok)
	}
	if at, ok := info.DefinitionAt(10, 10); !ok || at.Line != 1 {
		t.Errorf("definition %+v, %v", at, ok)
	}
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	for _, entry := range []struct{ source, want string }{
		{"word hi()\n    print(\"hi\")", ""}, {"word two(f: () -> Unit)\n    f()\n    f()", ""}, {"two(hi)", ""},
		{"word go()\n    two(hi)", ""}, {"go()", ""}, {"let k: () -> Unit = hi", ""}, {"k()", ""},
	} {
		if value, err := session.Enter(entry.source); err != nil || value != entry.want {
			t.Fatalf("%q: %q, %v", entry.source, value, err)
		}
	}
	if out.String() != "hi\nhi\nhi\nhi\nhi\n" {
		t.Fatalf("output %q", out.String())
	}
}
