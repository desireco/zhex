package lang

import (
	"bytes"
	"strings"
	"testing"
)

// The one-line flow (#240, #241): `x |> step |> step` writes what `flow x`
// plus indented step lines writes. Outside blocks it stands on its own line,
// as the right-hand side of a binding or assignment, after `return`, as a
// parenthesized call argument, or inside parentheses `(...)`.

// ------------------------------------------------------------- allowed places

func TestInlineFlowRunsOnItsOwnLine(t *testing.T) {
	source := "word square(n: Int) -> Int\n    n * n\nword double(n: Int) -> Int\n    n + n\n4 |> square |> double |> print\nlet n = if true\n    5 |> square\nelse\n    6\nprint(n)\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "32\n25\n" {
		t.Fatal(out.String())
	}
}

func TestInlineFlowBindsThroughLetVarAndAssignment(t *testing.T) {
	source := "let n = [4] |> list.append 4 |> list.length\nvar m = 0\nm = \"42\" |> text.to-int try |> double\nprint(n)\nprint(m)\nword double(v: Int) -> Int\n    v + v\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\n84\n" {
		t.Fatal(out.String())
	}
}

func TestInlineFlowIsTheLastLineOfAWord(t *testing.T) {
	source := "word shout(raw: String) -> String\n    raw |> text.upper\nprint(shout(\"zhex\"))\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "ZHEX\n" {
		t.Fatal(out.String())
	}
}

func TestInlineFlowSeedCanBorrowTryAndStepsKeepTheirs(t *testing.T) {
	source := "let n = \"42\" |> text.to-int try |> double\nprint(n)\nlet m = text.to-int(\"4\") try |> double\nprint(m)\nword double(v: Int) -> Int\n    v + v\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "84\n8\n" {
		t.Fatal(out.String())
	}
}

func TestInlineFlowFallibleStepRequiresTry(t *testing.T) {
	source := "let n = \"42\" |> text.to-int\n"
	_, err := Compile("test.zhex", source)
	if err == nil {
		t.Fatal("expected a try-input error")
	}
	d, ok := err.(*diagnostic)
	if !ok || d.code != CodeTryInput || d.pos.line != 1 {
		t.Fatalf("got %v", err)
	}
}

func TestInlineFlowStepsTakeBareAndParenthesizedArguments(t *testing.T) {
	source := "let n = [1] |> list.append(2) |> list.append 3 |> list.length\nprint(n)\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "3\n" {
		t.Fatal(out.String())
	}
}

func TestInlineFlowBareWordAndFunctionValueSteps(t *testing.T) {
	source := "word double(v: Int) -> Int\n    v + v\nlet f = double(_)\n2 |> double |> print\n3 |> f |> print\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "4\n6\n" {
		t.Fatal(out.String())
	}
}

func TestInlineFlowUnitSeedFromPrintIsATypeError(t *testing.T) {
	// print xs is the seed (a Unit), not a nested call: a step needing a
	// value fails on the Unit the pipe hands it.
	source := "print 1 |> int.to-string\n"
	_, err := Compile("test.zhex", source)
	if err == nil {
		t.Fatal("expected a type error from the Unit seed")
	}
	d, ok := err.(*diagnostic)
	if !ok || d.code != CodeArgumentType || d.pos.line != 1 {
		t.Fatalf("got %v", err)
	}
}

func TestInlineFlowAnnotationFlowsToTheLastStep(t *testing.T) {
	source := "let n: Int = 4 |> int.to-string |> text.length\nprint(n)\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "1\n" {
		t.Fatal(out.String())
	}
}

// ------------------------------------------------------------------- limits

