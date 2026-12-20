package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestListReverseFreshCopySharedElements(t *testing.T) {
	source := `let inner = [1, 2]
let xs = [inner, [3]]
let rev = list.reverse(xs)
print(list.length(rev))
print(rev[0][0])
list.append(inner, 9)
print(list.length(rev[1]))
print(xs[0][0])
list.append(rev, [4])
print(list.length(xs))
let empty: List<Int> = list.new()
print(list.length(list.reverse(empty)))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\n3\n3\n1\n2\n0\n" {
		t.Fatal(out.String())
	}
}

func TestListReverseIsTotalAndRejectsTry(t *testing.T) {
	if _, err := Compile("test.zhex", "let xs = list.reverse([1, 2]) try\n"); err == nil ||
		!strings.Contains(err.Error(), "try requires a Result") {
		t.Fatalf("wanted try rejection, got %v", err)
	}
	if _, err := Compile("test.zhex", "let xs = list.reverse(1)\n"); err == nil {
		t.Fatal("accepted non-list")
	}
}
