package lang

import (
	"errors"
	"sort"
	"strings"
	"testing"
)

func TestUnwrapDiagnosticAndVocabulary(t *testing.T) {
	_, err := Compile("bad.zhex", "let x = unknown-var\n")
	if err == nil {
		t.Fatal("expected compile error")
	}
	info, ok := UnwrapDiagnostic(err)
	if !ok {
		t.Fatalf("UnwrapDiagnostic failed on %T", err)
	}
	if info.Code != string(CodeUnknownName) || info.Severity != "error" || info.File != "bad.zhex" || info.Line != 1 || info.Column <= 0 {
		t.Fatalf("unexpected diagnostic info: %+v", info)
	}
	if !strings.Contains(info.URL, "#"+string(CodeUnknownName)) {
		t.Fatalf("expected docs URL with code, got %q", info.URL)
	}
	if _, ok := UnwrapDiagnostic(errors.New("plain")); ok {
		t.Fatal("expected UnwrapDiagnostic to return false for non-diagnostic")
	}

	hw := HostWords()
	if !sort.StringsAreSorted(hw) || len(hw) != len(hostWords) {
		t.Fatalf("HostWords not sorted or wrong length: len=%d", len(hw))
	}
	// Mutating returned slice must not affect hostWords.
	hw[0] = "mutated"
	if HostWords()[0] == "mutated" {
		t.Fatal("HostWords did not return a copy")
	}

	kw := Keywords()
	if !sort.StringsAreSorted(kw) || len(kw) == 0 {
		t.Fatalf("Keywords not sorted or empty: %v", kw)
	}
	for _, k := range kw {
		if !Reserved(k) {
			t.Fatalf("Keywords() contains non-reserved %q", k)
		}
	}
}

