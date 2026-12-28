package native

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"zhex/internal/lang"
)

// Typed json.encode and json.decode (#287): the interpreter is the oracle.
// One program reads a document per line, decodes it into the type its first
// two characters name, and prints the value again or every part of the
// failure; the lines are hand-picked cases and fixed-seed random documents.

const typedJSONProgram = `type Inner = record
    n: Int
    ok: Bool
    tags: List<String> = ["declared"]

type Outer = record
    name: String
    type: String
    inner: Inner
    items: List<Inner>
    table: Map<String, Inner>
    note: Option<String>
    child: Option<Inner>
    matrix: List<List<Int>>
    flags: Map<String, List<Bool>>
    maybes: List<Option<Int>>

type Pair = record
    left: List<String>
    right: List<String>
    first: Inner
    second: Inner
    by: Map<String, List<String>>
    also: Map<String, List<String>>
    held: Option<List<String>>
    deep: Option<Inner>

type Sets = record
    numbers: Set<Int>
    words: Set<String>
    truths: Set<Bool>
    many: List<Set<String>>

word report(problem: Error)
    print(error.code(problem) + " " + error.operation(problem) + " " + error.message(problem))
    print("at " + error.line(problem) + ":" + error.column(problem))
    print(error.detail(problem, "path"))
    print(error.detail(problem, "reason"))
    print(error.detail(problem, "expected"))
    print(error.detail(problem, "actual"))
    print(error.detail(problem, "offset"))

word outer-full() -> Outer
    let inner = Inner(7, true, ["d"])
    Outer("dn", "dt", inner, [inner], {"k": inner}, Option.Some("dnote"), Option.Some(Inner(8, false, [])), [[1], []], {"f": [true]}, [Option.None, Option.Some(3)])

word outer-none() -> Outer
    let tags: List<String> = []
    let items: List<Inner> = []
    let table: Map<String, Inner> = {}
    let matrix: List<List<Int>> = []
    let flags: Map<String, List<Bool>> = {}
    let maybes: List<Option<Int>> = []
    Outer("", "", Inner(0, false, tags), items, table, Option.None, Option.None, matrix, flags, maybes)

word show-outer(text: String, defaults: Outer)
    let back = json.decode(text, defaults) catch problem
        report(problem)
        defaults
    print(json.encode(back) try)

word show-inner(text: String)
    let back = json.decode(text, Inner(-1, true, ["x", "y"])) catch problem
        report(problem)
        Inner(0, false, [])
    print(json.encode(back) try)

word show-inners(text: String)
    let back = json.decode(text, [Inner(1, true, ["unused"])]) catch problem
        report(problem)
        []
    print(json.encode(back) try)

word show-counts(text: String)
    let back = json.decode(text, {"unused": 1}) catch problem
        report(problem)
        {}
    print(json.encode(back) try)

word show-ints(text: String)
    let back = json.decode(text, [1]) catch problem
        report(problem)
        []
    print(json.encode(back) try)

word show-option(text: String)
    let back = json.decode(text, Option.Some(Inner(5, true, ["o"]))) catch problem
        report(problem)
        Option.None
    print(json.encode(back) try)

word show-int(text: String)
    let back = json.decode(text, 42) catch problem
        report(problem)
        0
    print(json.encode(back) try)

word show-string(text: String)
    let back = json.decode(text, "d") catch problem
        report(problem)
        ""
    print(json.encode(back) try)

word show-bool(text: String)
    let back = json.decode(text, true) catch problem
        report(problem)
        false
    print(json.encode(back) try)

word show-optional-list(text: String)
    let back = json.decode(text, Option.Some([9])) catch problem
        report(problem)
        Option.None
    print(json.encode(back) try)

word show-optional-values(text: String)
    let start: Map<String, Option<Inner>> = {"z": Option.None}
    let back = json.decode(text, start) catch problem
        report(problem)
        {}
    print(json.encode(back) try)

# The defaults share lists, records, and maps: what is taken from them is one
# copy each, and changing either side afterwards shows which is which.
word show-pair(text: String)
    let shared = ["s"]
    let inner = Inner(1, true, shared)
    let groups = {"g": shared}
    let defaults = Pair(shared, shared, inner, inner, groups, groups, Option.Some(shared), Option.Some(inner))
    let back = json.decode(text, defaults) catch problem
        report(problem)
        defaults
    list.append(back.left, "left")
    list.append(back.first.tags, "tag")
    map.put(back.by, "added", ["a"])
    list.append(shared, "after")
    map.put(groups, "late", shared)
    print(json.encode(back) try)
    print(json.encode(defaults) try)

word show-sets(text: String)
    let back = json.decode(text, [""]) catch problem
        report(problem)
        []
    let numbers: Set<Int> = set.new()
    let words: Set<String> = set.new()
    let truths: Set<Bool> = set.new()
    for item in back
        set.add(words, item)
        set.add(numbers, text.length(item))
        set.add(truths, item == "")
    print(json.encode(Sets(numbers, words, truths, [words, set.new()])) try)
    print(json.encode(words) try)

for line in console.lines()
    let kind = text.slice(line, 0, 2)
    let text = text.slice(line, 2, text.length(line))
    if kind == "OF"
        show-outer(text, outer-full()) try
    elif kind == "ON"
        show-outer(text, outer-none()) try
    elif kind == "IN"
        show-inner(text) try
    elif kind == "LI"
        show-inners(text) try
    elif kind == "MI"
        show-counts(text) try
    elif kind == "II"
        show-ints(text) try
    elif kind == "OI"
        show-option(text) try
    elif kind == "NU"
        show-int(text) try
    elif kind == "ST"
        show-string(text) try
    elif kind == "BO"
        show-bool(text) try
    elif kind == "OL"
        show-optional-list(text) try
    elif kind == "MO"
        show-optional-values(text) try
    elif kind == "PA"
        show-pair(text) try
    elif kind == "SE"
        show-sets(text) try
`

