package lang

import (
	"strings"
	"testing"
)

func TestExportLeanLawRecordsKeepNominalTypesAndGuardEveryInt(t *testing.T) {
	const source = `use data

type Pair = record
    low: Int
    high: Int
    open: Bool

word swap(pair: data.Pair) -> Pair
    Pair(pair.high, pair.low, pair.open)

word requires(pair: data.Pair) -> Bool
    true

word expects(pair: data.Pair, result: Pair) -> Bool
    let rebuilt = (Pair(result.low, result.high, result.open)).low
    rebuilt == pair.high and result.high == pair.low and result.open == pair.open
`
	const imported = `type Pair = record
    low: Int
    high: Int
    open: Bool
`
	program, err := CompileModules("record-law.zhex", source, func(name string) (ModuleSource, bool) {
		return ModuleSource{Path: "data.zhex", Source: imported}, name == "data"
	})
	if err != nil {
		t.Fatal(err)
	}
	model, err := program.ExportLeanLaw(Law{Word: "swap", Requires: "requires", Expects: "expects"})
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{
		"structure «record:Pair» where",
		"structure «record:data.Pair» where",
		"«field:open» : Bool",
		"«record:Pair».mk",
		"∀ (input0 : «record:data.Pair»)",
		"Laws.inRange input0.«field:low» ∧ Laws.inRange input0.«field:high»",
		"∃ result : «record:Pair»",
	} {
		if !strings.Contains(model, part) {
			t.Errorf("missing %q in export:\n%s", part, model)
		}
	}
	for _, nominal := range []string{"structure «record:data.Pair»", "structure «record:Pair»"} {
		if count := strings.Count(model, nominal); count != 1 {
			t.Errorf("found %d declarations of %q in export:\n%s", count, nominal, model)
		}
	}
}

func TestExportLeanLawOptionsGuardIntPayloads(t *testing.T) {
	const source = `word select(value: Option<Int>, enabled: Option<Bool>) -> Option<Int>
    match enabled
        case Option.Some(flag)
            if flag
                value
            else
                Option.None
        case _
            Option.Some(0)

word requires(value: Option<Int>, enabled: Option<Bool>) -> Bool
    true

word expects(value: Option<Int>, enabled: Option<Bool>, result: Option<Int>) -> Bool
    match result
        case Option.Some(_)
            true
        case Option.None
            true
`
	program, err := Compile("option-law.zhex", source)
	if err != nil {
		t.Fatal(err)
	}
	model, err := program.ExportLeanLaw(Law{Word: "select", Requires: "requires", Expects: "expects"})
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{
		"∀ (input0 : (Option Int))",
		"∀ (input1 : (Option Bool))",
		"match input0 with | .none => True | .some item => Laws.inRange item",
		"Option.some ",
		"(Option.none : (Option Int))",
		"| .some _ =>",
		"| _ =>",
	} {
		if !strings.Contains(model, part) {
			t.Errorf("missing %q in export:\n%s", part, model)
		}
	}
	if strings.Contains(model, "match input1") {
		t.Errorf("Bool payloads must have no range guard:\n%s", model)
	}
}

func TestExportLeanLawRejectsUnmodeledValues(t *testing.T) {
	const predicates = `
word requires() -> Bool
    true

word expects(result: Bool) -> Bool
    result
`
	cases := []struct{ name, source, want string }{
		{"mutable field", `type Config = record
    flag: Bool
    values: List<Int>

word target() -> Bool
    let config = Config(true, [1])
    config.flag
`, "expression type Config"},
		{"nested record", `type Record = record
    flag: Bool

type Nested = record
    inner: Record

word target() -> Bool
    let config = Nested(Record(true))
    config.inner.flag
`, "expression type Nested"},
		{"non-tail match", `word target() -> Bool
    let value: Option<Int> = Option.Some(0)
    let selected = match value
        case Option.Some(item)
            item == 0
        case _
            false
    selected
`, "expression \"match\""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			program, err := Compile("value-law.zhex", tc.source+predicates)
			if err != nil {
				t.Fatal(err)
			}
			model, err := program.ExportLeanLaw(Law{Word: "target", Requires: "requires", Expects: "expects"})
			if model != "" || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("export = %q, error = %v, want %q", model, err, tc.want)
			}
		})
	}
}

func TestExportLeanLawArithmeticConstStatementValueAndRecordDefaults(t *testing.T) {
	const src = `const LIMIT: Int = 10

type Config = record
    flag: Bool
    remaining: Int = 1

word compute(a: Int, b: Int) -> Int
    let cfg = Config(remaining: LIMIT, flag: true)
    let defCfg = Config(true)
    let step = if cfg.flag
        a + b * defCfg.remaining
    else
        a / b
    int.mod-floor(step % b, b)

word req(a: Int, b: Int) -> Bool
    b != 0

word exp(a: Int, b: Int, r: Int) -> Bool
    r == r
`
	p, err := Compile("arith-law.zhex", src)
	if err != nil {
		t.Fatal(err)
	}
	model, err := p.ExportLeanLaw(Law{Word: "compute", Requires: "req", Expects: "exp"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"deriving DecidableEq, Repr",
		"(10 : Int)",
		"Laws.add",
		"Laws.mul",
		"Laws.div",
		"Laws.rem",
		"Laws.modFloor",
		"«record:Config».mk",
	} {
		if !strings.Contains(model, want) {
			t.Errorf("model missing %q:\n%s", want, model)
		}
	}
}
