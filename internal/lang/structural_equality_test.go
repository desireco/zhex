package lang

import (
	"os"
	"strings"
	"testing"
)

// == and != on records, choices, lists, arrays, sets, maps, Option, and Json
// (#526). The fixture is shared with the native and WebAssembly differential
// tests.
func TestStructuralEquality(t *testing.T) {
	source, err := os.ReadFile("../wasm/testdata/equality.zhex")
	if err != nil {
		t.Fatal(err)
	}
	want := `true
false
false
true
true
true
false
true
true
false
true
false
true
false
false
false
true
true
true
false
true
false
true
false
true
false
false
false
true
true
false
false
true
true
true
true
false
false
false
true
true
true
true
true
false
true
false
false
true
false
true
true
false
true
false
true
true
true
false
true
false
false
true
false
false
true
false
true
true
true
false
true
true
false
true
true
false
true
`
	got := runOut(t, string(source))
	if got != want {
		t.Fatalf("stdout =\n%s\nwant     \n%s", got, want)
	}
}

// deepEqualitySource builds a program comparing inline records nested near
// the 256 type-nesting limit: equal and unequal, spelled out so every level
// is checked.
func deepEqualitySource(depth int) string {
	deep := "1"
	for i := 0; i < depth; i++ {
		deep = "(v: " + deep + ", n: 0)"
	}
	other := strings.Replace(deep, "(v: 1, n: 0)", "(v: 2, n: 0)", 1)
	return "let deep = " + deep + "\nlet copy = " + deep + "\nlet other = " + other +
		"\nprint(deep == copy)\nprint(deep == other)\n"
}

// == is the same comparison check.equal makes: one program runs the operator
// and the assertion beside each other, deep nesting included (#526).
func TestStructuralEqualityMatchesCheckEqual(t *testing.T) {
	// A value nested near the type-nesting limit: 200 inline records deep,
	// spelled out so the checker sees every level.
	const depth = 200
	deep := "1"
	for i := 0; i < depth; i++ {
		deep = "(v: " + deep + ", n: 0)"
	}
	deepOther := strings.Replace(deep, "(v: 1, n: 0)", "(v: 2, n: 0)", 1)
	source := `
type Point = record
    x: Int
    y: Int

type Shape = choice
    Empty
    Circle(radius: Int)
    Box(width: Int, height: Int)

let point = Point(1, 2)
let same-point = Point(1, 2)
let other-point = Point(2, 1)
check.equal(point == same-point, true, "records agree")
check.equal(point == other-point, false, "records disagree")
check.equal([1, 2] == [1, 2], true, "lists agree")
check.equal([1, 2] == [2, 1], false, "lists keep order")
check.equal({"a": 1} == {"a": 1}, true, "maps agree")
check.equal({"a": 1} == {"b": 1}, false, "maps disagree")
var marks-a: Set<Int> = set.new()
set.add(marks-a, 1)
set.add(marks-a, 2)
var marks-b: Set<Int> = set.new()
set.add(marks-b, 2)
set.add(marks-b, 1)
check.equal(marks-a == marks-b, true, "sets ignore order")
check.equal(Shape.Circle(1) == Shape.Circle(1), true, "choices agree")
check.equal(Shape.Circle(1) == Shape.Box(1, 1), false, "variants disagree")
check.equal(Option.Some([1]) == Option.Some([1]), true, "options agree")
let json-a: Json = Json.Object({"a": Json.Number("1.5")})
let json-b: Json = Json.Object({"a": Json.Number("1.5")})
check.equal(json-a == json-b, true, "json agrees")
let deep = ` + deep + `
let deep-copy = ` + deep + `
let deep-other = ` + deepOther + `
check.equal(deep == deep-copy, true, "deep values agree")
check.equal(deep == deep-other, false, "deep values disagree")
check.equal(Point(1, 2) == Point(1, 3), false, "records disagree on a part")
`
	runSource(t, source)
}

// A deeply nested value compares the same way on every target (#526).
func TestStructuralEqualityDeepValue(t *testing.T) {
	if got := runOut(t, deepEqualitySource(200)); got != "true\nfalse\n" {
		t.Fatalf("stdout = %q", got)
	}
}

