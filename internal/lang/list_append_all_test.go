package lang

import (
	"bytes"
	"strings"
	"testing"

	"zhex/internal/zhexrt"
)

func TestListAppendAllMutatesReceiverAndReturnsIt(t *testing.T) {
	source := `let xs = [1, 2]
let ys = [3, 4]
let same = list.append-all(xs, ys)
print(list.length(xs))
print(list.length(ys))
print(same[3])
list.append(same, 5)
print(list.length(xs))
let none: List<Int> = list.new()
let kept = list.append-all(xs, none)
list.append(kept, 6)
print(list.length(xs))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "4\n2\n4\n5\n6\n" {
		t.Fatal(out.String())
	}
}

func TestListAppendAllSelfAliasSnapshotsCurrentItems(t *testing.T) {
	source := `let xs = [1, 2]
list.append-all(xs, xs)
print(list.length(xs))
print(xs[0])
print(xs[3])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "4\n1\n2\n" {
		t.Fatal(out.String())
	}
}

func TestListAppendAllGuardsBeforeChangeAndCheckedLimit(t *testing.T) {
	source := `let xs = [1, 2]
for v in xs
    let failed = list.append-all(xs, [9]) catch problem
        print(error.code(problem))
        xs
    print(list.length(failed))
print(list.length(xs))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "collection-iterating\n2\ncollection-iterating\n2\n2\n" {
		t.Fatal(out.String())
	}
	// plain failure leaves the list unchanged
	plain := "let xs = [1]\nfor v in xs\n    list.append-all(xs, [2])\n"
	if err := Run("test.zhex", plain, strings.NewReader(""), &bytes.Buffer{}); err == nil ||
		!strings.Contains(err.Error(), "collection-iterating") {
		t.Fatalf("wanted collection-iterating, got %v", err)
	}
	// checked limit failure reports the operation and leaves the receiver unchanged
	limit := `let big: List<Int> = list.new()
for n in range(0, 600000)
    list.append(big, n)
let failed = list.append-all(big, big) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(list.length(big))
    let fallback: List<Int> = list.new()
    fallback
print(list.length(failed))
print(list.length(big))
`
	out.Reset()
	if err := Run("test.zhex", limit, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "collection-limit\nlist.append-all\n600000\n0\n600000\n" {
		t.Fatal(out.String())
	}
}

func TestListAppendAllLimitLeavesDataUnchanged(t *testing.T) {
	full := &listValue{items: make([]value, maxCollectionElements-1)}
	items := &listValue{items: []value{{number: zhexrt.I64(2)}, {number: zhexrt.I64(3)}}}
	r := runtime{}
	call := &expression{text: "list.append-all", pos: position{file: "test.zhex", line: 1, column: 1}}
	result, err := r.builtin(call, []value{listVal(full), listVal(items)})
	if err != nil || result.asResult() == nil || result.asResult().err == nil || result.asResult().err.(*diagnostic).code != CodeCollectionLimit || len(full.items) != maxCollectionElements-1 {
		t.Fatalf("limit failure: %v %+v", err, result)
	}
}

func TestListAppendAllRejectsMismatchedLists(t *testing.T) {
	for _, source := range []string{
		"let xs = list.append-all([1], [\"a\"])\n",
		"let xs = list.append-all(1, [2])\n",
		"let xs = list.append-all([1])\n",
	} {
		if _, err := Compile("test.zhex", source); err == nil {
			t.Fatalf("compiled invalid append-all: %q", source)
		}
	}
}
