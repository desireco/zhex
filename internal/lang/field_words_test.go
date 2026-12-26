package lang

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// `_.name` is a function that reads a field (#536).
func TestFieldWords(t *testing.T) {
	source, err := os.ReadFile("../wasm/testdata/field-words.zhex")
	if err != nil {
		t.Fatal(err)
	}
	got, err := runTextBlock(t, string(source))
	want := "[\"Ada\", \"Bo\"]\n[1, 2]\n1\ntrue\n2\n1\nBo Ada\n[2]\nowner Bo\nnumber #2\nAda\n100\n[1, 1]\n"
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

// A module with a parameter without a type, written or made of `_.n`, may
// have a word that can fail: both passes of the inference see the same.
func TestFieldWordsBesideAWordThatFails(t *testing.T) {
	for _, module := range []string{
		"type T = record\n    n: Int\nword parse(raw: String) -> List<T>\n    [T(text.to-int(raw) try)]\nword sorted(ts: List<T>) -> List<T>\n    list.sort-by(ts, _.n)\n",
		"type T = record\n    n: Int\nword parse(raw: String) -> List<T>\n    [T(text.to-int(raw) try)]\nword key(t)\n    t.n\nword sorted(ts: List<T>) -> List<T>\n    list.sort-by(ts, key(_))\n",
		"type T = record\n    n: Int\nword parse(raw: String)\n    let n = text.to-int(raw) try\n    if n < 0\n        fail(\"low\", \"too low\")\n    [T(n)]\nword again(raw: String)\n    parse(raw) try\nword sorted(ts: List<T>)\n    let many = again(\"3\") catch []\n    list.sort-by(many, _.n)\n",
	} {
		resolve := func(name string) (ModuleSource, bool) {
			return ModuleSource{Path: "m.zhex", Source: module}, name == "m"
		}
		var out bytes.Buffer
		err := RunWithModules("app.zhex", "use m\nprint(list.length(m.sorted(m.parse(\"1\") catch [])))\n", strings.NewReader(""), &out, nil, nil, resolve)
		if err != nil || out.String() != "1\n" {
			t.Errorf("error %v, output %q\n%s", err, out.String(), module)
		}
	}
}

func TestFieldWordsRefused(t *testing.T) {
	const head = "type T = record\n    n: Int\n    name: String\n    items: List<Int>\nlet ts = [T(1, \"a\", [])]\n"
	const alone = "is a function and stands alone as an argument or a value"
	for _, tc := range []struct{ line, at, message, hint string }{
		{"let a = list.map(ts, _.n + 1)", "6:22", "_.n " + alone, "as in is-open(_) for _.n"},
		{"let a = list.map(ts, 1 + _.n)", "6:26", "_.n " + alone, ""},
		{"let a = list.any(ts, not _.n)", "6:26", "_.n " + alone, ""},
		{"let a = list.any(ts, _.name == \"a\")", "6:22", "_.name " + alone, ""},
		{"let a = list.map(ts, _.items[0])", "6:22", "_.items " + alone, ""},
		{"let a = list.map(ts, _.name())", "6:22", "_.name " + alone, ""},
		{"let f = _.n", "6:9", "nothing tells which type _.n reads", "as in let key: (Ticket) -> Int = _.n"},
		{"print(_.n)", "6:7", "nothing tells which type _.n reads", ""},
		{"let a = list.map(ts, _.nam)", "6:22", "type T has no field \"nam\"", "did you mean \"name\"?"},
		{"let a = list.map([1], _.n)", "6:23", "type Int has no field \"n\"", ""},
		{"print(list.length(ts |> _.n))", "6:25", "_.n is a function and not a step", "as in value.n"},
		{"let f: (T) -> String = _.n", "6:24", "String at line 6 and Int at line 6", ""},
		{"let a = _.with(n: 3)", "6:9", "with cannot be partial", ""},
		{"const c = _.n", "6:11", "a constant needs the types of _.n, and they are not written", "declare the constant's type"},
	} {
		var out bytes.Buffer
		err := Run("bad.zhex", head+tc.line+"\n", strings.NewReader(""), &out)
		if err == nil || !strings.Contains(err.Error(), "bad.zhex:"+tc.at+": ") || !strings.Contains(err.Error(), tc.message) || !strings.Contains(err.Error(), tc.hint) {
			t.Errorf("%s: wanted %q at %s, got %v", tc.line, tc.message, tc.at, err)
		}
		if err != nil && strings.Contains(err.Error(), "@") {
			t.Errorf("%s: the message shows the key: %v", tc.line, err)
		}
	}
}

// The words the parser makes are seen nowhere as words.
func TestFieldWordsStayHidden(t *testing.T) {
	source := "type T = record\n    n: Int\n\nlet ts = [T(2), T(1)]\nlet sorted = list.sort-by(ts, _.n)\nprint(list.length(sorted))\n"
	info, err := Inspect("app.zhex", source, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, symbol := range info.Symbols() {
		if strings.HasPrefix(symbol.Name, "_.") {
			t.Errorf("symbol %q", symbol.Name)
		}
	}
	for _, item := range info.CompletionsAt(6, 1, "") {
		if strings.HasPrefix(item.Label, "_.") || item.Label == "value" {
			t.Errorf("completion %q", item.Label)
		}
	}
	if hover, ok := info.HoverAt(5, 33); !ok || !strings.Contains(hover.Contents, "_.n: (T) -> Int") {
		t.Errorf("hover %+v, %v", hover, ok)
	}
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	for _, entry := range []string{"type T = record\n    n: Int", "let ts = [T(2), T(1)]", "let f: (T) -> Int = _.n", "let g: ((cols: Int, rows: Int)) -> Int = _.rows", "f(ts[0])"} {
		value, err := session.Enter(entry)
		if err != nil {
			t.Fatalf("%q: %v", entry, err)
		}
		if entry == "f(ts[0])" && value != "2" {
			t.Fatalf("value %q", value)
		}
	}
	if out.String() != "" || len(session.Words()) != 0 {
		t.Fatalf("output %q, words %q", out.String(), session.Words())
	}
}
