package lang

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const exampleShapes = `type Limit = record
    active: Bool
    remaining: Int

type Op = choice
    Zero
    Bump(delta: Int)
`

// lawExampleProgram checks a law source whose imports resolve to the shared
// shapes module.
func lawExampleProgram(t *testing.T, source string) *Program {
	t.Helper()
	p, err := CompileModules("law.zhex", source, func(name string) (ModuleSource, bool) {
		return ModuleSource{Path: name + ".zhex", Source: exampleShapes}, name == "shapes"
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

var exampleLaw = Law{Word: "target", Requires: "needs", Expects: "holds"}

func replayLawSource(t *testing.T, source, example string) error {
	t.Helper()
	p := lawExampleProgram(t, source)
	decoded, err := p.DecodeLawExample(exampleLaw, []byte(example))
	if err != nil {
		t.Fatalf("DecodeLawExample(%s): %v", example, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return p.ReplayLawExample(ctx, decoded)
}

func identityLaw(typ, check string) string {
	return "use shapes\n\nword target(x: " + typ + ") -> " + typ + "\n    x\n\n" +
		"word needs(x: " + typ + ") -> Bool\n    " + check + "\n\n" +
		"word holds(x: " + typ + ", answer: " + typ + ") -> Bool\n    true\n"
}

func TestLawExampleReplaysEveryInputType(t *testing.T) {
	const maximum = "170141183460469231731687303715884105727"
	const minimum = "-170141183460469231731687303715884105728"
	for _, tc := range []struct{ typ, check, value string }{
		{"Int", "x == " + maximum, maximum},
		{"Int", "x == " + minimum, minimum},
		{"Int", "x == 9007199254740993", "9007199254740993"},
		{"Bool", "x", "true"},
		{"String", `x == "zhex"`, `"zhex"`},
		{"List<Int>", "x[0] == 4 and x[1] == 5", "[4, 5]"},
		{"List<Int>", "list.length(x) == 0", "[]"},
		{"Array<Int>", "x[1] == 5", "[4, 5]"},
		{"shapes.Limit", "x.active and x.remaining == -3", `{"remaining": -3, "active": true}`},
		{"Option<Int>", "x == Option.None", "null"},
		{"Option<Int>", "x == Option.Some(7)", "7"},
		{"Option<Bool>", "x == Option.Some(false)", "false"},
		{"Error", `error.code(x) == "nope" and error.message(x) == "no"`, `{"code": "nope", "message": "no"}`},
	} {
		t.Run(tc.typ+" "+tc.value, func(t *testing.T) {
			if err := replayLawSource(t, identityLaw(tc.typ, tc.check), `{"x": `+tc.value+`}`); err != nil {
				t.Fatal(err)
			}
		})
	}
	t.Run("choice", func(t *testing.T) {
		const source = `use shapes

word target(x: shapes.Op) -> Int
    match x
        case shapes.Op.Zero
            0
        case shapes.Op.Bump(d)
            d

word needs(x: shapes.Op) -> Bool
    true

word holds(x: shapes.Op, answer: Int) -> Bool
    answer == 3
`
		if err := replayLawSource(t, source, `{"x": {"Bump": {"delta": 3}}}`); err != nil {
			t.Fatal(err)
		}
		if err := replayLawSource(t, source, `{"x": {"Zero": {}}}`); err == nil || !strings.Contains(err.Error(), "expects returned false") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("several parameters", func(t *testing.T) {
		const source = `word target(a: Int, b: Int) -> Int
    a - b

word needs(a: Int, b: Int) -> Bool
    a == 10 and b == 3

word holds(a: Int, b: Int, answer: Int) -> Bool
    answer == 7
`
		if err := replayLawSource(t, source, `{"b": 3, "a": 10}`); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("no parameters", func(t *testing.T) {
		const source = "word target() -> Int\n    1\n\nword needs() -> Bool\n    true\n\nword holds(answer: Int) -> Bool\n    answer == 1\n"
		if err := replayLawSource(t, source, `{}`); err != nil {
			t.Fatal(err)
		}
	})
}

func TestLawExampleRejectsBadInput(t *testing.T) {
	p := lawExampleProgram(t, `use shapes

word target(n: Int, limit: shapes.Limit, op: shapes.Op) -> Int
    n

word needs(n: Int, limit: shapes.Limit, op: shapes.Op) -> Bool
    true

word holds(n: Int, limit: shapes.Limit, op: shapes.Op, answer: Int) -> Bool
    true
`)
	const good = `{"n": 1, "limit": {"active": true, "remaining": 2}, "op": {"Zero": {}}}`
	if _, err := p.DecodeLawExample(exampleLaw, []byte(good)); err != nil {
		t.Fatal(err)
	}
	change := func(old, new string) string { return strings.Replace(good, old, new, 1) }
	for _, tc := range []struct{ name, example, want string }{
		{"missing parameter", change(`"n": 1, `, ""), `missing parameter "n"`},
		{"extra name", change(`"n": 1`, `"n": 1, "m": 2`), `no parameter "m"`},
		{"duplicate parameter", change(`"n": 1`, `"n": 1, "n": 2`), "duplicate"},
		{"not an object", `[1]`, "object"},
		{"wrong type", change(`"n": 1`, `"n": "1"`), `n: expected Int, got string`},
		{"fraction", change(`"n": 1`, `"n": 1.5`), `n: expected an Int in the signed 128-bit range`},
		{"exponent", change(`"n": 1`, `"n": 1e3`), `n: expected an Int`},
		{"above range", change(`"n": 1`, `"n": 170141183460469231731687303715884105728`), `n: expected an Int`},
		{"below range", change(`"n": 1`, `"n": -170141183460469231731687303715884105729`), `n: expected an Int`},
		{"missing field", change(`"active": true, `, ""), `limit.active: missing field`},
		{"unknown field", change(`"active": true`, `"active": true, "x": 1`), `limit: no field "x"`},
		{"field type", change(`"active": true`, `"active": 1`), `limit.active: expected Bool, got number`},
		{"unknown variant", change(`"Zero": {}`, `"Nope": {}`), `op: no variant "Nope"`},
		{"two variants", change(`"Zero": {}`, `"Zero": {}, "Bump": {"delta": 1}`), `op: expected one variant`},
		{"variant field", change(`"Zero": {}`, `"Bump": {}`), `op.delta: missing field`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := p.DecodeLawExample(exampleLaw, []byte(tc.example))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v; want %q", err, tc.want)
			}
		})
	}
}

// null cannot say whether it is the outer or the inner None.
func TestLawExampleRefusesNestedOption(t *testing.T) {
	p := lawExampleProgram(t, identityLaw("Option<Option<Int>>", "true"))
	_, err := p.DecodeLawExample(exampleLaw, []byte(`{"x": null}`))
	if err == nil || !strings.Contains(err.Error(), "x: an example cannot write Option<Option<Int>>") {
		t.Fatalf("err = %v", err)
	}
}

func TestLawExampleNamesTheFailingStep(t *testing.T) {
	const template = `word target(n: Int) -> Int
    TARGET

word needs(n: Int) -> Bool
    REQUIRES

word holds(n: Int, answer: Int) -> Bool
    EXPECTS
`
	for _, tc := range []struct{ name, requires, target, expects, step, want string }{
		{"requires false", "n > 0 and n < 0", "n", "true", "requires", "requires returned false"},
		{"expects false", "true", "n", "answer != n", "expects", "expects returned false"},
		{"requires fault", "n / 0 == 0", "n", "true", "requires", "by zero"},
		{"target overflow", "true", "n + 170141183460469231731687303715884105727", "true", "target", "integer overflow"},
		{"target recursion", "true", "target(n)", "true", "target", "depth limit"},
		{"expects fault", "true", "n", "n % 0 == 0", "expects", "by zero"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := strings.NewReplacer("TARGET", tc.target, "REQUIRES", tc.requires, "EXPECTS", tc.expects).Replace(template)
			err := replayLawSource(t, source, `{"n": 5}`)
			var failure *LawExampleError
			if !errors.As(err, &failure) || failure.Step != tc.step || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v; want step %s with %q", err, tc.step, tc.want)
			}
		})
	}
}

func TestLawExampleStopsAtTheDeadline(t *testing.T) {
	p := lawExampleProgram(t, `word target(n: Int) -> Int
    var total = 0
    for i in range(0, n)
        total = i
    total

word needs(n: Int) -> Bool
    true

word holds(n: Int, answer: Int) -> Bool
    true
`)
	decoded, err := p.DecodeLawExample(exampleLaw, []byte(`{"n": 170141183460469231731687303715884105727}`))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	err = p.ReplayLawExample(ctx, decoded)
	if err == nil || !strings.Contains(err.Error(), "time limit") {
		t.Fatalf("err = %v", err)
	}
}

// A Result target follows the theorem: a success-typed expects needs ok, and
// an Option expects sees an err as None.
func TestLawExampleFollowsResultExpectations(t *testing.T) {
	const template = `word target(n: Int) -> Result<Int, Error>
    if n < 0
        err(error.new("negative", "negative"))
    else
        ok(n)

word needs(n: Int) -> Bool
    true

word holds(n: Int, answer: TYPE) -> Bool
    BODY
`
	success := strings.NewReplacer("TYPE", "Int", "BODY", "answer == n").Replace(template)
	option := strings.NewReplacer("TYPE", "Option<Int>", "BODY", "(n < 0 and answer == Option.None) or answer == Option.Some(n)").Replace(template)
	if err := replayLawSource(t, success, `{"n": 2}`); err != nil {
		t.Fatal(err)
	}
	if err := replayLawSource(t, success, `{"n": -2}`); err == nil || !strings.Contains(err.Error(), "target returned an error") {
		t.Fatalf("err = %v", err)
	}
	for _, n := range []string{`{"n": 2}`, `{"n": -2}`} {
		if err := replayLawSource(t, option, n); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLawRequiresAnything(t *testing.T) {
	for _, tc := range []struct {
		check string
		want  bool
	}{{"true", false}, {"x > 0", true}, {"false", true}} {
		p := lawExampleProgram(t, identityLaw("Int", tc.check))
		if got := p.LawRestrictsInput(exampleLaw); got != tc.want {
			t.Fatalf("LawRestrictsInput(%s) = %v", tc.check, got)
		}
	}
}
