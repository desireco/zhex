package lang

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// runShow runs one program and returns its stdout, failing on error.
func runShow(t *testing.T, source string) string {
	t.Helper()
	var out strings.Builder
	if err := Run("show.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	return out.String()
}

// TestValueShowSharedTable runs the one table every target shares
// (internal/wasm/testdata/value-show.zhex) and pins its golden output:
// quoted texts with escapes, named record fields, choices with their
// type, maps in insertion order, deep nesting ending in …, and the
// opaque kinds named in <...>.
func TestValueShowSharedTable(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "wasm", "testdata", "value-show.zhex"))
	if err != nil {
		t.Fatal(err)
	}
	parts := make([]string, 60)
	for i := range parts {
		parts[i] = strconv.Itoa(i)
	}
	many := "[" + strings.Join(parts, ", ") + "]"
	long := "\"" + strings.Repeat("ab", 100) + "\""
	want := strings.Join([]string{
		`42`,
		`-7`,
		`9223372036854775807`,
		`true`,
		`false`,
		`"Fix it"`,
		`""`,
		`"a\"b\\c"`,
		`"one\ntwo\ttab\rCR"`,
		`"héllo 😀"`,
		`"bell\a"`,
		`"one\ntwo"`,
		`Ticket(number: 12, title: "Fix it")`,
		`Ticket(number: 3, title: "Ship it\nnow")`,
		`Ticket(number: 12, title: "Fix it")`,
		`[Ticket(number: 12, title: "Fix it"), Ticket(number: 3, title: "Ship it")]`,
		`{"t": [Ticket(number: 1, title: "a")]}`,
		`(cols: 80, rows: 24)`,
		`(cols: 80, rows: 24)`,
		`[(cols: 1, rows: 2), (cols: 3, rows: 4)]`,
		`Shape.Square(5)`,
		`Shape.Empty`,
		`[Shape.Square(2), Shape.Empty]`,
		`Option.Some(42)`,
		`Option.None`,
		`Option.Some([1, 2])`,
		`Option.Some(Option.Some("x"))`,
		`Option.Some(Shape.Empty)`,
		`[[1, 2], [3]]`,
		`["a", "b"]`,
		`[true, false]`,
		`[]`,
		`[[], [1]]`,
		many,
		long,
		`{"Ada": 10, "Bob": 20}`,
		`{"b": 9, "a": 1}`,
		`{"a": 1, "b": 5}`,
		`{1: "one", 2: "two"}`,
		`{true: 7}`,
		`{}`,
		`{"b", "a"}`,
		`{3}`,
		`array[2 3][7, 7, 7, 7, 7, 7]`,
		`array[2 2]["x", "x", "x", "x"]`,
		`array[0][]`,
		`bytes(3)`,
		`bytes(0)`,
		`[bytes(1), bytes(0)]`,
		`1.5s`,
		`1h30m0s`,
		`Json.Object({"a": Json.List([Json.Number("1"), Json.Text("x"), Json.Bool(true), Json.Null]), "b": Json.Number("1.50")})`,
		`Json.Null`,
		`Json.Text("héllo")`,
		`Json.List([Json.Number("1"), Json.List([Json.Number("2")])])`,
		`Json.Object({})`,
		`Json.List([])`,
		`Json.List([Json.List([Json.List([Json.List([…])])])])`,
		`[[[[[[[[…]]]]]]]]`,
		`<Buffer, 6 bytes>`,
		`<Buffer, 0 bytes>`,
		`<word>`,
		`<Unit>`,
		`<Error>`,
		`[Ticket(number: 12, title: "Fix it"), Ticket(number: 3, title: "Ship it")]`,
		`[1, 2]`,
		`[1, 2]`,
		`now: [1, 2]`,
		`"free"`,
		`free`,
	}, "\n") + "\n"
	if got := runShow(t, string(source)); got != want {
		t.Fatalf("shared table output changed:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

// TestValueShowTemporalValues pins the temporal kinds, which only the
// interpreter and native target carry: they show as their to-string
// forms, exactly as check.equal renders them.
func TestValueShowTemporalValues(t *testing.T) {
	source := `
print(value.show(date.new(2026, 12, 26)))
print(value.show(time.new(10, 30, 5)))
print(value.show(duration.new(2000000000)))
print(value.show(instant.parse("2026-12-26T10:30:00Z") try))
print(value.show(timezone.load("Europe/Paris") try))
print(value.show(zoned.new(date.new(2026, 12, 26), time.new(10, 30, 0), timezone.load("UTC") try)))
print(value.show(170141183460469231731687303715884105727))
`
	want := "2026-12-26\n10:30:05\n2s\n2026-12-26T10:30:00Z\nEurope/Paris\n2026-12-26T10:30:00Z[UTC]\n170141183460469231731687303715884105727\n"
	if got := runShow(t, source); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// TestValueShowOpaqueKindsNamesNoPath pins rule 4: a File shows as
// <File> with no path in it, a Lock as <Lock>, and a Buffer with its
// byte length only.
func TestValueShowOpaqueKindsNamesNoPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "show.txt")
	if err := os.WriteFile(path, []byte("contents"), 0o644); err != nil {
		t.Fatal(err)
	}
	source := fmt.Sprintf(`
let handle = file.open(%s) try
print(value.show(handle))
file.close(handle)
let lock = file.lock(%s) try
print(value.show(lock))
file.unlock(lock)
let buf = buffer.new()
buffer.append(buf, "123456789012")
print(value.show(buf))
`, strconv.Quote(path), strconv.Quote(path+".lock"))
	got := runShow(t, source)
	want := "<File>\n<Lock>\n<Buffer, 12 bytes>\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if strings.Contains(got, path) || strings.Contains(got, "show.txt") {
		t.Fatalf("path leaked into show output: %q", got)
	}
}

