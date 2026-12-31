package lang

import (
	"bufio"
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestIsIncomplete(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		want         bool
	}{
		{"word header", "word double(n: Int) -> Int", true},
		{"if header", "if true", true},
		{"for header", "for n in range(1, 5)", true},
		{"while header", "while true", true},
		{"flow header", "flow 4", true},
		{"collect header", "let xs = collect", true},
		{"collect header trailing newline", "let xs = collect\n", true},
		{"collect empty submitted", "let xs: List<Int> = collect\n\n", false},
		{"collect with body", "let xs = collect\n    1", false},
		{"collect empty no type", "let xs = collect\n\n", false},
		{"dangling operator", "let x = 1 +", false},
		{"open parenthesis", "let x = (1", true},
		{"open bracket", "let x = [1", true},
		{"comprehension unclosed", "let ys = [x for x in xs", true},
		{"comprehension complete", "let ys = [x for x in [1, 2]]", false},
		{"open brace", "let x = {\"a\": 1", true},
		{"missing name", "let = 1", false},
		{"unterminated string", "let x = \"oops", false},
		{"top-level indent", "    1", false},
		{"valid program", "let x = 1\nprint(x)\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Compile("repl", tc.source)
			if IsIncomplete(err) != tc.want {
				t.Fatalf("IsIncomplete(%v) = %t, want %t", err, IsIncomplete(err), tc.want)
			}
		})
	}
}

func TestSessionEnterEchoes(t *testing.T) {
	for _, tc := range []struct {
		name, source, echo, output string
	}{
		{"integer sum", "1 + 2", "3", ""},
		{"mixed concat echoes as text", "1 + \"a\"", "1a", ""},
		{"string", "\"hi\"", "hi", ""},
		{"bool", "true", "true", ""},
		{"print", "print(2)", "", "2\n"},
		{"let", "let x = 5", "", ""},
		{"word definition", "word id(n: Int) -> Int\n    n\n", "", ""},
		// Multi-statement entries echo the LAST statement's value only.
		{"last statement wins", "let a = 2\na * 3", "6", ""},
		{"comprehension", "[x * 2 for x in [1, 2]]", "list(2 elements)", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			session := NewSession(strings.NewReader(""), &out, nil, nil)
			echo, err := session.Enter(tc.source + "\n")
			if err != nil || echo != tc.echo || out.String() != tc.output {
				t.Fatalf("echo %q, output %q, error %v", echo, out.String(), err)
			}
		})
	}
}

// The REPL never auto-invokes a defined main word (#134): the reserved entry
// point belongs to zhex run and zhex compile, not to session entries.
func TestSessionNeverRunsMainWord(t *testing.T) {
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	if echo, err := session.Enter("word main() -> Unit\n    print(\"hi\")\n"); err != nil || echo != "" {
		t.Fatalf("define: echo %q, error %v", echo, err)
	}
	if out.String() != "" {
		t.Fatalf("defining main printed %q", out.String())
	}
	if echo, err := session.Enter("print(\"bye\")"); err != nil || echo != "" {
		t.Fatalf("later entry: echo %q, error %v", echo, err)
	}
	if out.String() != "bye\n" {
		t.Fatalf("output %q, want the entry's own output only", out.String())
	}
}

func TestSessionKeepsDefinitionsAcrossEntries(t *testing.T) {
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	if echo, err := session.Enter("word double(n: Int) -> Int\n    n + n\n"); err != nil || echo != "" {
		t.Fatalf("define: echo %q, error %v", echo, err)
	}
	if echo, err := session.Enter("double(21)"); err != nil || echo != "42" {
		t.Fatalf("call: echo %q, error %v", echo, err)
	}
	if echo, err := session.Enter("let y = 2"); err != nil || echo != "" {
		t.Fatalf("let: echo %q, error %v", echo, err)
	}
	if echo, err := session.Enter("y * 3"); err != nil || echo != "6" {
		t.Fatalf("use: echo %q, error %v", echo, err)
	}
}

