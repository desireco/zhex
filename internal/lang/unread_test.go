package lang

import (
	"fmt"
	"strings"
	"testing"
)

func unreadWarningsOf(t *testing.T, source string) []*diagnostic {
	t.Helper()
	p, err := Compile("app.zhex", source)
	if err != nil {
		t.Fatalf("compile failed: %v", err)
	}
	return unreadWarnings(p)
}

func warningPlaces(ds []*diagnostic) []string {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = fmt.Sprintf("%s:%d:%d: %s", d.pos.file, d.pos.line, d.pos.column, d.message)
	}
	return out
}

// The name of an argument is no read of a local with the same name, and a
// default that is left out in the middle still reads what it uses.
func TestUnreadBesideNamedArguments(t *testing.T) {
	source := "word _start() -> Int\n    3\nword add(a: Int, b: Int = _start(), c: Int = 1) -> Int\n    a + b + c\nword main() -> Unit\n    let c = 2\n    let z = 4\n    print(add(1, c: z))\n"
	got := warningPlaces(unreadWarningsOf(t, source))
	if len(got) != 1 || got[0] != "app.zhex:6:9: c is never read" {
		t.Fatalf("warnings %q", got)
	}
}

// What the hint of a record pattern says can be written as it stands.
func TestUnreadFieldHintWorks(t *testing.T) {
	source := "let size = (cols: 1, rows: 2)\nlet (cols, rows) = size\nprint(cols)\n"
	got := unreadWarningsOf(t, source)
	if len(got) != 1 || !strings.Contains(got[0].Error(), "write rows: _rows to keep the field") {
		t.Fatalf("warnings %v", got)
	}
	if left := unreadWarningsOf(t, strings.Replace(source, "(cols, rows) =", "(cols, rows: _rows) =", 1)); len(left) != 0 {
		t.Fatalf("still warned: %v", left)
	}
}

