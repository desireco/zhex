package lang

import (
	"strings"
	"testing"
)

// #529: a type mismatch found by return inference names both types and
// both places, with the caret under the second value — never the bare
// "incompatible inferred types" at the word's name. Where one side is the
// Result of the other the hint is try or catch, as elsewhere; two arms of
// a word that gives nothing keep the `-> Unit` hint.

func assertMismatch(t *testing.T, got, first, excerpt, hint string) {
	t.Helper()
	if !strings.HasPrefix(got, "bad.zhex:"+first) {
		t.Fatalf("first line: want prefix %q, got:\n%s", "bad.zhex:"+first, got)
	}
	if !strings.Contains(got, excerpt) {
		t.Fatalf("caret excerpt missing %q, got:\n%s", excerpt, got)
	}
	if hint != "" && !strings.Contains(got, "hint: "+hint) {
		t.Fatalf("hint: want %q, got:\n%s", hint, got)
	}
	if strings.Contains(got, ": incompatible inferred types\n") {
		t.Fatalf("bare incompatible message survived:\n%s", got)
	}
}

func TestInferredMismatchNamesBothTypesAndLines(t *testing.T) {
	tryHintText := "this value is a Result; add postfix try to unwrap it"
	cases := []struct {
		name, source, first, excerpt, hint string
	}{
		{
			// The #529 case: a declared String word whose last line gives
			// a Result, with inference running because of the probe word.
			name:    "declared word ends with a Result",
			source:  "word probe(v)\n    v + 1\n\nword plain(raw: String) -> String\n    let out = buffer.new()\n    buffer.add-line(out, raw)\n    buffer.to-text(out)\n",
			first:   "7:5: this gives Result<String, Error>, and the word declares String at line 4",
			excerpt: "\n        buffer.to-text(out)\n        ^\n",
			hint:    tryHintText,
		},
		{
			name:    "declared word ends with a match arm that gives a Result",
			source:  "word probe(v)\n    v + 1\n\nword plain(raw: String) -> String\n    let out = buffer.new()\n    match raw\n        case \"\"\n            \"\"\n        case _\n            buffer.to-text(out)\n",
			first:   "10:13: incompatible inferred types: String at line 8 and Result<String, Error> at line 10",
			excerpt: "\n                buffer.to-text(out)\n                ^\n",
			hint:    tryHintText,
		},
		{
			name:    "declared Result word ends with its plain success value",
			source:  "word g(x)\n    x + 1\nword f(s: String) -> Result<Int, Error>\n    let n = text.to-int(s) try\n    g(n)\n",
			first:   "5:5: this gives Int, and the word declares Result<Int, Error> at line 3",
			excerpt: "\n        g(n)\n        ^\n",
			hint:    "declare the success type with `-> Int`, or wrap the value with ok(...)",
		},
		{
			name:    "two returns",
			source:  "word f(n: Int)\n    if n == 0\n        return 1\n    \"x\"\n",
			first:   "4:5: word \"f\" gives Int at line 3 and String at line 4",
			excerpt: "\n        \"x\"\n        ^\n",
			hint:    "give every return and the last line the same type",
		},
		{
			name:    "two arms of an if tail keep the Unit hint",
			source:  "word pick(c: Bool)\n    if c\n        1\n    else\n        \"one\"\n",
			first:   "5:9: incompatible inferred types: Int at line 3 and String at line 5",
			excerpt: "\n            \"one\"\n            ^\n",
			hint:    "if this word returns nothing, declare `-> Unit`; otherwise give both arms the same type",
		},
		{
			name:    "two arms of a match tail keep the Unit hint",
			source:  "type Shape = choice\n    Dot\n    Ring(radius: Int)\n\nword describe(s: Shape)\n    match s\n        case Shape.Dot\n            1\n        case Shape.Ring(radius)\n            \"ring\"\n",
			first:   "10:13: incompatible inferred types: Int at line 8 and String at line 10",
			excerpt: "\n                \"ring\"\n                ^\n",
			hint:    "if this word returns nothing, declare `-> Unit`; otherwise give both arms the same type",
		},
		{
			name:    "nested arms keep the annotation hint",
			source:  "word nested(c: Bool)\n    if c\n        if c\n            1\n        else\n            \"x\"\n    else\n        print(2)\n",
			first:   "6:13: incompatible inferred types: Int at line 4 and String at line 6",
			excerpt: "\n                \"x\"\n                ^\n",
			hint:    "add an explicit return annotation or correct the conflicting values",
		},
		{
			name:    "a list with two element types",
			source:  "word probe(v)\n    v + 1\n\nlet xs = [1,\n    \"x\"]\n",
			first:   "5:5: incompatible inferred types: Int at line 4 and String at line 5",
			excerpt: "\n        \"x\"]\n        ^\n",
			hint:    "add an explicit return annotation or correct the conflicting values",
		},
		{
			name:    "a word inferred and then read as another type by its caller",
			source:  "word value()\n    1\nword caller()\n    let s: String = value()\n    s\n",
			first:   "4:5: incompatible inferred types: Int at line 2 and String declared at line 4",
			excerpt: "\n        let s: String = value()\n        ^\n",
			hint:    "make the value's type match the annotation, or fix the annotation",
		},
		{
			name:    "two words that call each other",
			source:  "word a(n: Int)\n    if n == 0\n        1\n    else\n        b(n - 1)\nword b(n: Int)\n    if n == 0\n        \"x\"\n    else\n        a(n - 1)\n",
			first:   "10:9: incompatible inferred types: String at line 8 and Int at line 3",
			excerpt: "\n            a(n - 1)\n            ^\n",
			hint:    "if this word returns nothing, declare `-> Unit`; otherwise give both arms the same type",
		},
		{
			name:    "a catch fallback of another type",
			source:  "word f(raw: String)\n    text.to-int(raw) catch problem\n        \"zero\"\n",
			first:   "3:9: incompatible inferred types: Int at line 2 and String at line 3",
			excerpt: "\n            \"zero\"\n            ^\n",
			hint:    "add an explicit return annotation or correct the conflicting values",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertMismatch(t, runError(t, tc.source), tc.first, tc.excerpt, tc.hint)
		})
	}
}

func TestInferredMismatchInAModuleNamesBothTypesAndLines(t *testing.T) {
	resolve := mapResolver(map[string]string{
		"data.zhex": "word pick(c: Bool)\n    if c\n        1\n    else\n        \"one\"\n",
	})
	got := compileModulesError(t, "use data\nprint(data.pick(true))\n", resolve)
	first := "data.zhex:5:9: incompatible inferred types: Int at line 3 and String at line 5"
	if !strings.HasPrefix(got, first) {
		t.Fatalf("first line: want prefix %q, got:\n%s", first, got)
	}
	if !strings.Contains(got, "\n            \"one\"\n            ^\n") {
		t.Fatalf("caret excerpt missing, got:\n%s", got)
	}
	if !strings.Contains(got, "hint: if this word returns nothing, declare `-> Unit`") {
		t.Fatalf("missing Unit hint:\n%s", got)
	}
	if strings.Contains(got, ": incompatible inferred types\n") {
		t.Fatalf("bare incompatible message survived:\n%s", got)
	}
}
