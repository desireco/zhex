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
		{"map field", `type Config = record
    flag: Bool
    values: Map<String, Int>

word target() -> Bool
    let config = Config(true, {"a": 1})
    config.flag
`, "expression type Config"},
		{"choice with map field", `type Tag = choice
    Empty
    Entries(m: Map<String, Int>)

word target() -> Bool
    let t = Tag.Entries({"a": 1})
    match t
        case Tag.Empty
            false
        case Tag.Entries(_)
            true
`, "expression type Tag"},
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

// TestExportLeanLawFoldsIntegerLiterals (#346): every integer literal
// spelling — the 0x/0o/0b prefixes and `_` separators, uppercase prefixes
// included — reaches the model as the decimal Int the lexer folded it to,
// in a word body and in a top-level const alike.
func TestExportLeanLawFoldsIntegerLiterals(t *testing.T) {
	const src = `const MASK: Int = 0xFF

word literal(n: Int) -> Int
    if n == 0
        0xFF
    elif n == 1
        0o600
    elif n == 2
        0b1010_0101
    else
        10_000_000

word req(n: Int) -> Bool
    true

word exp(n: Int, r: Int) -> Bool
    r == MASK + 0Xff + 0O17 + 0B101 + 1_000
`
	p, err := Compile("literal-law.zhex", src)
	if err != nil {
		t.Fatal(err)
	}
	model, err := p.ExportLeanLaw(Law{Word: "literal", Requires: "req", Expects: "exp"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"def «word:literal» (depth : Nat) (_arg0 : Int) : Laws.Outcome Int :=",
		"def «word:exp» (depth : Nat) (_arg0 : Int) (_arg1 : Int) : Laws.Outcome Bool :=",
	} {
		if !strings.Contains(model, want) {
			t.Errorf("model missing %q:\n%s", want, model)
		}
	}
	for _, tc := range []struct{ spelled, folded string }{
		{"0xFF", "(255 : Int)"},
		{"0Xff", "(255 : Int)"},
		{"0o600", "(384 : Int)"},
		{"0O17", "(15 : Int)"},
		{"0b1010_0101", "(165 : Int)"},
		{"0B101", "(5 : Int)"},
		{"10_000_000", "(10000000 : Int)"},
		{"1_000", "(1000 : Int)"},
	} {
		if !strings.Contains(model, tc.folded) {
			t.Errorf("%s did not fold to %s in the model:\n%s", tc.spelled, tc.folded, model)
		}
		if strings.Contains(model, tc.spelled) {
			t.Errorf("the spelling %s leaked into the model:\n%s", tc.spelled, model)
		}
	}
}

func TestExportLeanLawWaveB(t *testing.T) {
	const src = `type Bounds = record
    lo: Int
    hi: Int

type Action = choice
    Keep
    Shift(amount: Int, mask: Int)

type Job = record
    bounds: Bounds
    action: Action

word bump(x: Int, delta: Int = 1) -> Int
    x + delta

word apply-job(job: Job) -> Int
    let base = match job.action
        case Action.Keep
            job.bounds.lo
        case Action.Shift(amount, mask)
            let shifted = int.shift-right(int.shift-left(job.bounds.hi, amount), 1)
            let combined = int.xor(int.or(int.and(shifted, mask), 1), 1)
            int.popcount(combined) + int.count-trailing-zeros(combined)
    base |> bump |> bump 2

word req(job: Job) -> Bool
    true

word exp(job: Job, r: Int) -> Bool
    r == r
`
	p, err := Compile("waveb-law.zhex", src)
	if err != nil {
		t.Fatal(err)
	}
	model, err := p.ExportLeanLaw(Law{Word: "apply-job", Requires: "req", Expects: "exp"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"structure «record:Bounds» where",
		"inductive «choice:Action» where",
		"| «variant:Keep»",
		"| «variant:Shift» (_f0 : Int) (_f1 : Int)",
		"structure «record:Job» where",
		"«field:bounds» : «record:Bounds»",
		"«field:action» : «choice:Action»",
		"Laws.shiftLeft",
		"Laws.shiftRight",
		"Laws.bitAnd",
		"Laws.bitOr",
		"Laws.bitXor",
		"Laws.popcount",
		"Laws.countTrailingZeros",
		"«word:bump» _activeDepth",
		"(1 : Int)",
		"(2 : Int)",
	} {
		if !strings.Contains(model, want) {
			t.Errorf("model missing %q:\n%s", want, model)
		}
	}
}

func TestExportLeanLawResultTryCatch(t *testing.T) {
	const src = `word safe-div(a: Int, b: Int) -> Result<Int, Error>
    if b == 0
        err(error.new("div-zero", "zero"))
    else
        ok(a / b)

word div-plus-one(a: Int, b: Int) -> Int
    let q = safe-div(a, b) try
    q + 1

word div-or-zero(a: Int, b: Int) -> Int
    safe-div(a, b) catch e
        if error.code(e) == "div-zero"
            0
        else
            -1

word req(a: Int, b: Int) -> Bool
    true

word exp-opt(a: Int, b: Int, outcome: Option<Int>) -> Bool
    match outcome
        case Option.None
            b == 0
        case Option.Some(q)
            b != 0 and q == a / b

word exp-ok(a: Int, b: Int, q: Int) -> Bool
    q == div-or-zero(a, b) + 1
`
	p, err := Compile("result-law.zhex", src)
	if err != nil {
		t.Fatal(err)
	}
	modelOpt, err := p.ExportLeanLaw(Law{Word: "safe-div", Requires: "req", Expects: "exp-opt"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"(Laws.Result Int)",
		"Laws.finishExplicitResult",
		"Laws.Result.err",
		"Laws.Result.ok",
		"Laws.ZError.mk",
		"result.toOption = .ok true",
	} {
		if !strings.Contains(modelOpt, want) {
			t.Errorf("option-expects model missing %q:\n%s", want, modelOpt)
		}
	}
	modelInferred, err := p.ExportLeanLaw(Law{Word: "div-plus-one", Requires: "req", Expects: "exp-ok"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Laws.finishInferredResult",
		"Laws.tryResult",
		"Laws.catchResult",
		"Laws.ZError.code",
		"= .ok (.ok result)",
	} {
		if !strings.Contains(modelInferred, want) {
			t.Errorf("inferred-result model missing %q:\n%s", want, modelInferred)
		}
	}
}

func TestExportLeanLawStringAndCollections(t *testing.T) {
	const src = `word summarize(xs: List<Int>, sep: String) -> String
    let head = list.first(xs)
    let tail = list.last(xs)
    let mid = xs[-1]
    let sub = list.slice(xs, 0, 2)
    let has = list.contains(sub, mid)
    let parts = [int.to-string(head), int.to-string(tail)]
    let joined = text.join(parts, sep)
    if has and text.contains(joined, sep) and text.starts-with(joined, "") and text.ends-with(joined, "")
        text.reverse(joined) + ":" + text.length(joined) + list.length(xs)
    else
        joined

word req(xs: List<Int>, sep: String) -> Bool
    list.length(xs) > 0

word exp(xs: List<Int>, sep: String, r: String) -> Bool
    text.length(r) >= 0
`
	p, err := Compile("coll-law.zhex", src)
	if err != nil {
		t.Fatal(err)
	}
	model, err := p.ExportLeanLaw(Law{Word: "summarize", Requires: "req", Expects: "exp"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"∀ (input0 : (List Int))",
		"∈ input0, Laws.inRange",
		"Laws.listFirst",
		"Laws.listLast",
		"Laws.listGet",
		"Laws.listSlice",
		"Laws.listContains",
		"Laws.intToString",
		"Laws.textJoin",
		"Laws.textContains",
		"Laws.textStartsWith",
		"Laws.textEndsWith",
		"Laws.textReverse",
		"Laws.textConcat",
		"Laws.textLength",
		"Laws.listLength",
	} {
		if !strings.Contains(model, want) {
			t.Errorf("missing %q in export:\n%s", want, model)
		}
	}
}