func TestInspectSymbolsHoverDefinitionCompletions(t *testing.T) {
	mathSrc := strings.Join([]string{
		"## Base offset constant.",
		"const OFFSET = 10",
		"",
		"type Vec = record",
		"    x: Int",
		"    y: Int",
		"",
		"## Adds two integers.",
		"word add(a: Int, b: Int) -> Int",
		"    a + b",
		"",
		"word _helper(n: Int) -> Int",
		"    n + 1",
		"",
	}, "\n")

	mainSrc := strings.Join([]string{
		"use math",
		"",
		"## Maximum retries.",
		"const MAX = 3",
		"",
		"type Point = record",
		"    x: Int",
		"    y: Int",
		"",
		"type Shape = choice",
		"    Circle(radius: Int)",
		"    None",
		"",
		"type Names = List<String>",
		"",
		"## Doubles a number.",
		"word double(n: Int) -> Int",
		"    let sum = math.add(n, n)",
		"    sum + MAX",
		"",
		"let p = Point(1, 2)",
		"let v = math.Vec(3, 4)",
		"let res = double(math.OFFSET)",
		"print(list.length([1, 2]))",
		"",
	}, "\n")

	resolve := func(name string) (ModuleSource, bool) {
		if name == "math" {
			return ModuleSource{Path: "/proj/math.zhex", Source: mathSrc}, true
		}
		return ModuleSource{}, false
	}

	info, err := Inspect("/proj/main.zhex", mainSrc, resolve)
	if err != nil {
		t.Fatalf("Inspect failed: %v", err)
	}

	// 1. Symbols
	syms := info.Symbols()
	wantSyms := []struct {
		name     string
		kind     string
		children int
	}{
		{"MAX", "constant", 0},
		{"Point", "struct", 2},
		{"Shape", "enum", 2},
		{"Names", "type", 0},
		{"double", "function", 0},
	}
	if len(syms) != len(wantSyms) {
		t.Fatalf("got %d symbols, want %d: %+v", len(syms), len(wantSyms), syms)
	}
	for i, w := range wantSyms {
		if syms[i].Name != w.name || syms[i].Kind != w.kind || len(syms[i].Children) != w.children {
			t.Errorf("symbol[%d] = %+v, want name=%s kind=%s children=%d", i, syms[i], w.name, w.kind, w.children)
		}
	}
	if syms[1].Children[0].Name != "x" || syms[1].Children[0].Kind != "field" {
		t.Errorf("Point child[0] = %+v", syms[1].Children[0])
	}
	if syms[2].Children[0].Name != "Circle" || syms[2].Children[0].Kind != "enum-member" {
		t.Errorf("Shape child[0] = %+v", syms[2].Children[0])
	}

	// 2. Hover
	// Word call `double` on line 23: `let res = double(math.OFFSET)`
	if h, ok := info.HoverAt(23, 12); !ok || !strings.Contains(h.Contents, "word double(n: Int) -> Int") || !strings.Contains(h.Contents, "Doubles a number.") {
		t.Errorf("hover on double call: ok=%v, contents=%q", ok, h.Contents)
	}
	// Const `MAX` on line 19: `    sum + MAX`
	if h, ok := info.HoverAt(19, 12); !ok || !strings.Contains(h.Contents, "const MAX: Int = 3") || !strings.Contains(h.Contents, "Maximum retries.") {
		t.Errorf("hover on MAX: ok=%v, contents=%q", ok, h.Contents)
	}
	// Record `Point` on line 21: `let p = Point(1, 2)`
	if h, ok := info.HoverAt(21, 10); !ok || !strings.Contains(h.Contents, "type Point = record") || !strings.Contains(h.Contents, "x: Int") {
		t.Errorf("hover on Point: ok=%v, contents=%q", ok, h.Contents)
	}
	// Choice `Shape` on line 10: `type Shape = choice`
	if h, ok := info.HoverAt(10, 7); !ok || !strings.Contains(h.Contents, "type Shape = choice") || !strings.Contains(h.Contents, "Circle(radius: Int)") {
		t.Errorf("hover on Shape: ok=%v, contents=%q", ok, h.Contents)
	}
	// Imported `math.add` on line 18: `    let sum = math.add(n, n)`
	if h, ok := info.HoverAt(18, 17); !ok || !strings.Contains(h.Contents, "word math.add(a: Int, b: Int) -> Int") || !strings.Contains(h.Contents, "Adds two integers.") {
		t.Errorf("hover on math.add: ok=%v, contents=%q", ok, h.Contents)
	}
	// Local binding `sum` on line 19: `    sum + MAX`
	if h, ok := info.HoverAt(19, 6); !ok || !strings.Contains(h.Contents, "sum: Int") {
		t.Errorf("hover on local binding sum: ok=%v, contents=%q", ok, h.Contents)
	}
	// Parameter `n` on line 18: `    let sum = math.add(n, n)`
	if h, ok := info.HoverAt(18, 24); !ok || !strings.Contains(h.Contents, "n: Int") {
		t.Errorf("hover on param n: ok=%v, contents=%q", ok, h.Contents)
	}
	// Host word `list.length` on line 24: `print(list.length([1, 2]))`
	if h, ok := info.HoverAt(24, 10); !ok || !strings.Contains(h.Contents, "list.length") {
		t.Errorf("hover on host word list.length: ok=%v, contents=%q", ok, h.Contents)
	}

	// 3. Definition
	// `use math` on line 1 -> /proj/math.zhex:1:1
	if loc, ok := info.DefinitionAt(1, 6); !ok || loc.File != "/proj/math.zhex" || loc.Line != 1 || loc.Column != 1 {
		t.Errorf("def on use math: ok=%v, loc=%+v", ok, loc)
	}
	// `double` call on line 23 -> /proj/main.zhex:17
	if loc, ok := info.DefinitionAt(23, 12); !ok || loc.File != "/proj/main.zhex" || loc.Line != 17 {
		t.Errorf("def on double: ok=%v, loc=%+v", ok, loc)
	}
	// `math.add` on line 18 -> /proj/math.zhex:9
	if loc, ok := info.DefinitionAt(18, 17); !ok || loc.File != "/proj/math.zhex" || loc.Line != 9 {
		t.Errorf("def on math.add: ok=%v, loc=%+v", ok, loc)
	}
	// `math.OFFSET` on line 23 -> /proj/math.zhex:2
	if loc, ok := info.DefinitionAt(23, 21); !ok || loc.File != "/proj/math.zhex" || loc.Line != 2 {
		t.Errorf("def on math.OFFSET: ok=%v, loc=%+v", ok, loc)
	}
	// `math.Vec` on line 22 -> /proj/math.zhex:4
	if loc, ok := info.DefinitionAt(22, 12); !ok || loc.File != "/proj/math.zhex" || loc.Line != 4 {
		t.Errorf("def on math.Vec: ok=%v, loc=%+v", ok, loc)
	}
	// local `sum` on line 19 -> /proj/main.zhex:18
	if loc, ok := info.DefinitionAt(19, 6); !ok || loc.File != "/proj/main.zhex" || loc.Line != 18 {
		t.Errorf("def on local sum: ok=%v, loc=%+v", ok, loc)
	}

	// 4. Completions
	// `math.` -> add, OFFSET, Vec (no _helper)
	modItems := info.CompletionsAt(20, 1, "math.")
	labels := make(map[string]CompletionItemInfo)
	for _, item := range modItems {
		labels[item.Label] = item
	}
	for _, want := range []string{"add", "OFFSET", "Vec"} {
		if _, ok := labels[want]; !ok {
			t.Errorf("math. completions missing %q: %+v", want, modItems)
		}
	}
	if _, ok := labels["_helper"]; ok {
		t.Errorf("math. completions should exclude private _helper")
	}

	// `list.` -> append, length, ...
	listItems := info.CompletionsAt(20, 1, "list.")
	listLabels := make(map[string]bool)
	for _, item := range listItems {
		listLabels[item.Label] = true
	}
	if !listLabels["append"] || !listLabels["length"] {
		t.Errorf("list. completions missing append/length: %+v", listItems)
	}

	// Unqualified completions include local words, consts, types, modules, host words, keywords.
	allItems := info.CompletionsAt(20, 1, "")
	allLabels := make(map[string]bool)
	for _, item := range allItems {
		allLabels[item.Label] = true
	}
	for _, want := range []string{"double", "MAX", "Point", "math", "print", "word", "collect"} {
		if !allLabels[want] {
			t.Errorf("local completions missing %q", want)
		}
	}
}

