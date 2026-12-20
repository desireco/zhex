package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestCollectCheckExpectedAndUnification(t *testing.T) {
	valid := []string{
		"let xs: List<Int> = collect\n",
		"let xs: List<Int> = collect\n    1\n    2\n",
		"let xs = collect\n    1\n    2\n",
		"let xs = collect\n    1\n    ...([2, 3])\n",
		"let xs: List<List<Int>> = collect\n    []\n    ...([[1]])\n",
		"let xs = collect\n    if true\n        1\n    else\n        2\n",
		"let xs = collect\n    if false\n        1\n",
		"let xs = collect\n    for n in [1, 2]\n        n * 2\n",
		"let xs = collect\n    for i, n in [1, 2]\n        n + i\n",
		"let xs = collect\n    for n in [1, 2]\n        if n > 1\n            n\n",
	}
	for _, source := range valid {
		if _, err := Compile("test.zhex", source); err != nil {
			t.Fatalf("valid collect rejected: %q: %v", source, err)
		}
	}
}

func TestCollectCheckDiagnostics(t *testing.T) {
	cases := []struct{ name, source, code, msg string }{
		{"empty needs expected", "let xs = collect\n", "argument-type", "collect requires an expected List type"},
		{"entry mismatch", "let xs: List<Int> = collect\n    \"a\"\n", "argument-type", "collect entry has type String; expected Int"},
		{"later entry mismatch", "let xs = collect\n    1\n    \"a\"\n", "argument-type", "collect entry has type String; expected Int"},
		{"splice mismatch", "let xs = collect\n    1\n    ...[\"a\"]\n", "argument-type", "collect splice has element type String; expected Int"},
		{"splice non-list", "let xs = collect\n    1\n    ...2\n", "argument-type", "collect splice requires List<Int>, found Int"},
		{"if branch mismatch", "let xs = collect\n    if true\n        1\n    else\n        \"a\"\n", "argument-type", "collect entry has type String; expected Int"},
		{"if condition", "let xs = collect\n    if 1\n        1\n", "condition-type", "condition must have type Bool"},
		{"for non-collection", "let xs = collect\n    for n in 1\n        n\n", "range-type", "collection loop requires a List, Array, or Map"},
		{"result entry", "let xs = collect\n    text.to-int(\"1\")\n", "unhandled-result", "a Result cannot be an entry in collect"},
		{"result splice", "let xs = collect\n    ...text.to-int(\"1\")\n", "unhandled-result", "a Result cannot be an entry in collect"},
		{"collect try", "let xs: List<Int> = collect\n    ...[]\nlet ys = xs try\n", "try-input", "try requires a Result, found List<Int>"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Compile("test.zhex", tc.source)
			if err == nil {
				t.Fatalf("accepted invalid collect: %q", tc.source)
			}
			d, ok := err.(*diagnostic)
			if !ok || string(d.code) != tc.code || !strings.Contains(d.message, tc.msg) {
				t.Fatalf("want %s %q, got %v", tc.code, tc.msg, err)
			}
		})
	}
}

func TestCollectTryInsideEntryIsAllowedAndInfersFallibleWord(t *testing.T) {
	source := `word parse-all(raw: List<String>)
    collect
        for s in raw
            text.to-int(s) try
let nums = parse-all(["1", "2"]) try
print(list.length(nums))
print(nums[1])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\n2\n" {
		t.Fatal(out.String())
	}
}

func TestCollectInferenceFlowsThroughParametersAndReturns(t *testing.T) {
	source := `word doubled(xs)
    collect
        for x in xs
            x * 2
let out = doubled([1, 2, 3])
print(list.length(out))
print(out[2])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "3\n6\n" {
		t.Fatal(out.String())
	}
}

func TestCollectEmptyWithoutExpectedFailsInInference(t *testing.T) {
	for _, source := range []string{
		"word empty()\n    collect\n",
		"let xs = collect\n",
	} {
		_, err := Compile("test.zhex", source)
		if err == nil || !strings.Contains(err.Error(), "collect requires an expected List type") {
			t.Fatalf("%q: wanted expected-list diagnostic, got %v", source, err)
		}
	}
}

func TestCollectEmptyWithExpectedCompiles(t *testing.T) {
	source := "let xs: List<Int> = collect\nprint(list.length(xs))\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "0\n" {
		t.Fatal(out.String())
	}
}

func TestLawsRejectsCollectWithUnsupportedDiagnostic(t *testing.T) {
	const entry = `word requires() -> Bool
    true

word expects(result: List<Int>) -> Bool
    true
`
	p, err := Compile("law.zhex", entry+"word target() -> List<Int>\n    collect\n        1\n")
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.ExportLeanLaw(Law{Word: "target", Requires: "requires", Expects: "expects"})
	if out != "" || err == nil || !strings.Contains(err.Error(), "laws:") || !strings.Contains(err.Error(), "collect") {
		t.Fatalf("export = %q, error = %v", out, err)
	}
}

func TestInspectCollectEntryBindings(t *testing.T) {
	src := "let numbers = [1, 2]\nlet xs = collect\n    for i, n in numbers\n        n * 2\n"
	info, err := Inspect("/proj/main.zhex", src, nil)
	if err != nil {
		t.Fatal(err)
	}
	if h, ok := info.HoverAt(4, 9); !ok || !strings.Contains(h.Contents, "n") {
		t.Fatalf("hover over collect loop binding: ok=%v %q", ok, h.Contents)
	}
	items := info.CompletionsAt(4, 9, "")
	found := false
	for _, item := range items {
		if item.Label == "n" && item.Kind == "variable" {
			found = true
		}
	}
	if !found {
		t.Fatalf("collect loop binding missing from completions: %+v", items)
	}
}
