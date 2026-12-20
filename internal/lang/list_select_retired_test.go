package lang

import (
	"strings"
	"testing"
)

func TestListSelectIsRetiredForFilter(t *testing.T) {
	_, err := Compile("test.zhex", "word even(n: Int) -> Bool\n    n % 2 == 0\nlet xs = [1, 2]\nlet kept = list.select(xs, even(_))\n")
	if err == nil {
		t.Fatal("list.select compiled; expected unknown-word retirement")
	}
	msg := err.Error()
	if !strings.Contains(msg, `unknown word "list.select"`) {
		t.Fatalf("missing unknown-word first line: %v", err)
	}
	if !strings.Contains(msg, `did you mean "list.filter"?`) {
		t.Fatalf("missing did-you-mean naming list.filter: %v", err)
	}
}
