package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestListTryMapStopsAtFirstErrorPreservingOrigin(t *testing.T) {
	source := `word parse(s: String) -> Result<Int, Error>
    ok(text.to-int(s) try)
let ok-list = list.try-map(["1", "2"], parse(_)) try
print(list.length(ok-list))
print(ok-list[0])
print(ok-list[1])
let empty: List<String> = list.new()
print(list.length(list.try-map(empty, parse(_)) try))
let failed = list.try-map(["1", "x", "3"], parse(_))
let outcome = failed catch problem
    print(error.code(problem))
    let fallback: List<Int> = list.new()
    fallback
print(list.length(outcome))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\n1\n2\n0\ntext-to-int\n0\n" {
		t.Fatal(out.String())
	}
}

func TestListTryMapNeverCallsLaterCallbacksAndHoldsGuard(t *testing.T) {
	source := `word noisy(s: String) -> Result<Int, Error>
    print(s)
    if s == "bad"
        err(error.new("app-bad", "bad value"))
    else
        ok(1)
let failed = list.try-map(["a", "bad", "c"], noisy(_))
let kept = failed catch problem
    print(error.code(problem))
    let fallback: List<Int> = list.new()
    fallback
print(list.length(kept))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "a\nbad\napp-bad\n0\n" {
		t.Fatal(out.String())
	}
	guard := `word touch(source: List<String>, s: String) -> Result<Int, Error>
    list.append(source, "9")
    ok(1)
let source = ["a"]
let out = list.try-map(source, touch(source, _)) try
print(list.length(out))
`
	if err := Run("test.zhex", guard, strings.NewReader(""), &bytes.Buffer{}); err == nil ||
		!strings.Contains(err.Error(), "collection-iterating") {
		t.Fatalf("wanted traversal guard, got %v", err)
	}
}

func TestListTryMapRequiresResultCallback(t *testing.T) {
	for _, source := range []string{
		"word plain(n: Int) -> Int\n    n\nlet xs = list.try-map([1], plain(_))\n",
		"let xs = list.try-map([1], 2)\n",
		"let xs = list.try-map([1])\n",
	} {
		if _, err := Compile("test.zhex", source); err == nil {
			t.Fatalf("compiled invalid try-map: %q", source)
		}
	}
	// Other callback words still reject Result callbacks.
	bad := "word parse(s: String) -> Result<Int, Error>\n    ok(text.to-int(s) try)\nlet xs = list.map([\"1\"], parse(_))\n"
	if _, err := Compile("test.zhex", bad); err == nil ||
		!strings.Contains(err.Error(), "a Result cannot be returned from a callback") {
		t.Fatalf("wanted map rejection, got %v", err)
	}
}
