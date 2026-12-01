package lang

import (
	"bytes"
	"strings"
	"testing"
)

// The one-line flow (#240): `x |> step |> step` writes what `flow x` plus
// indented step lines writes, allowed only where the block flow stands —
// its own line, the right-hand side of a binding or assignment, and the
// last line of a word whose value is read.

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
		{"inside a call", "word double(v: Int) -> Int\n    v + v\nprint(4 |> double)\n", 3},
		{"inside a list literal", "let xs = [1 |> double]\n", 1},
		{"inside a map literal", "let m = {1: 2 |> double}\n", 1},
		{"in a condition", "if 4 |> double\n    print(1)\n", 1},
		{"in an index", "let xs = [1, 2]\nprint(xs[0 |> double])\n", 2},
		{"after return", "word f() -> Int\n    return 4 |> double\n", 2},
		{"first token of a block step line", "flow 4\n    |> double\n", 2},
		{"after the flow keyword's seed", "flow 4 |> double\n", 1},
		{"in a while condition", "while 4 |> double\n    print(1)\n", 1},
		{"in a for-collection", "for x in [1] |> double\n    print(x)\n", 1},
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
			if !strings.Contains(err.Error(), "a one-line flow must stand on its own line or be the right-hand side of a binding or assignment") {
				t.Fatalf("message mismatch:\n%v", err)
			}
			if strings.Contains(err.Error(), "hint:") {
				t.Fatalf("flow-location carries no hint:\n%v", err)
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
		"print(4 |> double)\n",
		"if 4 |> double\n    print(1)\n",
		"return 4 |> double\n",
	} {
		_, err := parse("repl", source)
		if err == nil {
			t.Fatalf("expected an error for %q", source)
		}
		if IsIncomplete(err) {
			t.Fatalf("%q signalled incomplete: %v", source, err)
		}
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
		`{"event":"flow-step","word":"text.length","value":"4","file":"test.zhex","line":1}`,
		`{"event":"flow-step","word":"print","value":"1","file":"test.zhex","line":1}`,
	}, "\n") + "\n"
	if inlineTrace.String() != want {
		t.Fatalf("inline trace:\n%s\nwant:\n%s", inlineTrace.String(), want)
	}
}
