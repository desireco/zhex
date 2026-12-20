package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestComprehensionCheckValidFormsAndInference(t *testing.T) {
	valid := []string{
		"let ys = [x * 2 for x in [1, 2, 3]]\n",
		"let ys: List<Int> = [x for x in [1, 2, 3]]\n",
		"let ys = [x for x in [1, 2, 3] if x > 1 if x < 3]\n",
		"let ys = [x + y for x in [1, 2] for y in [10, 20]]\n",
		"let ys = [x + y for x in [1, 2] if x > 1 for y in [10, 20] if y > 10]\n",
		"let m: Map<Int, String> = {1: \"a\", 2: \"b\"}\nlet ys = [int.to-string(k) + v for k, v in m if k > 0]\n",
		"let grid: Array<Int> = array.new([2, 2], 0)\nlet ys = [c[0] + v for c, v in grid]\n",
		"let rows = [[1, 2], [3]]\nlet ys = [...row for row in rows]\n",
		"let grid = [[1, 2], [3]]\nlet ys = [[x * 2 for x in row] for row in grid]\n",
		"let ys = list.length([x for x in [1, 2]])\n",
		"let n = flow [x for x in [1, 2]]\n    list.length\n",
		"let xs: List<Int> = []\nlet ys = [x for x in xs]\n",
		"let ys = collect\n    ...([x for x in [1, 2]])\n",
	}
	for _, source := range valid {
		if _, err := Compile("test.zhex", source); err != nil {
			t.Fatalf("valid comprehension rejected: %q: %v", source, err)
		}
	}
}

func TestComprehensionCheckDiagnostics(t *testing.T) {
	cases := []struct {
		name, source, code, msg string
	}{
		{"element mismatch", "let ys: List<Int> = [\"a\" for x in [1]]\n", "argument-type", "collect entry has type String; expected Int"},
		{"splice non-list", "let ys: List<Int> = [...2 for x in [1]]\n", "argument-type", "collect splice requires List<Int>, found Int"},
		{"splice mismatch", "let ys: List<Int> = [...[\"a\"] for x in [1]]\n", "argument-type", "collect splice has element type String; expected Int"},
		{"filter type", "let ys = [x for x in [1, 2] if x]\n", "condition-type", "condition must have type Bool"},
		{"source type", "let ys = [x for x in 1]\n", "range-type", "collection loop requires a List, Array, or Map"},
		{"result element", "let ys = [text.to-int(\"1\") for x in [1]]\n", "unhandled-result", "a Result cannot be an entry in collect"},
		{"result splice", "let ys = [...text.to-int(\"1\") for x in [1]]\n", "unhandled-result", "a Result cannot be an entry in collect"},
		{"try on comprehension", "let ys = [x for x in [1, 2]] try\n", "try-input", "try requires a Result, found List<Int>"},
		{"empty literal still needs type", "let ys = []\n", "argument-type", "empty list requires an expected List type"},
		{"const comprehension", "const ys = [x for x in [1]]\n", "const-expr", "constant initializer must be a compile-time constant expression"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Compile("test.zhex", tc.source)
			if err == nil {
				t.Fatalf("accepted invalid comprehension: %q", tc.source)
			}
			d, ok := err.(*diagnostic)
			if !ok || string(d.code) != tc.code || !strings.Contains(d.message, tc.msg) {
				t.Fatalf("want %s %q, got %v", tc.code, tc.msg, err)
			}
		})
	}
}

func TestComprehensionInferenceFlowsThroughWordsAndTry(t *testing.T) {
	source := `word doubled(xs)
    [x * 2 for x in xs]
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

	parseAll := `word parse-all(raw: List<String>)
    [text.to-int(s) try for s in raw]
let nums = parse-all(["1", "2"]) try
print(list.length(nums))
print(nums[1])
`
	out.Reset()
	if err := Run("test.zhex", parseAll, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\n2\n" {
		t.Fatal(out.String())
	}

	caught := `let fallback = [(text.to-int(s) catch 0) for s in ["1", "x"]]
print(list.length(fallback))
print(fallback[0])
print(fallback[1])
`
	out.Reset()
	if err := Run("test.zhex", caught, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\n1\n0\n" {
		t.Fatal(out.String())
	}
}

func TestLawsRejectsComprehensionAsCollect(t *testing.T) {
	const entry = `word requires() -> Bool
    true

word expects(result: List<Int>) -> Bool
    true
`
	p, err := Compile("law.zhex", entry+"word target() -> List<Int>\n    [x for x in [1]]\n")
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.ExportLeanLaw(Law{Word: "target", Requires: "requires", Expects: "expects"})
	if out != "" || err == nil || !strings.Contains(err.Error(), "laws:") || !strings.Contains(err.Error(), "collect") {
		t.Fatalf("export = %q, error = %v", out, err)
	}
}
