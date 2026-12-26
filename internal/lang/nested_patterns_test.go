package lang

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestNestedPatterns(t *testing.T) {
	source, err := os.ReadFile("../wasm/testdata/nested-patterns.zhex")
	if err != nil {
		t.Fatal(err)
	}
	got, err := runTextBlock(t, string(source))
	if err != nil || got != "9\n0\n-1\ntrue\nfalse\nfalse\n1\n0\n0\nAda, one\nAda back 2\non 3\nEve\nnowhere\nstays\nno\n" {
		t.Fatalf("error %v, output %q", err, got)
	}
	if formatted, err := FormatSource(string(source)); err != nil || formatted != string(source) {
		t.Fatalf("error %v, formatted %q", err, formatted)
	}
}

func TestNestedPatternsRefused(t *testing.T) {
	cases := []struct{ source, at, message, hint string }{
		{"type S = choice\n    Empty\n    Full(n: Int)\nlet s: Option<S> = Option.Some(S.Full(1))\nmatch s\n    case Option.Some(_)\n        pass\n    case Option.Some(S.Full(n))\n        pass\n    case Option.None\n        pass\n", "8:10", "case can never be reached: the cases before it already match these values", "remove this case, or move it up"},
		{"type S = choice\n    Empty\n    Full(n: Int)\nlet s: Option<S> = Option.Some(S.Full(1))\nmatch s\n    case Option.Some(S.Full(n))\n        pass\n    case Option.Some(S.Full(n))\n        pass\n    case Option.None\n        pass\n", "8:10", "duplicate case Option.Some(S.Full(n))", ""},
		{"type S = choice\n    Empty\nword f(s: Option<S>) -> Bool\n    match s\n        case Option.Some(Nope.Empty)\n            true\n        case _\n            false\n", "5:26", "case Nope.Empty is not a variant of S", ""},
		{"word f(s: Option<String>) -> Bool\n    match s\n        case Option.Some(7)\n            true\n        case _\n            false\n", "3:26", "case patterns on String must be literals", ""},
		{"type S = choice\n    Full(n: Int)\nword f(s: Option<S>) -> Bool\n    match s\n        case Option.Some(S.Full)\n            true\n        case _\n            false\n", "5:26", "case S.Full requires 1 payload pattern", ""},
		{"type S = choice\n    Empty\n    Full(n: Int)\nlet s: Option<S> = Option.Some(S.Full(1))\nmatch s\n    case Option.Some(n), Option.None\n        pass\n", "6:10", "a pattern that gives names stands alone in its case", ""},
		{"type S = choice\n    Empty\n    Full(n: Int)\nlet s: Option<S> = Option.Some(S.Full(1))\nmatch s\n    case Option.None, Option.Some\n        pass\n", "6:23", "carries a value and stands alone in its case", "give it a case of its own that names the value, or _ for one that is not needed"},
		{"type S = choice\n    Full(n: Int)\nmatch S.Full(1)\n    case S.Full(n)\n        print(n)\n    case S.Full(n)\n        print(n)\n", "6:10", "duplicate case S.Full(n)", ""},
	}
	for _, tc := range cases {
		var out bytes.Buffer
		err := Run("bad.zhex", tc.source, strings.NewReader(""), &out)
		if err == nil || !strings.Contains(err.Error(), tc.message) || !strings.Contains(err.Error(), "bad.zhex:"+tc.at+":") {
			t.Fatalf("wanted %q at %s, got %v", tc.message, tc.at, err)
		}
		if tc.hint != "" && !strings.Contains(err.Error(), "hint: "+tc.hint) {
			t.Fatalf("wanted hint %q, got %v", tc.hint, err)
		}
	}
}

// TestNestedPatternsRepl checks a nested pattern at the REPL prompt.
func TestNestedPatternsRepl(t *testing.T) {
	var out bytes.Buffer
	s := NewSession(strings.NewReader(""), &out, nil, nil)
	echo, err := s.Enter("match Option.Some(3)\n    case Option.Some(3)\n        \"three\"\n    case Option.Some(_)\n        \"other\"\n    case Option.None\n        \"none\"")
	if err != nil {
		t.Fatal(err)
	}
	if echo != "three" {
		t.Fatalf("echo %q", echo)
	}
}

