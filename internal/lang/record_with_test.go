package lang

import (
	"bytes"
	"strings"
	"testing"
)

const withLandType = `type Land = record
    phase: String
    step: String = ""
    moves: Int = 0
    tags: List<String> = []
`

func TestRecordWithBuildsAChangedCopy(t *testing.T) {
	source := withLandType + `let at = Land(phase: "plan")
let next = at.with(phase: "push")
print(at.phase + "," + at.step + "," + at.moves)
print(next.phase + "," + next.step + "," + next.moves)
let later = next.with(step: "check", moves: next.moves + 1)
print(later.step + "," + later.moves + "," + next.step)
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "plan,,0\npush,,0\ncheck,1,\n" {
		t.Fatalf("output %q", out.String())
	}
}

func TestRecordWithTypedAndInferredWords(t *testing.T) {
	source := withLandType + `word written(at: Land) -> Land
    at.with(phase: "done")
word inferred(at: Land)
    at.with(moves: at.moves + 1)
word bumped(at)
    at.with(step: "bump")
let at = Land(phase: "plan")
print(written(at).phase)
print(inferred(at).moves)
print(bumped(at).step)
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "done\n1\nbump\n" {
		t.Fatalf("output %q", out.String())
	}
}

func TestRecordWithEvaluatesReceiverOnceThenValuesInOrder(t *testing.T) {
	source := withLandType + `word mark(tag: String) -> String
    print(tag)
    tag
word made() -> Land
    print("made")
    Land(phase: "start")
let next = made().with(phase: mark("a"), step: mark("b"))
print(next.phase + next.step)
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "made\na\nb\nab\n" {
		t.Fatalf("output %q", out.String())
	}
}

func TestRecordWithKeepsUnnamedFieldsAndTheirValues(t *testing.T) {
	source := withLandType + `let at = Land(phase: "plan", tags: ["a"])
let kept = at.with(phase: "push")
list.append(at.tags, "b")
print(list.length(kept.tags))
print(at.tags[0] + kept.tags[1])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\nab\n" {
		t.Fatalf("output %q", out.String())
	}
}

func TestRecordWithGivesExpectedTypesToEmptyValues(t *testing.T) {
	source := `type Land = record
    tags: List<String> = []
    stamp: Option<Int> = Option.None
let at = Land(tags: [], stamp: Option.None)
let marked = at.with(stamp: Option.Some(3))
let tagged = at.with(tags: [])
print(list.length(tagged.tags))
match marked.stamp
    case Option.Some(n)
        print(n)
    case Option.None
        print("none")
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "0\n3\n" {
		t.Fatalf("output %q", out.String())
	}
}

func TestRecordWithOnInlineNamedRecords(t *testing.T) {
	source := `let point = (cols: 80, rows: 24)
let wide = point.with(cols: 90)
print(wide.cols + "," + point.cols)
let wide2: (cols: Int, rows: Int) = point.with(cols: 90, rows: point.rows)
print(wide2.cols * wide2.rows)
print(wide == (rows: 24, cols: 90))
word widen(p: (cols: Int, rows: Int))
    p.with(cols: 90)
let from-word = widen(point)
print(from-word.cols + "," + from-word.rows)
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "90,80\n2160\ntrue\n90,24\n" {
		t.Fatalf("output %q", out.String())
	}
}

func TestRecordWithOnModuleRecordsAndPositions(t *testing.T) {
	resolve := func(name string) (ModuleSource, bool) {
		return ModuleSource{Path: "people.zhex", Source: "type Customer = record\n    name: String\n    visits: Int = 0\n"}, true
	}
	source := "use people\nlet c = people.Customer(\"Ada\")\nlet d = c.with(visits: 2)\nprint(d.name + \":\" + d.visits + \",\" + c.visits)\nprint(people.Customer(\"Grace\").with(visits: 1).name)\n"
	var out bytes.Buffer
	if err := RunWithModules("main.zhex", source, strings.NewReader(""), &out, nil, nil, resolve); err != nil {
		t.Fatal(err)
	}
	if out.String() != "Ada:2,0\nGrace\n" {
		t.Fatalf("output %q", out.String())
	}
}

