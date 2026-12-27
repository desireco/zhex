package lang

import (
	"bytes"
	"strings"
	"testing"
)

const constHead = "type Op = record\n    run: (Int) -> Int\nword double(n: Int) -> Int\n    n * 2\nword guess(n: Int)\n    n * 3\nword loose(a, b: Int) -> Int\n    a + b\nword risky(s: String) -> Int\n    text.to-int(s) try\n"

// Constants that hold words (#542).
func TestConstWords(t *testing.T) {
	sharedProgram(t, "const-words", "11|23|Aa-b|112|6|say hi|hello|15|16|-1|[false, true]|7|42|default *|*10a|default *|*10b|12|114|25|")
	checkPrints(t, constHead, [][2]string{
		// Types that are not written at the word are written at the constant.
		{"const f: (Int) -> Int = guess(_)\nprint(f(2))", "6\n"},
		{"const f: (Int) -> Int = loose(_, 2)\nprint(f(3))", "5\n"},
		{"const op = Op(guess)\nprint(op.run(2))", "6\n"},
		{"const f: (List<Int>) -> Int = list.length\nprint(f([1, 2]))", "2\n"},
		{"const key: (Op) -> (Int) -> Int = _.run\nprint(key(Op(double))(4))", "8\n"},
		{"const f = risky(_)\nword w(s: String) -> Int\n    f(s) try\nprint((w(\"2\") catch 0) + (w(\"x\") catch 5))", "7\n"},
		{"const f = double(_)\nlet y = f 5\nprint(y)", "10\n"},
	})
	module := "word _twice(n: Int) -> Int\n    n * 2\n\nword add(a: Int, b: Int) -> Int\n    a + b\n\nconst twice = _twice(_)\nconst ops = (up: add(_, 1), size: 2)\nconst _own = add(_, 5)\n\nword five(n) -> Int\n    _own(n)\n"
	modulePrints(t, module, "use m\nconst here = m.twice\nconst more = m.add(_, 3)\nprint(m.twice(4) + m.ops.up(1))\nprint(list.map([1], m.twice)[0] + here(2) + more(1) + m.five(1))\n", "10\n16\n")
}

func TestConstWordsRefused(t *testing.T) {
	const written = "a constant needs the types of "
	checkRefused(t, constHead, []refused{
		{"const f: Int = double", "11:16", "double is a word, and a value of type Int belongs here", "call double(...)"},
		{"const f = guess(_)", "11:11", written + "guess, and they are not written", "write them at word guess, or declare the constant's type"},
		{"const f = loose(_, 2)", "11:11", written + "loose", ""},
		{"const f = _.run", "11:11", written + "_.run", "declare the constant's type"},
		{"const f = Option.Some(_)", "11:11", written + "Option.Some", "declare the constant's type"},
		{"const f: (Int) -> String = guess(_)", "11:28", "guess has type (Int) -> Int, and the constant has (Int) -> String", ""},
		{"const f: (String) -> Int = double", "11:7", "constant f has type (Int) -> Int; declared (String) -> Int", ""},
		{"const f = double(_, _)", "11:11", "double requires 1 argument, found 2", ""},
		{"const f = plus(_, \"a\")\nword plus(a: Int, b: Int) -> Int\n    a + b", "11:11", "argument 2 of plus requires type Int, found String", ""},
		{"const f = double(3)", "11:11", "constant expression cannot call \"double\"", ""},
		{"const f = dooble(_)", "11:11", "unknown word \"dooble\"", "did you mean \"double\"?"},
		{"const f = double(_)\nprint(f == f)", "12:9", "cannot compare type (Int) -> Int", ""},
		{"const limit = 3\nprint(limit(2))", "12:7", "limit has type Int, and only a word can be called", ""},
	})
}

func TestConstWordsInTools(t *testing.T) {
	source := constHead + "const f = double(_)\nprint(f(2))\n"
	info, err := Inspect("app.zhex", source, nil)
	if err != nil {
		t.Fatal(err)
	}
	if hover, ok := info.HoverAt(11, 7); !ok || !strings.Contains(hover.Contents, "const f: (Int) -> Int\n") {
		t.Errorf("hover %+v, %v", hover, ok)
	}
	if warnings := unreadWarningsOf(t, "word _double(n: Int) -> Int\n    n * 2\nconst f = _double(_)\nprint(f(2))\n"); len(warnings) != 0 {
		t.Errorf("warnings %v", warnings)
	}
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	for _, entry := range []struct{ source, want string }{
		{"word hi(n: Int) -> Int\n    n + 1", ""}, {"const f = hi(_)", ""}, {"f(1)", "2"}, {"word go(n: Int) -> Int\n    f(n)", ""}, {"go(5)", "6"},
	} {
		if value, err := session.Enter(entry.source); err != nil || value != entry.want {
			t.Fatalf("%q: %q, %v", entry.source, value, err)
		}
	}
}
