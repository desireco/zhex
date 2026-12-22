package lang

import (
	"bytes"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// compileStdErr returns the error of a failed CompileModules run, for
// tests that also read its structured code.
func compileStdErr(t *testing.T, entry string, resolve func(string) (ModuleSource, bool)) error {
	t.Helper()
	_, err := CompileModules("main.zhex", entry, resolve)
	if err == nil {
		t.Fatal("expected an error")
	}
	return err
}

// withStdFS swaps the embedded standard library for an in-memory tree for one
// test, restoring the real embedded filesystem afterwards.
func withStdFS(t *testing.T, modules map[string]string) {
	t.Helper()
	files := make(fstest.MapFS, len(modules))
	for name, source := range modules {
		files["std/"+name+".zhex"] = &fstest.MapFile{Data: []byte(source)}
	}
	previous := stdSources
	stdSources = files
	t.Cleanup(func() { stdSources = previous })
}

func TestUseStdParsesStdFlag(t *testing.T) {
	p, err := parse("main.zhex", "use std/math\nuse helper\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.uses) != 2 {
		t.Fatalf("uses = %+v, want two", p.uses)
	}
	if p.uses[0] != (use{name: "math", std: true, pos: p.uses[0].pos, end: p.uses[0].end}) {
		t.Fatalf("first use = %+v, want std/math", p.uses[0])
	}
	if p.uses[0].key() != "std/math" {
		t.Fatalf("key = %q, want std/math", p.uses[0].key())
	}
	if p.uses[1].name != "helper" || p.uses[1].std || p.uses[1].key() != "helper" {
		t.Fatalf("second use = %+v, want plain helper", p.uses[1])
	}
}

func TestUseStdBadPaths(t *testing.T) {
	t.Run("empty name", func(t *testing.T) {
		got := compileModulesError(t, "use std/\n", nil)
		if !strings.HasPrefix(got, "main.zhex:1:9: expected a module name, found end of line") {
			t.Fatalf("first line changed: %q", got)
		}
		if !strings.Contains(got, `hint: write use std/<name>, as in use std/math`) {
			t.Fatalf("missing hint: %q", got)
		}
		if code, _ := codeOf(t, compileStdErr(t, "use std/\n", nil)); code != "expected-name" {
			t.Fatalf("code = %q, want expected-name", code)
		}
	})
	t.Run("two segments", func(t *testing.T) {
		err := compileStdErr(t, "use std/http/server\n", nil)
		got := err.Error()
		if !strings.HasPrefix(got, `main.zhex:1:13: expected a module name, found "/"`) {
			t.Fatalf("first line changed: %q", got)
		}
		if !strings.Contains(got, "hint: standard module names are one segment; write use std/<name>") {
			t.Fatalf("missing hint: %q", got)
		}
		if code, _ := codeOf(t, err); code != "expected-name" {
			t.Fatalf("code = %q, want expected-name", code)
		}
	})
	t.Run("dotted name", func(t *testing.T) {
		err := compileStdErr(t, "use std/http.extra\n", nil)
		got := err.Error()
		if !strings.HasPrefix(got, `main.zhex:1:9: expected a module name, found "http.extra"`) {
			t.Fatalf("first line changed: %q", got)
		}
		if !strings.Contains(got, "hint: module names cannot contain dots; use the module's name, as in use std/math") {
			t.Fatalf("missing hint: %q", got)
		}
		if code, _ := codeOf(t, err); code != "expected-name" {
			t.Fatalf("code = %q, want expected-name", code)
		}
	})
}

func TestUseStdReservedNames(t *testing.T) {
	for _, name := range []string{"text", "list", "json"} {
		err := compileStdErr(t, "use std/"+name+"\n", nil)
		got := err.Error()
		want := `main.zhex:1:1: standard module "std/` + name + `" cannot use reserved host namespace "` + name + `"`
		if !strings.HasPrefix(got, want) {
			t.Fatalf("first line changed: %q", got)
		}
		if !strings.Contains(got, "hint:") {
			t.Fatalf("missing hint: %q", got)
		}
		if code, _ := codeOf(t, err); code != "use-reserved" {
			t.Fatalf("code = %q, want use-reserved", code)
		}
	}
}

func TestUseStdResolvesEmbeddedSeed(t *testing.T) {
	called := false
	resolve := func(name string) (ModuleSource, bool) {
		called = true
		return ModuleSource{}, false
	}
	var out bytes.Buffer
	source := "use std/math\nprint(math.min(3, 5))\n"
	if err := RunWithModules("main.zhex", source, strings.NewReader(""), &out, nil, nil, resolve); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if out.String() != "3\n" {
		t.Fatalf("output = %q, want 3\\n", out.String())
	}
	if called {
		t.Fatal("resolver must not be consulted for std/ modules")
	}
}

func TestUseStdBindsUnderName(t *testing.T) {
	source := `use std/math
print(math.min(3, 5))
print(math.max(3, 5))
print(math.clamp(12, 0, 10))
print(math.clamp(-5, 0, 10))
`
	var out bytes.Buffer
	if err := RunWithModules("main.zhex", source, strings.NewReader(""), &out, nil, nil, nil); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if out.String() != "3\n5\n10\n0\n" {
		t.Fatalf("output = %q", out.String())
	}

	resolve := mapResolver(map[string]string{"math.zhex": mathModule})
	for _, tc := range []struct {
		name, source, boundBy string
	}{
		{"std then sibling", "use std/math\nuse math\nprint(1)\n", "use std/math"},
		{"sibling then std", "use math\nuse std/math\nprint(1)\n", "use math"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := compileStdErr(t, tc.source, resolve)
			got := err.Error()
			want := `main.zhex:2:1: module name "math" is already bound by ` + tc.boundBy
			if !strings.HasPrefix(got, want) {
				t.Fatalf("first line changed: %q", got)
			}
			if !strings.Contains(got, "hint: import it once — use std/<name> and use <name> both bind the name math") {
				t.Fatalf("missing hint: %q", got)
			}
			if code, _ := codeOf(t, err); code != "duplicate-name" {
				t.Fatalf("code = %q, want duplicate-name", code)
			}
		})
	}

	calls := 0
	counting := func(name string) (ModuleSource, bool) {
		calls++
		return mapResolver(map[string]string{"math.zhex": mathModule})(name)
	}
	if _, err := CompileModules("main.zhex", "use std/math\nuse std/math\nprint(1)\n", counting); err != nil {
		t.Fatalf("duplicate std use must be a no-op: %v", err)
	}
	if calls != 0 {
		t.Fatalf("resolver called %d times for std uses", calls)
	}
}