func TestInlineFlowForbiddenPositionsFail(t *testing.T) {
	cases := []struct {
		name   string
		source string
		line   int
	}{
		{"inside a list literal", "let xs = [1 |> double]\n", 1},
		{"inside a map literal", "let m = {1: 2 |> double}\n", 1},
		{"in a condition", "if 4 |> double\n    print(1)\n", 1},
		{"in a comparison condition", "let xs = [1]\nif xs |> list.length > 0\n    print(1)\n", 2},
		{"in an index", "let xs = [1, 2]\nprint(xs[0 |> double])\n", 2},
		{"after the flow keyword's seed", "flow 4 |> double\n", 1},
		{"in a while condition", "while 4 |> double\n    print(1)\n", 1},
		{"in a for-collection", "for x in [1] |> double\n    print(x)\n", 1},
		{"after a partial hole", "word f(n: Int) -> Int\n    n\nlet p = f(_ |> f)\n", 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Compile("test.zhex", tc.source)
			if err == nil {
				t.Fatalf("expected a flow-location error for %q", tc.source)
			}
			d, ok := err.(*diagnostic)
			if !ok || d.code != CodeFlowLocation {
				t.Fatalf("got %v", err)
			}
			if d.pos.line != tc.line {
				t.Fatalf("error at line %d, want %d:\n%v", d.pos.line, tc.line, err)
			}
			if !strings.Contains(err.Error(), "a one-line flow cannot stand unparenthesized here") {
				t.Fatalf("message mismatch:\n%v", err)
			}
			if !strings.Contains(err.Error(), "(x |> step)") {
				t.Fatalf("expected parenthesizing hint:\n%v", err)
			}
		})
	}
}

func TestInlineFlowDanglingPipeNeedsAStep(t *testing.T) {
	for _, source := range []string{
		"4 |>\n",
		"4 |> \n",
		"let n = 4 |>\n",
		"4 |> double |>\nword double(v: Int) -> Int\n    v + v\n",
	} {
		_, err := Compile("test.zhex", source)
		if err == nil {
			t.Fatalf("expected a flow-step error for %q", source)
		}
		d, ok := err.(*diagnostic)
		if !ok || d.code != CodeFlowStep || !strings.Contains(d.message, "expected a step after |>") {
			t.Fatalf("got %v", err)
		}
	}
}

func TestInlineFlowNeverSignalsIncomplete(t *testing.T) {
	// A pipe in a forbidden position must not keep a REPL entry pending.
	for _, source := range []string{
		"let xs = [1 |> double]\n",
		"if 4 |> double\n    print(1)\n",
		"while 4 |> double\n    print(1)\n",
	} {
		_, err := parse("repl", source)
		if err == nil {
			t.Fatalf("expected an error for %q", source)
		}
		if IsIncomplete(err) {
			t.Fatalf("%q signalled incomplete: %v", source, err)
		}
	}
	// An unclosed parenthesized call containing a pipe is legitimately incomplete.
	if _, err := parse("repl", "print(4 |> double\n"); err == nil || !IsIncomplete(err) {
		t.Fatalf("expected incomplete for unclosed call, got %v", err)
	}
}

func TestInlineFlowWithLineUnderItStaysWithLocation(t *testing.T) {
	for _, source := range []string{
		"let n = [1, 2] |> list.append 3\nwith list\n    length\n",
		"[1, 2] |> list.append 3\nwith list\n    length\n",
	} {
		_, err := Compile("test.zhex", source)
		if err == nil {
			t.Fatalf("expected a with-location error for %q", source)
		}
		d, ok := err.(*diagnostic)
		if !ok || d.code != CodeWithLocation {
			t.Fatalf("got %v", err)
		}
	}
}

func TestInlineFlowSplitAcrossLinesFailsFlowLocation(t *testing.T) {
	// The one-line form is one line; a |> starting a line is the split
	// chain, diagnosed at the pipe. An indented stray line keeps the
	// parser's ordinary stray-indent error.
	for _, source := range []string{
		"[1, 2]\n|> list.length\n",
		"flow 4\n    int.to-string\n|> text.length\n",
	} {
		_, err := Compile("test.zhex", source)
		if err == nil {
			t.Fatalf("expected a flow-location error for %q", source)
		}
		d, ok := err.(*diagnostic)
		if !ok || d.code != CodeFlowLocation {
			t.Fatalf("got %v", err)
		}
	}
	// A |> in operand position stays the ordinary expression error: no
	// flow is being written there.
	_, err := Compile("test.zhex", "print(1 + |> 2)\n")
	if err == nil {
		t.Fatal("expected an expression error")
	}
	d, ok := err.(*diagnostic)
	if !ok || d.code != CodeExpectedExpression {
		t.Fatalf("got %v", err)
	}
}

func TestInlineFlowLoneBarStaysAnUnexpectedCharacter(t *testing.T) {
	_, err := Compile("test.zhex", "4 | 5\n")
	if err == nil {
		t.Fatal("expected an unexpected-character error")
	}
	d, ok := err.(*diagnostic)
	if !ok || d.code != CodeUnexpectedCharacter || !strings.Contains(d.message, `'|'`) {
		t.Fatalf("got %v", err)
	}
}

