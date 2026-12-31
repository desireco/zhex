package lang

import (
	"strings"
	"testing"
)

var needsModules = map[string]string{
	"store":  "word load(path: String) -> String\n    _open(path) try\nword _open(path: String) -> String\n    file.read(path) try\nword base(path: String) -> String\n    file.base(path)\n",
	"honest": "needs nothing\nword stamp() -> Instant\n    instant.now()\n",
	"wide":   "needs file, clock\nword stamp() -> Instant\n    instant.now()\n",
	"rows":   "type Row = record\n    a: Int\n    at: Instant = instant.now()\n    b: Int = 0\nword count(a: Int, at: Instant = instant.now(), b: Int = 0) -> Int\n    a + b\n",
}

func compileWithNeeds(source string) (*Program, error) {
	return CompileModules("main.zhex", source, func(name string) (ModuleSource, bool) {
		text, ok := needsModules[name]
		return ModuleSource{Path: name + ".zhex", Source: text}, ok
	})
}

func TestNeedsLine(t *testing.T) {
	for _, test := range []struct{ title, source, want string }{
		{"names what is needed", "needs clock, console\nprint(value.show(instant.now()))\n", ""},
		{"nothing", "needs nothing\nword f() -> Int\n    1\n", ""},
		{"after the uses and a comment", "# Notes.\nuse store\n\nneeds file\nuse std/math\nword f() -> String\n    store.load(\"a\") try\nword g() -> Int\n    math.max(1, 2)\n", ""},
		{"the last line without a newline", "needs nothing", ""},
		{"a pure word of a module that reaches", "use store\nneeds nothing\nword f() -> String\n    store.base(\"a\")\n", ""},
		{"a wide module, used by a file without a line", "use wide\nlet at = wide.stamp()\nprint(value.show(at))\n", ""},

		{"too much, in a word", "needs file\nword f()\n    print(\"a\")\n",
			"main.zhex:3:5: print needs console, and this file says needs file|hint: take this out of the file, or write needs file, console at its top"},
		{"too much, at the top level", "needs nothing\nprint(\"a\")\n",
			"main.zhex:2:1: print needs console, and this file says needs nothing|write needs console at its top"},
		{"too much, in a default", "needs nothing\nword f(at: Instant = instant.now()) -> Instant\n    at\n", "main.zhex:2:22: instant.now needs clock"},
		{"too much, in the default of a field", "needs nothing\ntype Row = record\n    at: Instant = instant.now()\n", "main.zhex:3:19: instant.now needs clock"},
		{"too much, in a constant", "needs nothing\nconst op = random.uuid\n", "main.zhex:2:12: random.uuid needs random"},
		{"through a module", "use store\nneeds clock\nword f() -> String\n    store.load(\"a\") try\n",
			"main.zhex:4:5: store.load needs file (store.load → store._open → file.read), and this file says needs clock"},
		{"a skipped default of a module's word", "needs nothing\nuse rows\n\n\n\nword f() -> Int\n    rows.count(1, b: 2)\n", "main.zhex:7:5: rows.count needs clock (rows.count → instant.now)"},
		{"a skipped default of a module's field", "needs nothing\nuse rows\n\n\n\nword f() -> rows.Row\n    rows.Row(1, b: 2)\n", "main.zhex:7:5: rows.Row needs clock (rows.Row → instant.now)"},
		{"a module's defaults, all given", "needs nothing\nuse rows\nword f(at: Instant) -> Int\n    rows.Row(1, at).b + rows.count(1, at)\n", ""},
		{"the place itself, not who calls it", "needs nothing\nword f()\n    g()\nword g()\n    print(1)\n", "main.zhex:5:5: print needs console, and"},
		{"the first of two places", "needs nothing\nword f()\n    print(1)\n    console.err(\"a\")\nlet at = instant.now()\nprint(value.show(at))\n", "main.zhex:3:5: print needs console, and this file says needs nothing|write needs console, clock at its top"},
		{"a module's own line", "use honest\nprint(value.show(honest.stamp()))\n", "honest.zhex:3:5: instant.now needs clock, and this file says needs nothing"},

		{"no such service", "needs network\n", "main.zhex:1:7: network is no service|the services are file, net"},
		{"a misspelled service", "needs file, clok\n", "main.zhex:1:13: clok is no service|did you mean \"clock\""},
		{"twice in the line", "needs file, file\n", "main.zhex:1:13: file stands twice"},
		{"nothing and a service", "needs nothing, file\n", "main.zhex:1:1: needs nothing stands alone"},
		{"two lines", "needs file\nneeds net\n", "main.zhex:2:1: a file has one needs line"},
		{"a comma at the end", "needs file,\n", "main.zhex:1:12: expected name"},
		{"below a word", "word f() -> Int\n    1\n\nneeds nothing\n", "main.zhex:4:1: the needs line stands at the top of a file"},

		{"a word named needs", "word needs(file: Int)\n    print(file)\nlet file = 1\nneeds file\n", ""},
		{"a local name", "let needs = 1\nprint(needs)\n", ""},
		{"a field and a parameter", "type Row = record\n    needs: Int\nword f(needs: Int) -> Row\n    Row(needs)\n", ""},
	} {
		t.Run(test.title, func(t *testing.T) {
			_, err := compileWithNeeds(test.source)
			if test.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil {
				t.Fatal("no error")
			}
			for _, part := range strings.Split(test.want, "|") {
				if !strings.Contains(err.Error(), part) {
					t.Fatalf("got %s\nwant %q", err, part)
				}
			}
		})
	}
}