func TestSessionRuntimeDiagnosticUsesOriginalSource(t *testing.T) {
	for _, tc := range []struct{ name, definition, call, want, wrong string }{
		{"word", "word explode() -> Int\n    1 / 0\n", "if true\n    explode()\nelse\n    0\n", "1 / 0", "explode()"},
		{"partial", "word divide(n: Int) -> Int\n    1 / n\nlet f = divide _\n", "if true\n    f(0)\nelse\n    0\n", "1 / n", "f(0)"},
		{"record default", "type Box = record\n    n: Int = 1 / 0\n", "let box = Box()\n", "1 / 0", "Box()"},
		{"word default", "word number(n: Int = 1 / 0) -> Int\n    n\n", "number()\n", "1 / 0", "number()"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewSession(strings.NewReader(""), io.Discard, nil, nil)
			if _, err := s.Enter(tc.definition); err != nil {
				t.Fatal(err)
			}
			_, err := s.Enter(tc.call)
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), tc.wrong) {
				t.Fatalf("diagnostic %v, want original %q and not %q", err, tc.want, tc.wrong)
			}
		})
	}
	s := NewSession(strings.NewReader(""), io.Discard, nil, nil)
	_, err := s.Enter("if true\n    2 / 0\nelse\n    0\n")
	if err == nil || !strings.Contains(err.Error(), "2 / 0") {
		t.Fatalf("current entry diagnostic: %v", err)
	}
}

func TestSessionWordRedefinitionReplacesWithNote(t *testing.T) {
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	if _, err := session.Enter("word double(n: Int) -> Int\n    n + n\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Enter("word double(n: Int) -> Int\n    n * 3\n"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "redefined double\n") {
		t.Fatalf("output %q misses redefinition note", out.String())
	}
	if echo, err := session.Enter("double(2)"); err != nil || echo != "6" {
		t.Fatalf("echo %q, error %v", echo, err)
	}
}

func TestSessionRejectsHostWordShadowing(t *testing.T) {
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	_, err := session.Enter("word print(n: Int) -> Int\n    n\n")
	if err == nil || err.(*diagnostic).code != CodeDuplicateWord {
		t.Fatalf("expected duplicate-word, got %v", err)
	}
	if echo, err := session.Enter("print(3)"); err != nil || echo != "" || out.String() != "3\n" {
		t.Fatalf("echo %q, output %q, error %v", echo, out.String(), err)
	}
}

func TestSessionFailedEntryDefinesNothing(t *testing.T) {
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	if _, err := session.Enter("let x = missing(1)"); err == nil || err.(*diagnostic).code != CodeUnknownWord {
		t.Fatalf("expected unknown-word, got %v", err)
	}
	if _, err := session.Enter("x"); err == nil || err.(*diagnostic).code != CodeUnknownName {
		t.Fatalf("expected unknown-name for x, got %v", err)
	}
	if echo, err := session.Enter("1 + 1"); err != nil || echo != "2" {
		t.Fatalf("echo %q, error %v", echo, err)
	}
}

// TestSessionShortPartialReportsArityAtThePartial pins the session's report
// of a partial that leaves a required argument out (#285): the same
// argument-count diagnostic a file gets, at the partial, and a session that
// goes on without the binding.
// A try on a value that is not a Result keeps the checker's diagnostic
// in a word that also holds a partial, where the inference pass runs
// first (#286).
func TestSessionMisplacedTryKeepsItsDiagnostic(t *testing.T) {
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	for _, entry := range []string{
		"word g(a: String, b: String) -> String\n    a + b\n",
		"word f() -> Unit\n    print(1)\n",
	} {
		if _, err := session.Enter(entry); err != nil {
			t.Fatal(err)
		}
	}
	_, err := session.Enter("word main() -> Unit\n    let stub = g _, _\n    f() try\n")
	failure, ok := err.(*diagnostic)
	if !ok || failure.code != CodeTryInput || !strings.HasPrefix(err.Error(), "repl:3:9: try requires a Result, found Unit") {
		t.Fatalf("expected try-input at the try, got %v", err)
	}
	if !strings.Contains(err.Error(), "        f() try\n        ^^^^^^^\n") {
		t.Fatalf("caret must span the expression: %q", err)
	}
	if _, err := session.Enter("print(g(\"a\", \"b\"))"); err != nil || out.String() != "ab\n" {
		t.Fatalf("the session must survive: output %q, error %v", out.String(), err)
	}
}

func TestSessionShortPartialReportsArityAtThePartial(t *testing.T) {
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	if _, err := session.Enter("word add(a: Int, b: Int) -> Int\n    a + b\n"); err != nil {
		t.Fatal(err)
	}
	_, err := session.Enter("let stub = add _")
	failure, ok := err.(*diagnostic)
	if !ok || failure.code != CodeArgumentCount || !strings.Contains(err.Error(), "add requires 2 arguments, found 1") {
		t.Fatalf("expected argument-count at the partial, got %v", err)
	}
	if _, err := session.Enter("stub"); err == nil || err.(*diagnostic).code != CodeUnknownName {
		t.Fatalf("expected unknown-name for stub, got %v", err)
	}
	if echo, err := session.Enter("print(add(1, 2))"); err != nil || echo != "" || out.String() != "3\n" {
		t.Fatalf("echo %q, output %q, error %v", echo, out.String(), err)
	}
}

