package lang

import (
	"bytes"
	"strings"
	"testing"
)

type refused struct{ line, at, message, hint string }

func checkRefused(t *testing.T, head string, cases []refused) {
	t.Helper()
	for _, tc := range cases {
		var out bytes.Buffer
		err := Run("bad.zhex", head+tc.line+"\n", strings.NewReader(""), &out)
		if err == nil || !strings.Contains(err.Error(), "bad.zhex:"+tc.at+": ") || !strings.Contains(err.Error(), tc.message) || !strings.Contains(err.Error(), tc.hint) {
			t.Errorf("%s: wanted %q at %s, got %v", tc.line, tc.message, tc.at, err)
		}
		if err != nil && strings.Contains(err.Error(), "@") {
			t.Errorf("%s: the message shows the key: %v", tc.line, err)
		}
	}
}

func checkPrints(t *testing.T, head string, cases [][2]string) {
	t.Helper()
	for _, tc := range cases {
		var out bytes.Buffer
		err := Run("ok.zhex", head+tc[0]+"\n", strings.NewReader(""), &out)
		if err != nil || out.String() != tc[1] {
			t.Errorf("%s\nerror %v, output %q", tc[0], err, out.String())
		}
	}
}

func modulePrints(t *testing.T, module, source, want string) {
	t.Helper()
	resolve := func(name string) (ModuleSource, bool) {
		return ModuleSource{Path: "m.zhex", Source: module}, name == "m"
	}
	var out bytes.Buffer
	err := RunWithModules("app.zhex", source, strings.NewReader(""), &out, nil, nil, resolve)
	if err != nil || out.String() != want {
		t.Errorf("error %v, output %q\n%s", err, out.String(), source)
	}
}

const constructorHead = "type Point = record\n    x: Int\n    y: Int\ntype Shape = choice\n    Square(side: Int)\n    Box(width: Int, height: Int)\n    Empty\ntype Tree<T> = choice\n    Leaf(value: T)\n    Node(left: T, right: T)\nword show(p: Point) -> String\n    \"p\" + p.x + p.y\n"

// Constructors as partials and by their bare name (#541).
func TestConstructorWords(t *testing.T) {
	sharedProgram(t, "constructor-words", "p1(1, 0) p1(2, 0)|n 9|q(9, 1) q(9, 2)|p1(3, 4)|p1(3, 4)|[1, 4]|30|[Option.Some(1), Option.Some(2)]|a|2|25|10|n 7|7|z(5, 6)|")
	checkPrints(t, constructorHead, [][2]string{
		{"let f: (Int, Int) -> Point = Point\nprint(show(f(1, 2)))", "p12\n"},
		{"word mk(x: Int) -> (Int) -> Point\n    Point(x, _)\nprint(show(mk(1)(2)))", "p12\n"},
		{"let f = Shape.Box(_, 2)\nmatch f(1)\n    case Shape.Box(_, h)\n        print(h)\n    case _\n        pass", "2\n"},
		{"print(value.show(list.map([\"a\"], Tree.Leaf)))", "[Tree.Leaf(\"a\")]\n"},
		{"print(value.show(list.zip-with([1], [2], Tree.Node)))", "[Tree.Node(1, 2)]\n"},
		{"print(value.show(Point(_, _)))", "<word>\n"},
	})
	module := "type Point = record\n    x: Int\n    y: Int = 7\n\ntype _Secret = record\n    n: Int\n\nword row(xs) -> List<Point>\n    list.map(xs, Point(_, 1))\n\nword hidden(xs: List<Int>) -> Int\n    list.length(list.map(xs, _Secret))\n"
	modulePrints(t, module, "use m\nlet ps = list.map([1, 2], m.Point)\nprint(ps[1].x + ps[1].y)\nprint(m.row([5])[0].x)\nprint(m.hidden([1]))\nlet make: (Int) -> m.Point = m.Point(x: 1, y: _)\nprint(make(3).y)\n", "9\n5\n1\n3\n")
}

func TestConstructorWordsRefused(t *testing.T) {
	checkRefused(t, constructorHead, []refused{
		{"let f = Point(_)", "13:9", "Point requires 2 arguments, found 1", ""},
		{"let f = Point(_, 1, 2)", "13:9", "Point requires 2 arguments, found 3", ""},
		{"let f = Point(_, \"a\")", "13:9", "argument 2 of Point requires type Int, found String", ""},
		{"let f = Point(z: _, y: 1)", "13:15", "record Point has no field \"z\"", ""},
		{"let f = Point(x: _)", "13:9", "record Point requires field \"y\"", ""},
		{"let f = Point", "13:9", "Point requires 2 arguments, found 0", "write Point(_, _) to keep"},
		{"print(show(Point))", "13:12", "Point is a constructor, and a value of type Point belongs here", "call Point(...)"},
		{"let n = 1 + Point", "13:13", "Point is a constructor, and a value belongs here", "write Point(_, _) for the constructor itself"},
		{"let a = Option.Some(_)", "13:9", "nothing tells which types Option.Some takes", "as in let f: (Int) -> Option<Int> = Option.Some"},
		{"let a = list.map([1], Shape.Empty)", "13:9", "found Shape", ""},
		{"let a = Shape.Box(width: _, height: 2)", "13:19", "choice constructors take positional arguments", ""},
	})
}

// The words the checker makes are seen nowhere as words.
func TestConstructorWordsStayHidden(t *testing.T) {
	info, err := Inspect("app.zhex", constructorHead+"let ps = list.map([1], Point(_, 0))\nprint(show(ps[0]))\n", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, symbol := range info.Symbols() {
		if strings.Contains(symbol.Name, "@") {
			t.Errorf("symbol %q", symbol.Name)
		}
	}
	for _, item := range info.CompletionsAt(14, 1, "") {
		if strings.Contains(item.Label, "@") {
			t.Errorf("completion %q", item.Label)
		}
	}
	if hover, ok := info.HoverAt(13, 25); !ok || strings.Contains(hover.Contents, "@") || !strings.Contains(hover.Contents, "Point") {
		t.Errorf("hover %+v, %v", hover, ok)
	}
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	for _, entry := range []struct{ source, want string }{
		{"type P = record\n    x: Int", ""}, {"let ps = list.map([1, 2], P)", ""}, {"ps[1].x", "2"},
		{"const make = P(_)", ""}, {"make(4).x", "4"}, {"let f: (Int) -> Option<Int> = Option.Some", ""}, {"f(1) catch 0", "1"},
	} {
		if value, err := session.Enter(entry.source); err != nil || value != entry.want {
			t.Fatalf("%q: %q, %v", entry.source, value, err)
		}
	}
	if len(session.Words()) != 0 {
		t.Fatalf("words %q", session.Words())
	}
}
