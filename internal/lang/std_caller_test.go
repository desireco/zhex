package lang

import (
	"bytes"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"testing"

	"zhex/internal/zhexrt"
)

// callerStd is a small fake standard library whose words fail on purpose, so
// each shape of failure is pinned without a host (#401).
var callerStd = map[string]string{
	"boom": `word div(a: Int) -> Int
    1 / a

word make() -> Result<Int, Error>
    err(error.new("boom", "made in the module"))

word each(f: (Int) -> Int) -> Int
    f(0)

word deep(n: Int) -> Int
    if n == 0
        1 / n
    else
        deep(n - 1)

word wrapped() -> Result<Int, Error>
    let n = boom-inner() catch problem
        return err(error.wrap("boom-outer", "outer context", problem))
    ok(n)

word boom-inner() -> Result<Int, Error>
    err(error.new("boom-inner", "inner failure"))
`,
	"outer": `use std/boom

word go() -> Int
    boom.div(0)
`,
}

// calledFrom is the block the report adds: the caller's position, its line,
// and a caret under the call.
func calledFrom(file string, line, column int, sourceLine string) string {
	return "\ncalled from " + file + ":" + strconv.Itoa(line) + ":" + strconv.Itoa(column) + "\n    " + sourceLine + "\n    " + strings.Repeat(" ", column-1) + "^"
}

func callerRun(t *testing.T, source string, modules map[string]string) string {
	t.Helper()
	err := RunWithModules("main.zhex", source, strings.NewReader(""), io.Discard, nil, nil, callerResolver(modules))
	if err == nil {
		t.Fatalf("expected a failure:\n%s", source)
	}
	return err.Error()
}

func callerResolver(modules map[string]string) func(string) (ModuleSource, bool) {
	return func(name string) (ModuleSource, bool) {
		source, ok := modules[name]
		return ModuleSource{Path: name + ".zhex", Source: source}, ok
	}
}