func TestSessionValueRedefinitionShadows(t *testing.T) {
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	for _, source := range []string{"let x = 1", "let x = \"two\""} {
		if _, err := session.Enter(source); err != nil {
			t.Fatal(err)
		}
	}
	if echo, err := session.Enter("x"); err != nil || echo != "two" {
		t.Fatalf("echo %q, error %v", echo, err)
	}
}

func TestSessionVarAssignmentPersists(t *testing.T) {
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	for _, source := range []string{"var count = 1", "count = 2"} {
		if _, err := session.Enter(source); err != nil {
			t.Fatal(err)
		}
	}
	if echo, err := session.Enter("count"); err != nil || echo != "2" {
		t.Fatalf("echo %q, error %v", echo, err)
	}
}

func TestSessionDuplicateWordsInOneEntry(t *testing.T) {
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	source := "word f(n: Int) -> Int\n    n\nword f(n: Int) -> Int\n    n\n"
	if _, err := session.Enter(source); err == nil || err.(*diagnostic).code != CodeDuplicateWord {
		t.Fatalf("expected duplicate-word, got %v", err)
	}
	if words := session.Words(); len(words) != 0 {
		t.Fatalf("session adopted %q from a failed entry", words)
	}
}

func TestSessionRuntimeErrorKeepsEarlierEffects(t *testing.T) {
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	if _, err := session.Enter("var n = 1"); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Enter("n = 5\n1 / 0"); err == nil || err.(*diagnostic).code != CodeDivisionZero {
		t.Fatalf("expected division-zero, got %v", err)
	}
	if echo, err := session.Enter("n"); err != nil || echo != "5" {
		t.Fatalf("echo %q, error %v", echo, err)
	}
}

func TestSessionRuntimeErrorKeepsSession(t *testing.T) {
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	if _, err := session.Enter("1 / 0"); err == nil || err.(*diagnostic).code != CodeDivisionZero {
		t.Fatalf("expected division-zero, got %v", err)
	}
	if echo, err := session.Enter("1 + 1"); err != nil || echo != "2" {
		t.Fatalf("echo %q, error %v", echo, err)
	}
}

func TestSessionRejectsStoredResult(t *testing.T) {
	session := NewSession(strings.NewReader("Ada\n"), io.Discard, nil, nil)
	if _, err := session.Enter("read-line(\"\")"); err == nil {
		t.Fatal("bare Result accepted")
	}
	if _, err := session.Enter("let pending = read-line(\"\")"); err == nil {
		t.Fatal("unhandled Result persisted")
	}
	if echo, err := session.Enter("let name = read-line(\"\") try\nname\n"); err != nil || echo != "Ada" {
		t.Fatalf("echo %q, error %v", echo, err)
	}
}

func TestSessionWordsListsSignatures(t *testing.T) {
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	if words := session.Words(); len(words) != 0 {
		t.Fatalf("words %q", words)
	}
	if _, err := session.Enter("word add(a: Int, b: Int) -> Int\n    a + b\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Enter("word double(n: Int) -> Int\n    n + n\n"); err != nil {
		t.Fatal(err)
	}
	want := []string{"add(a: Int, b: Int) -> Int", "double(n: Int) -> Int"}
	if words := session.Words(); len(words) != 2 || words[0] != want[0] || words[1] != want[1] {
		t.Fatalf("words %q, want %q", words, want)
	}
}

// ## doc comments: contiguous full-line ## lines directly above a word
// declaration become that word's doc; words lists them indented four spaces
// under the signature, and doc-less words stay one line.
func TestSessionWordsShowsWordDocComments(t *testing.T) {
	session := NewSession(strings.NewReader(""), &strings.Builder{}, nil, nil)
	if _, err := session.Enter("## doubles n.\n## second line.\nword double(n: Int) -> Int\n    n * 2\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Enter("word plain() -> Int\n    1\n"); err != nil {
		t.Fatal(err)
	}
	words := session.Words()
	want := []string{"double(n: Int) -> Int\n    doubles n.\n    second line.", "plain() -> Int"}
	seen := make([]bool, len(want))
	for _, word := range words {
		for i, candidate := range want {
			if word == candidate {
				seen[i] = true
			}
		}
	}
	for i, ok := range seen {
		if !ok {
			t.Fatalf("words %q misses %q", words, want[i])
		}
	}
}

