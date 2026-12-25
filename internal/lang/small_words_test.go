package lang

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const smallWordsWant = `[b]
[]
none
none
[x]
[x]
[b]
[llo]
[]
none
none
[b]
[b]
ok:a-B-c
ok:hello
err:text-once:0:text.replace-once old text occurs 0 times
err:text-once:3:text.replace-once old text occurs 3 times
err:text-once:2:text.replace-once old text occurs 2 times
ok:ba
ok:aab
a+b
a+b
10
fallback present
10
fallback absent
0
-1
false
2
two
0
0
10
20
"first"
"second"
{"data":{"items":[{"title":"first"},{"title":"second"}]},"null":null,"0":"field-zero"}
null
"field-zero"
none
none
none
none
none
none
none
none
none
none
"second"
"field-zero"
"first"
{"data":{"items":[{"title":"first"},{"title":"second"}]},"null":null,"0":"field-zero"}
`

// TestSmallWordsTable pins the shared #508 fixture on the interpreter; the
// same fixture runs through native, browser, and WASI in their gates.
func TestSmallWordsTable(t *testing.T) {
	path := filepath.Join("..", "wasm", "testdata", "small-words.zhex")
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Run("small-words.zhex", string(source), strings.NewReader(""), &out); err != nil {
		t.Fatalf("run: %v\noutput so far: %q", err, out.String())
	}
	if out.String() != smallWordsWant {
		t.Fatalf("got:\n%s\nwant:\n%s", out.String(), smallWordsWant)
	}
}

func TestSmallWordsTyping(t *testing.T) {
	cases := []struct{ name, source, want string }{
		{"between raw type", "print(text.between(1, \"a\", \"b\"))\n", "argument 1 of text.between requires type String, found Int"},
		{"between from type", "print(text.between(\"a\", 1, \"b\"))\n", "argument 2 of text.between requires type String, found Int"},
		{"between to type", "print(text.between(\"a\", \"b\", 1))\n", "argument 3 of text.between requires type String, found Int"},
		{"between count", "print(text.between(\"a\", \"b\"))\n", "text.between requires 3 arguments, found 2"},
		{"once raw type", "print(text.replace-once(1, \"a\", \"b\") try)\n", "argument 1 of text.replace-once requires type String, found Int"},
		{"once old type", "print(text.replace-once(\"a\", 1, \"b\") try)\n", "argument 2 of text.replace-once requires type String, found Int"},
		{"once new type", "print(text.replace-once(\"a\", \"b\", 1) try)\n", "argument 3 of text.replace-once requires type String, found Int"},
		{"once count", "print(text.replace-once(\"a\", \"b\") try)\n", "text.replace-once requires 3 arguments, found 2"},
		{"get key type", "print(map.get({\"a\": 1}, 1, 0))\n", "map.get key requires String"},
		{"get fallback type", "print(map.get({\"a\": 1}, \"a\", \"x\"))\n", "map.get requires a matching key and fallback"},
		{"get map type", "print(map.get([1], \"a\", 0))\n", "map.get requires a Map"},
		{"get count", "print(map.get({\"a\": 1}, \"a\"))\n", "map.get requires 3 arguments, found 2"},
		{"at doc type", "print(json.at(1, [\"a\"]))\n", "argument 1 of json.at requires type Json, found Int"},
		{"at path type", "let d = json.parse(\"{}\") try\nprint(json.at(d, \"a\"))\n", "argument 2 of json.at requires type List<String>, found String"},
		{"at path element", "let d = json.parse(\"{}\") try\nprint(json.at(d, [1]))\n", "list element has type Int; expected String"},
		{"at count", "let d = json.parse(\"{}\") try\nprint(json.at(d))\n", "json.at requires 2 arguments, found 1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			err := Run("typing.zhex", tc.source, strings.NewReader(""), &out)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("wanted %q, got %v", tc.want, err)
			}
		})
	}
}

func TestSmallWordsEmptyTextIsReplaceEmpty(t *testing.T) {
	cases := []struct{ name, source, message, operation string }{
		{"between from", "match text.between(\"abc\", \"\", \"b\")\n    case Option.Some(part)\n        print(part)\n    case Option.None\n        print(\"none\")\n", "text.between from text is empty", "text.between"},
		{"between to", "match text.between(\"abc\", \"a\", \"\")\n    case Option.Some(part)\n        print(part)\n    case Option.None\n        print(\"none\")\n", "text.between to text is empty", "text.between"},
		{"replace once old", "let changed = text.replace-once(\"abc\", \"\", \"x\") try\nprint(changed)\n", "text.replace-once old text is empty", "text.replace-once"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := Run("bad.zhex", tc.source, strings.NewReader(""), &strings.Builder{})
			if err == nil {
				t.Fatal("expected an error")
			}
			d, ok := err.(*diagnostic)
			if !ok {
				t.Fatalf("wanted diagnostic, got %T %v", err, err)
			}
			if d.code != CodeReplaceEmpty || d.message != tc.message {
				t.Fatalf("got code %s message %q, want replace-empty %q", d.code, d.message, tc.message)
			}
			if d.operation != tc.operation {
				t.Fatalf("operation %q, want %q", d.operation, tc.operation)
			}
		})
	}
}
