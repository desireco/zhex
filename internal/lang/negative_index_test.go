package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestNegativeListIndexingInterpreter(t *testing.T) {
	source := `let xs = [10, 20, 30]
print(xs[-1])
print(xs[-2])
print(xs[-3])
print(xs[-1] try)
print(xs[-3] try)

xs[-1] = 99
xs[-3] = 11
print(xs[0])
print(xs[2])

(xs[-2] = 22) try
print(xs[1])

let oob = xs[-4] catch problem
    print(error.code(problem))
    print(error.detail(problem, "index"))
    print(error.detail(problem, "length"))
    0
print(oob)

(xs[-4] = 0) catch problem
    print(error.code(problem))
    print(error.detail(problem, "index"))

let empty: List<Int> = []
let e1 = empty[-1] catch problem
    print(error.code(problem))
    print(error.detail(problem, "index"))
    print(error.detail(problem, "length"))
    -9
print(e1)

let huge = xs[-100000000000000000000] catch problem
    print(error.code(problem))
    print(error.detail(problem, "index"))
    0
print(huge)

for v in xs
    (xs[-1] = v) catch problem
        print(error.code(problem))
    let _ = v

let m = {-1: "neg", 0: "zero"}
match m[-1]
    case Option.Some(s)
        print(s)
    case Option.None
        print("none")
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		"30", "20", "10", "30", "10",
		"11", "99",
		"22",
		"list-range", "-4", "3", "0",
		"list-range", "-4",
		"list-range", "-1", "0", "-9",
		"list-range", "-100000000000000000000", "0",
		"collection-iterating", "collection-iterating", "collection-iterating",
		"neg",
	}, "\n") + "\n"
	if out.String() != want {
		t.Fatalf("stdout:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestNegativeArrayIndexingInterpreter(t *testing.T) {
	source := `let grid = array.new([2, 3], 0) try
grid[0, 0] = 1
grid[0, 1] = 2
grid[0, 2] = 3
grid[1, 0] = 4
grid[1, 1] = 5
grid[1, 2] = 6

print(grid[-1, -1])
print(grid[-2, -3])
print(grid[0, -1])
print(grid[-1, 0] try)

grid[-1, -1] = 60
grid[-2, -3] = 10
print(grid[1, 2])
print(grid[0, 0])

(grid[-1, -2] = 50) try
print(grid[1, 1])

let oob = grid[-3, 0] catch problem
    print(error.code(problem))
    print(error.detail(problem, "axis"))
    print(error.detail(problem, "index"))
    print(error.detail(problem, "extent"))
    -1
print(oob)

(grid[0, -4] = 9) catch problem
    print(error.code(problem))
    print(error.detail(problem, "axis"))
    print(error.detail(problem, "index"))
    print(error.detail(problem, "extent"))

let zero = array.new([0, 2], 0) try
let z = zero[-1, 0] catch problem
    print(error.code(problem))
    print(error.detail(problem, "axis"))
    print(error.detail(problem, "index"))
    print(error.detail(problem, "extent"))
    -2
print(z)

for cell in grid
    (grid[-1, -1] = cell) catch problem
        print(error.code(problem))
    let _ = cell
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		"6", "1", "3", "4",
		"60", "10",
		"50",
		"array-range", "0", "-3", "2", "-1",
		"array-range", "1", "-4", "3",
		"array-range", "0", "-1", "0", "-2",
		"collection-iterating", "collection-iterating", "collection-iterating",
		"collection-iterating", "collection-iterating", "collection-iterating",
	}, "\n") + "\n"
	if out.String() != want {
		t.Fatalf("stdout:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestNegativeIndexingDifferentialWasm(t *testing.T) {
	source := `let nums = [10, 20, 30]
print(nums[-1])
print(nums[-3])
nums[-2] = 25
print(nums[1])
print(nums[-1] try)
let nbad = nums[-4] catch 77
print(nbad)

let flags = [true, false]
print(flags[-1])
flags[-2] = false
print(flags[0])
print(flags[-1] try)
let fbad = flags[-3] catch
    true
print(fbad)

let words = ["a", "b", "c"]
print(words[-1])
words[-3] = "z"
print(words[0])
print(words[-2] try)
let wbad = words[-4] catch "miss"
print(wbad)

let grid = array.new([2, 3], 0)
grid[-1, -1] = 9
grid[-2, -3] = 4
print(grid[1, 2])
print(grid[0, 0])
print(grid[-1, -1])

let bgrid = array.new([2, 2], false)
bgrid[-1, -2] = true
print(bgrid[1, 0])
print(bgrid[-1, -2])

let sgrid = array.new([2, 2], "x")
sgrid[-2, -1] = "hi"
print(sgrid[0, 1])
print(sgrid[-2, -1])

let m = {-1: 42}
match m[-1]
    case Option.Some(v)
        print(v)
    case Option.None
        print(0)
`
	var interpOut bytes.Buffer
	if err := Run("neg.zhex", source, strings.NewReader(""), &interpOut); err != nil {
		t.Fatalf("interpreter: %v", err)
	}
	want := interpOut.String()

	got := assembleAndRun(t, watOf(t, source))
	if got != want {
		t.Fatalf("wasm stdout:\n%s\nwant:\n%s", got, want)
	}
}
