package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestPlainIndexedWrites(t *testing.T) {
	source := "let values = [1, 2]\nvalues[0] = 9\nlet grid = array.new([2, 2], 0) try\ngrid[1, 1] = 7\nprint(values[0] try)\nprint(grid[1, 1] try)\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "9\n7\n" {
		t.Fatal(out.String())
	}
}

func TestPlainIndexedFailureIsRuntimeDiagnostic(t *testing.T) {
	for _, tc := range []struct {
		source string
		code   Code
	}{{"let values = [1]\nvalues[2] = 9\n", CodeListRange}, {"let grid = array.new([2, 2], 0) try\ngrid[0, 5] = 1\n", CodeArrayRange}, {"let grid = array.new([2, 2], 0) try\ngrid[0] = 1\n", CodeArrayRank}} {
		var out bytes.Buffer
		err := Run("test.zhex", tc.source, strings.NewReader(""), &out)
		if d, ok := err.(*diagnostic); !ok || d.code != tc.code {
			t.Errorf("wanted %s, got %v", tc.code, err)
		}
	}
}

func TestPlainIndexedWriteDoesNotInferFallibility(t *testing.T) {
	source := "word update(values: List<Int>) -> Unit\n    values[0] = 4\nlet values = [1]\nupdate(values)\nprint(values[0] try)\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "4\n" {
		t.Fatal(out.String())
	}
}

func TestPlainIndexedGuardFailureIsAtomicAndReleases(t *testing.T) {
	var out bytes.Buffer
	s := NewSession(strings.NewReader(""), &out, nil, nil)
	if _, err := s.Enter("let values = [1]\nlet alias = values\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enter("for value in values\n    alias[0] = 9\n"); err == nil {
		t.Fatal("accepted mutation while iterating")
	} else if d, ok := err.(*diagnostic); !ok || d.code != CodeCollectionIterating {
		t.Fatalf("wrong error %v", err)
	}
	if echo, err := s.Enter("values[0] try\n"); err != nil || echo != "1" {
		t.Fatalf("mutated after failure: %q %v", echo, err)
	}
	if _, err := s.Enter("values[0] = 4\n"); err != nil {
		t.Fatalf("guard remained active: %v", err)
	}
}

func TestParenthesizedIndexedWriteIsRejected(t *testing.T) {
	for _, source := range []string{
		"let values = [1]\n(values[0] = 4)\n",
		"word update(values: List<Int>) -> Unit\n    (values[9] = 4) try\n",
		"word update(values: List<Int>) -> Unit\n    (values[9] = 4) catch problem\n        print(error.code(problem))\n",
	} {
		_, err := Compile("test.zhex", source)
		if err == nil || !strings.Contains(err.Error(), "indexed assignment is a statement") {
			t.Errorf("wanted the statement-form rejection, got %v", err)
		}
	}
}

func TestPlainIndexedWriteEvaluatesOperandsOnce(t *testing.T) {
	source := "word index() -> Int\n    print(\"index\")\n    0\nword value() -> Int\n    print(\"value\")\n    4\nlet values = [1]\nvalues[index()] = value()\nprint(values[0] try)\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "index\nvalue\n4\n" {
		t.Fatal(out.String())
	}
}

func TestPlainWritePropagatesReceiverAndValueEffects(t *testing.T) {
	source := "word values() -> List<Int>\n    let n = text.to-int(\"1\") try\n    [n]\nword value() -> Int\n    text.to-int(\"4\") try\nword update() -> Unit\n    (values() try)[0] = value() try\nupdate() try\nprint(\"done\")\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "done\n" {
		t.Fatal(out.String())
	}
}

func TestPlainWriteDiagnosticKeepsOriginAndDetails(t *testing.T) {
	source := "let values = [1]\nvalues[4] = 9\n"
	var out bytes.Buffer
	err := Run("sample.zhex", source, strings.NewReader(""), &out)
	d, ok := err.(*diagnostic)
	if !ok || d.code != CodeListRange || d.pos.file != "sample.zhex" || d.pos.line != 2 || d.operation != "list.set" || d.details["index"] != "4" || d.details["length"] != "1" {
		t.Fatalf("diagnostic %#v", err)
	}
}

