package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestListMapIndexedPassesZeroBasedIndex(t *testing.T) {
	source := `word label(i: Int, name: String) -> String
    int.to-string(i) + ":" + name
word tag(i: Int, n: Int) -> String
    int.to-string(i) + ":" + int.to-string(n)
let out = list.map-indexed(["a", "b", "c"], label(_, _))
print(out[0])
print(out[1])
print(out[2])
let tagged = list.map-indexed([10, 20], tag(_, _))
print(tagged[0])
print(tagged[1])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "0:a\n1:b\n2:c\n0:10\n1:20\n" {
		t.Fatal(out.String())
	}
}

func TestListMapIndexedGuardAndRejectsResultCallback(t *testing.T) {
	guard := `word touch(source: List<Int>, i: Int, n: Int) -> Int
    list.append(source, n)
    n
let source = [1, 2]
let out = list.map-indexed(source, touch(source, _, _))
`
	if err := Run("test.zhex", guard, strings.NewReader(""), &bytes.Buffer{}); err == nil ||
		!strings.Contains(err.Error(), "collection-iterating") {
		t.Fatalf("wanted traversal guard, got %v", err)
	}
	bad := "word parse(i: Int, s: String) -> Result<Int, Error>\n    ok(text.to-int(s) try)\nlet out = list.map-indexed([\"1\"], parse(_, _))\n"
	if _, err := Compile("test.zhex", bad); err == nil ||
		!strings.Contains(err.Error(), "a Result cannot be returned from a callback") {
		t.Fatalf("wanted Result callback rejection, got %v", err)
	}
}