func TestInspectConstHoverStructuralValues(t *testing.T) {
	src := strings.Join([]string{
		"const MAX = 3",
		"const LABEL = \"hi\"",
		"const FLAG = true",
		"",
		"type Point = record",
		"    x: Int",
		"    y: Int",
		"",
		"type Shape = choice",
		"    Empty",
		"    Circle(radius: Int)",
		"",
		"const ORIGIN = Point(3, 4)",
		"const S: Shape = Shape.Circle(5)",
		"const E: Shape = Shape.Empty",
		"const N: Option<Int> = Option.None",
		"const M: Option<Int> = Option.Some(9)",
	}, "\n")

	info, err := Inspect("/proj/main.zhex", src, nil)
	if err != nil {
		t.Fatalf("Inspect failed: %v", err)
	}
	cases := []struct {
		line int
		col  int
		want string
	}{
		{1, 7, "const MAX: Int = 3"},
		{2, 7, "const LABEL: String = \"hi\""},
		{3, 7, "const FLAG: Bool = true"},
		{13, 7, "const ORIGIN: Point = Point(x: 3, y: 4)"},
		{14, 7, "const S: Shape = Shape.Circle(5)"},
		{15, 7, "const E: Shape = Shape.Empty"},
		{16, 7, "const N: Option<Int> = Option.None"},
		{17, 7, "const M: Option<Int> = Option.Some(9)"},
	}
	for _, tc := range cases {
		h, ok := info.HoverAt(tc.line, tc.col)
		if !ok || !strings.Contains(h.Contents, tc.want) {
			t.Errorf("hover at %d,%d: ok=%v contents=%q, want %q", tc.line, tc.col, ok, h.Contents, tc.want)
		}
	}
}