// == and != refuse a type with a part that cannot be compared, and two
// different types with the same fields (#526).
func TestStructuralEqualityRefusals(t *testing.T) {
	const record = "type Keep = record\n    n: Int\n"
	const choice = "type Turn = choice\n    On\n    Off(v: Int)\n"
	cases := []struct {
		name   string
		source string
		parts  []string
	}{
		{"word", "word f(a: Int) -> Int\n    a\nlet w = f(_)\nprint(w == f(_))\n", []string{"cannot compare type (Int) -> Int"}},
		{"file", "let f = file.open(\"x\") try\nprint(f == f)\n", []string{"cannot compare type File"}},
		{"buffer", "let b = buffer.new()\nprint(b == b)\n", []string{"cannot compare type Buffer"}},
		{"lock", "word f(l: Lock) -> Bool\n    l == l\n", []string{"cannot compare type Lock"}},
		{"process", "word f(p: Proc) -> Bool\n    p == p\n", []string{"cannot compare type Proc"}},
		{"net response", "word f(a: NetResponse, b: NetResponse) -> Bool\n    a == b\n", []string{"cannot compare type NetResponse"}},
		{"net stream", "word f(a: NetStream, b: NetStream) -> Bool\n    a == b\n", []string{"cannot compare type NetStream"}},
		{"error", "let e = error.new(\"a\", \"b\")\nprint(e == e)\n", []string{"cannot compare type Error"}},
		{"unit", "word u() -> Unit\n    pass\nprint(u() == u())\n", []string{"cannot compare type Unit"}},
		{"buffer in a record", "type Hold = record\n    b: Buffer\nword f(a: Hold, b: Hold) -> Bool\n    a == b\n", []string{`field "b" has type Buffer, which is not equality-capable`}},
		{"buffer in a choice", "type Hold = choice\n    One(b: Buffer)\n    Two\nword f(a: Hold, b: Hold) -> Bool\n    a == b\n", []string{`field "One.b" has type Buffer, which is not equality-capable`}},
		{"buffer in a list", "word f(a: List<Buffer>, b: List<Buffer>) -> Bool\n    a == b\n", []string{"cannot compare type List<Buffer>", "the elements have type Buffer, which is not equality-capable"}},
		{"buffer in a map value", "word f(a: Map<String, Buffer>, b: Map<String, Buffer>) -> Bool\n    a == b\n", []string{"cannot compare type Map<String, Buffer>", "the values have type Buffer, which is not equality-capable"}},
		{"buffer in an option", "word f(a: Option<Buffer>, b: Option<Buffer>) -> Bool\n    a == b\n", []string{"cannot compare type Option<Buffer>", "the Option.Some payload has type Buffer, which is not equality-capable"}},
		{"error behind a list in a record", "type Hold = record\n    xs: List<Error>\nword f(a: Hold, b: Hold) -> Bool\n    a == b\n", []string{`the elements of "xs" have type Error, which is not equality-capable`}},
		{"two records with the same fields", "type A = record\n    x: Int\ntype B = record\n    x: Int\nlet a = A(1)\nlet b = B(1)\nprint(a == b)\n", []string{`operator "==" has incompatible operand types A and B`}},
		{"two choices with the same variants", "type A = choice\n    V(v: Int)\ntype B = choice\n    V(v: Int)\nprint(A.V(1) == B.V(1))\n", []string{`operator "==" has incompatible operand types A and B`}},
	}
	for _, tc := range cases {
		code, msg := compileErr(t, tc.source)
		if code != "compare-type" && code != "operand-types" {
			t.Errorf("%s: code = %q, want compare-type or operand-types: %s", tc.name, code, msg)
		}
		for _, part := range tc.parts {
			if !strings.Contains(msg, part) {
				t.Errorf("%s: missing %q in %s", tc.name, part, msg)
			}
		}
	}
}

// == on the types the ticket adds works wherever a value stands: parameters
// without annotations, flow steps, comprehensions, and constants.
func TestStructuralEqualityContexts(t *testing.T) {
	const choice = "type State = choice\n    Waiting\n    Done\n"
	const record = "type Ticket = record\n    state: State\n    n: Int\n"
	cases := []string{
		choice + "word waiting(s: State) -> Bool\n    s == State.Waiting\nprint(waiting(State.Done))\n",
		choice + "word name(s: State) -> String\n    match s\n        case State.Waiting\n            \"waiting\"\n        case State.Done\n            \"done\"\nlet found = [State.Waiting, State.Done]\nprint([name(one) for one in found] == [\"waiting\", \"done\"])\n",
		choice + record + "let t = Ticket(State.Waiting, 1)\nprint(t.state == State.Waiting)\n",
		choice + "print([State.Done] != [State.Waiting])\n",
		choice + "const SAME: Bool = State.Waiting == State.Waiting\nprint(SAME)\n",
		"type Point = record\n    x: Int\n    y: Int\nconst A: Point = Point(1, 2)\nconst SAME: Bool = A == Point(1, 2)\nprint(SAME)\n",
		"let m: Map<String, List<Int>> = {\"a\": [1]}\nprint(m == {\"a\": [1]})\n",
		"word same-xs() -> Bool\n    var s: Set<Int> = set.new()\n    set.add(s, 1)\n    set.add(s, 2)\n    return set.values(s) == [1, 2]\nprint(same-xs())\n",
	}
	for _, src := range cases {
		if _, err := Compile("test.zhex", src); err != nil {
			t.Errorf("%q: %v", src, err)
		}
	}
}

// A generic choice compares through its type argument, interpreter-side
// (generic choices fence on the compiled targets).
func TestStructuralEqualityGenericChoice(t *testing.T) {
	src := `type Maybe<T> = choice
    Nothing
    Just(value: T)
let just: Maybe<List<Int>> = Maybe.Just([1, 2])
let nothing: Maybe<List<Int>> = Maybe.Nothing
print(just == Maybe.Just([1, 2]))
print(just == nothing)
print(just == Maybe.Just([1, 3]))
`
	if got := runOut(t, src); got != "true\nfalse\nfalse\n" {
		t.Fatalf("stdout = %q", got)
	}
}
