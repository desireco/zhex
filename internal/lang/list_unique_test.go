package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestListUniqueFirstOccurrenceOrderIntsAndStrings(t *testing.T) {
	source := `let nums = list.unique([2, 1, 2, 3, 1])
print(list.length(nums))
print(nums[0])
print(nums[1])
print(nums[2])
let words = list.unique(["b", "a", "b", "c", "a"])
print(list.length(words))
print(words[0])
print(words[1])
print(words[2])
let source = [1, 2]
let kept = list.unique(source)
list.append(kept, 9)
print(list.length(source))
print(list.length(kept))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "3\n2\n1\n3\n3\nb\na\nc\n2\n3\n" {
		t.Fatal(out.String())
	}
}

func TestListUniqueRejectsOtherTypesAndTry(t *testing.T) {
	for _, source := range []string{
		"let xs = list.unique([true, false])\n",
		"let xs = list.unique([[1], [1]])\n",
		"let xs = list.unique(1)\n",
	} {
		if _, err := Compile("test.zhex", source); err == nil ||
			!strings.Contains(err.Error(), "list.unique requires a List<Int> or List<String>") {
			t.Fatalf("wanted constrained-overload diagnostic for %q, got %v", source, err)
		}
	}
	if _, err := Compile("test.zhex", "let xs = list.unique([1]) try\n"); err == nil ||
		!strings.Contains(err.Error(), "try requires a Result") {
		t.Fatalf("wanted try rejection, got %v", err)
	}
}
