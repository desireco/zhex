package lang

import (
	"bytes"
	"strings"
	"testing"
)

func runConstSource(t *testing.T, source string) string {
	t.Helper()
	var out bytes.Buffer
	if err := Run("main.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return out.String()
}

func runConstModules(t *testing.T, entry string, files map[string]string) string {
	t.Helper()
	p, err := CompileModules("main.zhex", entry, mapResolver(files))
	if err != nil {
		t.Fatalf("CompileModules failed: %v", err)
	}
	var out bytes.Buffer
	if err := p.Run(strings.NewReader(""), &out); err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	return out.String()
}

func expectConstCode(t *testing.T, source string, want Code, files map[string]string) {
	t.Helper()
	var err error
	if files != nil {
		_, err = CompileModules("main.zhex", source, mapResolver(files))
	} else {
		_, err = Compile("main.zhex", source)
	}
	if err == nil {
		t.Fatalf("expected error %s, got nil", want)
	}
	d, ok := err.(*diagnostic)
	if !ok {
		t.Fatalf("expected diagnostic %s, got %T: %v", want, err, err)
	}
	if d.code != want {
		t.Fatalf("got code %s, want %s\nfull error:\n%v", d.code, want, err)
	}
}

func TestConstBasicLiteralsAndOperators(t *testing.T) {
	source := `## Basic constants
const answer = 42
const explicit: Int = -answer + 100
const flag: Bool = not false and (answer > 10)
const other = flag or (1 == 2)
const label = "answer=" + answer
const rev = answer + "!"
const math-val = (10 * 3 - 4) / 2 + 7 % 4
const forward = later + 1
const later = 99

word show() -> String
    label + " " + rev + " " + explicit + " " + math-val + " " + forward

print(show())
if flag and other
    print("ok")
`
	got := runConstSource(t, source)
	want := "answer=42 42! 58 16 100\nok\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestConstRecordsAndChoices(t *testing.T) {
	source := `type Point = record
    x: Int
    y: Int = 10

type Box = record
    origin: Point
    label: String

type Shape = choice
    Empty
    Circle(radius: Int)

const origin = Point(0)
const named = Point(y: 7, x: 3)
const box = Box(origin, "unit")
const origin-x = origin.x
const box-y = box.origin.y
const inline-x = (Point(5, 6)).x

const empty-shape: Shape = Shape.Empty
const circle = Shape.Circle(4)
const none-int: Option<Int> = Option.None
const some-int = Option.Some(99)

word describe(s: Shape) -> String
    match s
        case Shape.Empty
            "empty"
        case Shape.Circle(r)
            "r=" + r

word unwrap-or(opt: Option<Int>, fallback: Int) -> Int
    match opt
        case Option.None
            fallback
        case Option.Some(v)
            v

print(origin-x)
print(named.x + "," + named.y)
print(box.label + ":" + box-y + ":" + inline-x)
print(describe(empty-shape))
print(describe(circle))
print(unwrap-or(none-int, -1))
print(unwrap-or(some-int, -1))
`
	got := runConstSource(t, source)
	want := "0\n3,7\nunit:10:5\nempty\nr=4\n-1\n99\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestConstModulesPublicAndPrivate(t *testing.T) {
	cfgMod := `type Config = record
    host: String
    port: Int = _default-port

const _default-port = 8080
const app-name = "zhex"
const default-config = Config("localhost")
const from-private = _default-port + 1

word summary() -> String
    app-name + ":" + _default-port
`
	entry := `use cfg

const custom = cfg.Config("127.0.0.1")

print(cfg.app-name)
print(cfg.default-config.host + ":" + cfg.default-config.port)
print(cfg.from-private)
print(custom.host + ":" + custom.port)
print(cfg.summary())
`
	got := runConstModules(t, entry, map[string]string{"cfg.zhex": cfgMod})
	want := "zhex\nlocalhost:8080\n8081\n127.0.0.1:8080\nzhex:8080\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	// Private const cannot be accessed from outside the module.
	expectConstCode(t, "use cfg\nprint(cfg._default-port)\n", CodePrivateUse, map[string]string{"cfg.zhex": cfgMod})
	expectConstCode(t, "use cfg\nconst leaked = cfg._default-port\nprint(leaked)\n", CodePrivateUse, map[string]string{"cfg.zhex": cfgMod})

	// Public const cannot expose a private module type.
	badMod := `type _Secret = record
    n: Int

const exposed = _Secret(1)
`
	expectConstCode(t, "use bad\nprint(1)\n", CodePrivateUse, map[string]string{"bad.zhex": badMod})

	badModAnnotated := `type _Secret = record
    n: Int

const exposed: _Secret = _Secret(1)
`
	expectConstCode(t, "use bad\nprint(1)\n", CodePrivateUse, map[string]string{"bad.zhex": badModAnnotated})
}

func TestConstWithDualRoleMain(t *testing.T) {
	source := `const greeting = "hello"
const count = 3

word main()
    print(greeting + " " + count)
`
	got := runConstSource(t, source)
	if got != "hello 3\n" {
		t.Fatalf("got %q, want %q", got, "hello 3\n")
	}
}

func TestConstInTestFile(t *testing.T) {
	source := `const expected = 42

word test-uses-const()
    check.equal(expected, 42)
`
	suite, err := CompileTestFile("const.test.zhex", source, nil)
	if err != nil {
		t.Fatalf("CompileTestFile: %v", err)
	}
	if !suite.Discovered {
		t.Fatal("expected Discovered=true")
	}
	res := suite.RunTest("test-uses-const", strings.NewReader(""), nil)
	if res.Err != nil {
		t.Fatalf("test-uses-const failed: %v", res.Err)
	}
}

func TestConstLocationErrors(t *testing.T) {
	cases := []struct {
		name   string
		source string
	}{
		{"inside-word", "word f() -> Int\n    const x = 1\n    x\n"},
		{"inside-if", "if true\n    const x = 1\n    print(x)\n"},
		{"inside-for", "for i in range(0, 2)\n    const x = 1\n    print(i)\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectConstCode(t, tc.source, CodeConstLocation, nil)
		})
	}
}