func TestSessionWordDocStripsOneLeadingSpace(t *testing.T) {
	session := NewSession(strings.NewReader(""), &strings.Builder{}, nil, nil)
	if _, err := session.Enter("##nospace\n##  two spaces\n##\nword f() -> Int\n    1\n"); err != nil {
		t.Fatal(err)
	}
	words := session.Words()
	if len(words) != 1 || words[0] != "f() -> Int\n    nospace\n     two spaces\n" {
		t.Fatalf("words %q", words)
	}
}

func TestSessionWordDocDetachesOnBlankLine(t *testing.T) {
	session := NewSession(strings.NewReader(""), &strings.Builder{}, nil, nil)
	if _, err := session.Enter("## detached by the blank line\n\nword double(n: Int) -> Int\n    n * 2\n"); err != nil {
		t.Fatal(err)
	}
	words := session.Words()
	if len(words) != 1 || words[0] != "double(n: Int) -> Int" {
		t.Fatalf("words %q", words)
	}
}

// ## anywhere but directly above a word keyword stays a plain comment: no
// error, no doc.
func TestWordMisplacedDocCommentsStayPlainComments(t *testing.T) {
	source := "## above a binding\nlet x = 1\n\n## above a record\ntype Point = record\n    x: Int\n\n## detached by a plain comment\n# plain\nword f() -> Int\n    ## inside the body\n    7\n\nprint(f())\n"
	var out bytes.Buffer
	if err := Run("docs.zhex", source, strings.NewReader(""), &out); err != nil || out.String() != "7\n" {
		t.Fatalf("output %q, error %v", out.String(), err)
	}
}

func TestSessionWordRedefinitionReplacesDoc(t *testing.T) {
	session := NewSession(strings.NewReader(""), &strings.Builder{}, nil, nil)
	if _, err := session.Enter("## doubles n.\nword double(n: Int) -> Int\n    n * 2\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Enter("word double(n: Int) -> Int\n    n + n\n"); err != nil {
		t.Fatal(err)
	}
	if words := session.Words(); len(words) != 1 || words[0] != "double(n: Int) -> Int" {
		t.Fatalf("doc-less redefinition must clear the doc: %q", words)
	}
	if _, err := session.Enter("## adds n to itself.\nword double(n: Int) -> Int\n    n + n\n"); err != nil {
		t.Fatal(err)
	}
	if words := session.Words(); len(words) != 1 || words[0] != "double(n: Int) -> Int\n    adds n to itself." {
		t.Fatalf("redefinition must replace the doc: %q", words)
	}
}

func TestSessionSharesBufferedInput(t *testing.T) {
	input := bufio.NewReader(strings.NewReader("command\nAda\nremaining\n"))
	if _, err := input.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	session := NewSession(input, &out, nil, nil)
	if _, err := session.Enter("let name = read-line(\"Name: \") try\nprint(name)\n"); err != nil {
		t.Fatal(err)
	}
	if out.String() != "Name: Ada\n" {
		t.Fatalf("output %q", out.String())
	}
	remaining, err := input.ReadString('\n')
	if err != nil || remaining != "remaining\n" {
		t.Fatalf("remaining input %q, error %v", remaining, err)
	}
}

func TestSessionUseAdoptsModule(t *testing.T) {
	var out strings.Builder
	session := NewSession(strings.NewReader(""), &out, nil, mapResolver(map[string]string{"math.zhex": privateMathModule}))
	if _, err := session.Enter("use math\n"); err != nil {
		t.Fatal(err)
	}
	if out.String() != "" {
		t.Fatalf("adoption must be silent: %q", out.String())
	}
	if echo, err := session.Enter("math.gcd(54, 18)\n"); err != nil || echo != "18" {
		t.Fatalf("echo %q, err %v", echo, err)
	}
}

func TestSessionDoubleUseIsNoOp(t *testing.T) {
	var out strings.Builder
	session := NewSession(strings.NewReader(""), &out, nil, mapResolver(map[string]string{"math.zhex": privateMathModule}))
	if _, err := session.Enter("use math\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Enter("use math\n"); err != nil {
		t.Fatal(err)
	}
	if out.String() != "" {
		t.Fatalf("second use must print nothing: %q", out.String())
	}
	if n := strings.Count(strings.Join(session.Words(), "\n"), "math.gcd"); n != 1 {
		t.Fatalf("math.gcd listed %d times, want 1: %v", n, session.Words())
	}
}