func TestUseStdMissingDidYouMean(t *testing.T) {
	err := compileStdErr(t, "use std/mathx\nprint(1)\n", nil)
	got := err.Error()
	if !strings.HasPrefix(got, `main.zhex:1:1: standard module "std/mathx" is not a shipped standard module`) {
		t.Fatalf("first line changed: %q", got)
	}
	if !strings.Contains(got, "\n    ^^^^^^^^^^^^^\nhint: did you mean \"std/math\"?") {
		t.Fatalf("missing caret or did-you-mean: %q", got)
	}
	if code, _ := codeOf(t, err); code != "use-missing" {
		t.Fatalf("code = %q, want use-missing", code)
	}

	far := compileModulesError(t, "use std/zzz\nprint(1)\n", nil)
	if !strings.HasPrefix(far, `main.zhex:1:1: standard module "std/zzz" is not a shipped standard module`) {
		t.Fatalf("far first line changed: %q", far)
	}
	if !strings.Contains(far, "hint: shipped standard modules: std/math") {
		t.Fatalf("missing shipped list hint: %q", far)
	}

	called := false
	resolve := func(name string) (ModuleSource, bool) {
		called = true
		return ModuleSource{Path: "mathx.zhex", Source: mathModule}, true
	}
	noFallback := compileModulesError(t, "use std/mathx\nprint(1)\n", resolve)
	if !strings.Contains(noFallback, `standard module "std/mathx" is not a shipped standard module`) {
		t.Fatalf("std miss must not fall back to a sibling: %q", noFallback)
	}
	if called {
		t.Fatal("resolver must not be called for a missing std module")
	}
}