func TestConstCycleErrors(t *testing.T) {
	cases := []struct {
		name   string
		source string
	}{
		{"self", "const a = a\nprint(a)\n"},
		{"mutual", "const a = b\nconst b = a\nprint(a)\n"},
		{"three-way", "const a = b + 1\nconst b = c + 1\nconst c = a + 1\nprint(a)\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectConstCode(t, tc.source, CodeConstCycle, nil)
		})
	}
}

func TestConstExprErrors(t *testing.T) {
	cases := []struct {
		name   string
		source string
	}{
		{"word-call", "word f() -> Int\n    1\nconst x = f()\nprint(x)\n"},
		{"builtin-call", "const x = text.length(\"hi\")\nprint(x)\n"},
		{"partial", "word add(a: Int, b: Int) -> Int\n    a + b\nconst x = add(1, _)\nprint(1)\n"},
		{"list-literal", "const x = [1, 2]\nprint(1)\n"},
		{"map-literal", "const x = {\"a\": 1}\nprint(1)\n"},
		{"if-expr", "const x = if true\n    1\nelse\n    2\nprint(x)\n"},
		{"match-expr", "const o: Option<Int> = Option.Some(1)\nconst x = match o\n    case Option.None\n        0\n    case Option.Some(v)\n        v\nprint(x)\n"},
		{"flow-expr", "word inc(n: Int) -> Int\n    n + 1\nconst x = flow 1\n    inc\nprint(x)\n"},
		{"pipe-expr", "word inc(n: Int) -> Int\n    n + 1\nconst x = 1 |> inc\nprint(x)\n"},
		{"try-expr", "const x = text.to-int(\"1\") try\nprint(x)\n"},
		{"catch-expr", "const x = text.to-int(\"1\") catch 0\nprint(x)\n"},
		{"runtime-binding", "let y = 1\nconst x = y\nprint(x)\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectConstCode(t, tc.source, CodeConstExpr, nil)
		})
	}
}

