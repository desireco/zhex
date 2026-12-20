package lang

import (
	"bytes"
	"strings"
	"testing"
)

// A trailing comma is allowed in any comma-separated list the token grammar
// parses: collection literals, call and constructor arguments, word
// parameters (both spellings), choice variant fields, callable type
// arguments, and generic type arguments. #311.
func TestTrailingCommasAllowed(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name: "list literal",
			source: `let xs = [
    1,
    2,
    3,
]
print(list.length(xs))
print(xs[2])
`,
			want: "3\n3\n",
		},
		{
			name: "map literal",
			source: `let m = {
    "a": 1,
    "b": 2,
}
let b = match m["b"]
    case Option.Some(v)
        v
    case Option.None
        0
print(b)
`,
			want: "2\n",
		},
		{
			name: "call arguments",
			source: `word add(a: Int, b: Int) -> Int
    a + b
print(add(
    1,
    2,
))
`,
			want: "3\n",
		},
		{
			name: "named record constructor arguments",
			source: `type Point = record
    x: Int
    y: Int
let p = Point(
    x: 1,
    y: 2,
)
print(p.y)
`,
			want: "2\n",
		},
		{
			name: "word parameters parenthesized",
			source: `word add(
    a: Int,
    b: Int,
) -> Int
    a + b
print(add(4, 5))
`,
			want: "9\n",
		},
		{
			name: "word parameters short form",
			source: `word add a, b,
    a + b
print(add(4, 5))
`,
			want: "9\n",
		},
		{
			name: "choice variant fields",
			source: `type Shape = choice
    circle(radius: Int, tag: String,)
    dot
let s = Shape.circle(3, "big")
let r = match s
    case Shape.circle(rad, _)
        rad
    case Shape.dot
        0
print(r)
`,
			want: "3\n",
		},
		{
			name: "callable type arguments",
			source: `word twice(f: (Int,) -> Int, n: Int) -> Int
    f(f(n))
word inc(x: Int) -> Int
    x + 1
print(twice(inc(_), 5))
`,
			want: "7\n",
		},
		{
			name: "generic type arguments",
			source: `let m: Map<String, Int,> = {"a": 1}
let a = match m["a"]
    case Option.Some(v)
        v
    case Option.None
        0
print(a)
`,
			want: "1\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := Run("test.zhex", tt.source, strings.NewReader(""), &out); err != nil {
				t.Fatal(err)
			}
			if out.String() != tt.want {
				t.Fatalf("got %q, want %q", out.String(), tt.want)
			}
		})
	}
}