// jsonShape describes a type for the document generator.
type jsonShape struct {
	kind   string // int, bool, string, list, map, option, record
	item   *jsonShape
	names  []string
	fields []*jsonShape
}

func shapeOf(kind string, item *jsonShape) *jsonShape { return &jsonShape{kind: kind, item: item} }

func typedJSONShapes() map[string]*jsonShape {
	number, boolean, text := &jsonShape{kind: "int"}, &jsonShape{kind: "bool"}, &jsonShape{kind: "string"}
	texts := shapeOf("list", text)
	inner := &jsonShape{kind: "record", names: []string{"n", "tags", "ok"}, fields: []*jsonShape{number, texts, boolean}}
	outer := &jsonShape{kind: "record",
		names:  []string{"name", "type", "inner", "items", "table", "note", "child", "matrix", "flags", "maybes"},
		fields: []*jsonShape{text, text, inner, shapeOf("list", inner), shapeOf("map", inner), shapeOf("option", text), shapeOf("option", inner), shapeOf("list", shapeOf("list", number)), shapeOf("map", shapeOf("list", boolean)), shapeOf("list", shapeOf("option", number))},
	}
	pair := &jsonShape{kind: "record",
		names:  []string{"left", "right", "first", "second", "by", "also", "held", "deep"},
		fields: []*jsonShape{texts, texts, inner, inner, shapeOf("map", texts), shapeOf("map", texts), shapeOf("option", texts), shapeOf("option", inner)},
	}
	return map[string]*jsonShape{
		"OF": outer, "ON": outer, "IN": inner, "LI": shapeOf("list", inner), "MI": shapeOf("map", number),
		"II": shapeOf("list", number), "OI": shapeOf("option", inner), "NU": number, "ST": text, "BO": boolean,
		"OL": shapeOf("option", shapeOf("list", number)), "MO": shapeOf("map", shapeOf("option", inner)),
		"PA": pair, "SE": texts,
	}
}