func TestRecordWithSpansSeveralLinesLikeAConstructor(t *testing.T) {
	source := withLandType + `let at = Land(phase: "plan")
let next = at.with(
    phase: "push",
    step: "check",
)
print(next.phase + "," + next.step)
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "push,check\n" {
		t.Fatalf("output %q", out.String())
	}
}

func TestRecordWithReadsAFieldNamedWith(t *testing.T) {
	source := `type Odd = record
    with: String
    moves: Int = 0
    type: String = "t"
let o = Odd("kw")
print(o.with)
print(o.with(moves: 1).with)
print(o.with(moves: 1).moves)
print(o.with(type: "kw2").type)
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "kw\nkw\n1\nkw2\n" {
		t.Fatalf("output %q", out.String())
	}
}

func TestRecordWithOnFieldsAndIndexesAndChained(t *testing.T) {
	source := `type Turn = record
    cost: Int
type Farm = record
    turn: Turn
let state = Farm(Turn(3))
print(state.turn.with(cost: 1).cost)
print(state.turn.cost)
let items = [Turn(5)]
print(items[0].with(cost: 6).cost)
print(state.with(turn: state.turn.with(cost: 3)).turn.cost)
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "1\n3\n6\n3\n" {
		t.Fatalf("output %q", out.String())
	}
}

func TestRecordWithUnderAFlow(t *testing.T) {
	source := withLandType + `word show(at: Land) -> Unit
    print(at.phase)
let at = Land(phase: "plan")
flow at.with(phase: "push")
    show
flow at
with at
    show
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "push\nplan\n" {
		t.Fatalf("output %q", out.String())
	}
}

func TestRecordWithIsRefusedWhereItMustBe(t *testing.T) {
	base := withLandType + `type Mode = choice
    Off
    On(level: Int)
let at = Land(phase: "plan")
`
	for _, tc := range []struct{ name, source, want string }{
		{"unknown field", base + `let x = at.with(phaze: "a")` + "\n", `type Land has no field "phaze"`},
		{"unknown field hint", base + `let x = at.with(phaze: "a")` + "\n", `did you mean "phase"?`},
		{"wrong type", base + `let x = at.with(moves: "many")` + "\n", `field "moves" requires type Int, found String`},
		{"duplicate field", base + `let x = at.with(phase: "a", phase: "b")` + "\n", `field "phase" is supplied more than once`},
		{"wrong type hint", base + `let x = at.with(moves: "many")` + "\n", "hint: give moves a value of type Int"},
		{"Result hint", base + `let x = at.with(moves: text.to-int("1"))` + "\n", "add postfix try"},
		{"duplicate field hint", base + `let x = at.with(phase: "a", phase: "b")` + "\n", "hint: keep one value for phase and remove the other"},
		{"on an Int hint", base + `let x = 42.with(phase: "a")` + "\n", "hint: write with after a record"},
		{"value without a name", base + `let x = at.with("push")` + "\n", "with requires named fields"},
		{"name without a value", base + `let x = at.with(phase)` + "\n", "with requires named fields"},
		{"no fields", base + `let x = at.with()` + "\n", "with requires at least one field"},
		{"on an Int", base + `let x = 42.with(phase: "a")` + "\n", "with requires a record, found Int"},
		{"on a choice", base + `let x = Mode.On(1).with(level: 2)` + "\n", "with requires a record, found Mode"},
		{"receiver partial", base + `let x = _.with(phase: "a")` + "\n", "with cannot be partial"},
		{"value partial", base + `let x = at.with(phase: _)` + "\n", "with cannot be partial"},
		{"flow step", base + "flow 1\n    with(phase: \"a\")\n", "with"},
		{"wrong type in inferred word", base + `word set(at: Land)
    at.with(moves: "many")
let x = set(at)
print(x.moves)` + "\n", `field "moves" requires type Int, found String`},
		{"wrong type hint in inferred word", base + `word set(at: Land)
    at.with(moves: "many")
let x = set(at)
print(x.moves)` + "\n", "hint: give moves a value of type Int"},
		{"unknown field in inferred word", base + `word set(at: Land)
    at.with(phaze: "a")
let x = set(at)
print(x.moves)` + "\n", `type Land has no field "phaze"`},
		{"non-record in inferred word", base + `word bump(n: Int)
    n.with(phase: "a")
print(bump(1))` + "\n", "with requires a record, found Int"},
		{"non-record hint in inferred word", base + `word bump(n: Int)
    n.with(phase: "a")
print(bump(1))` + "\n", "hint: write with after a record"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Compile("test.zhex", tc.source); err == nil {
				t.Fatalf("accepted invalid program:\n%s", tc.source)
			} else if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("diagnostic %q misses %q:\n%s", err.Error(), tc.want, tc.source)
			}
		})
	}
}