func TestInspectHoverBuiltinRecordConstructors(t *testing.T) {
	src := strings.Join([]string{
		"const N: Option<Int> = Option.None",
		"const M: Option<Int> = Option.Some(9)",
		"let j = Json.Text(\"x\")",
		"let k: Json = Json.Null",
	}, "\n")

	info, err := Inspect("/proj/main.zhex", src, nil)
	if err != nil {
		t.Fatalf("Inspect failed: %v", err)
	}
	cases := []struct {
		line int
		col  int
		want string
	}{
		{1, 24, "(built-in) Option.None"},
		{2, 24, "(built-in) Option.Some(value: Int) -> Option<Int>"},
		{3, 9, "(built-in) Json.Text(value: String) -> Json"},
		{4, 15, "(built-in) Json.Null"},
	}
	for _, tc := range cases {
		h, ok := info.HoverAt(tc.line, tc.col)
		if !ok || !strings.Contains(h.Contents, tc.want) {
			t.Errorf("hover at %d,%d: ok=%v contents=%q, want %q", tc.line, tc.col, ok, h.Contents, tc.want)
		}
	}
}

func TestInspectCompletionsNestedBlockBindings(t *testing.T) {
	src := strings.Join([]string{
		"word work(n: Int) -> Int",
		"    let base = n * 2",
		"    if n > 1",
		"        let inner = base + 1",
		"        print(inner)",
		"    else",
		"        let other = 5",
		"        print(other)",
		"    for i in range(0, 3)",
		"        let step = base + i",
		"        print(step)",
		"    let done = base",
		"    done",
	}, "\n")

	info, err := Inspect("/proj/main.zhex", src, nil)
	if err != nil {
		t.Fatalf("Inspect failed: %v", err)
	}
	has := func(line int, label string) bool {
		for _, item := range info.CompletionsAt(line, 1, "") {
			if item.Label == label && item.Kind == "variable" {
				return true
			}
		}
		return false
	}
	// Inside the if body: its own binding, the outer binding, and the parameter.
	for _, label := range []string{"inner", "base", "n"} {
		if !has(5, label) {
			t.Errorf("completions at line 5 missing %q", label)
		}
	}
	// Inside the else body: the if body's binding is out of scope.
	if has(8, "inner") {
		t.Errorf("completions at line 8 offer if-body binding %q", "inner")
	}
	if !has(8, "other") || !has(8, "base") {
		t.Errorf("completions at line 8 missing other/base")
	}
	// Inside the for body: the loop binding and outer bindings, not the branch bindings.
	for _, label := range []string{"step", "i", "base"} {
		if !has(11, label) {
			t.Errorf("completions at line 11 missing %q", label)
		}
	}
	if has(11, "inner") || has(11, "other") {
		t.Errorf("completions at line 11 offer branch bindings")
	}
	// After the blocks: only the word's own scope survives.
	for _, label := range []string{"base", "done", "n"} {
		if !has(13, label) {
			t.Errorf("completions at line 13 missing %q", label)
		}
	}
	for _, label := range []string{"inner", "other", "step", "i"} {
		if has(13, label) {
			t.Errorf("completions at line 13 offer block-local binding %q", label)
		}
	}
}

func TestInspectErrorTolerantFallback(t *testing.T) {
	// Valid syntax, type error on line 6.
	src := strings.Join([]string{
		"const LIMIT = 5",
		"",
		"word greet(name: String) -> String",
		"    name",
		"",
		"let broken = greet(42)",
		"",
	}, "\n")

	info, err := Inspect("/proj/broken.zhex", src, nil)
	if err == nil {
		t.Fatal("expected type error")
	}
	if info == nil {
		t.Fatal("expected non-nil FileInfo on type error")
	}
	syms := info.Symbols()
	if len(syms) != 2 || syms[0].Name != "LIMIT" || syms[1].Name != "greet" {
		t.Fatalf("expected symbols from parse fallback, got %+v", syms)
	}
	items := info.CompletionsAt(6, 1, "gr")
	found := false
	for _, item := range items {
		if item.Label == "greet" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected greet completion in fallback mode, got %+v", items)
	}
}

// TestKeywordsIncludeDefer (#348): defer joins the reserved keywords, so
// REPL/LSP completion offers it and the reserved-name rules reject it.
func TestKeywordsIncludeDefer(t *testing.T) {
	kws := Keywords()
	found := false
	for _, k := range kws {
		if k == "defer" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Keywords() = %v, want defer listed", kws)
	}
	if !Reserved("defer") {
		t.Fatal("Reserved(\"defer\") = false, want true")
	}
}