type jsonDocuments struct {
	r *rand.Rand
	// noise is the chance, in a thousand, that any one value goes wrong.
	noise int
}

func (g jsonDocuments) pick(options ...string) string { return options[g.r.Intn(len(options))] }

func (g jsonDocuments) wrong() bool { return g.r.Intn(1000) < g.noise }

func (g jsonDocuments) space() string {
	if g.r.Intn(12) == 0 {
		return g.pick(" ", "  ", "\t")
	}
	return ""
}

func (g jsonDocuments) text() string {
	var b strings.Builder
	b.WriteByte('"')
	for range g.r.Intn(5) {
		b.WriteString(g.pick("a", "b", " ", "é", "☃", "😀", "<", ">", "&", "'", "/", "~", "\u2028", "\u2029", "\u007f",
			`\"`, `\\`, `\/`, `\n`, `\t`, `\r`, `\b`, `\f`, `\u0000`, `\u001f`, `\u00e9`, `\ud83d\ude00`, `\u2028`))
	}
	if g.wrong() {
		b.WriteString(g.pick(`\ud800`, `\udc00`, `\ud800\u0041`, `\x`, `\u12`, "\t", `\ud800\ud800`))
	}
	b.WriteByte('"')
	return b.String()
}

func (g jsonDocuments) key() string {
	return g.pick(`"a"`, `"b"`, `"c"`, `"d"`, `""`, `"a/b"`, `"a~1"`, `"é"`, `"a b"`, `"\n"`, `"<&>"`)
}

func (g jsonDocuments) number() string {
	switch {
	case g.wrong():
		return g.pick("1.0", "1e3", "1E+2", "-0.0", "01", "+1", ".5", "1.", "-", "NaN", "Infinity", "0x1",
			"170141183460469231731687303715884105728", "-170141183460469231731687303715884105729", "1e999", "--1")
	case g.r.Intn(6) == 0:
		return g.pick("170141183460469231731687303715884105727", "-170141183460469231731687303715884105728",
			"9223372036854775808", "-9223372036854775809", "18446744073709551616", "-0", "0")
	}
	return strconv.Itoa(g.r.Intn(2001) - 1000)
}

// any is a value of some kind, whatever the type wants.
func (g jsonDocuments) any() string {
	switch g.r.Intn(8) {
	case 0:
		return "null"
	case 1:
		return g.pick("true", "false")
	case 2:
		return g.number()
	case 3:
		return g.text()
	case 4:
		return "[]"
	case 5:
		return "{}"
	case 6:
		return "[" + g.pick("1", `"a"`, "null", "{}", "[1.5]") + "]"
	}
	return "{" + g.key() + ":" + g.pick("1", `"a"`, "null", "[]", "{}") + "}"
}

func (g jsonDocuments) value(s *jsonShape) string {
	if g.wrong() {
		return g.any()
	}
	switch s.kind {
	case "int":
		return g.number()
	case "bool":
		return g.pick("true", "false")
	case "string":
		return g.text()
	case "option":
		if g.r.Intn(3) == 0 {
			return "null"
		}
		return g.value(s.item)
	case "list":
		var items []string
		for range g.r.Intn(4) {
			items = append(items, g.space()+g.value(s.item)+g.space())
		}
		return "[" + strings.Join(items, ",") + "]"
	case "map":
		var members []string
		seen := map[string]bool{}
		for range g.r.Intn(4) {
			key := g.key()
			if seen[key] && !g.wrong() {
				continue
			}
			seen[key] = true
			members = append(members, g.space()+key+g.space()+":"+g.value(s.item))
		}
		return "{" + strings.Join(members, ",") + "}"
	}
	var members []string
	for i, name := range s.names {
		if g.r.Intn(8) == 0 {
			continue // taken from the defaults, or missing
		}
		member := `"` + name + `":` + g.space() + g.value(s.fields[i])
		members = append(members, member)
		if g.wrong() {
			members = append(members, member) // a duplicate key
		}
	}
	if g.wrong() {
		members = append(members, g.pick(`"extra"`, `"N"`, `"x/y~z"`, `""`)+":"+g.any())
	}
	g.r.Shuffle(len(members), func(i, j int) { members[i], members[j] = members[j], members[i] })
	return "{" + strings.Join(members, ",") + "}"
}

