package lang

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestComprehensionOrderFiltersAndMultipleClauses(t *testing.T) {
	source := `word mark(n: Int) -> Bool
    print(n)
    n > 1
let ys = [x * 10 + y for x in [1, 2, 3] if mark(x) for y in [4, 5] if y > 4]
print(list.length(ys))
print(ys[0])
print(ys[1])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "1\n2\n3\n2\n25\n35\n" {
		t.Fatal(out.String())
	}
}

func TestComprehensionFreshListSharedElementsAndSplices(t *testing.T) {
	source := `let rows = [[1, 2], [3]]
let flat = [...row for row in rows]
print(list.length(flat))
print(flat[0])
print(flat[2])
list.append(flat, 9)
print(list.length(rows[0]))
print(list.length(flat))
let source = [1, 2]
let doubled = [x * 2 for x in source]
list.append(doubled, 6)
print(list.length(source))
print(list.length(doubled))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "3\n1\n3\n2\n4\n2\n3\n" {
		t.Fatal(out.String())
	}
}

func TestComprehensionArrayMapAndDualBindings(t *testing.T) {
	source := `let grid: Array<Int> = array.new([2, 2], 0)
grid[0, 1] = 5
grid[1, 0] = 7
let coords = [c[0] * 10 + c[1] for c, v in grid if v > 0]
print(coords[0])
print(coords[1])
let m: Map<Int, String> = {2: "b", 1: "a"}
let labels = [int.to-string(k) + ":" + v for k, v in m if k > 0]
print(labels[0])
print(labels[1])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "1\n10\n2:b\n1:a\n" {
		t.Fatal(out.String())
	}
}

func TestComprehensionGuardsPropagationAndLimit(t *testing.T) {
	guard := `let xs = [1, 2]
let out = [list.length(list.append(xs, 9)) for x in xs]
`
	if err := Run("test.zhex", guard, strings.NewReader(""), &bytes.Buffer{}); err == nil ||
		!strings.Contains(err.Error(), "collection-iterating") {
		t.Fatalf("wanted traversal guard, got %v", err)
	}
	propagate := `word parse-all(raw: List<String>)
    [text.to-int(s) try for s in raw]
let xs = ["1", "x"]
let failed = parse-all(xs)
let kept = failed catch problem
    print(error.code(problem))
    let fallback: List<Int> = list.new()
    fallback
print(list.length(kept))
list.append(xs, "2")
print(list.length(xs))
`
	var out bytes.Buffer
	if err := Run("test.zhex", propagate, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "text-to-int\n0\n3\n" {
		t.Fatal(out.String())
	}
	limit := `let big: List<Int> = list.new()
for n in range(0, 600000)
    list.append(big, n)
print("before")
let out = [...big for x in [1, 2]]
print("after")
`
	out.Reset()
	err := Run("test.zhex", limit, strings.NewReader(""), &out)
	if err == nil || !strings.Contains(err.Error(), "collect exceeds element limit") {
		t.Fatalf("wanted collect collection-limit, got %v", err)
	}
	if out.String() != "before\n" {
		t.Fatal(out.String())
	}
}

func TestComprehensionNestedAndExpressionPositions(t *testing.T) {
	source := `let grid = [[1, 2], [3]]
let doubled = [[x * 2 for x in row] for row in grid]
print(list.length(doubled))
print(doubled[0][1])
print(doubled[1][0])
word squares(xs: List<Int>) -> List<Int>
    [x * x for x in xs]
let a = list.length([x for x in [1, 2, 3]])
let b = [x for x in [1, 2]] |> list.length
let c = collect
    ...[x for x in [1, 2]]
print(a)
print(b)
print(list.length(c))
print(squares([2, 3])[1])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\n4\n6\n3\n2\n2\n9\n" {
		t.Fatal(out.String())
	}
}

func TestComprehensionTraceUsesExistingEventKinds(t *testing.T) {
	source := `let ys = [n * 2 for n in [1, 2] if n > 0]
print(list.length(ys))
`
	var out, trace bytes.Buffer
	if err := RunWithTrace("test.zhex", source, strings.NewReader(""), &out, &trace); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\n" {
		t.Fatal(out.String())
	}
	allowed := map[string]bool{
		"word-call": true, "binding": true, "flow-step": true,
		"with-step": true, "word-return": true,
	}
	sawBinding := false
	for _, line := range strings.Split(strings.TrimSpace(trace.String()), "\n") {
		if line == "" {
			continue
		}
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("trace line %q: %v", line, err)
		}
		name, _ := event["event"].(string)
		if !allowed[name] {
			t.Fatalf("unexpected trace event kind %q: %s", name, line)
		}
		if name == "binding" && event["name"] == "n" {
			sawBinding = true
		}
	}
	if !sawBinding {
		t.Fatalf("comprehension loop binding missing from trace:\n%s", trace.String())
	}
}