func TestInspectStdModuleHoverDefinitionCompletions(t *testing.T) {
	src := "use std/math\nlet n = math.min(3, 5)\n"
	info, err := Inspect("main.zhex", src, nil)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	// Hover on math.min shows signature and doc.
	if h, ok := info.HoverAt(2, 13); !ok || !strings.Contains(h.Contents, "word math.min(left: Int, right: Int) -> Int") || !strings.Contains(h.Contents, "The smaller of two integers.") {
		t.Errorf("hover on math.min: ok=%v contents=%q", ok, h.Contents)
	}
	// Hover on the use directive shows the std path.
	if h, ok := info.HoverAt(1, 6); !ok || !strings.Contains(h.Contents, "use std/math") || !strings.Contains(h.Contents, "std/math.zhex") {
		t.Errorf("hover on use std/math: ok=%v contents=%q", ok, h.Contents)
	}
	// Definition of math.min points into the embedded module.
	if loc, ok := info.DefinitionAt(2, 13); !ok || loc.File != "std/math.zhex" || loc.Line != 11 {
		t.Errorf("definition of math.min: ok=%v loc=%+v", ok, loc)
	}
	// Definition of the use directive points at std/math.zhex line 1.
	if loc, ok := info.DefinitionAt(1, 6); !ok || loc.File != "std/math.zhex" || loc.Line != 1 || loc.Column != 1 {
		t.Errorf("definition of use std/math: ok=%v loc=%+v", ok, loc)
	}
	// math. completions include public words and exclude private _less.
	labels := map[string]CompletionItemInfo{}
	for _, item := range info.CompletionsAt(2, 1, "math.") {
		labels[item.Label] = item
	}
	for _, want := range []string{"min", "max", "clamp"} {
		if _, ok := labels[want]; !ok {
			t.Errorf("math. completions missing %q: %+v", want, info.CompletionsAt(2, 1, "math."))
		}
	}
	if _, ok := labels["_less"]; ok {
		t.Errorf("math. completions must exclude private _less")
	}
	// std/ prefix completions include the shipped modules.
	stdItems := info.CompletionsAt(1, 1, "std/")
	stdDetails := map[string]string{}
	for _, item := range stdItems {
		stdDetails[item.Label] = item.Detail
	}
	for _, name := range []string{"std/acp", "std/http", "std/jsonrpc", "std/math", "std/mcp", "std/oauth", "std/process", "std/sse"} {
		if stdDetails[name] != "standard module" {
			t.Errorf("std/ completions = %+v, want %s present with Detail standard module", stdItems, name)
		}
	}
	partial := info.CompletionsAt(1, 1, "std/ma")
	if len(partial) != 1 || partial[0].Label != "std/math" {
		t.Errorf("std/ma completions = %+v, want std/math", partial)
	}
}

func TestInspectStdModuleUncheckedFallback(t *testing.T) {
	// Type error after a std use: parse fallback still routes through the embedded FS.
	src := "use std/math\nlet n = math.min(1, 2)\nlet bad: Int = \"x\"\n"
	info, err := Inspect("main.zhex", src, nil)
	if err == nil {
		t.Fatal("expected type error")
	}
	if info == nil {
		t.Fatal("expected non-nil FileInfo on type error")
	}
	if h, ok := info.HoverAt(2, 13); !ok || !strings.Contains(h.Contents, "word math.min(left: Int, right: Int) -> Int") {
		t.Errorf("fallback hover on math.min: ok=%v contents=%q", ok, h.Contents)
	}
	if loc, ok := info.DefinitionAt(2, 13); !ok || loc.File != "std/math.zhex" || loc.Line != 11 {
		t.Errorf("fallback definition of math.min: ok=%v loc=%+v", ok, loc)
	}

	// Parse failure: scanned uses still find the embedded module for completions.
	broken := "use std/math\nlet x = (1\n"
	info, err = Inspect("main.zhex", broken, nil)
	if err == nil || info == nil {
		t.Fatalf("expected parse error with non-nil info, err=%v info=%v", err, info)
	}
	found := false
	for _, item := range info.CompletionsAt(2, 1, "math.") {
		if item.Label == "min" {
			found = true
		}
	}
	if !found {
		t.Errorf("parse-fallback math. completions missing min: %+v", info.CompletionsAt(2, 1, "math."))
	}
}