func TestSessionWordsListQualifiedSignatures(t *testing.T) {
	session := NewSession(strings.NewReader(""), &strings.Builder{}, nil, mapResolver(map[string]string{"math.zhex": privateMathModule}))
	if _, err := session.Enter("use math\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Enter("word double(n: Int) -> Int\n    n * 2\n"); err != nil {
		t.Fatal(err)
	}
	words := strings.Join(session.Words(), "\n")
	for _, want := range []string{"math.gcd(a: Int, b: Int) -> Int", "double(n: Int) -> Int"} {
		if !strings.Contains(words, want) {
			t.Fatalf("words %q misses %q", words, want)
		}
	}
	if strings.Contains(words, "_wrap") {
		t.Fatalf("module-private words must not be listed: %q", words)
	}
}

// documentedMathModule carries one doc'd public word and one doc-less public word.
const documentedMathModule = `## greatest common divisor of a and b.
word gcd(a: Int, b: Int) -> Int
    if b == 0
        a
    else
        gcd(b, a % b)

word scale(n: Int, by: Int) -> Int
    n * by
`

func TestSessionWordsListQualifiedModuleDoc(t *testing.T) {
	session := NewSession(strings.NewReader(""), &strings.Builder{}, nil, mapResolver(map[string]string{"math.zhex": documentedMathModule}))
	if _, err := session.Enter("use math\n"); err != nil {
		t.Fatal(err)
	}
	words := session.Words()
	want := []string{"math.gcd(a: Int, b: Int) -> Int\n    greatest common divisor of a and b.", "math.scale(n: Int, by: Int) -> Int"}
	for _, candidate := range want {
		found := false
		for _, word := range words {
			if word == candidate {
				found = true
			}
		}
		if !found {
			t.Fatalf("words %q misses %q", words, candidate)
		}
	}
}

func TestSessionPrivateUseFromLaterEntry(t *testing.T) {
	session := NewSession(strings.NewReader(""), &strings.Builder{}, nil, mapResolver(map[string]string{"math.zhex": privateMathModule}))
	if _, err := session.Enter("use math\n"); err != nil {
		t.Fatal(err)
	}
	_, err := session.Enter("math._wrap(1)\n")
	if err == nil {
		t.Fatal("expected private-use")
	}
	if !strings.HasPrefix(err.Error(), `repl:1:1: "_wrap" is private to module "math"`) {
		t.Fatalf("first line changed: %q", err.Error())
	}
	if !strings.Contains(err.Error(), "hint: remove the leading underscore in math.zhex to export it") {
		t.Fatalf("missing hint: %q", err.Error())
	}
	if echo, err := session.Enter("1 + 1\n"); err != nil || echo != "2" {
		t.Fatalf("session must survive: echo %q, err %v", echo, err)
	}
}

func TestSessionAdoptionReplacesDottedWordWithNote(t *testing.T) {
	var out strings.Builder
	session := NewSession(strings.NewReader(""), &out, nil, mapResolver(map[string]string{"math.zhex": runtimeMathModule}))
	if _, err := session.Enter("word math.halve(n: Int) -> Int\n    n\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Enter("use math\n"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "redefined math.halve\n") {
		t.Fatalf("missing redefined note: %q", out.String())
	}
	if echo, err := session.Enter("math.halve(84)\n"); err != nil || echo != "42" {
		t.Fatalf("the module's word must win: echo %q, err %v", echo, err)
	}
}

func TestSessionDottedWordReplacesAdoptedWithNote(t *testing.T) {
	var out strings.Builder
	session := NewSession(strings.NewReader(""), &out, nil, mapResolver(map[string]string{"math.zhex": runtimeMathModule}))
	if _, err := session.Enter("use math\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Enter("word math.halve(n: Int) -> Int\n    n + 1\n"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "redefined math.halve\n") {
		t.Fatalf("missing redefined note: %q", out.String())
	}
	if echo, err := session.Enter("math.halve(84)\n"); err != nil || echo != "85" {
		t.Fatalf("the session word must win: echo %q, err %v", echo, err)
	}
}