func TestUseStdTransitiveAndPrivacy(t *testing.T) {
	// Seed privacy: math._less is private and is not a suggestion candidate.
	seedErr := compileStdErr(t, "use std/math\nprint(math._less(1, 2))\n", nil)
	if !strings.HasPrefix(seedErr.Error(), `main.zhex:2:7: "_less" is private to module "math"`) {
		t.Fatalf("seed private word changed: %q", seedErr.Error())
	}
	if code, _ := codeOf(t, seedErr); code != "private-use" {
		t.Fatalf("code = %q, want private-use", code)
	}
	unknown := compileModulesError(t, "use std/math\nprint(math._les(1, 2))\n", nil)
	if strings.Contains(unknown, "_less") {
		t.Fatalf("private word leaked into suggestions: %q", unknown)
	}

	withStdFS(t, map[string]string{
		"a": "use std/b\nword a() -> Int\n    b.b()\nword _private() -> Int\n    1\n",
		"b": "word b() -> Int\n    2\nword _secret() -> Int\n    3\n",
	})

	var out bytes.Buffer
	if err := RunWithModules("main.zhex", "use std/a\nprint(a.a())\n", strings.NewReader(""), &out, nil, nil, nil); err != nil {
		t.Fatalf("transitive std run failed: %v", err)
	}
	if out.String() != "2\n" {
		t.Fatalf("output = %q, want 2\\n", out.String())
	}

	// The importing module's own imports stay private to it.
	err := compileStdErr(t, "use std/a\nprint(b.b())\n", nil)
	if !strings.HasPrefix(err.Error(), `main.zhex:2:7: unknown word "b.b"`) {
		t.Fatalf("transitive import leaked into entry: %q", err)
	}

	for _, tc := range []struct{ name, source, want string }{
		{"module private word", "use std/a\nprint(a._private())\n", `main.zhex:2:7: "_private" is private to module "a"`},
		{"transitive private word", "use std/b\nprint(b._secret())\n", `main.zhex:2:7: "_secret" is private to module "b"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := compileStdErr(t, tc.source, nil)
			if !strings.HasPrefix(err.Error(), tc.want) {
				t.Fatalf("first line changed: %q", err.Error())
			}
			if code, _ := codeOf(t, err); code != "private-use" {
				t.Fatalf("code = %q, want private-use", code)
			}
		})
	}
}

func TestUseStdCycle(t *testing.T) {
	withStdFS(t, map[string]string{
		"a": "use std/b\nword a() -> Int\n    1\n",
		"b": "use std/a\nword b() -> Int\n    1\n",
	})
	err := compileStdErr(t, "use std/a\nprint(1)\n", nil)
	got := err.Error()
	if !strings.HasPrefix(got, "std/b.zhex:1:1: module cycle: std/a.zhex -> std/b.zhex -> std/a.zhex") {
		t.Fatalf("two-module std cycle changed: %q", got)
	}
	if code, _ := codeOf(t, err); code != "use-cycle" {
		t.Fatalf("code = %q, want use-cycle", code)
	}

	withStdFS(t, map[string]string{
		"a": "use std/a\nword a() -> Int\n    1\n",
	})
	self := compileModulesError(t, "use std/a\nprint(1)\n", nil)
	if !strings.HasPrefix(self, "std/a.zhex:1:1: module cycle: std/a.zhex -> std/a.zhex") {
		t.Fatalf("self std cycle changed: %q", self)
	}
}

func TestUseStdModuleRules(t *testing.T) {
	t.Run("top-level statement", func(t *testing.T) {
		withStdFS(t, map[string]string{
			"a": "print(1)\nword f() -> Int\n    1\n",
		})
		err := compileStdErr(t, "use std/a\nprint(1)\n", nil)
		got := err.Error()
		if !strings.HasPrefix(got, "std/a.zhex:1:1: imported files declare words only; move the statements into the file you run") {
			t.Fatalf("module-body changed: %q", got)
		}
		if code, _ := codeOf(t, err); code != "module-body" {
			t.Fatalf("code = %q, want module-body", code)
		}
	})
	t.Run("syntax error annotates std path", func(t *testing.T) {
		withStdFS(t, map[string]string{
			"a": "word f() -> Int\n    (1\n",
		})
		got := compileModulesError(t, "use std/a\nprint(1)\n", nil)
		if !strings.Contains(got, "std/a.zhex:") {
			t.Fatalf("syntax error must name std/a.zhex: %q", got)
		}
	})
	t.Run("runtime error annotates std path", func(t *testing.T) {
		withStdFS(t, map[string]string{
			"a": "word boom() -> Int\n    1 / 0\n",
		})
		var out bytes.Buffer
		err := RunWithModules("main.zhex", "use std/a\nprint(a.boom())\n", strings.NewReader(""), &out, nil, nil, nil)
		if err == nil {
			t.Fatal("expected runtime error")
		}
		got := err.Error()
		if !strings.Contains(got, "std/a.zhex:2:") || !strings.Contains(got, "1 / 0") {
			t.Fatalf("runtime error must annotate std/a.zhex: %q", got)
		}
	})
	t.Run("trace carries std file", func(t *testing.T) {
		var out, trace bytes.Buffer
		err := RunWithModules("main.zhex", "use std/math\nprint(math.min(3, 5))\n",
			strings.NewReader(""), &out, &trace, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(trace.String(), `"word-return"`) || !strings.Contains(trace.String(), `"file":"std/math.zhex"`) {
			t.Fatalf("trace missing std/math.zhex word-return:\n%s", trace.String())
		}
	})
}

func TestUseStdDoctests(t *testing.T) {
	if failures := RunDoctests("main.zhex", "use std/math\n", strings.NewReader(""), &strings.Builder{}, nil); len(failures) != 0 {
		t.Fatalf("seed doctests failed: %q", doctestTexts(failures))
	}
	for _, name := range StdModuleNames() {
		failures := RunDoctests("main.zhex", "use std/"+name+"\n", strings.NewReader(""), &strings.Builder{}, nil)
		if len(failures) != 0 {
			t.Fatalf("embedded module std/%s doctests failed: %q", name, doctestTexts(failures))
		}
	}

	withStdFS(t, map[string]string{
		"bad": "## > wrong(1)\n## 2\nword wrong(n: Int) -> Int\n    n\n",
	})
	failures := RunDoctests("main.zhex", "use std/bad\n", strings.NewReader(""), &strings.Builder{}, nil)
	if len(failures) != 1 {
		t.Fatalf("want one failing std doctest, got %q", doctestTexts(failures))
	}
	if code, _ := codeOf(t, failures[0]); code != "doctest-mismatch" {
		t.Fatalf("code = %q, want doctest-mismatch", code)
	}
}

func TestUseStdFormat(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"canonical stays", "use std/math\n", "use std/math\n"},
		{"spaces normalize", "use std / math\n", "use std/math\n"},
		{"division untouched", "let x = a / b\n", "let x = a / b\n"},
		{"plain use untouched", "use math\n", "use math\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Format("main.zhex", tc.in)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("Format(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
	if _, err := Format("main.zhex", "use std/a/b\n"); err == nil {
		t.Fatal("malformed std path must fail Format")
	} else if code, _ := codeOf(t, err); code != "expected-name" {
		t.Fatalf("code = %q, want expected-name", code)
	}
}

func TestSessionUseStd(t *testing.T) {
	var out bytes.Buffer
	calls := 0
	resolve := func(name string) (ModuleSource, bool) {
		calls++
		return mapResolver(map[string]string{"math.zhex": mathModule})(name)
	}
	s := NewSession(strings.NewReader(""), &out, nil, resolve)
	if _, err := s.Enter("use std/math\n"); err != nil {
		t.Fatalf("use std/math failed: %v", err)
	}
	if calls != 0 {
		t.Fatalf("resolver called %d times for std use", calls)
	}
	words := s.Words()
	if !slices.ContainsFunc(words, func(w string) bool {
		return strings.HasPrefix(w, "math.min(a: Int, b: Int) -> Int\n")
	}) {
		t.Fatalf("words missing math.min: %q", words)
	}
	if slices.ContainsFunc(words, func(w string) bool { return strings.Contains(w, "_less") }) {
		t.Fatalf("words leaked private _less: %q", words)
	}
	if echo, err := s.Enter("math.min(4, 9)\n"); err != nil || echo != "4" {
		t.Fatalf("math.min echo %q, error %v", echo, err)
	}
	out.Reset()
	if _, err := s.Enter("use std/math\n"); err != nil {
		t.Fatalf("repeat use std/math failed: %v", err)
	}
	if out.Len() != 0 {
		t.Fatalf("repeat use std/math produced output: %q", out.String())
	}
	if calls != 0 {
		t.Fatalf("repeat std use consulted resolver")
	}

	for _, tc := range []struct{ name, first, second, boundBy string }{
		{"std then sibling", "use std/math\n", "use math\n", "use std/math"},
		{"sibling then std", "use math\n", "use std/math\n", "use math"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewSession(strings.NewReader(""), io.Discard, nil, mapResolver(map[string]string{"math.zhex": mathModule}))
			if _, err := s.Enter(tc.first); err != nil {
				t.Fatal(err)
			}
			_, err := s.Enter(tc.second)
			if err == nil {
				t.Fatal("expected duplicate-name collision")
			}
			want := `repl:1:1: module name "math" is already bound by ` + tc.boundBy
			if !strings.HasPrefix(err.Error(), want) {
				t.Fatalf("collision = %q, want prefix %q", err.Error(), want)
			}
			if code, _ := codeOf(t, err); code != "duplicate-name" {
				t.Fatalf("code = %q, want duplicate-name", code)
			}
		})
	}

	missing := NewSession(strings.NewReader(""), io.Discard, nil, nil)
	_, err := missing.Enter("use std/mathx\n")
	if err == nil {
		t.Fatal("expected missing std module error")
	}
	got := err.Error()
	if !strings.HasPrefix(got, `repl:1:1: standard module "std/mathx" is not a shipped standard module`) {
		t.Fatalf("missing first line changed: %q", got)
	}
	if !strings.Contains(got, `hint: did you mean "std/math"?`) || strings.Contains(got, "working directory") {
		t.Fatalf("missing std hint wrong: %q", got)
	}

	withStdFS(t, map[string]string{
		"boom": "word fail() -> Int\n    1 / 0\n",
	})
	s = NewSession(strings.NewReader(""), io.Discard, nil, nil)
	if _, err := s.Enter("use std/boom\n"); err != nil {
		t.Fatal(err)
	}
	_, err = s.Enter("boom.fail()\n")
	if err == nil || !strings.Contains(err.Error(), "std/boom.zhex:2:") {
		t.Fatalf("session runtime error must annotate std/boom.zhex: %v", err)
	}
}

func TestStdModuleInventory(t *testing.T) {
	names := StdModuleNames()
	if !slices.Equal(names, []string{"math"}) {
		t.Fatalf("StdModuleNames() = %q, want [math]", names)
	}
	for _, name := range names {
		ms, ok := StdModule(name)
		if !ok {
			t.Fatalf("StdModule(%q) not found", name)
		}
		if ms.Path != "std/"+name+".zhex" {
			t.Fatalf("StdModule(%q).Path = %q", name, ms.Path)
		}
		parsed, err := parse(ms.Path, ms.Source)
		if err != nil {
			t.Fatalf("std/%s does not parse: %v", name, err)
		}
		if len(parsed.body) != 0 {
			t.Fatalf("std/%s has top-level statements", name)
		}
	}
	source, ok := StdSourceByPath("std/math.zhex")
	if !ok || !strings.Contains(source, "word min(") {
		t.Fatalf("StdSourceByPath(std/math.zhex) = %q, %v", source, ok)
	}
	for _, path := range []string{"std/nope.zhex", "main.zhex", "math.zhex", "std/../math.zhex"} {
		if _, ok := StdSourceByPath(path); ok {
			t.Fatalf("StdSourceByPath(%q) should be false", path)
		}
	}
}