func TestConstTypeErrors(t *testing.T) {
	cases := []struct {
		name   string
		source string
	}{
		{"list", "const xs: List<Int> = [1]\nprint(1)\n"},
		{"array", "const xs: Array<Int> = [1]\nprint(1)\n"},
		{"map", "const m: Map<String, Int> = {\"a\": 1}\nprint(1)\n"},
		{"set", "const s: Set<Int> = set.new()\nprint(1)\n"},
		{"stack", "const s: Stack<Int> = stack.new()\nprint(1)\n"},
		{"buffer", "const b: Buffer = buffer.new()\nprint(1)\n"},
		{"file", "const f: File = file.open(\"a\") try\nprint(1)\n"},
		{"unit", "const u: Unit = 1\nprint(1)\n"},
		{"result", "const r: Result<Int, Error> = ok(1)\nprint(1)\n"},
		{"error", "const e: Error = error.new(\"x\", \"y\")\nprint(1)\n"},
		{"function", "const f: (Int) -> Int = 1\nprint(1)\n"},
		{"option-list", "const o: Option<List<Int>> = Option.None\nprint(1)\n"},
		{"record-with-list", "type Bag = record\n    items: List<Int>\nconst b = Bag([1])\nprint(1)\n"},
		{"choice-with-list", "type Box = choice\n    Empty\n    Items(xs: List<Int>)\nconst b = Box.Empty\nprint(1)\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectConstCode(t, tc.source, CodeConstType, nil)
		})
	}
}

func TestConstImmutableAndNoShadowing(t *testing.T) {
	// Assigning to a local or module const is immutable-name.
	expectConstCode(t, "const n = 1\nn = 2\n", CodeImmutableName, nil)
	expectConstCode(t, "use m\nm.n = 2\n", CodeImmutableName, map[string]string{"m.zhex": "const n = 1\n"})

	// Shadowing a const in any local scope is duplicate-name.
	shadowCases := []struct {
		name   string
		source string
	}{
		{"word-param", "const x = 1\nword f(x: Int) -> Int\n    x\nprint(f(2))\n"},
		{"let", "const x = 1\nlet x = 2\nprint(x)\n"},
		{"var", "const x = 1\nvar x = 2\nprint(x)\n"},
		{"for", "const x = 1\nfor x in range(0, 2)\n    print(x)\n"},
		{"for-collection", "const x = 1\nfor x in [1, 2]\n    print(x)\n"},
		{"match-arm", "const x = 1\nlet o: Option<Int> = Option.Some(2)\nlet r = match o\n    case Option.None\n        0\n    case Option.Some(x)\n        x\nprint(r)\n"},
		{"catch-binding", "const x = 1\nlet r = text.to-int(\"bad\") catch x\n    0\nprint(r)\n"},
	}
	for _, tc := range shadowCases {
		t.Run(tc.name, func(t *testing.T) {
			expectConstCode(t, tc.source, CodeDuplicateName, nil)
		})
	}
}

func TestConstConflictsWithUsedModule(t *testing.T) {
	mod := "const rate = 5\n\nword apply(n: Int) -> Int\n    n * rate\n"
	// A const taking a used module's name would capture qualified lookups
	// like m.rate and misreport them as field reads on the constant.
	expectConstCode(t, "use m\nconst m = 7\nprint(m.rate)\n", CodeDuplicateName, map[string]string{"m.zhex": mod})
	// The same collision inside a module against its own use.
	inner := "use m\n\nconst m = 7\n"
	expectConstCode(t, "use outer\nprint(1)\n", CodeDuplicateName, map[string]string{"m.zhex": mod, "outer.zhex": inner})
}

