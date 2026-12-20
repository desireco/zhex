package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestListConcatFlattensOneLevelInOrder(t *testing.T) {
	source := `let a = [1, 2]
let b: List<Int> = list.new()
let c = [3]
let merged = list.concat([a, b, c])
print(list.length(merged))
print(merged[0])
print(merged[1])
print(merged[2])
print(list.length(a))
print(list.length(c))
list.append(a, 9)
print(merged[0])
print(a[0])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "3\n1\n2\n3\n2\n1\n1\n1\n" {
		t.Fatal(out.String())
	}
}

func TestListConcatEmptyNeedsExpectedType(t *testing.T) {
	var out bytes.Buffer
	if err := Run("test.zhex", "let xs = list.concat([])\n", strings.NewReader(""), &out); err == nil ||
		!strings.Contains(err.Error(), "expected List type") {
		t.Fatalf("wanted expected-type diagnostic, got %v", err)
	}
	source := "let xs: List<Int> = list.concat([])\nprint(list.length(xs))\n"
	out.Reset()
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "0\n" {
		t.Fatal(out.String())
	}
}

func TestListConcatLimitFailsBeforeAllocatingChecked(t *testing.T) {
	source := `let big: List<Int> = list.new()
for n in range(0, 600000)
    list.append(big, n)
let failed = list.concat([big, big]) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    let fallback: List<Int> = list.new()
    fallback
print(list.length(failed))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "collection-limit\nlist.concat\n0\n" {
		t.Fatal(out.String())
	}
}

func TestListConcatRejectsWrongTypes(t *testing.T) {
	cases := []string{
		"let xs = list.concat(5)\n",
		"let xs = list.concat([1, 2])\n",
		"let xs = list.concat([[1], [\"a\"]])\n",
		"let xs = list.concat([[1]], [[2]])\n",
	}
	for _, source := range cases {
		if _, err := Compile("test.zhex", source); err == nil {
			t.Fatalf("compiled invalid concat: %q", source)
		}
	}
}
