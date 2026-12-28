package lang

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// Every host word is in a service or marked as pure, never both, and no list
// names a word that is gone.
func TestEveryHostWordHasServicesOrIsPure(t *testing.T) {
	for _, name := range hostWords {
		namespace, _, dotted := strings.Cut(name, ".")
		pure := slices.Contains(pureHostWords, name) || dotted && slices.Contains(pureNamespaces, namespace)
		if reaches := hostServices[name] != nil; reaches == pure {
			t.Errorf("%s: put it in hostServices, with what it reaches outside the program, or in pureHostWords", name)
		}
	}
	for name, needs := range hostServices {
		if !HostWord(name) {
			t.Errorf("hostServices names %s, which is no host word", name)
		}
		for _, service := range needs {
			if !slices.Contains(services, service) {
				t.Errorf("%s: %q is no service", name, service)
			}
		}
	}
	for _, name := range pureHostWords {
		if !HostWord(name) {
			t.Errorf("pureHostWords names %s, which is no host word", name)
		}
	}
}

func checkedNeeds(t *testing.T, source string, modules map[string]string) map[string]string {
	t.Helper()
	p, err := CompileModules("main.zhex", source, func(name string) (ModuleSource, bool) {
		text, ok := modules[name]
		return ModuleSource{Path: name + ".zhex", Source: text}, ok
	})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{"(file)": strings.Join(needsOf(p.fileNodes()...), " ")}
	for _, w := range p.words {
		out[w.name] = strings.Join(needsOf(wordNodes(w)...), " ")
	}
	return out
}

func TestNeedsOfWords(t *testing.T) {
	modules := map[string]string{
		"store": `const place = "a.txt"
const reader = file.read
type Source = record
    read: (String) -> Result<String, Error> = file.read
word load() -> String
    file.read(place) try
word name() -> String
    file.base(place)
word stamp() -> Instant
    instant.now()
`,
		"deep": "use store\nword both() -> String\n    print(value.show(store.stamp()))\n    store.load() try\n",
	}
	for _, test := range []struct{ title, body, want string }{
		{"nothing", "word f(a: Int) -> Int\n    a + 1\n", ""},
		{"a pure word of a namespace that reaches", "word f() -> String\n    file.join(\"a\", \"b\")\n", ""},
		{"its own body", "word f()\n    print(value.show(instant.now()))\n", "console clock"},
		{"env.load reads a file too", "word f()\n    env.load() try\n", "file env"},
		{"another word", "word g() -> Instant\n    instant.now()\nword f() -> Instant\n    g()\n", "clock"},
		{"a later word", "word f() -> Instant\n    g()\nword g() -> Instant\n    instant.now()\n", "clock"},
		{"itself", "word f(n: Int) -> Int\n    if n == 0\n        print(n)\n        return 0\n    f(n - 1)\n", "console"},
		{"two that call each other", "word f(n: Int) -> Int\n    if n == 0\n        return 0\n    g(n - 1)\nword g(n: Int) -> Int\n    print(n)\n    f(n)\n", "console"},
		{"a module", "use store\nword f() -> String\n    store.load() try\n", "file"},
		{"a pure word of a module that reaches", "use store\nword f() -> String\n    store.name()\n", ""},
		{"a module's module", "use deep\nword f() -> String\n    deep.both() try\n", "file console clock"},
		{"a standard module", "use std/http\nword f() -> String\n    let response = http.fetch(http.Request(\"u\")) try\n    http.body-text(response.body) try\n", "net"},
		{"a passed word", "word show-it(n: Int)\n    print(n)\nword f(ns: List<Int>)\n    for unit in ns\n        run(show-it)\nword run(job: (Int) -> Unit)\n    job(1)\n", "console"},
		{"a parameter that is called", "word f(job: (Int) -> Unit)\n    job(1)\n", ""},
		{"a passed host word", "word f(paths: List<String>) -> List<String>\n    list.try-map(paths, file.read) try\n", "file"},
		{"a partial of a host word", "word f() -> (String) -> Result<Unit, Error>\n    file.write(\"x\", _)\n", "file"},
		{"a partial of a word", "word g(a: Int, b: Int)\n    print(a + b)\nword f() -> (Int) -> Unit\n    g(1, _)\n", "console"},
		{"a flow", "word f(path: String) -> String\n    path |> file.read try |> text.upper\n", "file"},
		{"a flow with a namespace", "word f(path: String) -> Bool\n    file.exists(path) try\n", "file"},
		{"a default", "word f(at: Instant = instant.now()) -> String\n    instant.to-string(at)\n", "clock"},
		{"a constant that holds a word", "const op = file.read\nword f() -> String\n    op(\"a\") try\n", "file"},
		{"a constant of a module", "use store\nword f() -> String\n    store.reader(\"a\") try\n", "file"},
		{"a plain constant of a module", "use store\nword f() -> String\n    store.place\n", ""},
		{"the default of a field", "use store\nword f() -> String\n    let source = store.Source()\n    source.read(\"a\") try\n", "file"},
		{"a default that is given", "word g(a: Int, at: Instant = instant.now(), b: Int = 0) -> Int\n    a + b\nword f(at: Instant) -> Int\n    g(1, at)\n", ""},
		{"a default that is skipped by name", "word g(a: Int, at: Instant = instant.now(), b: Int = 0) -> Int\n    a + b\nword f() -> Int\n    g(1, b: 2)\n", "clock"},
		{"a default given in a flow", "word g(a: Int, at: Instant = instant.now()) -> Int\n    a\nword f(at: Instant) -> Int\n    1 |> g(at)\n", ""},
		{"a default given in a partial", "word g(a: Int, at: Instant = instant.now()) -> Int\n    a\nword f(at: Instant) -> List<Int>\n    list.map([1], g(_, at))\n", ""},
		{"a default behind a bare name", "word g(a: Int, at: Instant = instant.now()) -> Int\n    a\nword f() -> List<Int>\n    list.map([1], g)\n", "clock"},
		{"the default of a field that is given", "type Row = record\n    a: Int\n    at: Instant = instant.now()\nword f(at: Instant) -> Row\n    Row(1, at)\n", ""},
		{"a loop over a file", "word f(path: String)\n    for line in file.stream(path)\n        pass\n", "file"},
		{"a loop over the input", "word f()\n    for line in console.lines()\n        pass\n", "console"},
		{"a condition", "word f() -> Int\n    if env.get(\"A\") is Option.Some(a) and a == \"b\"\n        return 1\n    0\n", "env"},
		{"an arm and a handler", "word f(n: Int) -> String\n    match n\n        case 1\n            random.uuid() catch \"\"\n        case _\n            text.to-int(\"a\") catch problem\n                console.err(error.message(problem))\n                0\n            \"\"\n", "console random"},
		{"a collect", "word f(names: List<String>) -> List<String>\n    collect\n        for name in names\n            if (file.exists(name) catch false)\n                name\n", "file"},
		{"a comprehension", "word f(names: List<String>) -> List<Bool>\n    [terminal.stdin-is-tty() for name in names]\n", "terminal"},
		{"a one-line if", "word f(a: Bool) -> Instant\n    if a then instant.now() else instant.now()\n", "clock"},
		{"a text with values", "word f() -> String\n    $\"at {if terminal.stdin-is-tty() then \"a\" else \"b\"}\"\n", "terminal"},
		{"a defer", "word f(path: String)\n    defer file.delete(path) catch problem\n        pass\n", "file"},
		{"a local name like a namespace", "word f() -> Int\n    let run = (now: 1, then-some: 2)\n    run.now\n", ""},
	} {
		t.Run(test.title, func(t *testing.T) {
			if got := checkedNeeds(t, test.body, modules)["f"]; got != test.want {
				t.Fatalf("needs %q, want %q", got, test.want)
			}
		})
	}
}