func TestRecordWithInAConstIsRefusedLikeACall(t *testing.T) {
	source := `type Note = record
    text: String
    seen: Int = 0
const BASE = Note("plan")
const NEXT = BASE.with(text: "push")
`
	_, err := Compile("test.zhex", source)
	if err == nil {
		t.Fatal("accepted with in a const")
	}
	if !strings.Contains(err.Error(), "constant initializer must be a compile-time constant expression") {
		t.Fatalf("diagnostic %q", err.Error())
	}
}

func TestRecordWithStaysUnusedLikeAConstructor(t *testing.T) {
	source := withLandType + `word work(at: Land) -> Unit
    let moved = at.with(phase: "push")
    print(moved.phase)
work(Land(phase: "plan"))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "push\n" {
		t.Fatalf("output %q", out.String())
	}
	bad := withLandType + `let at = Land(phase: "plan")
at.with(phase: "push")
`
	if _, err := Compile("test.zhex", bad); err == nil || !strings.Contains(err.Error(), "unused") {
		t.Fatalf("wanted unused-value, got %v", err)
	}
}

func TestRecordWithInferredResultAndParameterTypes(t *testing.T) {
	source := withLandType + `word bump(at)
    at.with(moves: at.moves + 1)
let at = Land(phase: "plan", moves: 1)
print(bump(at).moves)
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\n" {
		t.Fatalf("output %q", out.String())
	}
}

func TestRecordWithInTheRepl(t *testing.T) {
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	if _, err := session.Enter("type Land = record\n    phase: String\n    moves: Int = 0\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Enter("let at = Land(phase: \"plan\")\n"); err != nil {
		t.Fatal(err)
	}
	if echo, err := session.Enter("at.with(phase: \"push\").phase\n"); err != nil || echo != "push" {
		t.Fatalf("echo %q, error %v", echo, err)
	}
	if echo, err := session.Enter("at.phase\n"); err != nil || echo != "plan" {
		t.Fatalf("echo %q, error %v", echo, err)
	}
	if _, err := session.Enter("at.with(phaze: \"x\")\n"); err == nil {
		t.Fatal("accepted unknown field in the REPL")
	}
}

func TestRecordWithFormatsLikeAConstructorCall(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{"let x = at.with( phase: \"push\" )\n", "let x = at.with(phase: \"push\")\n"},
		{"let x = at.with(\n    phase: \"push\",\n    step: \"check\",\n)\n", "let x = at.with(\n    phase: \"push\",\n    step: \"check\",\n)\n"},
	} {
		got, err := FormatSource(tc.source)
		if err != nil {
			t.Fatalf("FormatSource(%q): %v", tc.source, err)
		}
		if got != tc.want {
			t.Fatalf("FormatSource(%q) = %q, want %q", tc.source, got, tc.want)
		}
	}
}

func TestRecordWithCompilesEverywhere(t *testing.T) {
	source := withLandType + `word made() -> Land
    print("made")
    Land(phase: "plan", step: "", moves: 0, tags: ["a"])
let next = made().with(phase: "push", moves: 2)
print(next.phase + "," + next.moves + "," + next.tags[0])
let wide = (cols: 80, rows: 24).with(cols: 90)
print(wide.cols + "," + wide.rows)
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	want := "made\npush,2,a\n90,24\n"

	got := assembleAndRun(t, watOf(t, source))
	if got != want {
		t.Fatalf("wasm stdout:\n%s\nwant:\n%s", got, want)
	}

	goSrc, err := compileNative(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(goSrc, "zhexrt.Print(") {
		t.Fatalf("native output misses the print call:\n%s", goSrc)
	}
	if strings.Contains(goSrc, "not available in this build") {
		t.Fatalf("native fenced the record update:\n%s", goSrc)
	}
}

func TestRecordWithLawsExporterRefusesByName(t *testing.T) {
	source := withLandType + `word requires(at: Land) -> Bool
    true
word expects(at: Land, result: Land) -> Bool
    true
word bumped(at: Land) -> Land
    at.with(moves: at.moves + 1)
`
	p, err := Compile("law.zhex", source)
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.ExportLeanLaw(Law{Word: "bumped", Requires: "requires", Expects: "expects"})
	if out != "" || err == nil {
		t.Fatalf("export = %q, error = %v, want a refusal", out, err)
	}
	if !strings.Contains(err.Error(), "changing a record with record.with(...)") {
		t.Fatalf("the Laws exporter refused it without naming it: %v", err)
	}
}
