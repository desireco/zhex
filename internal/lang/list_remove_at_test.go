package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestListRemoveAtNegativeIndexAndIdentity(t *testing.T) {
	source := `let xs = [10, 20, 30, 40]
let same = list.remove-at(xs, -1)
print(list.length(xs))
print(same[2])
list.remove-at(xs, -3)
print(list.length(xs))
print(xs[0])
list.remove-at(xs, 0)
print(xs[0])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "3\n30\n2\n20\n30\n" {
		t.Fatal(out.String())
	}
}

func TestListRemoveAtOutOfRangeLeavesListUnchanged(t *testing.T) {
	source := `let xs = [1, 2]
let failed = list.remove-at(xs, 2) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    xs
print(list.length(failed))
print(list.length(xs))
let empty: List<Int> = list.new()
let bad = list.remove-at(empty, 0) catch problem
    print(error.code(problem))
    empty
print(list.length(bad))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "list-range\nlist.remove-at\n2\n2\nlist-range\n0\n" {
		t.Fatal(out.String())
	}
	if err := Run("test.zhex", "let xs = [1]\nlist.remove-at(xs, 1)\n", strings.NewReader(""), &bytes.Buffer{}); err == nil ||
		!strings.Contains(err.Error(), "list-range") {
		t.Fatalf("wanted plain list-range, got %v", err)
	}
}

func TestListRemoveAtGuardBeforeChange(t *testing.T) {
	source := `let xs = [1, 2]
for v in xs
    let failed = list.remove-at(xs, 0) catch problem
        print(error.code(problem))
        xs
    print(list.length(failed))
print(xs[0])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "collection-iterating\n2\ncollection-iterating\n2\n1\n" {
		t.Fatal(out.String())
	}
}

func TestListRemoveAtRejectsWrongTypes(t *testing.T) {
	for _, source := range []string{
		"let xs = list.remove-at([1], \"0\")\n",
		"let xs = list.remove-at(1, 0)\n",
		"let xs = list.remove-at([1])\n",
	} {
		if _, err := Compile("test.zhex", source); err == nil {
			t.Fatalf("compiled invalid remove-at: %q", source)
		}
	}
}