func TestConstCompileTimeArithmeticErrors(t *testing.T) {
	expectConstCode(t, "const x = 1 / 0\nprint(x)\n", CodeDivisionZero, nil)
	expectConstCode(t, "const x = 1 % 0\nprint(x)\n", CodeDivisionZero, nil)
	expectConstCode(t, "const x = 170141183460469231731687303715884105727 + 1\nprint(x)\n", CodeIntegerOverflow, nil)
	expectConstCode(t, "const x: Int = \"not-an-int\"\nprint(x)\n", CodeAssignmentType, nil)
}

func TestConstWithInferenceDefaultsAndDoctests(t *testing.T) {
	// Parameter inference, return inference, and word default expression referencing a const.
	mathMod := `const factor = 10

word scale(n)
    n * factor
`
	entry := `use m

const base = 5

word add-base(x, extra: Int = base)
    x + extra + m.factor

print(add-base(2))
print(m.scale(3))
`
	got := runConstModules(t, entry, map[string]string{"m.zhex": mathMod})
	want := "17\n30\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	// Doctests referencing a const.
	docSource := `const offset = 7

## Adds offset.
## > bump(3)
## 10
word bump(n: Int) -> Int
    n + offset
`
	if failures := RunDoctests("doc.zhex", docSource, strings.NewReader(""), &bytes.Buffer{}, nil); len(failures) != 0 {
		t.Fatalf("doctests failed: %v", failures)
	}
}

func TestConstInREPLAndExport(t *testing.T) {
	modFiles := map[string]string{
		"m.zhex": "const rate = 5\nconst _hidden = 9\nword apply(n: Int) -> Int\n    n * rate\n",
	}
	var out bytes.Buffer
	s := NewSession(strings.NewReader(""), &out, nil, mapResolver(modFiles))

	if _, err := s.Enter("use m\n"); err != nil {
		t.Fatalf("use m: %v", err)
	}
	if _, err := s.Enter("## Base value\nconst base = 10\n"); err != nil {
		t.Fatalf("const base: %v", err)
	}
	if _, err := s.Enter("word calc(x: Int) -> Int\n    x + base + m.rate\n"); err != nil {
		t.Fatalf("word calc: %v", err)
	}
	echo, err := s.Enter("calc(2)\n")
	if err != nil {
		t.Fatalf("calc(2): %v", err)
	}
	if echo != "17" {
		t.Fatalf("calc(2) = %q, want %q", echo, "17")
	}

	// Private module const still rejected in REPL.
	if _, err := s.Enter("m._hidden\n"); err == nil {
		t.Fatal("expected private-use error for m._hidden")
	} else if d, ok := err.(*diagnostic); !ok || d.code != CodePrivateUse {
		t.Fatalf("expected private-use, got %v", err)
	}

	// Export emits const before words and round-trips cleanly.
	exported, err := s.Export()
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if !strings.Contains(exported, "## Base value\nconst base = 10\n") {
		t.Fatalf("exported session missing const:\n%s", exported)
	}
	constIdx := strings.Index(exported, "const base = 10")
	wordIdx := strings.Index(exported, "word calc")
	if constIdx < 0 || wordIdx < 0 || constIdx > wordIdx {
		t.Fatalf("expected const before word in export:\n%s", exported)
	}

	var out2 bytes.Buffer
	s2 := NewSession(strings.NewReader(""), &out2, nil, mapResolver(modFiles))
	if _, err := s2.Enter(exported); err != nil {
		t.Fatalf("re-entering exported session failed: %v\nexport:\n%s", err, exported)
	}
	echo2, err := s2.Enter("calc(2)\n")
	if err != nil {
		t.Fatalf("calc(2) in restored session: %v", err)
	}
	if echo2 != "17" {
		t.Fatalf("restored calc(2) = %q, want %q", echo2, "17")
	}
}
