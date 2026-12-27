package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestIsPattern(t *testing.T) {
	sharedProgram(t, "is-pattern", `9 10 0 0|4 2|5|seen 3|not both|three 8|narrow 2|pair|leaf|7|[1, 0, 4]|[1, 4]|now a|later a|true|false|true|true|5|1|36|6|4|`)
}

const isHead = "type S = choice\n    A(n: Int)\n    B\nword half(n: Int) -> Option<Int>\n    Option.Some(n)\nlet o = half(3)\nlet s = S.A(1)\n"

func TestIsPatternRefused(t *testing.T) {
	const unused, use = `nothing can use the name "v" here`, "write _ for it, or test it in an if or while"
	checkRefused(t, isHead, []refused{
		{"let k = o is Option.Some(v)", "8:26", unused, use},
		{"if o is Option.Some(v) or true\n    pass", "8:21", unused, use},
		{"if not (o is Option.Some(v))\n    pass", "8:26", unused, use},
		{"if not o is Option.Some(_)\n    pass", "8:4", "not stands with the value alone here", "not (x is Option.Some(_))"},
		{"if o is Option.Some(v)\n    pass\nelse\n    print(v)", "11:11", `unknown name "v"`, ""},
		{"if o is Option.Some(v)\n    pass\nprint(v)", "10:7", `unknown name "v"`, ""},
		{"if o is Option.Some(v) and o is Option.Some(v)\n    pass", "8:45", `name "v" is already defined`, ""},
		{"while o is Option.Some(v)\n    v = 3", "9:5", `cannot assign to immutable name "v"`, ""},
		{"if o is S.A(_)\n    pass", "8:9", "is not a variant of Option<Int>", ""},
		{"if o is Some(v)\n    pass", "8:9", "pattern Some(v) is not a variant of Option<Int>", "write Option.Some(v)"},
		{"if o is other\n    pass", "8:9", "pattern other is not a variant", "to compare with a value, write =="},
		{"if o is Option.Some\n    pass", "8:9", "pattern Option.Some requires 1 payload pattern", ""},
		{"if o is _\n    pass", "8:9", "_ fits every value", "x is Option.Some(_)"},
		{"if [1] is 1\n    pass", "8:8", "is requires a choice, String, Int, or Bool value, found List<Int>", ""},
		{"if 3 is \"a\"\n    pass", "8:9", "patterns on Int must be whole numbers", ""},
		{"if text.to-int(\"1\") is 1\n    pass", "8:21", "found Result<Int, Error>", "add postfix try"},
		{"o is Option.Some(_)", "8:1", "this value is not used", ""},
	})
}

func TestIsPatternPlaces(t *testing.T) {
	checkPrints(t, isHead, [][2]string{
		{"print(o is Option.Some(3))", "true\n"},
		{"if o is Option.Some(v) and s is S.A(m) then print(v + m) else print(0)", "4\n"},
		{"word fits(x) -> Bool\n    x is Option.Some(3)\nprint(fits(o))", "true\n"},
		{"word go(x) -> Int\n    if x is S.A(n)\n        return n\n    0\nprint(go(s))", "1\n"},
		{"if o is Option.Some(half)\n    print(half)\nprint(half(2) is Option.Some(2))", "3\ntrue\n"},
		// is is no reserved word.
		{"let is = 3\nprint is\nprint(is + 1)", "3\n4\n"},
		{"type R = record\n    is: Int\nprint(R(is: 2).is)", "2\n"},
		{"word is(n: Int) -> Int\n    n\nprint(is(4) is 4)", "true\n"},
	})
}

func TestIsPatternInTools(t *testing.T) {
	source := isHead + "if o is Option.Some(found) and found > 1\n    print(found)\n"
	info, err := Inspect("app.zhex", source, nil)
	if err != nil {
		t.Fatal(err)
	}
	if hover, ok := info.HoverAt(9, 12); !ok || !strings.Contains(hover.Contents, "found: Int") {
		t.Errorf("hover %+v, %v", hover, ok)
	}
	if at, ok := info.DefinitionAt(9, 12); !ok || at.Line != 8 {
		t.Errorf("definition %+v, %v", at, ok)
	}
	if warnings := unreadWarningsOf(t, isHead+"print(s is S.B)\nif o is Option.Some(v)\n    print(1)\n"); len(warnings) != 1 {
		t.Errorf("warnings %v", warnings)
	}
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	for _, entry := range []struct{ source, want string }{
		{"let o = Option.Some(3)", ""}, {"o is Option.Some(_)", "true"}, {"if o is Option.Some(n)\n    print(n)", ""},
	} {
		if value, err := session.Enter(entry.source); err != nil || value != entry.want {
			t.Fatalf("%q: %q, %v", entry.source, value, err)
		}
	}
	if out.String() != "3\n" {
		t.Fatalf("output %q", out.String())
	}
}

func TestIsPatternCompletes(t *testing.T) {
	info, err := Inspect("app.zhex", isHead+"if o is Option.Some(found)\n    print(found)\nprint(1)\n", nil)
	if err != nil {
		t.Fatal(err)
	}
	for line, want := range map[int]bool{9: true, 10: false} {
		got := false
		for _, item := range info.CompletionsAt(line, 10, "fou") {
			got = got || item.Label == "found"
		}
		if got != want {
			t.Errorf("line %d: found offered: %v", line, got)
		}
	}
}