func TestStandardModuleErrorsNameTheCaller(t *testing.T) {
	withStdFS(t, callerStd)
	cases := []struct {
		name, source string
		modules      map[string]string
		top          string // first line
		called       string // "" when nothing is added
	}{
		{name: "hard", source: "use std/boom\nprint(boom.div(0))\n",
			top: "std/boom.zhex:2:7: ", called: calledFrom("main.zhex", 2, 7, "print(boom.div(0))")},
		{name: "result", source: "use std/boom\nlet n = boom.make() try\nprint(n)\n",
			top: "std/boom.zhex:5:9: made in the module", called: calledFrom("main.zhex", 2, 9, "let n = boom.make() try")},
		{name: "handled later", source: "use std/boom\nlet first = boom.make()\nlet n = first try\nprint(n)\n",
			top: "std/boom.zhex:5:9: ", called: calledFrom("main.zhex", 2, 13, "let first = boom.make()")},
		{name: "stored and rethrown", source: "use std/boom\n\nword again(p: Error) -> Result<Int, Error>\n    err(p)\n\nvar kept: List<Error> = []\nlet a = boom.make() catch p\n    list.append(kept, p)\n    0\nlet b = again(kept[0]) try\nprint(a + b)\n",
			top: "std/boom.zhex:5:9: ", called: calledFrom("main.zhex", 7, 9, "let a = boom.make() catch p")},
		{name: "first caller wins", source: "use std/boom\n\nword inner() -> Int\n    boom.div(0)\n\nword outer() -> Int\n    inner()\n\nprint(outer())\n",
			top: "std/boom.zhex:2:7: ", called: calledFrom("main.zhex", 4, 5, "    boom.div(0)")},
		{name: "sibling module", source: "use helper\nprint(helper.go())\n",
			modules: map[string]string{"helper": "use std/boom\n\nword go() -> Int\n    boom.div(0)\n"},
			top:     "std/boom.zhex:2:7: ", called: calledFrom("helper.zhex", 4, 5, "    boom.div(0)")},
		{name: "module calling a module", source: "use std/outer\nprint(outer.go())\n",
			top: "std/boom.zhex:2:7: ", called: calledFrom("main.zhex", 2, 7, "print(outer.go())")},
		{name: "partial", source: "use std/boom\nlet f = boom.div(_)\nprint(f(0))\n",
			top: "std/boom.zhex:2:7: ", called: calledFrom("main.zhex", 3, 7, "print(f(0))")},
		{name: "callback of a built-in", source: "use std/boom\nlet xs = list.map([0], boom.div(_))\nprint(list.length(xs))\n",
			top: "std/boom.zhex:2:7: ", called: calledFrom("main.zhex", 2, 10, "let xs = list.map([0], boom.div(_))")},
		{name: "partial passed to a module", source: "use std/boom\nprint(boom.each(boom.div(_)))\n",
			top: "std/boom.zhex:2:7: ", called: calledFrom("main.zhex", 2, 7, "print(boom.each(boom.div(_)))")},
		{name: "user callback fails", source: "use std/boom\n\nword bad(n: Int) -> Int\n    1 / n\n\nprint(boom.each(bad(_)))\n",
			top: "main.zhex:4:7: "},
		{name: "user callback calls a module", source: "use std/boom\n\nword bad(n: Int) -> Int\n    boom.div(n)\n\nprint(boom.each(bad(_)))\n",
			top: "std/boom.zhex:2:7: ", called: calledFrom("main.zhex", 4, 5, "    boom.div(n)")},
		{name: "flow step", source: "use std/boom\nlet n = flow 0\n    boom.div\nprint(n)\n",
			top: "std/boom.zhex:2:7: ", called: calledFrom("main.zhex", 3, 5, "    boom.div")},
		{name: "defer", source: "use std/boom\n\nword go() -> Unit\n    defer boom.div(0)\n    print(\"body\")\n\ngo()\n",
			top: "std/boom.zhex:2:7: ", called: calledFrom("main.zhex", 4, 11, "    defer boom.div(0)")},
		{name: "recursion", source: "use std/boom\nprint(boom.deep(5))\n",
			top: "std/boom.zhex:12:11: ", called: calledFrom("main.zhex", 2, 7, "print(boom.deep(5))")},
		{name: "main word", source: "use std/boom\n\nword main\n    let n = boom.make() try\n    print(n)\n",
			top: "std/boom.zhex:5:9: ", called: calledFrom("main.zhex", 4, 13, "    let n = boom.make() try")},
		{name: "user wrap keeps the caller", source: "use std/boom\n\nword load() -> Result<Int, Error>\n    let n = boom.make() catch p\n        return err(error.wrap(\"app\", \"while loading\", p))\n    ok(n)\n\nlet n = load() try\nprint(n)\n",
			top: "std/boom.zhex:5:9: while loading", called: calledFrom("main.zhex", 4, 13, "    let n = boom.make() catch p")},
		{name: "module wrap", source: "use std/boom\nlet n = boom.wrapped() try\nprint(n)\n",
			top: "std/boom.zhex:22:9: outer context", called: calledFrom("main.zhex", 2, 9, "let n = boom.wrapped() try")},
		{name: "own error", source: "word go() -> Int\n    1 / 0\n\nprint(go())\n", top: "main.zhex:2:7: "},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := callerRun(t, c.source, c.modules)
			if !strings.HasPrefix(got, c.top) {
				t.Fatalf("first line: want prefix %q, got:\n%s", c.top, got)
			}
			if c.called == "" {
				if strings.Contains(got, "called from") {
					t.Fatalf("nothing should be added:\n%s", got)
				}
				return
			}
			if !strings.Contains(got, c.called) || strings.Count(got, "called from") != 1 {
				t.Fatalf("want:%s\ngot:\n%s", c.called, got)
			}
			if learn := strings.Index(got, "\nlearn: "); learn >= 0 && learn < strings.Index(got, "\ncalled from ") {
				t.Fatalf("called from belongs before learn:\n%s", got)
			}
		})
	}
}

// A user file under a folder called std is the user's own file.
func TestUserFileUnderStdFolderIsNotAStandardModule(t *testing.T) {
	err := Run("std/math.zhex", "print(1 / 0)\n", strings.NewReader(""), io.Discard)
	if err == nil || strings.Contains(err.Error(), "called from") {
		t.Fatalf("got %v", err)
	}
}

func TestCallerInTheJSONReport(t *testing.T) {
	withStdFS(t, callerStd)
	report := func(source string) map[string]any {
		err := Run("main.zhex", source, strings.NewReader(""), io.Discard)
		text, ok := Report(err)
		if !ok {
			t.Fatalf("no report for %v", err)
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(text), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	got := report("use std/boom\nprint(boom.div(0))\n")
	if got["file"] != "std/boom.zhex" || got["caller_file"] != "main.zhex" || got["caller_line"] != 2.0 || got["caller_column"] != 7.0 {
		t.Fatalf("got %v", got)
	}
	for _, key := range []string{"caller_file", "caller_line", "caller_column"} {
		if _, ok := report("print(1 / 0)\n")[key]; ok {
			t.Fatalf("%s must be absent", key)
		}
	}
}

// What a program can observe about an Error does not change: its position
// words, what traceing renders, and check.equal.
func TestCallerStaysOutOfValuesAndTraces(t *testing.T) {
	withStdFS(t, callerStd)
	source := `use std/boom

word go() -> Int
    let n = boom.make() catch p
        print(error.file(p))
        print(error.line(p))
        print(error.column(p))
        print(error.message(p))
        0
    n

print(go())
let r = boom.make()
let m = r catch _
    1
print(m)
`
	var out, trace bytes.Buffer
	if err := RunWithTrace("main.zhex", source, strings.NewReader(""), &out, &trace); err != nil {
		t.Fatal(err)
	}
	if want := "std/boom.zhex\n5\n9\nmade in the module\n0\n1\n"; out.String() != want {
		t.Fatalf("out = %q", out.String())
	}
	if strings.Contains(trace.String(), "called from") {
		t.Fatalf("trace changed:\n%s", trace.String())
	}
}

func TestREPLNamesTheCallerInItsEntry(t *testing.T) {
	withStdFS(t, callerStd)
	s := NewSession(strings.NewReader(""), io.Discard, nil, nil)
	for _, entry := range []string{"use std/boom\n", "word go() -> Int\n    boom.div(0)\n"} {
		if _, err := s.Enter(entry); err != nil {
			t.Fatal(err)
		}
	}
	_, err := s.Enter("print(boom.div(0))\n")
	if want := calledFrom("repl", 1, 7, "print(boom.div(0))"); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v", err)
	}
	// A word defined in an earlier entry shows that entry's line.
	_, err = s.Enter("go()\n")
	if want := calledFrom("repl", 2, 5, "    boom.div(0)"); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v", err)
	}
}