// -------------------------------------------------------------------- REPL

func TestReplInlineFlowEchoesAsOneEntry(t *testing.T) {
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	echo, err := session.Enter("1 |> int.to-string\n")
	if err != nil || echo != "1" {
		t.Fatalf("echo %q, error %v", echo, err)
	}
}

// ------------------------------------------------------------------ doctest

func TestDoctestHoldsAnInlineFlow(t *testing.T) {
	entry := "## > 4 |> double\n## 8\nword double(n: Int) -> Int\n    n + n\n"
	if got := runDoctests(t, entry, nil); len(got) != 0 {
		t.Fatalf("inline-flow doctest reported failures: %q", doctestTexts(got))
	}
}

// ------------------------------------------------------------------- trace

func TestInlineFlowTraceMatchesTheBlockForm(t *testing.T) {
	block := "flow 4\n    int.to-string\n    text.length\n    print\n"
	inline := "4 |> int.to-string |> text.length |> print\n"
	var blockOut, blockTrace, inlineOut, inlineTrace bytes.Buffer
	if err := RunWithTrace("test.zhex", block, strings.NewReader(""), &blockOut, &blockTrace); err != nil {
		t.Fatal(err)
	}
	if err := RunWithTrace("test.zhex", inline, strings.NewReader(""), &inlineOut, &inlineTrace); err != nil {
		t.Fatal(err)
	}
	if blockOut.String() != inlineOut.String() || blockOut.String() != "1\n" {
		t.Fatalf("outputs differ: %q vs %q", blockOut.String(), inlineOut.String())
	}
	// Same words and values as the block form; each step reports the
	// pipe's line, where the block's steps report their own lines.
	want := strings.Join([]string{
		`{"event":"flow-step","word":"int.to-string","value":"4","file":"test.zhex","line":1}`,
		`{"event":"word-call","word":"int.to-string","file":"test.zhex","line":1,"args":["4"]}`,
		`{"event":"word-return","word":"int.to-string","value":"4","file":"test.zhex","line":1}`,
		`{"event":"flow-step","word":"text.length","value":"4","file":"test.zhex","line":1}`,
		`{"event":"word-call","word":"text.length","file":"test.zhex","line":1,"args":["4"]}`,
		`{"event":"word-return","word":"text.length","value":"1","file":"test.zhex","line":1}`,
		`{"event":"flow-step","word":"print","value":"1","file":"test.zhex","line":1}`,
		`{"event":"word-call","word":"print","file":"test.zhex","line":1,"args":["1"]}`,
		`{"event":"word-return","word":"print","value":"","file":"test.zhex","line":1}`,
	}, "\n") + "\n"
	if got := stripTraceTimestamps(t, inlineTrace.String()); got != want {
		t.Fatalf("inline trace:\n%s\nwant:\n%s", got, want)
	}
}

// --------------------------------------------------- expression positions #241

func TestInlineFlowInReturn(t *testing.T) {
	source := strings.Join([]string{
		"word double(n: Int) -> Int",
		"    n + n",
		"word inc(n: Int) -> Int",
		"    n + 1",
		"word compute(x: Int) -> Result<Int, Error>",
		"    if x > 0",
		"        return x |> double |> inc |> ok",
		"    return err(error.new(\"neg\", \"must be positive\"))",
		"print(compute(4) try)",
		"print(compute(0) catch -1)",
		"",
	}, "\n")
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "9\n-1\n" {
		t.Fatalf("got %q, want %q", out.String(), "9\n-1\n")
	}

	// return x |> f in a non-Result word fails word-result, not flow-location.
	_, err := Compile("test.zhex", "word double(n: Int) -> Int\n    n + n\nword f() -> Int\n    return 4 |> double\n")
	d, ok := err.(*diagnostic)
	if !ok || d.code != CodeWordResult {
		t.Fatalf("expected word-result error, got %v", err)
	}
}

