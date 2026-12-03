package lang

import (
	"bytes"
	"strings"
	"testing"
)

// Pipe-separated step lines (#242): inside a flow or with block, |> on a
// step line separates steps — a line may hold several steps and may start
// with |>. Every segment is an ordinary step of that block, exactly as if
// it stood on its own line; in a with block every segment receives the
// fixed seed like every step there.

// ------------------------------------------------------------------- running

func TestFlowBlockPipeStepLinesRun(t *testing.T) {
	cases := []struct {
		name   string
		source string
		want   string
	}{
		{"a leading pipe continues the passing value", "flow \"  ada  \"\n    |> text.trim\n    |> text.upper\n    print\n", "ADA\n"},
		{"a pipe after a plain step line", "flow [4, 5]\n    list.append 4\n    |> list.length\n    print\n", "3\n"},
		{"two steps on one line", "flow [4, 5]\n    list.append 4 |> list.length\n    print\n", "3\n"},
		{"segments after a leading pipe on one line", "flow \"  ada  \"\n    |> text.trim |> text.upper\n    print\n", "ADA\n"},
		{"the line's last step ends the flow", "let n = flow [4, 5]\n    list.append 4 |> list.length\nprint(n)\n", "3\n"},
		{"plain lines and pipe lines mix", "word double(n: Int) -> Int\n    n + n\nflow 4\n    double\n    double |> print\n", "16\n"},
		{"a function value segment after a leading pipe", "word double(n: Int) -> Int\n    n + n\nlet f = double(_)\nflow 4\n    |> f\n    |> print\n", "8\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := Run("test.zhex", tc.source, strings.NewReader(""), &out); err != nil {
				t.Fatal(err)
			}
			if out.String() != tc.want {
				t.Fatalf("output %q, want %q", out.String(), tc.want)
			}
		})
	}
}

func TestFlowBlockPipeLinesEqualOneStepPerLine(t *testing.T) {
	// The same text means the same thing: a pipe line's segments behave
	// exactly as if each stood on its own line.
	pipe := "word double(n: Int) -> Int\n    n + n\nflow 4\n    double\n    double |> double |> print\nlet n = flow \"42\"\n    |> text.to-int try\n    |> double\nprint(n)\n"
	lines := "word double(n: Int) -> Int\n    n + n\nflow 4\n    double\n    double\n    double\n    print\nlet n = flow \"42\"\n    text.to-int try\n    double\nprint(n)\n"
	var pipeOut, linesOut bytes.Buffer
	if err := Run("test.zhex", pipe, strings.NewReader(""), &pipeOut); err != nil {
		t.Fatal(err)
	}
	if err := Run("test.zhex", lines, strings.NewReader(""), &linesOut); err != nil {
		t.Fatal(err)
	}
	if pipeOut.String() != linesOut.String() || pipeOut.String() != "32\n84\n" {
		t.Fatalf("pipe lines %q vs one per line %q", pipeOut.String(), linesOut.String())
	}
}

func TestWithBlockPipeStepLinesReceiveTheFixedSeed(t *testing.T) {
	cases := []struct {
		name   string
		source string
		want   string
	}{
		// append mutates the shared seed list; length reads the fixed seed.
		{"the issue's with example", "let n = flow [4, 5]\nwith list\n    append 4\n    |> length\nprint(n)\n", "3\n"},
		// length receives the seed "ada" (3), never the discarded
		// "adaada" (6) — a with block never threads a segment from the
		// line before it.
		{"every segment receives the seed", "let n = flow \"ada\"\nwith text\n    repeat 2\n    |> length\nprint(n)\n", "3\n"},
		{"leading pipe under with", "let n = flow \"ada\"\nwith text\n    |> repeat 2\n    |> length\nprint(n)\n", "3\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := Run("test.zhex", tc.source, strings.NewReader(""), &out); err != nil {
				t.Fatal(err)
			}
			if out.String() != tc.want {
				t.Fatalf("output %q, want %q", out.String(), tc.want)
			}
		})
	}
}

// -------------------------------------------------------------------- limits

func TestPipeStepLineDanglingPipeIsFlowStep(t *testing.T) {
	for _, source := range []string{
		"flow 4\n    int.to-string |>\n",
		"flow 4\n    |>\n",
		"word double(v: Int) -> Int\n    v + v\nflow 4\n    double |> |> print\n",
		"let n = flow [4]\nwith list\n    append 4 |>\n",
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

func TestPipeStepLineFallibleSegmentRequiresTry(t *testing.T) {
	_, err := Compile("test.zhex", "flow \"42\"\n    |> text.to-int\n    print\n")
	if err == nil {
		t.Fatal("expected a try-input error")
	}
	d, ok := err.(*diagnostic)
	if !ok || d.code != CodeTryInput || d.pos.line != 2 {
		t.Fatalf("got %v", err)
	}
	// With its try the segment runs like any step.
	var out bytes.Buffer
	if err := Run("test.zhex", "flow \"42\"\n    |> text.to-int try\n    print\n", strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "42\n" {
		t.Fatalf("output %q", out.String())
	}
}

func TestPipeStepLineNeverSignalsIncomplete(t *testing.T) {
	// A dangling pipe on a step line must not keep a REPL entry pending.
	for _, source := range []string{
		"flow 4\n    int.to-string |>\n",
		"flow 4\n    |>\n",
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

// -------------------------------------------------------------------- trace

func TestPipeStepLineTraceEventsPerSegment(t *testing.T) {
	// Each segment is an ordinary step: one flow-step event on the
	// segment's own line, nothing extra for the pipe itself.
	var out, trace bytes.Buffer
	if err := RunWithTrace("test.zhex", "flow 4\n    int.to-string |> text.length |> print\n", strings.NewReader(""), &out, &trace); err != nil {
		t.Fatal(err)
	}
	if out.String() != "1\n" {
		t.Fatalf("output %q", out.String())
	}
	want := strings.Join([]string{
		`{"event":"flow-step","word":"int.to-string","value":"4","file":"test.zhex","line":2}`,
		`{"event":"word-call","word":"int.to-string","file":"test.zhex","line":2,"args":["4"]}`,
		`{"event":"word-return","word":"int.to-string","value":"4","file":"test.zhex","line":2}`,
		`{"event":"flow-step","word":"text.length","value":"4","file":"test.zhex","line":2}`,
		`{"event":"word-call","word":"text.length","file":"test.zhex","line":2,"args":["4"]}`,
		`{"event":"word-return","word":"text.length","value":"1","file":"test.zhex","line":2}`,
		`{"event":"flow-step","word":"print","value":"1","file":"test.zhex","line":2}`,
		`{"event":"word-call","word":"print","file":"test.zhex","line":2,"args":["1"]}`,
		`{"event":"word-return","word":"print","value":"","file":"test.zhex","line":2}`,
	}, "\n") + "\n"
	if got := stripTraceTimestamps(t, trace.String()); got != want {
		t.Fatalf("trace:\n%s\nwant:\n%s", got, want)
	}
}

// --------------------------------------------------------------------- REPL

func TestReplPipeStepLinesRunThroughPendingState(t *testing.T) {
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	if _, err := session.Enter("let n = flow [4, 5]\nwith list\n    append 4\n    |> length\n"); err != nil {
		t.Fatal(err)
	}
	if echo, err := session.Enter("n"); err != nil || echo != "3" {
		t.Fatalf("echo %q, error %v", echo, err)
	}
}
