package lang

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestCollectBuildsFreshListFromEntriesAndSplices(t *testing.T) {
	source := `let left = [1, 2]
let right = [3]
let merged = collect
    0
    ...left
    ...right
    4
print(list.length(merged))
print(merged[0])
print(merged[2])
print(merged[4])
list.append(merged, 9)
print(list.length(left))
print(list.length(right))
let empty: List<Int> = collect
print(list.length(empty))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "5\n0\n2\n4\n2\n1\n0\n" {
		t.Fatal(out.String())
	}
}

func TestCollectIfElifElseAndForEntriesRunInOrder(t *testing.T) {
	source := `word mark(n: Int) -> Int
    print(n)
    n
let nums = [1, 2, 3, 4]
let out = collect
    if false
        mark(10)
    elif true
        mark(20)
    else
        mark(30)
    for i, n in nums
        if n % 2 == 0
            n + i
print(list.length(out))
print(out[0])
print(out[1])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "20\n3\n20\n3\n" {
		t.Fatal(out.String())
	}
}

func TestCollectForArrayAndMapBindings(t *testing.T) {
	source := `let grid: Array<Int> = array.new([2, 2], 0)
grid[0, 1] = 5
grid[1, 0] = 7
let coords = collect
    for c, v in grid
        if v > 0
            c[0] * 10 + c[1]
print(coords[0])
print(coords[1])
let m: Map<Int, String> = {2: "b", 1: "a"}
let labels = collect
    for k, v in m
        int.to-string(k) + ":" + v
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

func TestCollectGuardsActiveTraversalAndReleasesOnPropagation(t *testing.T) {
	guard := `let xs = [1, 2]
let out = collect
    for x in xs
        list.append(xs, 9)
`
	if err := Run("test.zhex", guard, strings.NewReader(""), &bytes.Buffer{}); err == nil ||
		!strings.Contains(err.Error(), "collection-iterating") {
		t.Fatalf("wanted traversal guard, got %v", err)
	}
	propagate := `word parse-all(raw: List<String>)
    collect
        for s in raw
            text.to-int(s) try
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
}

func TestCollectLimitDiscardsBuilderAndKeepsEarlierEffects(t *testing.T) {
	source := `let big: List<Int> = list.new()
for n in range(0, 600000)
    list.append(big, n)
print("before")
let out = collect
    ...big
    ...big
print("after")
`
	var out bytes.Buffer
	err := Run("test.zhex", source, strings.NewReader(""), &out)
	if err == nil || !strings.Contains(err.Error(), "collect exceeds element limit") {
		t.Fatalf("wanted collect collection-limit, got %v", err)
	}
	if out.String() != "before\n" {
		t.Fatalf("earlier effects/output wrong: %q", out.String())
	}
}

func TestCollectTraceUsesExistingEventKinds(t *testing.T) {
	source := `let nums = [1, 2]
let out = collect
    for n in nums
        n * 2
print(list.length(out))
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
		t.Fatalf("collect for loop binding missing from trace:\n%s", trace.String())
	}
}