func TestInlineFlowInCallArguments(t *testing.T) {
	source := strings.Join([]string{
		"type Point = record",
		"    x: Int",
		"    y: Int",
		"word double(n: Int) -> Int",
		"    n + n",
		"word inc(n: Int) -> Int",
		"    n + 1",
		"word add(a: Int, b: Int) -> Int",
		"    a + b",
		"print(3 |> double |> inc)",
		"print(add(2 |> double, 3 |> inc))",
		"print(add(2 |> add 1, 3 |> add 4))",
		"let p = Point(x: 5 |> double, y: 6 |> inc)",
		"print(p.x)",
		"print(p.y)",
		"",
	}, "\n")
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "7\n8\n10\n10\n7\n" {
		t.Fatalf("got %q, want %q", out.String(), "7\n8\n10\n10\n7\n")
	}
}

func TestInlineFlowInParenthesizedExpressions(t *testing.T) {
	source := strings.Join([]string{
		"word double(n: Int) -> Int",
		"    n + n",
		"word dec(n: Int) -> Int",
		"    n - 1",
		"print((3 |> double) + 1)",
		"print(\"n=\" + (4 |> double |> int.to-string))",
		"let xs = [10, 20, 30]",
		"if (xs |> list.length) > 2",
		"    print(\"many\")",
		"let ys = [(2 |> double), (3 |> double)]",
		"print(ys[(1 |> dec)])",
		"var n = 3",
		"var total = 0",
		"while (n |> dec) > 0",
		"    total = total + n",
		"    n = n - 1",
		"print(total)",
		"",
	}, "\n")
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "7\nn=8\nmany\n4\n5\n" {
		t.Fatalf("got %q, want %q", out.String(), "7\nn=8\nmany\n4\n5\n")
	}
}

func TestInlineFlowNested(t *testing.T) {
	source := strings.Join([]string{
		"word double(n: Int) -> Int",
		"    n + n",
		"word inc(n: Int) -> Int",
		"    n + 1",
		"let xs = [1] |> list.append(2 |> double |> inc) |> list.append(3 |> double)",
		"print(xs[0])",
		"print(xs[1])",
		"print(xs[2])",
		"let v = (3 |> double) |> inc",
		"print(v)",
		"print(((2 |> inc) |> double) + 1)",
		"",
	}, "\n")
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "1\n5\n6\n7\n7\n" {
		t.Fatalf("got %q, want %q", out.String(), "1\n5\n6\n7\n7\n")
	}
}

func TestInlineFlowTryAndCatchInExpressions(t *testing.T) {
	source := strings.Join([]string{
		"word double(n: Int) -> Int",
		"    n + n",
		"word parse-print(raw: String)",
		"    print(raw |> text.to-int try |> double)",
		"parse-print(\"21\") try",
		"let a = (text.to-int(\"bad\") catch 5) |> double",
		"let b = text.to-int(\"bad\") catch (4 |> double)",
		"print(a)",
		"print(b)",
		"",
	}, "\n")
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "42\n10\n8\n" {
		t.Fatalf("got %q, want %q", out.String(), "42\n10\n8\n")
	}

	// A fallible step inside parens still requires try (try-input, not flow-location).
	_, err := Compile("test.zhex", "let x = (\"42\" |> text.to-int) catch 0\n")
	d, ok := err.(*diagnostic)
	if !ok || d.code != CodeTryInput {
		t.Fatalf("expected try-input error, got %v", err)
	}
}

func TestInlineFlowBlockFlowStillRejectedInExpressions(t *testing.T) {
	for _, source := range []string{
		"print(flow 1\n    int.to-string)\n",
		"let x = (flow 1\n    int.to-string)\n",
		"word f() -> Result<Int, Error>\n    return flow 1\n        ok\n",
	} {
		if _, err := Compile("test.zhex", source); err == nil {
			t.Fatalf("expected error for block flow in expression: %q", source)
		}
	}
}

func TestReplInlineFlowInExpressions(t *testing.T) {
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	if _, err := session.Enter("word double(n: Int) -> Int\n    n + n\n"); err != nil {
		t.Fatal(err)
	}
	echo, err := session.Enter("(3 |> double)\n")
	if err != nil || echo != "6" {
		t.Fatalf("paren echo %q, err %v", echo, err)
	}
	if _, err := session.Enter("print(4 |> double)\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Enter("print(\n    5 |> double\n)\n"); err != nil {
		t.Fatal(err)
	}
	if out.String() != "8\n10\n" {
		t.Fatalf("repl out %q, want %q", out.String(), "8\n10\n")
	}
}
