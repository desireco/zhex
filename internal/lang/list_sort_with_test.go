package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestListSortWithStableComparatorCopy(t *testing.T) {
	source := `word by-parity(a: Int, b: Int) -> Int
    (a % 2) - (b % 2)
let nums = [4, 1, 2, 3]
let sorted = list.sort-with(nums, by-parity(_, _))
print(sorted[0])
print(sorted[1])
print(sorted[2])
print(sorted[3])
print(nums[0])
list.append(sorted, 9)
print(list.length(nums))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "4\n2\n1\n3\n4\n4\n" {
		t.Fatal(out.String())
	}
}

func TestListSortWithDoesNotCompareEmptyOrSingle(t *testing.T) {
	source := `word noisy(a: Int, b: Int) -> Int
    print("compare")
    a - b
let empty: List<Int> = list.new()
print(list.length(list.sort-with(empty, noisy(_, _))))
print(list.length(list.sort-with([7], noisy(_, _))))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "0\n1\n" {
		t.Fatal(out.String())
	}
}

func TestListSortWithHoldsGuard(t *testing.T) {
	source := `word touch(source: List<Int>, a: Int, b: Int) -> Int
    list.append(source, b)
    a - b
let xs = [2, 1]
let out = list.sort-with(xs, touch(xs, _, _))
`
	if err := Run("test.zhex", source, strings.NewReader(""), &bytes.Buffer{}); err == nil ||
		!strings.Contains(err.Error(), "collection-iterating") {
		t.Fatalf("wanted traversal guard, got %v", err)
	}
}

func TestListSortWithRejectsWrongComparatorAndResult(t *testing.T) {
	if _, err := Compile("test.zhex", "let xs = list.sort-with([1], 2)\n"); err == nil {
		t.Fatal("accepted non-callback comparator")
	}
	bad := "word parse(a: Int, b: Int) -> Result<Int, Error>\n    ok(a)\nlet xs = list.sort-with([1], parse(_, _))\n"
	if _, err := Compile("test.zhex", bad); err == nil ||
		!strings.Contains(err.Error(), "a Result cannot be returned from a callback") {
		t.Fatalf("wanted Result comparator rejection, got %v", err)
	}
}
