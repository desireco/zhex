package lang

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runNamedSource(t *testing.T, source string) string {
	t.Helper()
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestNamedWordArgumentsEvaluateSourceOrderAndDefaults(t *testing.T) {
	source := `word mark(value: Int) -> Int
    print(value)
    value
word greet(name: String, greeting: String = "Hello", mark: String = "!") -> String
    $"{greeting} {name}{mark}"
print(greet("Ada", mark: "?"))
print(greet(name: "Bob", greeting: "Hi"))
print(greet(mark: "!", name: "Cy"))
print(greet("Dee"))
print(greet(greeting: "Yo", name: "Eve"))
type P = record
    a: Int
    b: Int = mark(2)
    c: Int = mark(3)
let p = P(1, c: 5)
print(p.a + p.b + p.c)
let q = P(a: mark(10), c: mark(30))
print(q.b)
let r = P(c: mark(40), a: 4)
print(r.b)
`
	want := strings.Join([]string{
		"Hello Ada?",
		"Hi Bob!",
		"Hello Cy!",
		"Hello Dee!",
		"Yo Eve!",
		"2", "8",
		"10", "30", "2", "2",
		"40", "2", "2",
	}, "\n") + "\n"
	if got := runNamedSource(t, source); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestNamedWordArgumentsFlowPartialsAndModule(t *testing.T) {
	files := mapResolver(map[string]string{
		"greet.zhex": `word greet(name: String, greeting: String = "Hello", mark: String = "!") -> String
    $"{greeting} {name}{mark}"
`,
	})
	source := `use greet
flow "Ada"
    greet.greet(mark: "?")
    print
let a = greet.greet(_, mark: "?")
print(a("Ada"))
let b = greet.greet("Ada", mark: _)
print(b("!"))
let c = greet.greet(mark: "?", name: "Zed")
print(c)
let d = greet.greet("Ada", greeting: "Hi")
print(d)
let e = greet.greet(_, mark: "!")
print(e("Ada"))
`
	program, err := CompileModules("main.zhex", source, files)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := program.Run(strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	want := "Hello Ada?\nHello Ada?\nHello Ada!\nHello Zed?\nHi Ada!\nHello Ada!\n"
	if out.String() != want {
		t.Fatalf("got %q want %q", out.String(), want)
	}
}

func TestNamedWordArgumentsBuiltinBoolAndDefaults(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "named")
	nested := filepath.Join(base, "a", "b")
	log := filepath.Join(dir, "log.txt")
	source := `file.make-folder(` + `"` + nested + `"` + `, parents: true) try
file.write("one\n", "` + log + `") try
file.write("two\n", "` + log + `", append: true) try
print(file.read("` + log + `") try)
print(text.pad-left("7", width: 3, fill: "0"))
print(text.pad-left("7", width: 3))
print(text.slice(text: "abcdef", start: 2, end: 4))
print(text.slice(text: "abcdef", start: 2))
`
	want := "one\ntwo\n\n007\n  7\ncd\ncdef\n"
	if got := runNamedSource(t, source); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if _, err := os.Stat(nested); err != nil {
		t.Fatalf("nested folder not created: %v", err)
	}
}

func TestNamedWordArgumentsRefusals(t *testing.T) {
	tests := []struct {
		name   string
		source string
		code   string
		line   int
		col    int
		msg    string
		hint   string
	}{
		{
			name:   "positional after named",
			source: "word greet(name: String, mark: String = \"!\") -> String\n    name + mark\nprint(greet(mark: \"?\", \"Ada\"))\n",
			code:   "argument-type",
			line:   3,
			col:    24,
			msg:    "positional argument cannot follow a named argument",
			hint:   "write positional arguments before named ones",
		},
		{
			name:   "missing required named",
			source: "word greet(name: String, mark: String = \"!\") -> String\n    name + mark\nprint(greet(mark: \"?\"))\n",
			code:   "argument-count",
			line:   3,
			col:    7,
			msg:    `greet requires parameter "name"`,
			hint:   "pass a value for name",
		},
		{
			name:   "duplicate named",
			source: "word greet(name: String, mark: String = \"!\") -> String\n    name + mark\nprint(greet(\"Ada\", mark: \"?\", mark: \"!\"))\n",
			code:   "duplicate-name",
			line:   3,
			col:    31,
			msg:    `parameter "mark" is supplied more than once`,
			hint:   `keep one value for "mark"`,
		},
		{
			name:   "duplicate positional and named",
			source: "word greet(name: String, mark: String = \"!\") -> String\n    name + mark\nprint(greet(\"Ada\", name: \"Bob\"))\n",
			code:   "duplicate-name",
			line:   3,
			col:    20,
			msg:    `parameter "name" is supplied more than once`,
			hint:   `keep one value for "name"`,
		},
		{
			name:   "unknown name hint",
			source: "word greet(name: String, mark: String = \"!\") -> String\n    name + mark\nprint(greet(\"Ada\", mrk: \"?\"))\n",
			code:   "unknown-name",
			line:   3,
			col:    20,
			msg:    `greet has no parameter "mrk"`,
			hint:   `did you mean "mark"?`,
		},
		{
			name:   "bare form no names",
			source: "word greet(name: String, mark: String = \"!\") -> String\n    name + mark\ngreet \"Ada\", mark: \"?\"\n",
			code:   "argument-type",
			line:   3,
			col:    14,
			msg:    "named arguments require parentheses",
			hint:   "write the call with parentheses",
		},
		{
			name:   "function value has no names",
			source: "word greet(name: String, mark: String = \"!\") -> String\n    name + mark\nlet f = greet _\nprint(f(name: \"Ada\"))\n",
			code:   "argument-type",
			line:   4,
			col:    9,
			msg:    "f is a function value, whose type has no parameter names",
			hint:   "call it with positional arguments only",
		},
		{
			name:   "choice constructor still positional",
			source: "print(Option.Some(value: 1))\n",
			code:   "argument-type",
			line:   1,
			col:    19,
			msg:    "choice constructors take positional arguments",
			hint:   "pass the payload values of Option.Some in order",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Compile("test.zhex", tc.source)
			if err == nil {
				t.Fatal("accepted invalid call")
			}
			info, ok := UnwrapDiagnostic(err)
			if !ok {
				t.Fatalf("not a diagnostic: %v", err)
			}
			if info.Code != tc.code || info.Line != tc.line || info.Column != tc.col {
				t.Fatalf("got %s at %d:%d, want %s at %d:%d\n%s", info.Code, info.Line, info.Column, tc.code, tc.line, tc.col, err)
			}
			if !strings.Contains(info.Message, tc.msg) {
				t.Fatalf("message %q missing %q", info.Message, tc.msg)
			}
			if !strings.Contains(info.Hint, tc.hint) {
				t.Fatalf("hint %q missing %q", info.Hint, tc.hint)
			}
		})
	}
}

func TestBuiltinParamNamesMatchInferenceTables(t *testing.T) {
	for name := range inferenceBuiltins {
		if _, ok := builtinParams[name]; !ok {
			t.Errorf("inferenceBuiltins has %s with no parameter names", name)
		}
	}
	for name := range inferenceArities {
		if _, ok := builtinParams[name]; !ok {
			t.Errorf("inferenceArities has %s with no parameter names", name)
		}
	}
	for name := range builtinTrailingDefaults {
		if _, ok := builtinParams[name]; !ok {
			t.Errorf("builtinTrailingDefaults has %s with no parameter names", name)
		}
	}
	for _, name := range hostWords {
		expected := -1
		if bounds, ok := inferenceArities[name]; ok {
			expected = bounds[1]
		}
		if sig, ok := inferenceBuiltins[name]; ok {
			if expected >= 0 && expected != len(sig.params) {
				t.Errorf("%s: inferenceArities max %d != inferenceBuiltins params %d", name, expected, len(sig.params))
			}
			expected = len(sig.params)
		}
		if d, ok := builtinTrailingDefaults[name]; ok {
			if expected >= 0 && expected != d.arity {
				t.Errorf("%s: earlier max %d != builtinTrailingDefaults arity %d", name, expected, d.arity)
			}
			expected = d.arity
		}
		if expected >= 0 && len(builtinParams[name]) != expected {
			t.Errorf("%s has %d parameter names, tables say max %d", name, len(builtinParams[name]), expected)
		}
	}
}

func TestBuiltinParamNamesMatchTablesAndInventory(t *testing.T) {
	for _, name := range hostWords {
		names, ok := builtinParams[name]
		if !ok {
			t.Errorf("host word %s has no parameter names", name)
			continue
		}
		seen := map[string]bool{}
		for _, p := range names {
			if p == "" || seen[p] {
				t.Errorf("%s has an empty or repeated parameter name %q in %v", name, p, names)
			}
			seen[p] = true
		}
	}
	for name, names := range builtinParams {
		if !HostWord(name) && name != "range" {
			t.Errorf("builtinParams has %s, not a host word", name)
		}
		min, max := builtinCallArity(name)
		if len(names) != max {
			t.Errorf("%s has %d parameter names, max arity is %d", name, len(names), max)
		}
		if min > max {
			t.Errorf("%s min %d > max %d", name, min, max)
		}
	}
	if got := builtinParams["file.lock"]; strings.Join(got, ",") != "path,shared,wait" {
		t.Errorf("file.lock names = %v", got)
	}
	if got := builtinParams["file.write-bytes"]; strings.Join(got, ",") != "bytes,path,append" {
		t.Errorf("file.write-bytes names = %v", got)
	}
}

func TestNamedWordArgumentsAllTargets(t *testing.T) {
	source := `word mark(value: Int) -> Int
    print(value)
    value
word greet(name: String, greeting: String = "Hello", mark: String = "!") -> String
    $"{greeting} {name}{mark}"
type P = record
    a: Int
    b: Int = mark(2)
    c: Int = 3
print(greet("Ada", mark: "?"))
print(greet(name: "Bob", greeting: "Hi"))
let p = P(1, c: mark(5))
print(p.a + p.b + p.c)
print(text.slice(text: "abcdef", start: 2, end: 4))
print(text.slice("abcdef", start: 2))
let problem = error.new(code: "app", message: "bad")
print(error.code(error: problem))
let make = error.new(code: _, message: "bad")
let problem2 = make("app2")
print(error.code(problem2))
flow "Cy"
    greet(mark: "!")
    print
let g = greet(_, mark: "?")
print(g("Dee"))
let cut = text.slice(_, start: 2, end: 4)
print(cut("abcdef"))
`
	want := runNamedSource(t, source)
	// WebAssembly runs the same program with defaults expanded at the call.
	if got := assembleAndRun(t, watOf(t, source)); got != want {
		t.Fatalf("wasm output %q, interpreter %q", got, want)
	}
	// Native emits and compiles the same program.
	goSource, err := compileNative(t, source)
	if err != nil {
		t.Fatalf("native compile: %v", err)
	}
	for _, wantText := range []string{"func greet(", "func mark(", "zhexrt.TextSlice("} {
		if !strings.Contains(goSource, wantText) {
			t.Fatalf("native Go misses %q:\n%s", wantText, goSource)
		}
	}
}

func TestNamedWordArgumentsFormatterAndInspect(t *testing.T) {
	source := "word greet(name: String, greeting: String = \"Hello\", mark: String = \"!\") -> String\n    $\"{greeting} {name}{mark}\"\nlet x = greet(\"Ada\", mark: \"?\")\nprint(x)\n"
	formatted, err := FormatSource(source)
	if err != nil {
		t.Fatal(err)
	}
	if formatted != source {
		t.Fatalf("formatter changed names:\n%s", formatted)
	}
	info, err := Inspect("test.zhex", source, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Line 3: let x = greet("Ada", mark: "?")
	if h, ok := info.HoverAt(3, 24); !ok || !strings.Contains(h.Contents, "mark: String") {
		t.Fatalf("hover on named arg = %+v, ok=%v", h, ok)
	}
	items := info.CompletionsAt(3, 24, "ma")
	found := false
	for _, item := range items {
		if item.Label == "mark" {
			found = true
		}
	}
	if !found {
		t.Fatalf("named arg completion missing mark: %+v", items)
	}
	// The names of the file itself stay on offer inside a call.
	found = false
	for _, item := range info.CompletionsAt(3, 24, "gree") {
		found = found || item.Label == "greet"
	}
	if !found {
		t.Fatal("completion inside a call hides the words of the file")
	}
}

// The programs of the target tests: their whole output, and the formatter
// leaves them alone.
func TestNamedArgumentPrograms(t *testing.T) {
	for name, want := range map[string]string{
		"named-args-defaults": "126\n127\n225\n226\n227\n253\n15\n17\n55\n",
		"named-args-order":    "false\ntrue\nsay 0\nsay 1\nsay 2\nsay 3\nsay 7\nsay 8\nfalse\n11100\n10307\n21100\nsay 3\n3\n5\nu 2 1\nsay 1\nsay 2\nu 3 3\ntrue\n[P(a: 1, b: 2, c: [1]), P(a: 2, b: 2, c: [2])]\nP(a: 1, b: 9, c: [1])\nsay 4\n14\nu 3 4\nu -1 8\nc\n",
		"named-args-flows":    "b\n2\n3\n[1, 2, 3]\n6\n5\n1\n4\nfour\n",
		"named-args":          "Hello Ada?\nHello Bo?\nsay 1\nsay 2\ndefault\n24001\nsay 1\nsay 2\nsay 3\n10302\nP(a: 1, b: 2, c: 5)\nsay 9\nsay 8\nP(a: 8, b: 2, c: 9)\nHello Ada?\nYo Hello Ada?!\nHello Zed#\nHey Al!\n6\n77\nHello x.,Hello y.\nin Hello T~ text\naba\nello\nel\n0\n2\n4\nsay 4\nbody\nHello defer4\n",
	} {
		source, err := os.ReadFile("../wasm/testdata/" + name + ".zhex")
		if err != nil {
			t.Fatal(err)
		}
		if got := runNamedSource(t, string(source)); got != want {
			t.Errorf("%s: output %q", name, got)
		}
		if formatted, err := FormatSource(string(source)); err != nil || formatted != string(source) {
			t.Errorf("%s: error %v, formatted %q", name, err, formatted)
		}
	}
}

func TestNamedArgumentOfTheWrongType(t *testing.T) {
	_, err := runTextBlock(t, "word greet(name: String, mark: String = \"!\") -> String\n    name + mark\nprint(greet(\"Ada\", mark: 5))\n")
	if err == nil || !strings.Contains(err.Error(), `argument "mark" of greet requires type String, found Int`) {
		t.Fatalf("got %v", err)
	}
}

func TestNamedWordArgumentsModuleDefaultsAndConstRecords(t *testing.T) {
	files := mapResolver(map[string]string{
		"math.zhex": `word fallback() -> Int
    print("fallback")
    7
word choose(n: Int, a: Int = fallback(), b: Int = 9) -> Int
    n + a + b
`,
	})
	source := `use math
print(math.choose(1, b: 20))
type Pair = record
    a: Int
    b: Int = 2
    c: Int = 3
const pair = Pair(1, c: 5)
print(pair.a + pair.b + pair.c)
`
	program, err := CompileModules("main.zhex", source, files)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := program.Run(strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "fallback\n28\n8\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestLLMSBuiltinSignaturesUseCheckerNames(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "site", "llms.txt"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for i := 0; i < len(text); i++ {
		if text[i] != '`' {
			continue
		}
		end := strings.IndexByte(text[i+1:], '`')
		if end < 0 {
			break
		}
		span := text[i+1 : i+1+end]
		i += end + 1
		open := strings.IndexByte(span, '(')
		if open <= 0 || !HostWord(span[:open]) {
			continue
		}
		word := span[:open]
		depth := 0
		closeAt := -1
		for j := open; j < len(span); j++ {
			switch span[j] {
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					closeAt = j
				}
			}
			if closeAt >= 0 {
				break
			}
		}
		if closeAt < 0 || !strings.Contains(span[closeAt+1:], "->") {
			continue
		}
		argsText := span[open+1 : closeAt]
		if strings.ContainsAny(argsText, "[<") || strings.Contains(argsText, "...") {
			continue
		}
		argsText = strings.ReplaceAll(argsText, "\n", " ")
		var parts []string
		var cur strings.Builder
		depth = 0
		for _, r := range argsText {
			switch r {
			case '<', '(':
				depth++
			case '>', ')':
				depth--
			}
			if r == ',' && depth == 0 {
				parts = append(parts, strings.TrimSpace(cur.String()))
				cur.Reset()
				continue
			}
			cur.WriteRune(r)
		}
		if s := strings.TrimSpace(cur.String()); s != "" {
			parts = append(parts, s)
		}
		var names []string
		ok := true
		for _, part := range parts {
			if part == "" || strings.HasPrefix(part, "...") {
				ok = false
				break
			}
			cut := strings.IndexAny(part, ":=")
			name := part
			if cut >= 0 {
				name = part[:cut]
			}
			name = strings.TrimSpace(name)
			if !isPlainName(name) {
				ok = false
				break
			}
			names = append(names, name)
		}
		if !ok {
			continue
		}
		want := builtinParams[word]
		if len(names) > len(want) {
			t.Errorf("llms signature %s has more parameters than builtinParams %v", span, want)
			continue
		}
		for j, name := range names {
			if name != want[j] {
				t.Errorf("llms signature %s parameter %d = %q, want %q", span, j+1, name, want[j])
			}
		}
	}
}

func isPlainName(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if (r >= 'a' && r <= 'z') || r == '-' || r == '_' || (i > 0 && r >= '0' && r <= '9') {
			continue
		}
		return false
	}
	return true
}