// TestInspectNestedPatternNames hovers and goes to a name bound inside a
// pattern.
func TestInspectNestedPatternNames(t *testing.T) {
	source := "type Shape = choice\n    Empty\n    Circle\n    Square(side: Int)\nlet found: Option<Shape> = Option.None\nlet area = match found\n    case Option.Some(Shape.Square(side))\n        side * side\n    case _\n        0\n"
	info, err := Inspect("/proj/main.zhex", source, nil)
	if err != nil {
		t.Fatal(err)
	}
	useCol := strings.Index("    case Option.Some(Shape.Square(side))", "Square(") + len("Square(") + 1
	if h, ok := info.HoverAt(7, useCol); !ok || !strings.Contains(h.Contents, "side: Int") {
		t.Fatalf("hover over pattern binding: ok=%v %q", ok, h.Contents)
	}
}

// TestNestedPatternsCoverage walks the table of matches that are and are not
// complete, with the missing form the checker names.
func TestNestedPatternsCoverage(t *testing.T) {
	shape := "type Shape = choice\n    Empty\n    Circle\n    Square(side: Int)\n"
	code := "type Code = choice\n    Ok(value: Int)\n    Err\n"
	cases := []struct {
		name, decl, subject string
		complete            bool
		missing             string
	}{
		{"every variant", shape, "match Shape.Circle\n    case Shape.Empty\n        pass\n    case Shape.Circle\n        pass\n    case Shape.Square(n)\n        pass\n", true, ""},
		{"one variant missing", shape, "match Shape.Circle\n    case Shape.Empty\n        pass\n    case Shape.Square(n)\n        pass\n", false, "Shape.Circle"},
		{"default covers", shape, "match Shape.Circle\n    case Shape.Square(n)\n        pass\n    case _\n        pass\n", true, ""},
		{"nested complete", shape, "let s: Option<Shape> = Option.None\nmatch s\n    case Option.Some(Shape.Empty)\n        pass\n    case Option.Some(Shape.Circle)\n        pass\n    case Option.Some(Shape.Square(n))\n        pass\n    case Option.None\n        pass\n", true, ""},
		{"nested one form missing", shape, "let s: Option<Shape> = Option.None\nmatch s\n    case Option.Some(Shape.Square(n))\n        pass\n    case Option.None\n        pass\n", false, "Option.Some(Shape.Empty)"},
		{"nested wildcard completes", shape, "let s: Option<Shape> = Option.None\nmatch s\n    case Option.Some(Shape.Square(n))\n        pass\n    case Option.Some(_)\n        pass\n    case Option.None\n        pass\n", true, ""},
		{"nested text incomplete", shape, "let s: Option<String> = Option.None\nmatch s\n    case Option.Some(\"y\")\n        pass\n    case Option.None\n        pass\n", false, "Option.Some(_)"},
		{"nested number incomplete", code, "let c: Option<Code> = Option.None\nmatch c\n    case Option.Some(Code.Ok(200))\n        pass\n    case Option.None\n        pass\n", false, "Option.Some(Code.Err)"},
		{"nested number complete", code, "let c: Option<Code> = Option.None\nmatch c\n    case Option.Some(Code.Ok(200))\n        pass\n    case Option.Some(Code.Ok(_))\n        pass\n    case Option.Some(Code.Err)\n        pass\n    case Option.None\n        pass\n", true, ""},
		{"nested bool incomplete", "let b: Option<Bool> = Option.None\n", "match b\n    case Option.Some(true)\n        pass\n    case Option.None\n        pass\n", false, "Option.Some(false)"},
		{"nested bool complete", "let b: Option<Bool> = Option.None\n", "match b\n    case Option.Some(true), Option.Some(false)\n        pass\n    case Option.None\n        pass\n", true, ""},
		{"bool missing false", "match true\n    case true\n        pass\n", "", false, "false"},
		{"bool complete", "match true\n    case true\n        pass\n    case false\n        pass\n", "", true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			err := Run("bad.zhex", tc.decl+tc.subject, strings.NewReader(""), &out)
			if tc.complete {
				if err != nil {
					t.Fatalf("error %v, wanted a complete match", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "no case matches "+tc.missing) {
				t.Fatalf("error %v, want no case matches %s", err, tc.missing)
			}
		})
	}
}