// document is one line: usually a value of the shape, sometimes broken text.
func (g jsonDocuments) document(s *jsonShape) string {
	doc := g.value(s)
	switch g.r.Intn(16) {
	case 0: // damage one byte, keeping the text valid UTF-8
		runes := []rune(doc)
		if len(runes) == 0 {
			return doc
		}
		at := g.r.Intn(len(runes))
		insert := g.pick("", ",", ":", "}", "]", "{", "[", `"`, "x", "0", `\`)
		return string(runes[:at]) + insert + string(runes[at+g.r.Intn(2):])
	case 1: // cut it short
		runes := []rune(doc)
		return string(runes[:g.r.Intn(len(runes)+1)])
	case 2:
		return doc + g.pick(" 1", "x", "}", "]", ",", " {}", `"`, "  ")
	}
	return doc
}

// typedJSONCases are the hand-picked lines, for every target type.
func typedJSONCases() []string {
	var lines []string
	add := func(kind string, docs ...string) {
		for _, doc := range docs {
			lines = append(lines, kind+doc)
		}
	}
	common := []string{"", " ", "null", "true", "1", "-0", "1.5", "1e2", `"s"`, "[]", "{}", "[1]", `{"a":1}`,
		"[", "{", "]", "}", "[1,]", `{"a":}`, `{"a" 1}`, `{1:2}`, "tru", "nul", "01", "1 2", "{}{}", "{} x",
		`{"a":1,"a":2}`, `[{"a/b~c":1,"a/b~c":2}]`, `"\ud800"`, `"\udc00x"`, `"\ud800\u0041"`, `"abc`, "\"a\tb\""}
	for _, kind := range []string{"OF", "ON", "IN", "LI", "MI", "II", "OI", "NU", "ST", "BO", "OL", "MO", "PA", "SE"} {
		add(kind, common...)
		// nesting: 256 is the last depth that parses
		for _, depth := range []int{256, 257, 258, 400} {
			add(kind, strings.Repeat("[", depth)+strings.Repeat("]", depth))
			add(kind, strings.Repeat(`{"a":`, depth)+"1"+strings.Repeat("}", depth))
		}
		add(kind, strings.Repeat("[", 300), strings.Repeat("[", 20000))
	}
	add("IN", `{"n":1,"tags":[],"ok":false}`, `{"ok":true}`, `{"n":null}`, `{"tags":null}`, `{"tags":[1]}`,
		`{"z":1,"n":"no"}`, `{"n":"no","z":1}`, `{"n":1,"tags":["a",2,"c"]}`, `{"N":1}`,
		`{"n":170141183460469231731687303715884105728}`, `{"a":1,"b":2,"c":3,"d":4,"e":5,"f":6,"g":7,"h":8,"i":9,"j":10,"a":0}`)
	add("LI", `[{"n":1,"ok":true}]`, `[{"n":1,"tags":[],"ok":true},{}]`)
	add("OF", `{"items":[{"n":1,"tags":[],"ok":true},{"n":"x"}]}`, `{"table":{"a/b":{"n":1}}}`, `{"table":{"~":{"n":1,"tags":[],"ok":1}}}`,
		`{"child":{}}`, `{"child":null,"note":null}`, `{"inner":{}}`, `{"matrix":[[1],[2,"x"]]}`, `{"flags":{"a":[true,null]}}`,
		`{"maybes":[null,1,null]}`, `{"type":1}`, `{"inner":{"n":2}}`)
	add("ON", `{"child":{}}`, `{"name":"a"}`, `{"child":{"n":1,"tags":[],"ok":true}}`)
	add("OI", `{}`, `{"ok":false}`, `null`)
	add("OL", `[]`, `null`, `[1,2]`, `["x"]`)
	add("MO", `{"a":null,"b":{"n":1,"tags":[],"ok":true}}`, `{"a":{}}`)
	add("PA", `{"left":["new"]}`, `{"first":{"n":2}}`, `{"by":{}}`, `{"held":null,"deep":null}`, `{"deep":{"n":3}}`, `{"left":[],"right":[],"by":{"q":[]}}`)
	add("SE", `["b","a","b","","<é>"]`, `["\ud83d\ude00","\u2028"]`)
	return lines
}

const typedJSONRandomCases = 1500

func TestNativeTypedJSON(t *testing.T) {
	t.Parallel()
	lines := typedJSONCases()
	shapes := typedJSONShapes()
	kinds := []string{"OF", "OF", "OF", "ON", "ON", "IN", "IN", "LI", "MI", "II", "OI", "NU", "ST", "BO", "OL", "MO", "PA", "PA", "PA", "SE"}
	r := rand.New(rand.NewSource(287))
	for range typedJSONRandomCases {
		kind := kinds[r.Intn(len(kinds))]
		g := jsonDocuments{r: r, noise: []int{0, 5, 30, 120}[r.Intn(4)]}
		lines = append(lines, kind+g.document(shapes[kind]))
	}
	diffLines(t, "typedjson", typedJSONProgram, lines)
}

// diffLines runs one program under both targets with lines as its input and
// reports the first line they disagree on.
func diffLines(t *testing.T, name, source string, lines []string) {
	t.Helper()
	binary := compileAndBuild(t, name, source)
	compare := func(lines []string) (string, bool) {
		stdin := strings.Join(lines, "\n") + "\n"
		wantOut, wantDiag, wantCode := interpret(t, name, source, stdin)
		out, diag, code := runBinary(t, binary, stdin)
		return fmt.Sprintf("native code=%d (want %d)\nnative stdout: %.2000q\ninterp stdout: %.2000q\nnative stderr: %q\ninterp stderr: %q",
			code, wantCode, out, wantOut, diag, wantDiag), out == wantOut && diag == wantDiag && code == wantCode
	}
	report, same := compare(lines)
	if same {
		if _, diag, code := interpret(t, name, source, strings.Join(lines, "\n")+"\n"); code != 0 {
			t.Fatalf("the program failed: %s", diag)
		}
		return
	}
	for _, line := range lines {
		if one, same := compare([]string{line}); !same {
			t.Fatalf("line %.300q\n%s", line, one)
		}
	}
	t.Fatal(report)
}

// TestNativeTypedJSONTypeDefaults: a record with no defaults value of its
// own — in a list, a map, an Option, or nested deeper — fills an omitted
// field from its type's declared default, afresh per record, and a defaults
// record at that place still wins (#488). The runs must agree byte-for-byte.
func TestNativeTypedJSONTypeDefaults(t *testing.T) {
	t.Parallel()
	diffCase(t, "typedjson-defaults", `type Item = record
    id: Int = 0
    note: String = ""

type Inner = record
    tag: String = "t"

type Mid = record
    inner: Inner = Inner()
    count: Int = 2

type State = record
    items: List<Item> = []
    mids: List<Mid> = []
    held: Option<Item> = Option.None

type Held = record
    item: Option<Item>

let state = json.decode("{\"items\":[{\"id\":1}],\"mids\":[{\"inner\":{}},{}],\"held\":{}}", State()) try
print(state.items[0].id)
print(state.items[0].note)
print(state.mids[0].inner.tag)
print(state.mids[0].count)
print(state.mids[1].inner.tag)
print(state.mids[1].count)
match state.held
    case Option.None
        print("none")
    case Option.Some(item)
        print(item.id)
        print(item.note)
print(json.encode(state) try)

type Tagged = record
    tags: List<String> = ["t"]

let fresh: List<Tagged> = json.decode("[{},{},{\"tags\":[\"own\"]}]", []) try
fresh[0].tags[0] = "x"
print(fresh[0].tags[0] try)
print(fresh[1].tags[0] try)
print(list.length(fresh[2].tags))
print(json.encode(fresh) try)

let by-name: Map<String, Tagged> = json.decode("{\"a\":{}}", {}) try
for key, item in by-name
    print(key)
    print(item.tags[0] try)

let held = json.decode("{\"item\":{}}", Held(Option.None)) try
match held.item
    case Option.None
        print("none")
    case Option.Some(item)
        print(item.id)
        print(item.note)

type Named = record
    name: String
    id: Int = 0

let names: List<Named> = []
let missed = json.decode("[{\"id\":1}]", names) catch problem
    print(error.code(problem))
    print(error.detail(problem, "path"))
    print(error.detail(problem, "reason"))
    names
let guarded = json.decode("[{\"name\":\"a\",\"id\":null}]", names) catch problem
    print(error.code(problem))
    names
print(list.length(guarded))

type Given = record
    id: Int = 0
    note: String = "typed"

type Outer = record
    item: Given

let wins = json.decode("{}", Outer(Given(9, "given"))) try
print(wins.item.id)
print(wins.item.note)
`, "")
}

// TestNativeTypedJSONCalls: when the codec runs and where its failures point,
// through flows, function values, partials, and word defaults; the run ends on
// an unhandled failure after its deferred encode.
func TestNativeTypedJSONCalls(t *testing.T) {
	t.Parallel()
	diffCase(t, "typedjsoncalls", `type State = record
    mine: Bool
    type: List<Int> = []

type Hooks = record
    read: (String) -> Result<State, Error>
    write: (State) -> Result<String, Error>

word noisy(label: String, text: String) -> String
    print("eval " + label)
    text

word noisy-state(label: String) -> State
    print("eval " + label)
    State(true)

word report(problem: Error)
    print(error.line(problem) + ":" + error.column(problem) + " " + error.operation(problem) + " " + error.message(problem))

word apply(read: (String) -> Result<State, Error>, text: String) -> State
    read(text) catch problem
        report(problem)
        State(false)

word show(state: State)
    print(json.encode(state) catch "no")

word word-default(state: State = State(true, [1]))
    show(state)

word through(text: String) -> State
    flow text
        json.decode(State(false)) try

word unchecked(read: (String) -> Result<State, Error>, text: String) -> State
    read(text) try

word run()
    defer show(json.decode("{}", State(true)) catch State(false))
    word-default()
    let o = json.decode(noisy("first", "{\"mine\":false}"), noisy-state("second")) try
    show(o)
    let failed = json.decode(noisy("a", "["), noisy-state("b")) catch problem
        report(problem)
        State(false)
    show(failed)
    let defaults = State(true, [1])
    let dec: (String) -> Result<State, Error> = json.decode(_, defaults)
    list.append(defaults.type, 2)
    let both: (String, State) -> Result<State, Error> = json.decode(_, _)
    let fixed: (State) -> Result<State, Error> = json.decode("{}", _)
    let enc: (State) -> Result<String, Error> = json.encode(_)
    let nums: (List<Int>) -> Result<String, Error> = json.encode(_)
    show(apply(dec, "{}"))
    show(apply(dec, "{"))
    show(apply(dec, "{\"mine\":1}"))
    show(both("{}", State(false)) try)
    show(fixed(State(false)) try)
    print(nums([3]) try)
    let bad = dec("[1]") catch problem
        report(problem)
        State(false)
    show(bad)
    let hooks = Hooks(dec, enc)
    let read = hooks.read
    let write = hooks.write
    print(write(read("{}") try) try)
    for item in list.try-map(["{}", "{\"mine\":false}"], dec) try
        show(item)
    let none = list.try-map(["{}", "{"], dec) catch problem
        report(problem)
        []
    print(list.length(none))
    show(through("{\"mine\":true}") try)
    print([json.encode(through(text) try) try for text in ["{}", "{\"type\":[9]}"]][1])
    print("{\"mine\":true}" |> json.decode(State(false)) try |> json.encode try)
    print(json.decode("7", 0) try + json.decode("8", 1) try)
    let count: Option<Int> = Option.None
    print(json.encode(json.decode("5", count) try) try)
    let seen: Set<Int> = set.new()
    set.add(seen, 2)
    set.add(seen, 1)
    print(json.encode(seen) try)
    let over = json.decode("[" + text.repeat("1,", 1000000) + "1]", [0]) catch problem
        report(problem)
        []
    print(list.length(over))
    show(unchecked(dec, "nope") try)

run() try
`, "")
}

// TestNativeTypedJSONModules: record types from modules, private ones
// included, and two modules' types of one name.
func TestNativeTypedJSONModules(t *testing.T) {
	t.Parallel()
	requireGo(t)
	dir := t.TempDir()
	files := map[string]string{
		"model.zhex": `type Id = Int
type _Hidden = record
    x: Int
type State = record
    id: Id
    match: Bool
    for: List<Id> = []

word load(text: String) -> State
    json.decode(text, State(0, false)) try

word save(state: State) -> String
    json.encode(state) try

word private(text: String) -> Int
    let hidden = json.decode(text, _Hidden(3)) try
    hidden.x
`,
		"other.zhex": "type State = record\n    name: String\n",
		"main.zhex": `use model
use other

type State = record
    mine: Bool

print(model.save(model.load("{\"match\":true,\"for\":[1]}") try) try)
print(model.private("{}") try)
print(json.encode(json.decode("{}", other.State("o")) try) try)
print(json.encode(json.decode("{}", State(true)) try) try)
let wrong = json.decode("1", model.State(1, true)) catch problem
    print(error.message(problem) + " " + error.detail(problem, "expected"))
    model.State(2, false)
print(model.save(wrong) try)
print(model.private("[]") try)
`,
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "main.zhex")
	var out, diag strings.Builder
	runErr := lang.RunWithModulesOptions(path, files["main.zhex"], strings.NewReader(""), &out, lang.RunOptions{Diagnostics: &diag}, corpusResolve(path))
	if runErr == nil {
		t.Fatal("the last line should fail")
	}
	fmt.Fprintln(&diag, runErr)
	binary := filepath.Join(dir, "typedjsonmodules")
	if err := Compile(path, files["main.zhex"], binary, corpusResolve(path)); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code := runBinary(t, filepath.Join(binary, "typedjsonmodules"), "")
	if stdout != out.String() || stderr != diag.String() || code != 1 {
		t.Fatalf("native code=%d\nnative stdout: %q\ninterp stdout: %q\nnative stderr: %q\ninterp stderr: %q",
			code, stdout, out.String(), stderr, diag.String())
	}
}

// TestNativeTypedJSONInvalidUTF8: the strings encode refuses reach a program
// only from outside, here the environment.
func TestNativeTypedJSONInvalidUTF8(t *testing.T) {
	t.Setenv("ZHEX_BAD_TEXT", "a\xffb")
	diffCase(t, "typedjsonutf8", `type State = record
    name: String
    by: Map<String, Int>

word report(problem: Error)
    print(error.message(problem) + " " + error.detail(problem, "expected") + " " + error.detail(problem, "actual"))

word show(state: State)
    let text = json.encode(state) catch problem
        report(problem)
        ""
    print(text)

match env.get("ZHEX_BAD_TEXT")
    case Option.Some(bad)
        show(State(bad, {}))
        let by: Map<String, Int> = {}
        map.put(by, bad, 1)
        show(State("ok", by))
        let items = json.encode([Option.Some(bad)]) catch problem
            report(problem)
            ""
        let back = json.decode(bad, "x") catch problem
            report(problem)
            ""
    case Option.None
        print("unset")
`, "")
}