// TestValueShowMatchesCheckEqualForm pins rule 2: for every comparable
// kind, the "got:" summary in a check.equal failure is byte-identical
// to value.show of the same value — one implementation.
func TestValueShowMatchesCheckEqualForm(t *testing.T) {
	cases := []struct {
		name   string
		decls  string
		actual string
		other  string
	}{
		{"list", "", "[1, 2, 3]", "[1, 2, 4]"},
		{"nested list", "", `[[1, 2], [3, 4]]`, `[[1, 2], [3, 5]]`},
		{"record", "type P = record\n    n: Int\n    s: String\n", `P(1, "a\nb")`, `P(1, "a")`},
		{"choice", "type S = choice\n    C(r: Int)\n    E\n", "S.C(5)", "S.E"},
		{"option", "", `Option.Some("x")`, `Option.None`},
		{"map", "", `{"a": 1, "b": 2}`, `{"a": 1}`},
		{"array", "", "array.new([2], 7)", "array.new([2], 8)"},
		{"bytes", "", `bytes.from-utf8("ab")`, `bytes.from-utf8("ac")`},
		{"json", "", `json.parse("{\"k\":[true,null]}") try`, `json.parse("null") try`},
		{"inline record", "", `(a: 1, b: "x")`, `(a: 1, b: "y")`},
		{"duration", "", "duration.new(1500000000)", "duration.new(2)"},
		{"date", "", "date.new(2026, 12, 26)", "date.new(2026, 12, 27)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			actual := tc.actual
			checkSource := tc.decls + fmt.Sprintf("check.equal(%s, %s)\n", actual, tc.other)
			var out strings.Builder
			err := Run("show.zhex", checkSource, strings.NewReader(""), &out)
			if err == nil {
				t.Fatal("expected check.equal failure")
			}
			rendered := err.Error()
			// Collections carry the summaries in the hint ("got: X;
			// expected: Y"); a top-level scalar carries them in the
			// message itself ("failed: got X, expected Y").
			var summary string
			if start := strings.Index(rendered, "got: "); start >= 0 {
				rest := rendered[start+len("got: "):]
				end := strings.Index(rest, "; expected: ")
				if end < 0 {
					t.Fatalf("no expected summary in %q", rendered)
				}
				summary = rest[:end]
			} else if start := strings.Index(rendered, "failed: got "); start >= 0 {
				rest := rendered[start+len("failed: got "):]
				end := strings.Index(rest, ", expected ")
				if end < 0 {
					t.Fatalf("no expected summary in %q", rendered)
				}
				summary = rest[:end]
			} else {
				t.Fatalf("no got summary in %q", rendered)
			}
			shown := runShow(t, tc.decls+"print(value.show("+actual+"))\n")
			if got := strings.TrimSuffix(shown, "\n"); got != summary {
				t.Fatalf("value.show = %q, check.equal got summary = %q", got, summary)
			}
		})
	}
}