func TestUnreadNameKinds(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		want         []string
	}{
		{
			"let read",
			"let names = [\"a\", \"b\"]\nlet count = list.length(names)\nprint(count)\n",
			nil,
		},
		{
			"let unread",
			"let names = [\"a\", \"b\"]\nlet count = list.length(names)\nprint(names[0])\n",
			[]string{"app.zhex:2:5: count is never read"},
		},
		{
			"var read",
			"var total = 0\ntotal = 1\nprint(total)\n",
			nil,
		},
		{
			"var written not read",
			"var total = 0\ntotal = 1\n",
			[]string{"app.zhex:1:5: total is never read"},
		},
		{
			"var read only on an assignment right side",
			"var total = 0\ntotal = total + 1\n",
			nil,
		},
		{
			"parameter read",
			"word twice(n: Int) -> Int\n    n + n\n\nword main()\n    print(twice(3))\n",
			nil,
		},
		{
			"parameter unread",
			"word first(n: Int, extra: Int) -> Int\n    n\n\nword main()\n    print(first(1, 2))\n",
			[]string{"app.zhex:1:20: extra is never read"},
		},
		{
			"pattern name read",
			"let point = (cols: 80, rows: 24)\nlet (cols, rows) = point\nprint(cols * rows)\n",
			nil,
		},
		{
			"pattern name unread",
			"let point = (cols: 80, rows: 24)\nlet (cols, rows) = point\nprint(cols)\n",
			[]string{"app.zhex:2:12: rows is never read"},
		},
		{
			"loop name read",
			"word main()\n    for i in range(0, 3)\n        print(i)\n",
			nil,
		},
		{
			"loop name unread",
			"word main()\n    for i in range(0, 3)\n        print(\"x\")\n",
			[]string{"app.zhex:2:9: i is never read"},
		},
		{
			"loop second name unread",
			"word main()\n    let counts = {\"a\": 1}\n    for key, value in counts\n        print(key)\n",
			[]string{"app.zhex:3:14: value is never read"},
		},
		{
			"catch name read",
			"word main()\n    let n = text.to-int(\"x\") catch problem\n        console.err(error.message(problem))\n        0\n    print(n)\n",
			nil,
		},
		{
			"catch name unread",
			"word main()\n    let n = text.to-int(\"x\") catch problem\n        console.err(\"bad\")\n        0\n    print(n)\n",
			[]string{"app.zhex:2:36: problem is never read"},
		},
		{
			"private word read",
			"word _helper() -> Int\n    1\n\nword main()\n    print(_helper())\n",
			nil,
		},
		{
			"private word unread",
			"word _helper() -> Int\n    1\n\nword main()\n    print(2)\n",
			[]string{"app.zhex:1:6: _helper is never read"},
		},
		{
			"private word calls only itself",
			"word _loop() -> Int\n    _loop()\n\nword main()\n    print(2)\n",
			[]string{"app.zhex:1:6: _loop is never read"},
		},
		{
			"two private words call only each other",
			"word _ping() -> Int\n    _pong()\n\nword _pong() -> Int\n    _ping()\n\nword main()\n    print(2)\n",
			[]string{"app.zhex:1:6: _ping is never read", "app.zhex:4:6: _pong is never read"},
		},
		{
			"private const read",
			"const _limit = 10\n\nword main()\n    print(_limit)\n",
			nil,
		},
		{
			"private const unread",
			"const _limit = 10\n\nword main()\n    print(0)\n",
			[]string{"app.zhex:1:7: _limit is never read"},
		},
		{
			"private type constructed",
			"type _point = record\n    x: Int\n\nword main()\n    print(_point(1).x)\n",
			nil,
		},
		{
			"private type unread",
			"type _point = record\n    x: Int\n\nword main()\n    print(0)\n",
			[]string{"app.zhex:1:6: _point is never read"},
		},
		{
			"private type read only by an annotation",
			"type _point = record\n    x: Int\n\nword _first(p: _point) -> Int\n    p.x\n\nword main()\n    print(0)\n",
			[]string{"app.zhex:4:6: _first is never read"},
		},
		{
			"private choice read by a variant",
			"type _box = choice\n    Full(value: Int)\n    Empty\n\nword main()\n    let b = _box.Full(3)\n    match b\n        case _box.Full(value)\n            print(value)\n        case _box.Empty\n            print(0)\n",
			nil,
		},
		{
			"private choice unread",
			"type _box = choice\n    Full(value: Int)\n    Empty\n\nword main()\n    print(0)\n",
			[]string{"app.zhex:1:6: _box is never read"},
		},
		{
			"const reads const",
			"const _base = 2\nconst _twice = _base * 2\n\nword main()\n    print(_twice)\n",
			nil,
		},
		{
			"unread const still reads the const it uses",
			"const _base = 2\nconst _twice = _base * 2\n\nword main()\n    print(0)\n",
			[]string{"app.zhex:2:7: _twice is never read"},
		},
		{
			"underscore local names are not reported",
			"word keep(_ignored: Int) -> Int\n    1\n\nword main()\n    let _unused = 1\n    let point = (cols: 1, rows: 2)\n    let (cols: _cols, rows) = point\n    let n = text.to-int(\"x\") catch _problem\n        console.err(\"bad\")\n        0\n    for _i in range(0, 2)\n        print(rows + n)\n",
			nil,
		},
		{
			"public declarations, test words, and main are not reported",
			"const public-limit = 10\n\ntype PublicPoint = record\n    x: Int\n\nword public-unused() -> Int\n    1\n\nword test-something()\n    check.equal(1, 1)\n\nword main()\n    print(0)\n",
			nil,
		},
		{
			"read in a dollar text",
			"word main()\n    let name = \"world\"\n    let other = \"x\"\n    print($\"hi {name}\")\n",
			[]string{"app.zhex:3:9: other is never read"},
		},
		{
			"read in a comprehension",
			"word main()\n    let xs = [1, 2, 3]\n    let ys = [n * 2 for n in xs]\n    print(list.length(ys))\n",
			nil,
		},
		{
			"unread comprehension binding",
			"word main()\n    let xs = [1, 2, 3]\n    let ys = [0 for n in xs]\n    print(list.length(ys))\n",
			[]string{"app.zhex:3:21: n is never read"},
		},
		{
			"read in a partial",
			"word bump(n: Int, by: Int) -> Int\n    n + by\n\nword main()\n    let step = 2\n    let xs = [1, 2]\n    print(list.length(list.map(xs, bump(_, step))))\n",
			nil,
		},
		{
			"read in a defer catch handler",
			"word main()\n    let out = buffer.new()\n    defer file.delete(\"unread-defer-never-runs\") catch problem\n        console.err(error.message(problem))\n        buffer.clear(out)\n    print(\"ran\")\n",
			nil,
		},
		{
			"read in a nested pattern",
			"type _inner = choice\n    One(value: Int)\n    Zero\n\ntype _outer = choice\n    Has(inner: _inner)\n    Nothing\n\nword main()\n    let v = _outer.Has(_inner.One(2))\n    match v\n        case _outer.Has(_inner.One(value))\n            print(value)\n        case _outer.Has(_inner.Zero)\n            print(0)\n        case _outer.Nothing\n            print(1)\n",
			nil,
		},
		{
			"unread nested pattern binding",
			"type _inner = choice\n    One(value: Int)\n    Zero\n\ntype _outer = choice\n    Has(inner: _inner)\n    Nothing\n\nword main()\n    let v = _outer.Has(_inner.One(2))\n    match v\n        case _outer.Has(_inner.One(value))\n            print(\"one\")\n        case _outer.Has(_inner.Zero)\n            print(0)\n        case _outer.Nothing\n            print(1)\n",
			[]string{"app.zhex:12:36: value is never read"},
		},
		{
			"read in a parameter default",
			"word _default() -> Int\n    2\n\nword label(text: String, width: Int = _default()) -> String\n    text.pad-left(text, width)\n\nword main()\n    print(label(\"ab\"))\n",
			nil,
		},
		{
			"read from a test word",
			"word _helper() -> Int\n    1\n\nword test-helper()\n    check.equal(_helper(), 1)\n",
			nil,
		},
		{
			"read in a defer call",
			"word main()\n    let out = buffer.new()\n    defer buffer.clear(out)\n    print(\"ran\")\n",
			nil,
		},
		{
			"read by a doctest",
			"## Show one.\n## > _shown(Option.Some(\"a\"))\n## Some(a)\nword _shown(value: Option<String>) -> String\n    match value\n        case Option.Some(text)\n            text\n        case Option.None\n            \"None\"\n\nword main()\n    print(0)\n",
			nil,
		},
		{
			"doctest using private helper in one-line if or pipe",
			"## Run one.\n## > if true then _helper(1) else 0\n## 2\n## > 1 |> _helper2\n## 3\nword run() -> Int\n    1\n\nword _helper(n: Int) -> Int\n    n + 1\n\nword _helper2(n: Int) -> Int\n    n + 2\n",
			nil,
		},
		{
			"inner shadow does not read the outer name",
			"word main()\n    let n = 1\n    if true\n        let n = 2\n        print(n)\n    print(0)\n",
			[]string{"app.zhex:2:9: n is never read"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := warningPlaces(unreadWarningsOf(t, tc.source))
			if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Fatalf("warnings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

func TestUnreadModuleUse(t *testing.T) {
	module := "word greet() -> String\n    \"hi\"\n\nword _unused() -> Int\n    1\n"
	resolve := func(name string) (ModuleSource, bool) {
		if name == "helper" {
			return ModuleSource{Path: "helper.zhex", Source: module}, true
		}
		return ModuleSource{}, false
	}

	t.Run("used", func(t *testing.T) {
		p, err := CompileModules("app.zhex", "use helper\n\nword main()\n    print(helper.greet())\n", resolve)
		if err != nil {
			t.Fatalf("compile failed: %v", err)
		}
		got := warningPlaces(unreadWarnings(p))
		want := []string{"helper.zhex:4:6: _unused is never read"}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Fatalf("warnings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	})

	t.Run("unused", func(t *testing.T) {
		p, err := CompileModules("app.zhex", "use helper\n\nword main()\n    print(1)\n", resolve)
		if err != nil {
			t.Fatalf("compile failed: %v", err)
		}
		got := warningPlaces(unreadWarnings(p))
		want := []string{"app.zhex:1:1: helper is never read", "helper.zhex:4:6: _unused is never read"}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Fatalf("warnings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	})

	t.Run("another file using the module does not count", func(t *testing.T) {
		// The module is read by the entry, yet its own use of a second
		// module is still reported in the module file.
		other := "word shout() -> String\n    \"hi\"\n"
		resolve2 := func(name string) (ModuleSource, bool) {
			switch name {
			case "helper":
				return ModuleSource{Path: "helper.zhex", Source: "use other\n\nword greet() -> String\n    other.shout()\n"}, true
			case "other":
				return ModuleSource{Path: "other.zhex", Source: other}, true
			}
			return ModuleSource{}, false
		}
		p, err := CompileModules("app.zhex", "use helper\n\nword main()\n    print(helper.greet())\n", resolve2)
		if err != nil {
			t.Fatalf("compile failed: %v", err)
		}
		if got := unreadWarnings(p); len(got) != 0 {
			t.Fatalf("unexpected warnings: %v", warningPlaces(got))
		}
	})
}

func TestUnreadIgnoresStandardModules(t *testing.T) {
	p, err := Compile("app.zhex", "use std/math\n\nword main()\n    print(1)\n")
	if err != nil {
		t.Fatalf("compile failed: %v", err)
	}
	got := warningPlaces(unreadWarnings(p))
	want := []string{"app.zhex:1:1: math is never read"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("warnings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestUnreadWarningRendersAndReports(t *testing.T) {
	ds := unreadWarningsOf(t, "word main()\n    let names = [\"a\"]\n    let count = list.length(names)\n    print(names[0])\n")
	if len(ds) != 1 {
		t.Fatalf("expected 1 warning, got %v", warningPlaces(ds))
	}
	d := ds[0]
	if d.severity != "warning" || d.code != CodeUnreadName {
		t.Fatalf("severity %q code %q", d.severity, d.code)
	}
	got := d.Error()
	if !strings.HasPrefix(got, "app.zhex:3:9: warning: count is never read\n") {
		t.Fatalf("first line: %q", got)
	}
	if !strings.Contains(got, "\n        let count = list.length(names)\n") || !strings.Contains(got, "\n            ^^^^^\n") {
		t.Fatalf("excerpt or caret: %q", got)
	}
	if !strings.Contains(got, "\nhint: remove it, or begin its name with _ to keep it\n") {
		t.Fatalf("hint: %q", got)
	}
	report, ok := Report(d)
	if !ok {
		t.Fatal("Report rejected the warning")
	}
	for _, want := range []string{
		`"code":"unread-name"`,
		`"severity":"warning"`,
		`"file":"app.zhex"`,
		`"line":3`,
		`"column":9`,
		`"message":"count is never read"`,
		`"span_start_column":9`,
		`"span_end_column":14`,
		`#unread-name`,
	} {
		if !strings.Contains(report, want) {
			t.Fatalf("report missing %s: %s", want, report)
		}
	}
}

// A warning is not an error: the program still runs, and Run reports no
// failure for it.
func TestUnreadWarningDoesNotFailRun(t *testing.T) {
	var out strings.Builder
	if err := Run("app.zhex", "let unused = 1\nprint(2)\n", strings.NewReader(""), &out); err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if out.String() != "2\n" {
		t.Fatalf("output %q", out.String())
	}
}

func TestUnreadWarningsSortedByPlace(t *testing.T) {
	ds := unreadWarningsOf(t, "let b = 1\nlet a = 2\nprint(0)\n")
	got := warningPlaces(ds)
	want := []string{"app.zhex:1:5: b is never read", "app.zhex:2:5: a is never read"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("warnings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A module or a private type that stands only in types is read: the checker
// puts the type itself in their place, and nothing else would tell.
func TestUnreadKnowsNamesInTypes(t *testing.T) {
	lib := "type Project = record\n    n: Int\n"
	resolve := func(name string) (ModuleSource, bool) {
		if name == "a-lib" {
			return ModuleSource{Path: "a-lib.zhex", Source: lib}, true
		}
		return ModuleSource{}, false
	}
	for name, source := range map[string]string{
		"parameter":     "use a-lib\nword f(p: a-lib.Project) -> Int\n    p.n\n",
		"in a list":     "use a-lib\nword f(ps: List<a-lib.Project>) -> Int\n    list.length(ps)\n",
		"local":         "use a-lib\nword f() -> Bool\n    let x: Option<a-lib.Project> = Option.None\n    x == Option.None\n",
		"record field":  "use a-lib\ntype Box = record\n    p: a-lib.Project\n",
		"function type": "use a-lib\nword f(g: (a-lib.Project) -> Int, p: a-lib.Project) -> Int\n    g(p)\n",
		"private alias": "type _Names = List<String>\nword f(x: _Names) -> Int\n    list.length(x)\n",
	} {
		p, err := CompileModules("app.zhex", source, resolve)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for _, w := range unreadWarnings(p) {
			t.Errorf("%s: %v", name, w)
		}
	}
	p, err := CompileModules("app.zhex", "use a-lib\nword f() -> Int\n    1\n", resolve)
	if err != nil || len(unreadWarnings(p)) != 1 {
		t.Fatalf("an unread module: %v", err)
	}
}