func TestUnneededService(t *testing.T) {
	p, err := compileWithNeeds("use wide\nneeds file, net, clock\nword f() -> Instant\n    wide.stamp()\nprint(file.exists(\"a\") catch false)\n")
	if err == nil || !strings.Contains(err.Error(), "print needs console") {
		t.Fatalf("got %v", err)
	}
	p, err = compileWithNeeds("use wide\nneeds file, net, clock\nword f() -> Instant\n    wide.stamp()\n")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, warning := range UnreadWarnings(p) {
		info, _ := UnwrapDiagnostic(warning)
		got = append(got, info.File+" "+string(info.Code)+" "+info.Message+" | "+info.Hint)
	}
	want := "main.zhex unneeded-service nothing in this file needs file | write needs clock\n" +
		"main.zhex unneeded-service nothing in this file needs net | write needs clock\n" +
		"wide.zhex unneeded-service nothing in this file needs file | write needs clock"
	if strings.Join(got, "\n") != want {
		t.Fatalf("got\n%s", strings.Join(got, "\n"))
	}
}

func TestLimitFromOutside(t *testing.T) {
	p, err := compileWithNeeds("use store\nprint(store.load(\"a\") try)\n")
	if err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]string{
		"file,console": "",
		"file":         "main.zhex:2:1: print needs console, and this run allows file\n",
		"nothing":      "this run allows nothing\n",
	} {
		allowed, err := ParseServices(text)
		if err != nil {
			t.Fatal(err)
		}
		if err = WithinNeeds(p, allowed); want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "allow it with --needs=file,console")) {
			t.Fatalf("%s: got %v", text, err)
		}
	}
	for _, text := range []string{"", "disk", "file, net", "file,nothing"} {
		if _, err := ParseServices(text); err == nil {
			t.Fatalf("%q was taken", text)
		}
	}
}

func TestReplHasNoNeedsLine(t *testing.T) {
	s := NewSession(strings.NewReader(""), &strings.Builder{}, nil, nil)
	if _, err := s.Enter("needs file\n"); err == nil || !strings.Contains(err.Error(), "a needs line belongs to a file") {
		t.Fatalf("got %v", err)
	}
}

func TestNeedsLineIsFormatted(t *testing.T) {
	got, err := Format("main.zhex", "needs   file ,clock\nword f() -> Int\n    1\n")
	if err != nil || !strings.HasPrefix(got, "needs file, clock\n") {
		t.Fatalf("%q %v", got, err)
	}
}

func TestNeedsLineCompletes(t *testing.T) {
	info, _ := Inspect("main.zhex", "needs c\n", nil)
	var labels []string
	for _, item := range info.CompletionsAt(1, 8, "c") {
		labels = append(labels, item.Label)
	}
	if strings.Join(labels, " ") != "console clock" {
		t.Fatalf("%q", labels)
	}
}

func TestNeedsCountsJSONDecodeRecordDefaults(t *testing.T) {
	resolve := mapResolver(map[string]string{
		"ev.zhex": "type Event = record\n    name: String\n    stamp: String = instant.to-string(instant.now())\n",
	})
	source := "needs nothing\nuse ev\nword parse(raw: String) -> List<ev.Event>\n    let empty: List<ev.Event> = []\n    json.decode(raw, empty) try\n"
	_, err := CompileModules("main.zhex", source, resolve)
	if err == nil {
		t.Fatal("expected needs-limit error when json.decode evaluates record default needing clock")
	}
	if d, ok := err.(*diagnostic); !ok || d.code != CodeNeedsLimit {
		t.Fatalf("got %v, want %s", err, CodeNeedsLimit)
	}
}