// TestValueShowNothingCutOff pins rule 3: a long value shows in full
// while check.equal truncates the same value, and nesting deeper than
// check.equal's limit ends in ….
func TestValueShowNothingCutOff(t *testing.T) {
	source := `
var many: List<Int> = []
for n in range(0, 80)
    list.append(many, n)
print(value.show(many))
print(text.length(value.show(many)))
`
	got := runShow(t, source)
	lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	if len(lines) != 2 || len(lines[0]) < 300 || strings.Contains(lines[0], "...") || strings.Contains(lines[0], "…") {
		t.Fatalf("long list was cut off: %q", got)
	}
	if lines[1] != strconv.Itoa(len(lines[0])) {
		t.Fatalf("length line = %q for shown %q", lines[1], lines[0])
	}
	// The same value through check.equal is truncated.
	checkSource := `
var many: List<Int> = []
for n in range(0, 80)
    list.append(many, n)
check.equal(many, [999])
`
	var out strings.Builder
	err := Run("show.zhex", checkSource, strings.NewReader(""), &out)
	if err == nil || !strings.Contains(err.Error(), "...") {
		t.Fatalf("check.equal should truncate, got %v", err)
	}
	// Depth: twelve nested lists show eight opens and ….
	deep := runShow(t, "print(value.show("+strings.Repeat("[", 10)+"1"+strings.Repeat("]", 10)+"))\n")
	if want := "[[[[[[[[…]]]]]]]]\n"; deep != want {
		t.Fatalf("deep = %q, want %q", deep, want)
	}
}

// TestValueShowPrintStaysStrict pins rule 6 and print's strictness:
// print still refuses these types, and its hint names value.show.
func TestValueShowPrintStaysStrict(t *testing.T) {
	for _, tc := range []struct{ name, source, typ string }{
		{"list", "print([1, 2])\n", "List<Int>"},
		{"record", "type P = record\n    n: Int\n\nprint(P(1))\n", "P"},
		{"choice", "type S = choice\n    C\n\nprint(S.C)\n", "S"},
		{"option", "let o: Option<Int> = Option.Some(1)\nprint(o)\n", "Option<Int>"},
		{"buffer", "print(buffer.new())\n", "Buffer"},
		{"json", "print(json.parse(\"null\") try)\n", "Json"},
		{"file", "let f = file.open(" + strconv.Quote(filepath.Join(t.TempDir(), "x.txt")) + ") try\nprint(f)\n", "File"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The file case needs the file to exist at runtime only;
			// the checker refuses before anything runs. Create it so
			// a regression past the checker would still be caught by
			// the code assertion below.
			_, err := Compile("bad.zhex", tc.source)
			if err == nil {
				t.Fatalf("expected print-type, compiled clean")
			}
			d, ok := err.(*diagnostic)
			if !ok || d.code != CodePrintType {
				t.Fatalf("code = %v, want print-type (%v)", err, err)
			}
			if !strings.Contains(d.message, "print does not support type "+tc.typ) {
				t.Fatalf("message = %q", d.message)
			}
			if !strings.Contains(d.hint, "value.show") {
				t.Fatalf("hint does not name value.show: %q", d.hint)
			}
		})
	}
}

// TestValueShowArityAndTry pins the refusal shapes: wrong argument
// counts fail argument-count, and try/catch on the String result fail
// try-input, exactly as on any other plain word.
func TestValueShowArityAndTry(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source string
		code   Code
	}{
		{"no args", "print(value.show())\n", CodeArgumentCount},
		{"two args", "print(value.show(1, 2))\n", CodeArgumentCount},
		{"try", "let s = value.show(1) try\nprint(s)\n", CodeTryInput},
		{"catch", "let s = value.show(1) catch \"x\"\nprint(s)\n", CodeTryInput},
		{"unknown named arg", "print(value.show(value: 1))\n", CodeUnknownName},
		{"never", "print(value.show(console.exit(1)))\n", CodeArgumentType},
		{"result", "print(value.show(text.to-int(\"42\")))\n", CodeArgumentType},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Compile("bad.zhex", tc.source)
			if err == nil {
				t.Fatalf("expected %s, compiled clean", tc.code)
			}
			d, ok := err.(*diagnostic)
			if !ok || d.code != tc.code {
				t.Fatalf("code = %v, want %s", err, tc.code)
			}
		})
	}
}

