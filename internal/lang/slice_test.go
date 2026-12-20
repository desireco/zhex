package lang

import (
	"bytes"
	"strings"
	"testing"
)

const sliceHelpers = `word show-ints(xs: List<Int>) -> Unit
    var parts: List<String> = []
    for x in xs
        list.append(parts, int.to-string(x))
    print("[" + text.join(parts, ", ") + "]")

word show-strings(xs: List<String>) -> Unit
    print("[" + text.join(xs, ", ") + "]")

word show-bools(xs: List<Bool>) -> Unit
    var parts: List<String> = []
    for b in xs
        if b
            list.append(parts, "true")
        else
            list.append(parts, "false")
    print("[" + text.join(parts, ", ") + "]")

`

func TestListSliceBracketAndWord(t *testing.T) {
	cases := []struct {
		name   string
		source string
		want   string
	}{
		{
			name: "all four bracket forms",
			source: sliceHelpers + `let xs = [10, 20, 30, 40, 50]
show-ints(xs[1:4])
show-ints(xs[:3])
show-ints(xs[2:])
show-ints(xs[:])
`,
			want: "[20, 30, 40]\n[10, 20, 30]\n[30, 40, 50]\n[10, 20, 30, 40, 50]\n",
		},
		{
			name: "list.slice 3-arg and 2-arg",
			source: sliceHelpers + `let xs = [10, 20, 30, 40, 50]
show-ints(list.slice(xs, 1, 4))
show-ints(list.slice(xs, 0, 3))
show-ints(list.slice(xs, 2))
show-ints(list.slice(xs, 0))
`,
			want: "[20, 30, 40]\n[10, 20, 30]\n[30, 40, 50]\n[10, 20, 30, 40, 50]\n",
		},
		{
			name: "negative bounds",
			source: sliceHelpers + `let xs = [10, 20, 30, 40, 50]
show-ints(xs[-3:])
show-ints(xs[:-2])
show-ints(xs[-4:-1])
show-ints(xs[1:-1])
show-ints(xs[-3:4])
show-ints(list.slice(xs, -2))
show-ints(list.slice(xs, -4, -1))
`,
			want: "[30, 40, 50]\n[10, 20, 30]\n[20, 30, 40]\n[20, 30, 40]\n[30, 40]\n[40, 50]\n[20, 30, 40]\n",
		},
		{
			name: "clamping and 128-bit extremes",
			source: sliceHelpers + `let xs = [1, 2, 3]
show-ints(xs[-100:100])
show-ints(xs[-100:2])
show-ints(xs[1:100])
show-ints(xs[10:20])
show-ints(xs[-100:-50])
show-ints(xs[-170141183460469231731687303715884105728:170141183460469231731687303715884105727])
show-ints(xs[-170141183460469231731687303715884105728:-170141183460469231731687303715884105728])
show-ints(list.slice(xs, 170141183460469231731687303715884105727))
`,
			want: "[1, 2, 3]\n[1, 2]\n[2, 3]\n[]\n[]\n[1, 2, 3]\n[]\n[]\n",
		},
		{
			name: "empty and reversed bounds",
			source: sliceHelpers + `let xs = [1, 2, 3, 4]
show-ints(xs[2:2])
show-ints(xs[3:1])
show-ints(xs[-1:-3])
show-ints(list.slice(xs, 4, 2))
let empty: List<Int> = []
show-ints(empty[:])
show-ints(empty[0:5])
show-ints(empty[-3:-1])
show-ints(list.slice(empty, -1))
`,
			want: "[]\n[]\n[]\n[]\n[]\n[]\n[]\n[]\n",
		},
		{
			name: "fresh copy independence",
			source: sliceHelpers + `let xs = [1, 2, 3, 4]
let ys = xs[1:3]
let zs = xs[:]
ys[0] = 99
list.append(ys, 100)
xs[1] = 77
show-ints(xs)
show-ints(ys)
show-ints(zs)
`,
			want: "[1, 77, 3, 4]\n[99, 3, 100]\n[1, 2, 3, 4]\n",
		},
		{
			name: "active iteration safety",
			source: `let xs = [1, 2, 3, 4]
var sum = 0
for x in xs
    let rest = xs[1:]
    sum = sum + x + list.length(rest)
print(sum)
`,
			want: "22\n",
		},
		{
			name: "bool string and record lists",
			source: sliceHelpers + `type Tag = record
    name: String

let flags = [true, false, true, false]
show-bools(flags[1:3])
let words = ["a", "b", "c", "d"]
show-strings(words[-2:])
let tags = [Tag("x"), Tag("y"), Tag("z")]
let sub = tags[1:]
print(list.length(sub))
print(sub[0].name)
print(sub[1].name)
`,
			want: "[false, true]\n[c, d]\n2\ny\nz\n",
		},
		{
			name: "flows with-list and inline pipe",
			source: sliceHelpers + `let xs = [10, 20, 30, 40, 50]
let a = xs |> list.slice 1, 4 |> list.length
print(a)
let b = xs[-3:] |> list.length
print(b)
let c = flow xs
    list.slice 1
    list.slice 0, 2
show-ints(c)
let d = flow xs
with list
    slice(1, 4)
show-ints(d)
let e = flow xs
with list
    slice(-2)
show-ints(e)
`,
			want: "3\n3\n[20, 30]\n[20, 30, 40]\n[40, 50]\n",
		},
		{
			name: "partials with list.slice",
			source: sliceHelpers + `let head3: (List<Int>) -> List<Int> = list.slice(_, 0, 3)
let tail2: (List<Int>) -> List<Int> = list.slice(_, -2)
let xs = [1, 2, 3, 4, 5]
show-ints(head3(xs))
show-ints(tail2(xs))
let from-xs = list.slice(xs, _, 4)
show-ints(from-xs(1))
let tail-xs = list.slice(xs, _)
show-ints(tail-xs(-3))
let rows = [[1, 2, 3, 4], [5, 6, 7, 8]]
let clipped = list.map(rows, list.slice(_, 1, 3))
show-ints(clipped[0])
show-ints(clipped[1])
`,
			want: "[1, 2, 3]\n[4, 5]\n[2, 3, 4]\n[3, 4, 5]\n[2, 3]\n[6, 7]\n",
		},
		{
			name: "chained indexing and slicing",
			source: sliceHelpers + `let xs = [10, 20, 30, 40, 50, 60]
print(xs[1:5][0])
print(xs[1:5][-1])
show-ints(xs[1:5][1:3])
let grid = [[1, 2, 3], [4, 5, 6], [7, 8, 9]]
show-ints(grid[1:][0][1:])
`,
			want: "20\n50\n[30, 40]\n[5, 6]\n",
		},
		{
			name: "parameter and return inference",
			source: sliceHelpers + `word tail(xs)
    xs[1:]

word take(xs, n)
    xs[:n]

word window(xs, a, b)
    list.slice(xs, a, b)

show-ints(tail([10, 20, 30]))
show-strings(take(["a", "b", "c"], 2))
show-ints(window([1, 2, 3, 4, 5], 1, 4))
`,
			want: "[20, 30]\n[a, b]\n[2, 3, 4]\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := runOK(t, tc.source)
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestListSliceErrors(t *testing.T) {
	cases := []struct {
		name   string
		source string
		want   string
	}{
		{"array bracket slice", "let a = array.new([3], 0)\nlet b = a[0:2]\n", "slicing requires a List"},
		{"map bracket slice", "let m = {\"a\": 1}\nlet b = m[0:1]\n", "slicing requires a List"},
		{"string bracket slice", "let s = \"hello\"\nlet b = s[0:2]\n", "slicing requires a List"},
		{"int bracket slice", "let n = 42\nlet b = n[0:1]\n", "slicing requires a List"},
		{"non-int start bound", "let xs = [1, 2, 3]\nlet b = xs[\"a\":2]\n", "slice bound must have type Int"},
		{"non-int end bound", "let xs = [1, 2, 3]\nlet b = xs[0:true]\n", "slice bound must have type Int"},
		{"list.slice non-list", "let b = list.slice(\"abc\", 0, 2)\n", "list.slice requires a List"},
		{"list.slice non-int start", "let xs = [1, 2, 3]\nlet b = list.slice(xs, \"a\")\n", "list.slice bounds must have type Int"},
		{"list.slice non-int end", "let xs = [1, 2, 3]\nlet b = list.slice(xs, 0, false)\n", "list.slice bounds must have type Int"},
		{"list.slice too few args", "let xs = [1, 2, 3]\nlet b = list.slice(xs)\n", "list.slice requires 2 or 3 arguments"},
		{"list.slice too many args", "let xs = [1, 2, 3]\nlet b = list.slice(xs, 0, 1, 2)\n", "list.slice requires 2 or 3 arguments"},
		{"slice assignment", "let xs = [1, 2, 3]\nxs[0:2] = [4, 5]\n", "cannot assign to a slice"},
		{"parenthesized slice assignment", "let xs = [1, 2, 3]\n(xs[0:2] = [4, 5])\n", "indexed assignment is a statement, not an expression"},
		{"multi-axis slice", "let xs = [1, 2, 3]\nlet b = xs[0:2, 1]\n", "expected ]"},
		{"multi-colon slice", "let xs = [1, 2, 3]\nlet b = xs[0:2:1]\n", "expected ]"},
		{"try on bracket slice", "let xs = [1, 2, 3]\nlet b = xs[0:2] try\n", "try requires a Result"},
		{"try on list.slice", "let xs = [1, 2, 3]\nlet b = list.slice(xs, 0, 2) try\n", "try requires a Result"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := runError(t, tc.source)
			if !strings.Contains(got, tc.want) {
				t.Fatalf("got error %q, want substring %q", got, tc.want)
			}
		})
	}
}

func TestListSliceREPL(t *testing.T) {
	var out bytes.Buffer
	session := NewSession(nil, &out, nil, nil)
	if _, err := session.Enter("let xs = [10, 20, 30, 40, 50]\n"); err != nil {
		t.Fatalf("define xs: %v", err)
	}
	got, err := session.Enter("xs[1:4]\n")
	if err != nil {
		t.Fatalf("bracket slice: %v", err)
	}
	if strings.TrimSpace(got) != "list(3 elements)" {
		t.Fatalf("bracket slice got %q, want list(3 elements)", got)
	}
	got, err = session.Enter("list.slice(xs, -2)\n")
	if err != nil {
		t.Fatalf("list.slice: %v", err)
	}
	if strings.TrimSpace(got) != "list(2 elements)" {
		t.Fatalf("list.slice got %q, want list(2 elements)", got)
	}
	got, err = session.Enter("xs[1:4][0]\n")
	if err != nil {
		t.Fatalf("chained slice: %v", err)
	}
	if strings.TrimSpace(got) != "20" {
		t.Fatalf("chained slice got %q, want 20", got)
	}
}