func TestSessionUseMissingNamesWorkingDirectory(t *testing.T) {
	session := NewSession(strings.NewReader(""), &strings.Builder{}, nil, mapResolver(nil))
	_, err := session.Enter("use geometry\n")
	if err == nil {
		t.Fatal("expected use-missing")
	}
	if !strings.HasPrefix(err.Error(), `repl:1:1: module "geometry" not found; searched geometry.zhex`) {
		t.Fatalf("first line changed: %q", err.Error())
	}
	if !strings.Contains(err.Error(), "hint: create geometry.zhex in the working directory, or fix the module name") {
		t.Fatalf("missing hint: %q", err.Error())
	}
	if len(session.Words()) != 0 {
		t.Fatalf("nothing must be adopted: %v", session.Words())
	}
	if echo, err := session.Enter("1 + 1\n"); err != nil || echo != "2" {
		t.Fatalf("session must survive: echo %q, err %v", echo, err)
	}
}

func TestSessionAdoptionChecksModuleBodies(t *testing.T) {
	session := NewSession(strings.NewReader(""), &strings.Builder{}, nil, mapResolver(map[string]string{
		"math.zhex": "word bad() -> Int\n    true\n",
	}))
	_, err := session.Enter("use math\n")
	if err == nil || !strings.HasPrefix(err.Error(), `math.zhex:1:6: word "bad" return type is Bool; declared Int`) {
		t.Fatalf("module body must be checked: %v", err)
	}
	if len(session.Words()) != 0 {
		t.Fatalf("nothing must be adopted: %v", session.Words())
	}
}

func TestSessionRuntimeErrorInModuleWordAnnotatesModuleSource(t *testing.T) {
	session := NewSession(strings.NewReader(""), &strings.Builder{}, nil, mapResolver(map[string]string{"math.zhex": runtimeMathModule}))
	if _, err := session.Enter("use math\n"); err != nil {
		t.Fatal(err)
	}
	_, err := session.Enter("math.boom()\n")
	if err == nil || !strings.HasPrefix(err.Error(), "math.zhex:2:7: division or remainder by zero") {
		t.Fatalf("module runtime error must annotate math.zhex: %v", err)
	}
	if !strings.Contains(err.Error(), "\n        1 / 0\n") {
		t.Fatalf("excerpt must come from the module file: %q", err.Error())
	}
}

// F1: a module's own imports stay private to it in the session too; naming
// the module directly later adopts it without reloading.
func TestSessionTransitiveUseDoesNotLeak(t *testing.T) {
	files := map[string]string{
		"a.zhex": "use b\nword f(n: Int) -> Int\n    b.g(n)\n",
		"b.zhex": "word g(n: Int) -> Int\n    n\n",
	}
	session := NewSession(strings.NewReader(""), &strings.Builder{}, nil, mapResolver(files))
	if _, err := session.Enter("use a\n"); err != nil {
		t.Fatal(err)
	}
	if echo, err := session.Enter("a.f(2)\n"); err != nil || echo != "2" {
		t.Fatalf("direct module must work: echo %q, err %v", echo, err)
	}
	_, err := session.Enter("b.g(2)\n")
	if err == nil || !strings.Contains(err.Error(), `unknown word "b.g"`) {
		t.Fatalf("transitive module must not leak: %v", err)
	}
	words := strings.Join(session.Words(), "\n")
	if !strings.Contains(words, "a.f(n: Int) -> Int") || strings.Contains(words, "b.g") {
		t.Fatalf("words must list only directly used modules: %q", words)
	}
	// The trap the review warned about: b is already loaded, so adoption must
	// merge from the module tables, not from this entry's freshly loaded set.
	if _, err := session.Enter("use b\n"); err != nil {
		t.Fatal(err)
	}
	if echo, err := session.Enter("b.g(2)\n"); err != nil || echo != "2" {
		t.Fatalf("use b must adopt the already-loaded module: echo %q, err %v", echo, err)
	}
	words = strings.Join(session.Words(), "\n")
	if !strings.Contains(words, "b.g(n: Int) -> Int") {
		t.Fatalf("words after use b: %q", words)
	}
}

// F2: an entry that adopts a module and then fails at runtime adopts
// nothing, and the session survives.
func TestSessionFailedUseRollsBackAdoption(t *testing.T) {
	session := NewSession(strings.NewReader(""), &strings.Builder{}, nil, mathFiles(runtimeMathModule))
	_, err := session.Enter("use math\nprint(math.boom())\n")
	if err == nil || !strings.Contains(err.Error(), "division or remainder by zero") {
		t.Fatalf("wanted the runtime error: %v", err)
	}
	if _, err := session.Enter("math.gcd(54, 18)\n"); err == nil || !strings.Contains(err.Error(), `unknown word "math.gcd"`) {
		t.Fatalf("failed entry must adopt nothing: %v", err)
	}
	if len(session.Words()) != 0 {
		t.Fatalf("words after failed adoption: %v", session.Words())
	}
	if echo, err := session.Enter("1 + 1\n"); err != nil || echo != "2" {
		t.Fatalf("session must survive: echo %q, err %v", echo, err)
	}
}