// TestValueShowInferenceAndPartials pins the inferred-return path (a
// word whose result is inferred through value.show) and that an
// unannotated partial refuses like print's, while an annotated one
// runs.
func TestValueShowInferenceAndPartials(t *testing.T) {
	source := `
word describe(xs: List<Int>)
    value.show(xs)

print(describe([1, 2]))
let show-ints: (List<Int>) -> String = value.show _
print(show-ints([3]))
flow [4, 5]
    value.show
    print
`
	want := "[1, 2]\n[3]\n[4, 5]\n"
	if got := runShow(t, source); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	got := runError(t, "let show = value.show _\n")
	if !strings.Contains(got, "cannot infer") || !strings.Contains(got, "add a function type annotation") {
		t.Fatalf("unannotated partial = %q", got)
	}
}

// TestValueShowNameStaysFree pins rule 7: `value` is still an ordinary
// name — a binding, a parameter, and even a sibling module named value
// — beside the value.show word.
func TestValueShowNameStaysFree(t *testing.T) {
	source := `
word twice(value: Int) -> Int
    value + value

let value = [1, 2]
print(value.show(value))
print(twice(21))
`
	if got := runShow(t, source); got != "[1, 2]\n42\n" {
		t.Fatalf("got %q", got)
	}
	p, err := CompileModules("main.zhex", "use value\nprint(value.other())\nprint(value.show([1]))\n",
		mapResolver(map[string]string{"value.zhex": "word other() -> Int\n    7\n"}))
	if err != nil {
		t.Fatalf("use value refused: %v", err)
	}
	var out strings.Builder
	if err := p.Run(strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "7\n[1]\n" {
		t.Fatalf("module value run = %q", out.String())
	}
	// A variable shadowed by a module word named show resolves to the
	// module's word, the ordinary qualified-call rule.
	p, err = CompileModules("main.zhex", "use value\nprint(value.show([1]))\n",
		mapResolver(map[string]string{"value.zhex": "word show(xs: List<Int>) -> String\n    \"module\"\n"}))
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := p.Run(strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "module\n" {
		t.Fatalf("module show = %q, want module word to win", out.String())
	}
}

// TestValueShowSuggestion pins the did-you-mean path: a misspelled
// value.show suggests the word.
func TestValueShowSuggestion(t *testing.T) {
	got := runError(t, "print(value.shwo([1]))\n")
	if !strings.Contains(got, `unknown word "value.shwo"`) {
		t.Fatalf("first line changed: %q", got)
	}
	if !strings.Contains(got, "value.show") {
		t.Fatalf("hint does not name value.show: %q", got)
	}
}

// TestValueShowReplEcho pins the REPL entry: the shown text echoes as
// the String value.
func TestValueShowReplEcho(t *testing.T) {
	var out strings.Builder
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	echo, err := session.Enter("value.show([1, 2])")
	if err != nil {
		t.Fatal(err)
	}
	if echo != "[1, 2]" {
		t.Fatalf("echo = %q, want [1, 2]", echo)
	}
	if _, err := session.Enter("let value = [9]"); err != nil {
		t.Fatal(err)
	}
	echo, err = session.Enter("value.show(value)")
	if err != nil {
		t.Fatal(err)
	}
	if echo != "[9]" {
		t.Fatalf("echo = %q, want [9]", echo)
	}
}

// TestExportLeanLawRejectsValueShow pins the Laws fence: the exporter
// does not model value.show, so a law over a word that calls it is
// refused by name.
func TestExportLeanLawRejectsValueShow(t *testing.T) {
	const entry = `word requires(n: Int) -> Bool
    true

word expects(n: Int, result: String) -> Bool
    true

word shown(n: Int) -> String
    value.show(n)
`
	p, err := Compile("law.zhex", entry)
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.ExportLeanLaw(Law{Word: "shown", Requires: "requires", Expects: "expects"})
	if err == nil || !strings.Contains(err.Error(), "call to value.show") {
		t.Fatalf("export error = %v, want call to value.show fence", err)
	}
}