func TestNeedsOfAFile(t *testing.T) {
	source := `const op = random.uuid
type Row = record
    at: Instant = instant.now()
word _setup()
    console.err("a")
word quiet() -> Int
    1
env.load() try
`
	needs := checkedNeeds(t, source, nil)
	if fmt.Sprint(needs["_setup"], "|", needs["quiet"], "|", needs["(file)"]) != "console||file env console clock random" {
		t.Fatalf("%q", needs)
	}
}

func TestHoverAndWordsShowNeeds(t *testing.T) {
	source := "## Reads it.\nword load(path: String) -> String\n    file.read(path) try\nword pure() -> Int\n    1\n"
	info, err := Inspect("main.zhex", source, nil)
	if err != nil {
		t.Fatal(err)
	}
	hover, _ := info.HoverAt(2, 7)
	if want := "```zhex\nword load(path: String) -> Result<String, Error>\n```\n\n`needs file`\n\nReads it."; hover.Contents != want {
		t.Fatalf("hover %q", hover.Contents)
	}
	if hover, _ := info.HoverAt(4, 7); strings.Contains(hover.Contents, "needs") {
		t.Fatalf("hover %q", hover.Contents)
	}

	s := NewSession(strings.NewReader(""), &strings.Builder{}, nil, nil)
	if _, err := s.Enter(source); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(s.Words(), "|"); got != "load(path: String) -> Result<String, Error>\n    needs file\n    Reads it.|pure() -> Int" {
		t.Fatalf("words %q", got)
	}
}

// The page about words lists every service with its words.
func TestServicesTableMatchesThePage(t *testing.T) {
	page, err := os.ReadFile("../../site/src/content/docs/words-and-flows.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, service := range services {
		var words []string
		for name, needs := range hostServices {
			if slices.Contains(needs, service) {
				words = append(words, "`"+name+"`")
			}
		}
		slices.Sort(words)
		if row := fmt.Sprintf("| `%s` | %s |\n", service, strings.Join(words, ", ")); !strings.Contains(string(page), row) {
			t.Errorf("words-and-flows.md misses this row:\n%s", row)
		}
	}
}

func TestDocShowsWhatAConstantNeeds(t *testing.T) {
	text, _, err := DocMarkdown("m.zhex", "const stamp = instant.now\nconst size = 1\n", nil)
	if err != nil || strings.Count(text, "`needs clock`") != 2 {
		t.Fatalf("error %v, want the line under the title and under the constant:\n%s", err, text)
	}
}

// The word went with #313; a call of it is an unknown word like any other.
func TestReporterWordIsUnknown(t *testing.T) {
	_, err := CompileModules("a.zhex", "word r(p: Error) -> Unit\n    print(error.message(p))\nerror.set-reporter(r)\n", nil)
	if err == nil || !strings.Contains(err.Error(), `unknown word "error.set-reporter"`) {
		t.Fatalf("got %v", err)
	}
}
