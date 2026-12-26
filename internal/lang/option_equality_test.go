package lang

import (
	"os"
	"strings"
	"testing"
)

// == and != on Option<T> (#408). The fixture is shared with the native and
// WebAssembly differential tests.
func TestOptionEquality(t *testing.T) {
	source, err := os.ReadFile("../wasm/testdata/option-equality.zhex")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Fields(`true true false
		true true false true true false false
		true true false true false
		true false false
		true false true
		true true false false true
		true false
		true false true
		1 2 false
		false 4 true
		1 1 true
		3
		true true`)
	// mark prints its argument before the comparison prints its answer, and
	// a short-circuited right side never runs.
	got := strings.Fields(runOut(t, string(source)))
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("stdout = %v\nwant     %v", got, want)
	}
}

func TestOptionEqualityAcrossModulesAndWithoutAnnotations(t *testing.T) {
	for name, src := range map[string]string{
		"parameter typed by the call":        "word unset(v)\n    v == Option.None\nprint(unset(env.get(\"ZHEX_408\")))\n",
		"parameter typed by the other side":  "word named(v)\n    v == Option.Some(\"a\")\nprint(1)\n",
		"parameter on the right":             "word unset(v)\n    Option.None != v\nlet n: Option<Int> = Option.None\nprint(unset(n))\n",
		"result of a comparison is Bool":     "word on-windows()\n    env.get(\"OS\") == Option.Some(\"Windows_NT\")\nprint(on-windows() or true)\n",
		"inside a flow step argument":        "word show(label: String, same: Bool) -> String\n    label + \" \" + if-text(same)\nword if-text(b: Bool) -> String\n    if b\n        \"y\"\n    else\n        \"n\"\nlet n: Option<Int> = Option.None\nflow \"x\"\n    show n == Option.None\n    print\n",
		"a bare literal name takes the type": "let v = [Option.Some(1)]\nprint(v[0] != Option.None)\n",
	} {
		if _, err := Compile("test.zhex", src); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOptionEqualityErrors(t *testing.T) {
	const option = "let a = Option.Some(1)\n"
	cases := []struct {
		name, source, code string
		parts              []string
	}{
		{"nothing gives the type", "print(Option.None == Option.None)\n", "compare-type",
			[]string{"cannot compare Option.None with Option.None", "neither side gives the Option type", "let empty: Option<Int> = Option.None"}},
		{"nothing gives a nested type", "print(Option.None != Option.Some(Option.None))\n", "compare-type",
			[]string{"neither side gives the Option type"}},
		{"nothing gives the type in a const", "const SAME: Bool = Option.None == Option.None\nprint(SAME)\n", "compare-type",
			[]string{"neither side gives the Option type"}},
		{"different payloads", option + "print(a == Option.Some(\"1\"))\n", "operand-types",
			[]string{`operator "==" has incompatible operand types Option<Int> and Option<String>`}},
		{"plain string", "print(env.get(\"OS\") == \"Windows_NT\")\n", "operand-types",
			[]string{"incompatible operand types Option<String> and String", "wrap the String side in Option.Some(...)"}},
		{"plain value first", option + "print(1 != a)\n", "operand-types",
			[]string{"incompatible operand types Int and Option<Int>", "wrap the Int side in Option.Some(...)"}},
		{"plain value in a const", "const A: Option<Int> = Option.Some(1)\nconst B: Bool = A == 1\nprint(B)\n", "operand-types",
			[]string{"wrap the Int side in Option.Some(...)"}},
		{"plain value in an inferred word", "word win()\n    env.get(\"OS\") == \"Windows_NT\"\nprint(win())\n", "operand-types",
			[]string{"wrap the String side in Option.Some(...)"}},
		{"None against a plain value", "let n = 1\nprint(n == Option.None)\n", "operand-types",
			[]string{"incompatible operand types Int and Option"}},
		{"None first against a plain value", "print(Option.None == \"x\")\n", "operand-types",
			[]string{"incompatible operand types Option and String"}},
		{"buffer payload", "word f(a: Option<Buffer>, b: Option<Buffer>) -> Bool\n    a == b\n", "compare-type",
			[]string{"cannot compare type Option<Buffer>", "the Option.Some payload has type Buffer, which is not equality-capable"}},
		{"record field in payload", "word f(a: Option<(a: Int, b: Buffer)>, b: Option<(a: Int, b: Buffer)>) -> Bool\n    a == b\n", "compare-type",
			[]string{`field "Some.b" has type Buffer, which is not equality-capable`}},
		{"option field in record", "word f(r: (a: Int, b: Option<Buffer>)) -> Bool\n    r == r\n", "compare-type",
			[]string{`payload "b.Some" has type Buffer, which is not equality-capable`}},
		{"nominal payload", "type P = record\n    b: Buffer\nword f(a: Option<P>, b: Option<P>) -> Bool\n    a == b\n", "compare-type",
			[]string{`field "Some.b" has type Buffer, which is not equality-capable`}},
		{"nominal choice with a part", "type C = choice\n    A(h: Buffer)\n    B\nword f(a: C, b: C) -> Bool\n    a == b\n", "compare-type",
			[]string{`field "A.h" has type Buffer, which is not equality-capable`}},
		{"ordering stays Int only", option + "print(a < a)\n", "ordering-type", []string{"ordering requires type Int"}},
	}
	for _, tc := range cases {
		code, msg := compileErr(t, tc.source)
		if code != tc.code {
			t.Errorf("%s: code = %q, want %q: %s", tc.name, code, tc.code, msg)
		}
		for _, part := range tc.parts {
			if !strings.Contains(msg, part) {
				t.Errorf("%s: missing %q in %s", tc.name, part, msg)
			}
		}
	}
}