// blockRightSides is one program with every right-side form an assignment to
// a name takes, on a list, a two-dimensional array, and a map (#523): catch
// on one line, catch with a handler block, if, match, a flow block, a
// one-line flow, collect, and the fused with block. The words that print
// write down the order: the collection and the index are worked out before
// the value, also when the value is a block.
const blockRightSides = `word trimmed-n(spec: String) -> Int
    text.length(text.trim(spec)) * 10

word ready() -> Bool
    true

var xs: List<Int> = [1, 2, 3, 4, 5]

xs[0] = text.to-int("bad") catch 0
xs[1] = text.to-int("x") catch problem
    print("fallback")
    -1
xs[2] = if ready()
    50
else
    60
xs[3] = match Option.Some(9)
    case Option.Some(n)
        n
    case Option.None
        0
xs[4] = flow " 40 "
    text.trim
    trimmed-n
print(xs[0])
print(xs[1])
print(xs[2])
print(xs[3])
print(xs[4])

var grid = array.new([2, 2], 0)
grid[0, 0] = text.to-int("7") catch 0
grid[0, 1] = "1234" |> trimmed-n
grid[1, 0] = if ready()
    8
else
    9
grid[1, 1] = match Option.Some(3)
    case Option.Some(n)
        n * 10
    case Option.None
        0
print(grid[0, 0])
print(grid[0, 1])
print(grid[1, 0])
print(grid[1, 1])

var counts: Map<String, Int> = {}
counts["a"] = text.to-int("bad") catch -2
counts["b"] = "16" |> trimmed-n
counts["c"] = if ready()
    20
else
    30
print(counts["a"] catch 99)
print(counts["b"] catch 99)
print(counts["c"] catch 99)

var table: List<List<Int>> = [[0], [0]]
table[0] = collect
    for n in [1, 2, 3]
        n * 2
table[1] = if ready()
    [4]
else
    [5]
print(table[0][0])
print(table[0][2])
print(table[1][0])

word place() -> Int
    print("place")
    0
word value() -> Int
    print("value")
    60
xs[place()] = if ready()
    value()
else
    0
print(xs[0])

xs[0] = "zhex"
with text
    length
print(xs[0])

word fill(values: List<Int>) -> Bool
    values[0] = text.to-int("bad") try
    true
let filled = fill(xs) catch problem
    print("failed")
    false
print(filled)
print(xs[0])

word pick(values: List<Int>) -> Int
    values[1] = text.to-int("x") catch problem
        return 70
    0
print(pick(xs))
print(xs[1])
`

var blockRightSidesWant = strings.Join([]string{
	"fallback",
	"0", "-1", "50", "9", "20",
	"7", "40", "8", "30",
	"-2", "20", "20",
	"2", "6", "4",
	"place", "value", "60",
	"4",
	"failed", "false", "4",
	"70", "-1",
}, "\n") + "\n"

func TestIndexedWriteTakesEveryBlockRightSide(t *testing.T) {
	var out bytes.Buffer
	if err := Run("test.zhex", blockRightSides, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != blockRightSidesWant {
		t.Fatalf("stdout:\n%s\nwant:\n%s", out.String(), blockRightSidesWant)
	}
}

func TestIndexedWriteBlockRightSidesDifferentialWasm(t *testing.T) {
	var out bytes.Buffer
	if err := Run("interp.zhex", blockRightSides, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	got := assembleAndRun(t, watOf(t, blockRightSides))
	if got != out.String() {
		t.Fatalf("wasm stdout:\n%s\nwant:\n%s", got, out.String())
	}
}

func TestIndexedWriteBlockRightSidesNative(t *testing.T) {
	goSource, err := compileNative(t, blockRightSides)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"zhexrt.ListSet(", "zhexrt.ArraySet(", "zhexrt.MapSetHard("} {
		if !strings.Contains(goSource, want) {
			t.Fatalf("emitted Go misses %q:\n%s", want, goSource)
		}
	}
}

func TestIndexedWriteBlockRightSideTypeIsChecked(t *testing.T) {
	for _, source := range []string{
		"let values = [1]\nvalues[0] = if true\n    \"a\"\nelse\n    \"b\"\n",
		"let values = [1]\nvalues[0] = text.to-int(\"bad\") catch \"none\"\n",
	} {
		if _, err := Compile("test.zhex", source); err == nil {
			t.Errorf("accepted wrong element type: %s", source)
		}
	}
}

func TestIndexedWriteBlockRightSideDuringIterationIsDiagnostic(t *testing.T) {
	source := "let xs = [1]\nfor v in xs\n    xs[0] = if true\n        v\n    else\n        0\n"
	err := Run("test.zhex", source, strings.NewReader(""), &bytes.Buffer{})
	if d, ok := err.(*diagnostic); !ok || d.code != CodeCollectionIterating {
		t.Fatalf("wanted collection-iterating, got %v", err)
	}
}