func TestInspectStdCompletionsScopeConstFieldsAndSpacedUse(t *testing.T) {
	// Typing "std" on an expression line must complete locals/words, not hijack with std/math.
	src := "let stdout = 1\nlet x = std\n"
	info, _ := Inspect("main.zhex", src, nil)
	items := info.CompletionsAt(2, 12, "std")
	hasStdout, hasStdMath := false, false
	for _, it := range items {
		if it.Label == "stdout" {
			hasStdout = true
		}
		if it.Label == "std/math" {
			hasStdMath = true
		}
	}
	if !hasStdout || hasStdMath {
		t.Fatalf("expression std completions = %+v, want stdout and not std/math", items)
	}

	// Field completions on a constant record imported from a std module.
	t.Run("std const fields", func(t *testing.T) {
		withStdFS(t, map[string]string{
			"geo": "type Point = record\n    x: Int\n    y: Int\nconst ORIGIN = Point(0, 0)\n",
		})
		geoSrc := "use std/geo\nlet n = geo.ORIGIN.x\n"
		geoInfo, err := Inspect("main.zhex", geoSrc, nil)
		if err != nil {
			t.Fatalf("Inspect geo: %v", err)
		}
		fields := geoInfo.CompletionsAt(2, 20, "geo.ORIGIN.")
		hasX, hasY := false, false
		for _, it := range fields {
			if it.Label == "x" {
				hasX = true
			}
			if it.Label == "y" {
				hasY = true
			}
		}
		if !hasX || !hasY {
			t.Fatalf("std const record field completions = %+v, want x and y", fields)
		}
	})

	// Spaced use std / math still works in parse-error fallback.
	spacedBroken := "use std / math\nlet x = (1\n"
	spacedInfo, err := Inspect("main.zhex", spacedBroken, nil)
	if err == nil || spacedInfo == nil {
		t.Fatalf("expected parse error with non-nil info, err=%v info=%v", err, spacedInfo)
	}
	foundMin := false
	for _, it := range spacedInfo.CompletionsAt(2, 1, "math.") {
		if it.Label == "min" {
			foundMin = true
		}
	}
	if !foundMin {
		t.Fatalf("spaced use std / math fallback completions missing min: %+v", spacedInfo.CompletionsAt(2, 1, "math."))
	}

	// Loop variables from for-collection / for-lines / for-console must not leak after the loop.
	loopSrc := "for item in [1, 2]\n    print(item)\nfor line in file.stream(\"a.txt\")\n    print(line)\nfor cline in console.lines()\n    print(cline)\nlet done = 1\n"
	loopInfo, err := Inspect("main.zhex", loopSrc, nil)
	if err != nil {
		t.Fatalf("Inspect loopSrc: %v", err)
	}
	afterLoop := loopInfo.CompletionsAt(7, 1, "")
	for _, it := range afterLoop {
		if it.Label == "item" || it.Label == "line" || it.Label == "cline" {
			t.Fatalf("loop variable %q leaked after loop into completions: %+v", it.Label, afterLoop)
		}
	}

	// Parse-error fallback must support subfolder imports and `as` aliases.
	subResolve := mapResolver(map[string]string{
		"ui/screen.zhex": "word draw() -> Int\n    1\n",
	})
	for _, tc := range []struct{ name, src, prefix, want string }{
		{"subfolder", "use ui/screen\nlet x = (1\n", "screen.", "draw"},
		{"subfolder alias", "use ui/screen as scr\nlet x = (1\n", "scr.", "draw"},
		{"std alias", "use std/math as m\nlet x = (1\n", "m.", "min"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info, err := Inspect("main.zhex", tc.src, subResolve)
			if err == nil || info == nil {
				t.Fatalf("expected parse error with non-nil info, err=%v info=%v", err, info)
			}
			found := false
			for _, it := range info.CompletionsAt(2, 1, tc.prefix) {
				if it.Label == tc.want {
					found = true
				}
			}
			if !found {
				t.Fatalf("%s fallback completions for %q missing %q: %+v", tc.name, tc.prefix, tc.want, info.CompletionsAt(2, 1, tc.prefix))
			}
		})
	}
}
