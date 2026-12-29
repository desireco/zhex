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
	if !strings.Contains(far, "hint: shipped standard modules: std/acp, std/http, std/jsonrpc, std/math, std/mcp, std/oauth") {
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
		return strings.HasPrefix(w, "math.min(left: Int, right: Int) -> Int\n")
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
		"boom": "word explode() -> Int\n    1 / 0\n",
	})
	s = NewSession(strings.NewReader(""), io.Discard, nil, nil)
	if _, err := s.Enter("use std/boom\n"); err != nil {
		t.Fatal(err)
	}
	_, err = s.Enter("boom.explode()\n")
	if err == nil || !strings.Contains(err.Error(), "std/boom.zhex:2:") {
		t.Fatalf("session runtime error must annotate std/boom.zhex: %v", err)
	}
}

func TestStdModuleInventory(t *testing.T) {
	names := StdModuleNames()
	if !slices.Equal(names, []string{"acp", "http", "jsonrpc", "math", "mcp", "oauth", "process", "sse"}) {
		t.Fatalf("StdModuleNames() = %q, want [acp http jsonrpc math mcp oauth process sse]", names)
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

// A file's imports are its own scope: the entry importing std/math and a
// helper importing the sibling math both bind the local name math without
// colliding, and each file resolves its own origin.
func TestUseStdCrossFileSameBoundName(t *testing.T) {
	files := map[string]string{
		"helper.zhex": "use math\nword double-gcd(n: Int) -> Int\n    math.gcd(n, n)\n",
		"math.zhex":   mathModule,
	}
	var out bytes.Buffer
	source := "use std/math\nuse helper\nprint(math.min(1, 2))\nprint(helper.double-gcd(6))\n"
	if err := RunWithModules("main.zhex", source, strings.NewReader(""), &out, nil, nil, mapResolver(files)); err != nil {
		t.Fatalf("entry std/math + helper sibling math failed: %v", err)
	}
	if out.String() != "1\n6\n" {
		t.Fatalf("output = %q, want 1\\n6\\n", out.String())
	}

	filesReverse := map[string]string{
		"helper.zhex": "use std/math\nword double-min(n: Int) -> Int\n    math.min(n, 4)\n",
		"math.zhex":   mathModule,
	}
	out.Reset()
	sourceReverse := "use math\nuse helper\nprint(math.gcd(54, 18))\nprint(helper.double-min(9))\n"
	if err := RunWithModules("main.zhex", sourceReverse, strings.NewReader(""), &out, nil, nil, mapResolver(filesReverse)); err != nil {
		t.Fatalf("entry sibling math + helper std/math failed: %v", err)
	}
	if out.String() != "18\n4\n" {
		t.Fatalf("reverse output = %q, want 18\\n4\\n", out.String())
	}
}

// A transitive std import shares a bound name with a sibling import in
// another file without colliding, mirroring Wave 4 std modules.
func TestUseStdTransitiveAndSiblingSameBoundName(t *testing.T) {
	withStdFS(t, map[string]string{
		"a": "use std/b\nword a() -> Int\n    b.b()\n",
		"b": "word b() -> Int\n    7\n",
	})
	files := map[string]string{
		"helper.zhex": "use b\nword h() -> Int\n    b.b()\n",
		"b.zhex":      "word b() -> Int\n    8\n",
	}
	var out bytes.Buffer
	source := "use std/a\nuse helper\nprint(a.a())\nprint(helper.h())\n"
	if err := RunWithModules("main.zhex", source, strings.NewReader(""), &out, nil, nil, mapResolver(files)); err != nil {
		t.Fatalf("transitive std/b + helper sibling b failed: %v", err)
	}
	if out.String() != "7\n8\n" {
		t.Fatalf("output = %q, want 7\\n8\\n", out.String())
	}
}

// A standard module may import only through use std/<name>; a plain use
// inside embedded stdlib code never reaches the caller's resolver.
func TestUseStdModuleRejectsPlainUse(t *testing.T) {
	withStdFS(t, map[string]string{
		"a": "use helper\nword a() -> Int\n    helper.n()\n",
	})
	called := false
	resolve := func(name string) (ModuleSource, bool) {
		called = true
		return ModuleSource{Path: name + ".zhex", Source: "word n() -> Int\n    1\n"}, true
	}
	err := compileStdErr(t, "use std/a\nprint(a.a())\n", resolve)
	got := err.Error()
	want := `std/a.zhex:1:1: standard module "std/a" cannot import plain module "helper"`
	if !strings.HasPrefix(got, want) {
		t.Fatalf("first line changed: %q", got)
	}
	if !strings.Contains(got, "hint: standard modules import only from the embedded standard library; write use std/<name>") {
		t.Fatalf("missing hint: %q", got)
	}
	if code, _ := codeOf(t, err); code != "use-missing" {
		t.Fatalf("code = %q, want use-missing", code)
	}
	if called {
		t.Fatal("resolver must not be consulted for a plain use inside a std module")
	}

	// Even when the entry already loaded the sibling module, the std module's
	// plain use is rejected rather than reusing it.
	err = compileStdErr(t, "use helper\nuse std/a\nprint(1)\n", resolve)
	if !strings.HasPrefix(err.Error(), want) {
		t.Fatalf("preloaded sibling still leaked into std module: %q", err)
	}
}

func TestUseStdNoSlashResolvesSibling(t *testing.T) {
	calls := []string{}
	resolve := func(name string) (ModuleSource, bool) {
		calls = append(calls, name)
		return mapResolver(map[string]string{
			"std.zhex": "word answer() -> Int\n    42\n",
		})(name)
	}
	var out bytes.Buffer
	if err := RunWithModules("main.zhex", "use std\nprint(std.answer())\n", strings.NewReader(""), &out, nil, nil, resolve); err != nil {
		t.Fatalf("use std sibling failed: %v", err)
	}
	if out.String() != "42\n" {
		t.Fatalf("output = %q, want 42\\n", out.String())
	}
	if len(calls) != 1 || calls[0] != "std" {
		t.Fatalf("resolver saw %v, want [std]", calls)
	}

	got := compileModulesError(t, "use std\nprint(1)\n", nil)
	if !strings.HasPrefix(got, `main.zhex:1:1: module "std" not found; searched std.zhex`) {
		t.Fatalf("use std without resolver must stay a sibling miss: %q", got)
	}
}

func TestSessionExportUseStd(t *testing.T) {
	s := NewSession(strings.NewReader(""), io.Discard, nil, nil)
	if _, err := s.Enter("use std/math\n"); err != nil {
		t.Fatal(err)
	}
	out, err := s.Export()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "use std/math\n") {
		t.Fatalf("export %q misses use std/math", out)
	}
	fresh := NewSession(strings.NewReader(""), io.Discard, nil, nil)
	if _, err := fresh.Enter(out); err != nil {
		t.Fatalf("fresh session rejected export %q: %v", out, err)
	}
	if echo, err := fresh.Enter("math.max(2, 7)\n"); err != nil || echo != "7" {
		t.Fatalf("exported std use echo %q, error %v", echo, err)
	}
}

func TestScannedUsesIncompleteStdPath(t *testing.T) {
	info, err := Inspect("main.zhex", "use std/\n", nil)
	if err == nil {
		t.Fatal("expected parse error")
	}
	if info == nil {
		t.Fatal("expected non-nil FileInfo")
	}
	if uses := info.scannedUses(); len(uses) != 0 {
		t.Fatalf("scannedUses = %+v, want none for incomplete use std/", uses)
	}
}

func TestUseStdCrossFileSameNameWordsRecordsBackendsAndLaws(t *testing.T) {
	// Entry imports std/math; helper imports sibling math which ALSO defines
	// word min with different behavior. Wasm, Native, and Laws must emit
	// distinct symbols without collision.
	files := map[string]string{
		"helper.zhex": "use math\nword sibling-min(a: Int, b: Int) -> Int\n    math.min(a, b)\n",
		"math.zhex":   "word min(a: Int, b: Int) -> Int\n    a + b\n",
	}
	entry := "use std/math\nuse helper\nword both(a: Int, b: Int) -> Int\n    math.min(a, b) + helper.sibling-min(a, b)\nword any-pair(a: Int, b: Int) -> Bool\n    true\nword holds(a: Int, b: Int, r: Int) -> Bool\n    r == r\nprint(both(3, 5))\n"
	var out bytes.Buffer
	if err := RunWithModules("main.zhex", entry, strings.NewReader(""), &out, nil, nil, mapResolver(files)); err != nil {
		t.Fatalf("interpreter failed: %v", err)
	}
	if out.String() != "11\n" {
		t.Fatalf("output = %q, want 11\\n", out.String())
	}
	wat, err := CompileWat("main.zhex", entry, mapResolver(files), WatSkinBrowser)
	if err != nil {
		t.Fatalf("CompileWat failed: %v", err)
	}
	if !strings.Contains(wat, "$zw_std_smath_qmin") || !strings.Contains(wat, "$zw_math_qmin") {
		t.Fatalf("WAT did not disambiguate std/math.min vs math.min")
	}
	goSrc, err := CompileNativeSource("main.zhex", entry, mapResolver(files))
	if err != nil {
		t.Fatalf("CompileNative failed: %v", err)
	}
	if strings.Count(goSrc, "func z_math_min(") > 1 {
		t.Fatalf("Native emitted duplicate Go function for std/math.min and math.min")
	}
	p, err := CompileModules("main.zhex", entry, mapResolver(files))
	if err != nil {
		t.Fatalf("CompileModules failed: %v", err)
	}
	lean, err := p.ExportLeanLaw(Law{Word: "both", Requires: "any-pair", Expects: "holds"})
	if err != nil {
		t.Fatalf("ExportLeanLaw failed: %v", err)
	}
	if !strings.Contains(lean, "«word:std/math.min»") || !strings.Contains(lean, "«word:math.min»") {
		t.Fatalf("Lean export did not disambiguate std/math.min vs math.min:\n%s", lean)
	}
}

func TestUseStdCrossFileNominalRecordTypeSafetyAndSessionExport(t *testing.T) {
	withStdFS(t, map[string]string{
		"geo": "type Point = record\n    x: Int\n    y: Int\nword sum(p: Point) -> Int\n    p.x + p.y\n",
	})
	files := map[string]string{
		"geo.zhex":    "type Point = record\n    only: Int\nword make(n: Int) -> Point\n    Point(n)\n",
		"helper.zhex": "use geo\nword make(n: Int) -> geo.Point\n    geo.make(n)\nword unwrap(p: geo.Point) -> Int\n    p.only\n",
	}
	// Passing sibling geo.Point to std/geo.sum must fail type checking (no type confusion).
	bad := "use std/geo\nuse helper\nlet p = helper.make(7)\nprint(geo.sum(p))\n"
	err := compileStdErr(t, bad, mapResolver(files))
	if code, _ := codeOf(t, err); code != "argument-type" {
		t.Fatalf("cross-origin record mismatch code = %q (%v), want argument-type", code, err)
	}
	// Using both distinct Point types in their own origins succeeds across
	// interpreter, Wasm, and Native.
	good := "use std/geo\nuse helper\nlet a = geo.Point(2, 3)\nlet b = helper.make(10)\nprint(geo.sum(a) + helper.unwrap(b))\n"
	var out bytes.Buffer
	if err := RunWithModules("main.zhex", good, strings.NewReader(""), &out, nil, nil, mapResolver(files)); err != nil {
		t.Fatalf("interpreter failed: %v", err)
	}
	if out.String() != "15\n" {
		t.Fatalf("output = %q, want 15\\n", out.String())
	}
	if _, err := CompileWat("main.zhex", good, mapResolver(files), WatSkinBrowser); err != nil {
		t.Fatalf("CompileWat failed: %v", err)
	}
	if _, err := CompileNativeSource("main.zhex", good, mapResolver(files)); err != nil {
		t.Fatalf("CompileNative failed: %v", err)
	}
	// Session.Export emits valid Zhex source for std/geo nominal record bindings.
	s := NewSession(strings.NewReader(""), io.Discard, nil, nil)
	if _, err := s.Enter("use std/geo\nlet p = geo.Point(4, 9)\n"); err != nil {
		t.Fatal(err)
	}
	exported, err := s.Export()
	if err != nil {
		t.Fatalf("Export failed: %v", err)
	}
	if strings.Contains(exported, "std/geo.Point") {
		t.Fatalf("Export leaked internal std/ type prefix:\n%s", exported)
	}
	fresh := NewSession(strings.NewReader(""), io.Discard, nil, nil)
	if _, err := fresh.Enter(exported); err != nil {
		t.Fatalf("fresh session rejected exported std record:\n%s\nerr: %v", exported, err)
	}
	if echo, err := fresh.Enter("geo.sum(p)\n"); err != nil || echo != "13" {
		t.Fatalf("reloaded std record sum = %q, err=%v; want 13", echo, err)
	}
}

func TestSiblingModuleWithSameNameCannotBypassStdPrivacy(t *testing.T) {
	withStdFS(t, map[string]string{
		"math": "const _SECRET: Int = 99\nword _less(a: Int, b: Int) -> Bool\n    a < b\ntype Box = record\n    v: Int = _SECRET\nword min(a: Int, b: Int) -> Int\n    if _less(a, b)\n        a\n    else\n        b\n",
	})
	t.Run("private word", func(t *testing.T) {
		files := map[string]string{
			"math.zhex": "use std/math\nword leak(a: Int, b: Int) -> Bool\n    math._less(a, b)\n",
		}
		err := compileStdErr(t, "use math\nprint(math.leak(1, 2))\n", mapResolver(files))
		if code, _ := codeOf(t, err); code != "private-use" {
			t.Fatalf("code = %q (%v), want private-use", code, err)
		}
	})
	t.Run("private const", func(t *testing.T) {
		files := map[string]string{
			"math.zhex": "use std/math\nword leak() -> Int\n    math._SECRET\n",
		}
		err := compileStdErr(t, "use math\nprint(math.leak())\n", mapResolver(files))
		if code, _ := codeOf(t, err); code != "private-use" {
			t.Fatalf("code = %q (%v), want private-use", code, err)
		}
	})
	t.Run("const record default evaluates in std origin", func(t *testing.T) {
		files := map[string]string{
			"math.zhex": "use std/math\nconst _SECRET: Int = 1\nconst B = math.Box()\nword val() -> Int\n    B.v\n",
		}
		var out bytes.Buffer
		if err := RunWithModules("main.zhex", "use math\nprint(math.val())\n", strings.NewReader(""), &out, nil, nil, mapResolver(files)); err != nil {
			t.Fatalf("run failed: %v", err)
		}
		if out.String() != "99\n" {
			t.Fatalf("default evaluated in wrong module: got %q, want 99\\n", out.String())
		}
	})
}

func TestUseSlashPathMissingAndTrailingSlash(t *testing.T) {
	// Subfolder/package slash paths parse cleanly and report use-missing when absent (#202).
	err := compileStdErr(t, "use foo/bar\n", nil)
	if code, _ := codeOf(t, err); code != "use-missing" {
		t.Fatalf("code = %q (%v), want use-missing", code, err)
	}
	// A trailing slash is still a syntax error.
	bad := compileStdErr(t, "use foo/\n", nil)
	if code, _ := codeOf(t, bad); code != "expected-name" {
		t.Fatalf("trailing slash code = %q (%v), want expected-name", code, bad)
	}
}
