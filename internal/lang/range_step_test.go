package lang

import (
	"bytes"
	"strings"
	"testing"
)

func runRangeStep(t *testing.T, source string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := Run("range-step.zhex", source, strings.NewReader(""), &out)
	return out.String(), err
}

func TestRangeStepLoops(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"up uneven", "for n in range(0, 5, 2)\n    print(n)\n", "0\n2\n4\n"},
		{"up by one explicit", "for n in range(1, 4, 1)\n    print(n)\n", "1\n2\n3\n"},
		{"down by one", "for n in range(3, 0, -1)\n    print(n)\n", "3\n2\n1\n"},
		{"down uneven", "for n in range(5, 0, -2)\n    print(n)\n", "5\n3\n1\n"},
		{"down default step is empty", "for n in range(3, 0)\n    print(n)\nprint(\"end\")\n", "end\n"},
		{"step away up", "for n in range(0, 5, -1)\n    print(n)\nprint(\"end\")\n", "end\n"},
		{"step away down", "for n in range(5, 0, 1)\n    print(n)\nprint(\"end\")\n", "end\n"},
		{"equal bounds down step", "for n in range(2, 2, -3)\n    print(n)\nprint(\"end\")\n", "end\n"},
		{"step past span up", "for n in range(0, 10, 100)\n    print(n)\n", "0\n"},
		{"step past span down", "for n in range(10, 0, -100)\n    print(n)\n", "10\n"},
		{"negative bounds", "for n in range(-2, 3, 2)\n    print(n)\n", "-2\n0\n2\n"},
		{"bounds and step once", "var to = 3\nvar step = 1\nfor n in range(0, to, step)\n    print(n)\n    to = 10\n    step = 5\nprint(\"done\")\n", "0\n1\n2\ndone\n"},
		{"break with step down", "var last = -1\nfor n in range(10, 0, -3)\n    if n == 4\n        break\n    last = n\nprint(last)\n", "7\n"},
		{"continue with step down", "var total = 0\nfor n in range(5, 0, -1)\n    if n == 3\n        continue\n    total = total + n\nprint(total)\n", "12\n"},
		{"over max edge ends", "for n in range(170141183460469231731687303715884105726, 170141183460469231731687303715884105727, 5)\n    print(n)\nprint(\"end\")\n", "170141183460469231731687303715884105726\nend\n"},
		{"under min edge ends", "for n in range(-170141183460469231731687303715884105727, -170141183460469231731687303715884105728, -5)\n    print(n)\nprint(\"end\")\n", "-170141183460469231731687303715884105727\nend\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := runRangeStep(t, tc.src)
			if err != nil || got != tc.want {
				t.Fatalf("output %q, error %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestRangeInComprehensionAndCollect(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"comprehension up step", "let xs = [n * n for n in range(0, 10, 3)]\nprint(list.length(xs))\nprint(xs[0])\nprint(xs[1])\nprint(xs[2])\nprint(xs[3])\n", "4\n0\n9\n36\n81\n"},
		{"comprehension down", "let xs = [n for n in range(3, 0, -1)]\nprint(list.length(xs))\nprint(xs[0])\nprint(xs[2])\n", "3\n3\n1\n"},
		{"comprehension default down empty", "let xs = [n for n in range(3, 0)]\nprint(list.length(xs))\n", "0\n"},
		{"comprehension condition", "let xs = [n for n in range(0, 10, 2) if n > 4]\nprint(list.length(xs))\nprint(xs[0])\nprint(xs[1])\n", "2\n6\n8\n"},
		{"comprehension second clause range", "let xs = [x * 10 + y for x in range(0, 2) for y in range(3, 0, -1)]\nprint(list.length(xs))\nprint(xs[0])\nprint(xs[2])\nprint(xs[5])\n", "6\n3\n1\n11\n"},
		{"comprehension range second after list", "let xs = [x + y for x in [10, 20] for y in range(5, 0, -2)]\nprint(list.length(xs))\nprint(xs[0])\nprint(xs[2])\nprint(xs[5])\n", "6\n15\n11\n21\n"},
		{"comprehension nested range bounds", "let xs = [[n for n in range(0, i)] for i in range(3, 0, -1)]\nprint(xs[0][2])\nprint(list.length(xs[2]))\n", "2\n1\n"},
		{"collect range step", "let xs = collect\n    for n in range(0, 5, 2)\n        n * 10\nprint(list.length(xs))\nprint(xs[2])\n", "3\n40\n"},
		{"collect range down nested", "let xs = collect\n    for x in range(2, 0, -1)\n        for y in range(0, x)\n            x * 10 + y\nprint(list.length(xs))\nprint(xs[0])\nprint(xs[2])\n", "3\n20\n10\n"},
		{"collect range with entries", "let xs = collect\n    99\n    for n in range(3, 0, -1)\n        n\nprint(xs[0])\nprint(xs[3])\n", "99\n1\n"},
		{"word return range comprehension", "word evens(n: Int) -> List<Int>\n    [i for i in range(0, n, 2)]\nprint(list.length(evens(6)))\nprint(evens(6)[2])\n", "3\n4\n"},
		{"inferred word range comprehension", "word down(n: Int)\n    [i for i in range(n, 0, -1)]\nprint(list.length(down(4)))\nprint(down(4)[3])\n", "4\n1\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := runRangeStep(t, tc.src)
			if err != nil || got != tc.want {
				t.Fatalf("output %q, error %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestRangeStepZeroIsRejected(t *testing.T) {
	literals := []struct {
		name string
		src  string
	}{
		{"for literal", "for n in range(0, 3, 0)\n    print(n)\n"},
		{"for negative zero", "for n in range(0, 3, -0)\n    print(n)\n"},
		{"comprehension literal", "let xs = [n for n in range(0, 3, 0)]\nprint(list.length(xs))\n"},
		{"collect literal", "let xs = collect\n    for n in range(0, 3, 0)\n        n\n"},
	}
	for _, tc := range literals {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Compile("range-step.zhex", tc.src); err == nil {
				t.Fatalf("compiled %q; want range-step", tc.src)
			} else {
				d, ok := err.(*diagnostic)
				if !ok || d.code != CodeRangeStep || !strings.Contains(d.message, "range step must not be 0") {
					t.Fatalf("want range-step step zero, got %v", err)
				}
				if !strings.Contains(err.Error(), "range(0, 3, 1)") && !strings.Contains(err.Error(), "non-zero") {
					t.Fatalf("hint missing: %v", err)
				}
			}
		})
	}
	runtimes := []struct {
		name string
		src  string
	}{
		{"for value", "var step = 0\nfor n in range(0, 3, step)\n    print(n)\n"},
		{"for computed value", "for n in range(0, 3, 1 - 1)\n    print(n)\n"},
		{"comprehension value", "let step = 0\nlet xs = [n for n in range(0, 3, step)]\nprint(list.length(xs))\n"},
		{"collect value", "let xs = collect\n    for n in range(0, 3, 2 - 2)\n        n\n"},
	}
	for _, tc := range runtimes {
		t.Run(tc.name, func(t *testing.T) {
			got, err := runRangeStep(t, tc.src)
			if err == nil {
				t.Fatalf("ran %q output %q; want range-step", tc.src, got)
			}
			d, ok := err.(*diagnostic)
			if !ok || d.code != CodeRangeStep || got != "" {
				t.Fatalf("want range-step before output, got %v output %q", err, got)
			}
		})
	}
}

func TestRangeStepTypeAndContextRejections(t *testing.T) {
	cases := []struct {
		name string
		src  string
		code Code
	}{
		{"step type", "for n in range(0, 3, \"x\")\n    print(n)\n", CodeRangeType},
		{"bound type with step", "for n in range(0, \"x\", 2)\n    print(n)\n", CodeRangeType},
		{"comprehension step type", "let xs = [n for n in range(0, 3, true)]\n", CodeRangeType},
		{"as a value", "let r = range(0, 3)\nprint(r)\n", CodeRangeContext},
		{"as a value with step", "let r = range(0, 3, 1)\nprint(r)\n", CodeRangeContext},
		{"dual binding comprehension", "let xs = [x for i, x in range(0, 3)]\nprint(list.length(xs))\n", CodeRangeContext},
		{"dual binding collect", "let xs = collect\n    for i, x in range(0, 3)\n        x\nprint(list.length(xs))\n", CodeRangeContext},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Compile("range-step.zhex", tc.src)
			if err == nil {
				t.Fatalf("compiled %q; want %s", tc.src, tc.code)
			}
			d, ok := err.(*diagnostic)
			if !ok || d.code != tc.code {
				t.Fatalf("want %s, got %v", tc.code, err)
			}
			if tc.code == CodeRangeContext && strings.Contains(tc.src, "let r = range") &&
				!strings.Contains(err.Error(), "[n for n in range(0, 3)]") {
				t.Fatalf("range-context hint must show the comprehension, got %v", err)
			}
		})
	}
}

func TestRangeComprehensionKeepsElementLimit(t *testing.T) {
	_, err := runRangeStep(t, "let xs = [n for n in range(0, 1000001)]\nprint(list.length(xs))\n")
	if err == nil || !strings.Contains(err.Error(), "collect exceeds element limit") {
		t.Fatalf("want collect collection-limit, got %v", err)
	}
}

func TestLawsRejectsRangeStep(t *testing.T) {
	const entry = `word requires(n: Int) -> Bool
    true

word expects(n: Int, result: Int) -> Bool
    true
`
	body := "word target(n: Int) -> Int\n    var x = n\n    for i in range(0, 3, 1)\n        x = x + i\n    x\n"
	p, err := Compile("law.zhex", entry+body)
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.ExportLeanLaw(Law{Word: "target", Requires: "requires", Expects: "expects"})
	if out != "" || err == nil || !strings.Contains(err.Error(), "laws: range step") {
		t.Fatalf("export = %q, error = %v, want laws range step fence", out, err)
	}
}

func TestRangeStepFormatter(t *testing.T) {
	in := "let xs=[n*n for n in range(0,10,2)]\nfor i in range(10,0,-1)\n    print(i)\n"
	want := "let xs = [n * n for n in range(0, 10, 2)]\nfor i in range(10, 0, -1)\n    print(i)\n"
	got, err := Format("range-step.zhex", in)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("formatted %q, want %q", got, want)
	}
	again, err := Format("range-step.zhex", got)
	if err != nil || again != got {
		t.Fatalf("not idempotent: %q, %v", again, err)
	}
}