func TestSessionNestedUseMissing(t *testing.T) {
	session := NewSession(strings.NewReader(""), &strings.Builder{}, nil, mapResolver(map[string]string{
		"a.zhex": "use b\nword f(n: Int) -> Int\n    n\n",
	}))
	_, err := session.Enter("use a\n")
	if err == nil || !strings.HasPrefix(err.Error(), `a.zhex:1:1: module "b" not found; searched b.zhex`) {
		t.Fatalf("nested missing module must report use-missing: %v", err)
	}
	if len(session.Words()) != 0 {
		t.Fatalf("nothing must be adopted: %v", session.Words())
	}
	if echo, err := session.Enter("1 + 1\n"); err != nil || echo != "2" {
		t.Fatalf("session must survive: echo %q, err %v", echo, err)
	}
}

func TestSessionReleasesUnreachableBindingsAfterEntries(t *testing.T) {
	var out bytes.Buffer
	s := NewSession(strings.NewReader(""), &out, nil, nil)
	if _, err := s.Enter("var count = 0\nlet shared = [0]\n"); err != nil {
		t.Fatal(err)
	}
	baseline := len(s.frame)
	for i := 0; i < 8; i++ {
		_, err := s.Enter("let unused = array.new([2, 2], 0)\ncount = count + 1\nshared[0] = count\n1 / 0\n")
		if err == nil {
			t.Fatal("expected runtime failure")
		}
		if len(s.frame) != baseline {
			t.Fatalf("failed entry retained %d unreachable values", len(s.frame)-baseline)
		}
	}
	if echo, err := s.Enter("count"); err != nil || echo != "8" {
		t.Fatalf("count %q: %v", echo, err)
	}
	if echo, err := s.Enter("shared[0]"); err != nil || echo != "8" {
		t.Fatalf("shared %q: %v", echo, err)
	}
	if _, err := s.Enter("unused"); err == nil {
		t.Fatal("adopted failed binding")
	}
	for i := 0; i < 4; i++ {
		if _, err := s.Enter("if true\n    let temporary = array.new([2, 2], 0)\n    1\nelse\n    1\n"); err != nil {
			t.Fatal(err)
		}
		if len(s.frame) != baseline {
			t.Fatalf("successful block retained %d unreachable values", len(s.frame)-baseline)
		}
	}
	if _, err := s.Enter("let shared = [99]\n"); err != nil {
		t.Fatal(err)
	}
	if len(s.frame) != baseline {
		t.Fatalf("shadowing retained unreachable value: %d vs %d", len(s.frame), baseline)
	}
}

func TestSessionPruningKeepsPartialCapturesAndBoundsScopeChain(t *testing.T) {
	var out bytes.Buffer
	s := NewSession(strings.NewReader(""), &out, nil, nil)
	if _, err := s.Enter("word size(values: List<Int>, n: Int) -> Int\n    list.length(values) + n\nlet shared = [1]\nlet f = size(shared, _)\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enter("let shared = [1, 2]\n"); err != nil {
		t.Fatal(err)
	}
	if echo, err := s.Enter("f(0)"); err != nil || echo != "1" {
		t.Fatalf("captured value %q: %v", echo, err)
	}
	for i := 0; i < 100; i++ {
		if _, err := s.Enter("1"); err != nil {
			t.Fatal(err)
		}
	}
	if s.scope == nil || s.scope.parent != nil {
		t.Fatal("session retained an unbounded scope chain")
	}
}

// TestSessionTopLevelDeferRunsAtEntryExit (#348): a top-level defer runs at
// the end of its entry — the echo is Unit (empty) and the cleanup prints —
// and never leaks into the next entry.
func TestSessionTopLevelDeferRunsAtEntryExit(t *testing.T) {
	var out bytes.Buffer
	s := NewSession(strings.NewReader(""), &out, nil, nil)
	echo, err := s.Enter("defer print(\"bye\")\nprint(\"entry\")\n")
	if err != nil {
		t.Fatalf("Enter: %v", err)
	}
	if echo != "" {
		t.Fatalf("echo %q, want empty for a Unit entry", echo)
	}
	if out.String() != "entry\nbye\n" {
		t.Fatalf("output %q, want entry then bye", out.String())
	}
	// The next entry starts with an empty defer stack.
	echo, err = s.Enter("print(\"next\")\n")
	if err != nil || echo != "" || out.String() != "entry\nbye\nnext\n" {
		t.Fatalf("second entry echo %q output %q error %v", echo, out.String(), err)
	}
}

