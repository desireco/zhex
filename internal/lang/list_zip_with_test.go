package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestListZipWithTruncatesToShorterAndHandlesEmpty(t *testing.T) {
	source := `word pair(a: String, b: Int) -> String
    a + ":" + int.to-string(b)
let out = list.zip-with(["a", "b", "c"], [1, 2], pair(_, _))
print(list.length(out))
print(out[0])
print(out[1])
let no-names: List<String> = list.new()
let empty: List<Int> = list.new()
print(list.length(list.zip-with(no-names, empty, pair(_, _))))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\na:1\nb:2\n0\n" {
		t.Fatal(out.String())
	}
}

func TestListZipWithHoldsBothGuards(t *testing.T) {
	source := `word touch(source: List<Int>, a: Int, b: Int) -> Int
    list.append(source, b)
    a
let left = [1, 2]
let right = [3, 4]
let out = list.zip-with(left, right, touch(left, _, _))
`
	if err := Run("test.zhex", source, strings.NewReader(""), &bytes.Buffer{}); err == nil ||
		!strings.Contains(err.Error(), "collection-iterating") {
		t.Fatalf("wanted guard failure, got %v", err)
	}
	bad := "word parse(s: String) -> Result<Int, Error>\n    ok(text.to-int(s) try)\nlet out = list.zip-with([\"1\"], [1], parse(_))\n"
	if _, err := Compile("test.zhex", bad); err == nil {
		t.Fatal("accepted Result-returning combiner")
	}
}