func TestDoctestsNameAUserCallerButNotTheirOwnLine(t *testing.T) {
	withStdFS(t, callerStd)
	source := `use std/boom

## > boom.div(0)
## 0
## > go()
## 0
word go() -> Int
    boom.div(0)
`
	failures := RunDoctests("main.zhex", source, strings.NewReader(""), io.Discard, nil)
	if len(failures) != 2 {
		t.Fatalf("failures = %v", failures)
	}
	if got := failures[0].Error(); strings.Contains(got, "called from") {
		t.Fatalf("the doc line is already the caller:\n%s", got)
	}
	if want := calledFrom("main.zhex", 8, 5, "    boom.div(0)"); !strings.Contains(failures[1].Error(), want) {
		t.Fatalf("got:\n%s", failures[1])
	}
}

// The shipped modules, on failures that need no network and start nothing:
// host words report through the runtime, without the parser's source.
func TestShippedModuleErrorsNameTheCaller(t *testing.T) {
	cases := []struct{ name, source, top, called string }{
		{"process", "use std/process\nlet r = process.run([\"zhex-no-such-command\"]) try\nprint(r.exit-code)\n",
			"std/process.zhex:", calledFrom("main.zhex", 2, 9, "let r = process.run([\"zhex-no-such-command\"]) try")},
		{"http", "use std/http\nlet r = http.fetch(http.Request(\"nowhere\")) try\nprint(r.status)\n",
			"std/http.zhex:", calledFrom("main.zhex", 2, 9, "let r = http.fetch(http.Request(\"nowhere\")) try")},
		{"module calling a module", "use std/oauth\nlet t = oauth.refresh(oauth.Provider(\"id\", \"nowhere\", \"nowhere\"), \"token\") try\nprint(t.access-token)\n",
			"std/oauth.zhex:", calledFrom("main.zhex", 2, 9, "let t = oauth.refresh(oauth.Provider(\"id\", \"nowhere\", \"nowhere\"), \"token\") try")},
		{"partial", "use std/process\nlet xs = list.try-map([\"file:///x\"], process.open-url(_)) try\nprint(list.length(xs))\n",
			"std/process.zhex:", calledFrom("main.zhex", 2, 10, "let xs = list.try-map([\"file:///x\"], process.open-url(_)) try")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := callerRun(t, c.source, nil)
			if !strings.HasPrefix(got, c.top) || !strings.Contains(got, c.called) {
				t.Fatalf("want:%s\ngot:\n%s", c.called, got)
			}
		})
	}
}

func TestCancelledModuleCallNamesTheCaller(t *testing.T) {
	cancel := zhexrt.NewCancel()
	cancel.Signal()
	err := RunWithModulesOptions("main.zhex", "use std/process\nlet r = process.run([\"echo\"]) try\nprint(r.exit-code)\n", strings.NewReader(""), io.Discard, RunOptions{Cancel: cancel}, nil)
	if want := calledFrom("main.zhex", 2, 9, "let r = process.run([\"echo\"]) try"); err == nil || !strings.Contains(err.Error(), "proc.run was cancelled") || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v", err)
	}
}

func TestTestRunsNameTheCaller(t *testing.T) {
	suite, err := CompileTestFile("a.test.zhex", "use std/process\n\nword test-open()\n    process.open-url(\"file:///x\") try\n", nil)
	if err != nil {
		t.Fatal(err)
	}
	result := suite.RunTest("test-open", strings.NewReader(""), nil)
	if want := calledFrom("a.test.zhex", 4, 5, "    process.open-url(\"file:///x\") try"); result.Err == nil || !strings.Contains(WithTestHint(result.Err, "rerun").Error(), want) {
		t.Fatalf("got %v", result.Err)
	}
}