// TestSessionTopLevelDeferRunsOnEntryError (#348): an entry that fails still
// drains its defers before the diagnostic, and the next entry runs clean.
func TestSessionTopLevelDeferRunsOnEntryError(t *testing.T) {
	var out bytes.Buffer
	s := NewSession(strings.NewReader(""), &out, nil, nil)
	_, err := s.Enter("defer print(\"cleanup\")\nlet n = text.to-int(\"bad\") try\n")
	if err == nil {
		t.Fatal("entry must fail")
	}
	if out.String() != "cleanup\n" {
		t.Fatalf("output %q, want cleanup printed before the diagnostic", out.String())
	}
	out.Reset()
	echo, err := s.Enter("print(\"next\")\n")
	if err != nil || echo != "" || out.String() != "next\n" {
		t.Fatalf("next entry output %q error %v", out.String(), err)
	}
}

// TestSessionDeferInWordRunsOnCall (#348): a word defined in one entry runs
// its defers on each call in later entries.
func TestSessionDeferInWordRunsOnCall(t *testing.T) {
	var out bytes.Buffer
	s := NewSession(strings.NewReader(""), &out, nil, nil)
	if _, err := s.Enter("word work() -> Unit\n    defer print(\"cleanup\")\n    print(\"body\")\n"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := s.Enter("work()\n"); err != nil {
			t.Fatal(err)
		}
	}
	if out.String() != "body\ncleanup\nbody\ncleanup\n" {
		t.Fatalf("output %q, want the defer to run on each call", out.String())
	}
}

func TestSessionRecordsEqualityShowAndCheckAcrossEntries(t *testing.T) {
	resolve := mapResolver(map[string]string{
		"geom.zhex": "type Box = record\n    w: Int\n    h: Int\n",
	})
	var out bytes.Buffer
	s := NewSession(strings.NewReader(""), &out, nil, resolve)
	for _, decl := range []string{
		"use geom\n",
		"type Point = record\n    x: Int\n    y: Int\n",
		"type Shape = choice\n    Dot\n    Circle(r: Int)\n",
	} {
		if _, err := s.Enter(decl); err != nil {
			t.Fatalf("%q: %v", decl, err)
		}
	}
	for _, tc := range []struct{ code, want string }{
		{"Point(1, 2) == Point(1, 2)", "true"},
		{"Point(1, 2) == Point(1, 3)", "false"},
		{"value.show(Point(1, 2))", "Point(x: 1, y: 2)"},
		{"Shape.Circle(3) == Shape.Circle(3)", "true"},
		{"value.show(Shape.Circle(3))", "Shape.Circle(3)"},
		{"geom.Box(4, 5) == geom.Box(4, 5)", "true"},
		{"value.show(geom.Box(4, 5))", "Box(w: 4, h: 5)"},
		{"check.equal(Point(1, 2), Point(1, 2))", ""},
	} {
		echo, err := s.Enter(tc.code + "\n")
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", tc.code, err)
		}
		if echo != tc.want {
			t.Fatalf("%s: got %q, want %q", tc.code, echo, tc.want)
		}
	}
}

func TestSessionUseAliasAndUseNeeds(t *testing.T) {
	resolve := mapResolver(map[string]string{
		"loud.zhex": "word shout() -> Unit\n    print(\"hi\")\n",
	})
	var out bytes.Buffer
	s := NewSession(strings.NewReader(""), &out, nil, resolve)
	if _, err := s.Enter("use std/math as m\n"); err != nil {
		t.Fatalf("use std/math as m: %v", err)
	}
	if echo, err := s.Enter("m.min(3, 5)\n"); err != nil || echo != "3" {
		t.Fatalf("m.min: echo=%q err=%v", echo, err)
	}
	if _, err := s.Enter("math.min(3, 5)\n"); err == nil {
		t.Fatal("expected unaliased math.min to be unknown after use std/math as m")
	}
	words := strings.Join(s.Words(), "\n")
	if !strings.Contains(words, "m.min(") || strings.Contains(words, "math.min(") {
		t.Fatalf("Words() should list m.min and not math.min:\n%s", words)
	}
	// use <mod> needs nothing must be enforced in REPL adopt.
	if _, err := s.Enter("use loud needs nothing\n"); err == nil {
		t.Fatal("expected use loud needs nothing to fail in REPL")
	}
}
