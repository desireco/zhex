package lang

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"zhex/internal/zhexrt"
)

func TestJSONDecodeRecordDefaultsAndEncode(t *testing.T) {
	source := "type Settings = record\n    retries: Int\n    verbose: Bool\nlet settings = json.decode(\"{\\\"retries\\\":5}\", Settings(3, false)) try\nprint(settings.retries)\nprint(settings.verbose)\nprint(json.encode(settings) try)\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "5\nfalse\n{\"retries\":5,\"verbose\":false}\n" {
		t.Fatal(out.String())
	}
}

func TestJSONRejectsInvalidFieldsAndExactIntegers(t *testing.T) {
	for i, raw := range []string{"{\\\"retries\\\":1.5}", "{\\\"retries\\\":170141183460469231731687303715884105728}", "{\\\"retries\\\":1,\\\"retries\\\":2}", "{\\\"unknown\\\":1}", "{\\\"retries\\\":null}"} {
		source := "type Settings = record\n    retries: Int\nlet result = json.decode(\"" + raw + "\", Settings(3)) catch problem\n    print(error.code(problem))\n    Settings(0)\n"
		var out bytes.Buffer
		if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
			t.Fatal(err)
		}
		if out.String() != []string{"json-range\n", "json-range\n", "json-field\n", "json-field\n", "json-type\n"}[i] {
			t.Fatalf("%s output %q", raw, out.String())
		}
	}
}

func TestJSONDefaultsAreClonedAndAliasesPreserved(t *testing.T) {
	source := "type Settings = record\n    left: List<Int>\n    right: List<Int>\nlet shared = [1]\nlet defaults = Settings(shared, shared)\nlet first = json.decode(\"{}\", defaults) try\nfirst.left[0] = 9\nlet second = json.decode(\"{}\", defaults) try\nprint(first.right[0] try)\nprint(defaults.left[0] try)\nprint(second.left[0] try)\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "9\n1\n1\n" {
		t.Fatal(out.String())
	}
}

func TestJSONOptionNullAndNestedMissingRecord(t *testing.T) {
	source := "type Inner = record\n    count: Int\n    enabled: Bool\ntype Settings = record\n    nested: Inner\n    timeout: Option<Int>\nlet defaults = Settings(Inner(3, true), Option.Some(8))\nlet result = json.decode(\"{\\\"nested\\\":{\\\"count\\\":5},\\\"timeout\\\":null}\", defaults) try\nprint(result.nested.count)\nprint(result.nested.enabled)\nmatch result.timeout\n    case Option.None\n        print(\"none\")\n    case Option.Some(value)\n        print(value)\nprint(json.encode(result) try)\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "5\ntrue\nnone\n{\"nested\":{\"count\":5,\"enabled\":true},\"timeout\":null}\n" {
		t.Fatal(out.String())
	}
}

func TestJSONRejectsUnsupportedSchemaBeforeExecution(t *testing.T) {
	for _, source := range []string{"let data = buffer.new()\njson.encode(data) try\n", "let m = {1: \"x\"}\njson.encode(m) try\n", "let grid = array.new([2, 2], 0) try\njson.encode(grid) try\n", "type Status = choice\n    On\njson.encode(Status.On) try\n"} {
		if _, err := Compile("test.zhex", source); err == nil {
			t.Errorf("accepted unsupported schema:\n%s", source)
		}
	}
}

func TestJSONReportsEscapedPointerAndReason(t *testing.T) {
	source := "let defaults: Map<String, Int> = {}\nlet result = json.decode(\"{\\\"a/b~c\\\":false}\", defaults) catch problem\n    print(error.code(problem))\n    print(error.detail(problem, \"path\"))\n    defaults\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "json-type\n/a~1b~0c\n" {
		t.Fatal(out.String())
	}
	source = "type Settings = record\n    retries: Int\nlet result = json.decode(\"{\\\"other\\\":1}\", Settings(3)) catch problem\n    print(error.detail(problem, \"path\"))\n    print(error.detail(problem, \"reason\"))\n    Settings(0)\n"
	out.Reset()
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "/other\nunknown\n" {
		t.Fatal(out.String())
	}
}

func TestJSONDecodeMapElementCap(t *testing.T) {
	object := func(n int) string {
		var raw strings.Builder
		raw.WriteString("{")
		for i := 0; i < n; i++ {
			if i > 0 {
				raw.WriteByte(',')
			}
			fmt.Fprintf(&raw, `"%d":1`, i)
		}
		raw.WriteString("}")
		return raw.String()
	}
	source := fmt.Sprintf("let defaults: Map<String, Int> = {}\nlet result = json.decode(%q, defaults) catch problem\n    print(error.code(problem))\n    print(error.detail(problem, \"reason\"))\n    defaults\nprint(map.length(result))\n", object(1000001))
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil || out.String() != "json-range\nmap-limit\n0\n" {
		t.Fatalf("err %v output %q", err, out.String())
	}
	source = fmt.Sprintf("let defaults: Map<String, Int> = {}\nlet m = json.decode(%q, defaults) try\nprint(map.length(m))\n", object(1000000))
	out.Reset()
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil || out.String() != "1000000\n" {
		t.Fatalf("err %v output %q", err, out.String())
	}
}

func TestJSONPresentCollectionsReplaceDefaults(t *testing.T) {
	source := "type Settings = record\n    left: List<Int>\n    right: List<Int>\nlet shared = [1, 2]\nlet defaults = Settings(shared, shared)\nlet value = json.decode(\"{\\\"left\\\":[7]}\", defaults) try\nvalue.left[0] = 9\nprint(list.length(value.left))\nprint(value.right[0] try)\nprint(defaults.left[0] try)\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "1\n1\n1\n" {
		t.Fatal(out.String())
	}
}

func TestJSONCollectionRecordsRequireAllFields(t *testing.T) {
	source := "type Person = record\n    name: String\n    age: Int\nlet defaults: List<Person> = []\nlet result = json.decode(\"[{\\\"name\\\":\\\"Ada\\\"}]\", defaults) catch problem\n    print(error.code(problem))\n    print(error.detail(problem, \"path\"))\n    print(error.detail(problem, \"reason\"))\n    defaults\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "json-field\n/0/age\nmissing\n" {
		t.Fatal(out.String())
	}
}

// TestJSONRecordInListUsesTypeDefaults: a record inside a list, map, or
// Option uses the defaults its type declares (#488).
func TestJSONRecordInListUsesTypeDefaults(t *testing.T) {
	source := "type Item = record\n    id: Int = 0\n    note: String = \"\"\ntype State = record\n    items: List<Item> = []\nlet state = json.decode(\"{\\\"items\\\":[{\\\"id\\\":1}]}\", State()) try\nprint(state.items[0].id)\nprint(state.items[0].note)\nprint(json.encode(state) try)\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "1\n\n{\"items\":[{\"id\":1,\"note\":\"\"}]}\n" {
		t.Fatal(out.String())
	}
}

func TestJSONRecordInMapAndOptionUseTypeDefaults(t *testing.T) {
	source := "type Item = record\n    id: Int = 7\n    note: String = \"d\"\nlet by-name: Map<String, Item> = json.decode(\"{\\\"a\\\":{}}\", {}) try\nfor key, item in by-name\n    print(key)\n    print(item.id)\n    print(item.note)\ntype Held = record\n    item: Option<Item>\nlet held = json.decode(\"{\\\"item\\\":{}}\", Held(Option.None)) try\nmatch held.item\n    case Option.None\n        print(\"none\")\n    case Option.Some(item)\n        print(item.id)\n        print(item.note)\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "a\n7\nd\n7\nd\n" {
		t.Fatal(out.String())
	}
}

func TestJSONRecordInRecordInListUsesTypeDefaults(t *testing.T) {
	source := "type Inner = record\n    tag: String = \"t\"\ntype Mid = record\n    inner: Inner = Inner()\n    count: Int = 2\ntype State = record\n    mids: List<Mid> = []\nlet state = json.decode(\"{\\\"mids\\\":[{\\\"inner\\\":{}},{}]}\", State()) try\nprint(state.mids[0].inner.tag)\nprint(state.mids[0].count)\nprint(state.mids[1].inner.tag)\nprint(state.mids[1].count)\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "t\n2\nt\n2\n" {
		t.Fatal(out.String())
	}
}

func TestJSONTypeDefaultsEvaluateAfreshPerRecord(t *testing.T) {
	source := "type Item = record\n    tags: List<String> = [\"t\"]\ntype State = record\n    items: List<Item> = []\nlet state = json.decode(\"{\\\"items\\\":[{},{}]}\", State()) try\nstate.items[0].tags[0] = \"x\"\nprint(state.items[0].tags[0] try)\nprint(state.items[1].tags[0] try)\nprint(json.encode(state) try)\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "x\nt\n{\"items\":[{\"tags\":[\"x\"]},{\"tags\":[\"t\"]}]}\n" {
		t.Fatal(out.String())
	}
}

func TestJSONTypeDefaultsKeepRequiredAndStrictFields(t *testing.T) {
	source := "type Item = record\n    name: String\n    id: Int = 0\nlet defaults: List<Item> = []\nlet missing = json.decode(\"[{\\\"id\\\":1}]\", defaults) catch problem\n    print(error.code(problem))\n    print(error.detail(problem, \"path\"))\n    print(error.detail(problem, \"reason\"))\n    defaults\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "json-field\n/0/name\nmissing\n" {
		t.Fatal(out.String())
	}
	for i, tc := range []struct{ raw, code string }{
		{"[{\"name\":\"a\",\"extra\":true}]", "json-field"},
		{"[{\"name\":\"a\",\"id\":null}]", "json-type"},
		{"[{\"name\":\"a\",\"id\":\"1\"}]", "json-type"},
	} {
		src := "type Item = record\n    name: String\n    id: Int = 0\nlet defaults: List<Item> = []\nlet result = json.decode(\"" + strings.ReplaceAll(tc.raw, "\"", "\\\"") + "\", defaults) catch problem\n    print(error.code(problem))\n    defaults\n"
		out.Reset()
		if err := Run("test.zhex", src, strings.NewReader(""), &out); err != nil {
			t.Fatal(err)
		}
		if out.String() != tc.code+"\n" {
			t.Fatalf("case %d: %q", i, out.String())
		}
	}
}

func TestJSONDefaultsValueStillWinsOverTypeDefaults(t *testing.T) {
	source := "type Item = record\n    id: Int = 0\n    note: String = \"typed\"\ntype State = record\n    item: Item\nlet defaults = State(Item(9, \"given\"))\nlet state = json.decode(\"{}\", defaults) try\nprint(state.item.id)\nprint(state.item.note)\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "9\ngiven\n" {
		t.Fatal(out.String())
	}
}

func TestJSONIntegerBoundariesAndTokenForm(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want i128
		ok   bool
	}{{"-9223372036854775808", zhexrt.I64(-9223372036854775808), true}, {"9223372036854775807", zhexrt.I64(9223372036854775807), true}, {"9223372036854775808", zhexrt.Int{Lo: 9223372036854775808, Hi: 0}, true}, {"170141183460469231731687303715884105727", i128Max, true}, {"170141183460469231731687303715884105728", zhexrt.Int{}, false}, {"1.0", zhexrt.Int{}, false}, {"1e0", zhexrt.Int{}, false}, {"-0", zhexrt.I64(0), true}} {
		n, ok := exactJSONInt(tc.raw)
		if ok != tc.ok || ok && n != tc.want {
			t.Errorf("%s => %s %v", tc.raw, zhexrt.Str(n), ok)
		}
	}
}

func TestJSONDecodeUsesExpectedTypeForEmptyDefaults(t *testing.T) {
	source := "word load() -> List<Int>\n    json.decode(\"[1,2]\", []) try\nlet result = load() try\nprint(list.length(result))\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\n" {
		t.Fatal(out.String())
	}
}

func TestJSONWorksThroughInferredFlow(t *testing.T) {
	source := "type Settings = record\n    retries: Int\nword parse(raw: String) -> Settings\n    flow raw\n        json.decode(Settings(3)) try\nlet settings = parse(\"{}\") try\nprint(settings.retries)\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "3\n" {
		t.Fatal(out.String())
	}
}

func TestJSONRejectsAmbiguousNestedOption(t *testing.T) {
	source := "let value: Option<Option<Int>> = Option.Some(Option.None)\njson.encode(value) try\n"
	if _, err := Compile("test.zhex", source); err == nil {
		t.Fatal("accepted non-round-trippable nested Option")
	}
	source = "let value: Option<List<Option<Int>>> = Option.Some([Option.None])\njson.encode(value) try\n"
	if _, err := Compile("test.zhex", source); err != nil {
		t.Fatalf("rejected representable nested option: %v", err)
	}
}

func TestJSONRejectsLoneSurrogateEscapes(t *testing.T) {
	for _, raw := range []string{`"\ud800"`, `"\udc00"`, `"\ud800x"`} {
		v, err := decodeJSON(position{file: "test.zhex", line: 1, column: 1}, raw, value{text: ""}, &jsonSchema{typ: stringType, kind: "string"}, nil)
		if err != nil || v.asResult() == nil || v.asResult().err == nil || v.asResult().err.(*diagnostic).code != CodeJSONSyntax {
			t.Errorf("accepted malformed surrogate %q (err %v)", raw, err)
		}
	}
	v, err := decodeJSON(position{file: "test.zhex", line: 1, column: 1}, `"\ud83d\ude00"`, value{text: ""}, &jsonSchema{typ: stringType, kind: "string"}, nil)
	if err != nil || v.asResult().err != nil || v.asResult().value.text != "😀" {
		t.Fatalf("valid surrogate pair: %v %+v", err, v.asResult())
	}
}

func TestJSONOptionDoesNotConsumeWireNestingDepth(t *testing.T) {
	schema := &jsonSchema{typ: intType, kind: "int"}
	v := value{number: zhexrt.I64(7)}
	for i := 0; i < 130; i++ {
		schema = &jsonSchema{kind: "option", element: schema}
		v = choiceVal(&choiceValue{name: "Option.Some", variant: 1, fields: []value{v}})
		schema = &jsonSchema{kind: "record", fields: []jsonField{{name: "next", schema: schema}}}
		v = recordVal(&recordValue{fields: []value{v}})
	}
	pos := position{file: "test.zhex", line: 1, column: 1}
	encoded := encodeJSON(pos, v, schema)
	if encoded.asResult().err != nil {
		t.Fatalf("encode: %v", encoded.asResult().err)
	}
	decoded, err := decodeJSON(pos, encoded.asResult().value.text, v, schema, nil)
	if err != nil || decoded.asResult().err != nil {
		t.Fatalf("decode: %v", decoded.asResult().err)
	}
}

func jsonSyntaxCases(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "json-syntax-cases.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		raw, err := strconv.Unquote(line)
		if err != nil {
			t.Fatalf("case %q: %v", line, err)
		}
		cases = append(cases, raw)
	}
	return cases
}

// TestJSONSyntaxCases runs the malformed JSON documents shared by the
// interpreter, native, WASI, and browser differentials through both
// interpreter entry points: json.parse and typed json.decode.
func TestJSONSyntaxCases(t *testing.T) {
	pos := position{file: "test.zhex", line: 1, column: 1}
	schema := &jsonSchema{typ: intType, kind: "int"}
	for _, raw := range jsonSyntaxCases(t) {
		decoded, _ := decodeJSON(pos, raw, value{number: zhexrt.I64(0)}, schema, nil)
		for _, tc := range []struct {
			name string
			v    value
		}{
			{"parse", parseJSONTree(pos, raw)},
			{"decode", decoded},
		} {
			if tc.v.asResult() == nil || tc.v.asResult().err == nil {
				t.Errorf("%s(%q) parsed", tc.name, raw)
				continue
			}
			code := tc.v.asResult().err.(*diagnostic).code
			if code != CodeJSONSyntax && code != CodeJSONField {
				t.Errorf("%s(%q) code = %s", tc.name, raw, code)
			}
		}
	}
}

// TestJSONSyntaxCasesMatchScanner: the interpreter reports the shared
// scanner's message, path, and offset over the shared cases on every Go
// version. Duplicate keys, depth, size, and surrogate failures may answer
// first.
func TestJSONSyntaxCasesMatchScanner(t *testing.T) {
	pos := position{file: "test.zhex", line: 1, column: 1}
	schema := &jsonSchema{typ: intType, kind: "int"}
	for _, raw := range jsonSyntaxCases(t) {
		scan := zhexrt.ScanJSON(raw)
		if scan == nil {
			continue
		}
		wantMessage := fmt.Sprintf("%s at %q", scan.Message, scan.Path)
		wantOffset := strconv.FormatInt(scan.Offset, 10)
		decoded, _ := decodeJSON(pos, raw, value{number: zhexrt.I64(0)}, schema, nil)
		for _, tc := range []struct {
			name string
			v    value
		}{
			{"parse", parseJSONTree(pos, raw)},
			{"decode", decoded},
		} {
			if tc.v.asResult() == nil || tc.v.asResult().err == nil {
				continue
			}
			d := tc.v.asResult().err.(*diagnostic)
			if d.code != CodeJSONSyntax || strings.HasPrefix(d.message, "unpaired UTF-16 surrogate at ") {
				continue
			}
			if d.message != wantMessage || d.details["path"] != scan.Path || d.details["offset"] != wantOffset {
				t.Fatalf("%s(%q): message=%q path=%q offset=%q; scanner message=%q path=%q offset=%d",
					tc.name, raw, d.message, d.details["path"], d.details["offset"], scan.Message, scan.Path, scan.Offset)
			}
		}
	}
}

func TestAppendJSONStringMatchesMarshal(t *testing.T) {
	samples := []string{
		"",
		"plain ascii 123 !#$%()*+,-./:;=?@[]^_`{|}~",
		`with "quotes" and \backslash`,
		"html <tag> & </tag>",
		"controls \x00 \x08 \t \n \r \x1f",
		"unicode café 日本語 🚀",
		"separators \u2028 and \u2029",
	}
	for _, s := range samples {
		want, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		appendJSONString(&out, s)
		if out.String() != string(want) {
			t.Fatalf("appendJSONString(%q) = %q, want %q", s, out.String(), string(want))
		}
		out.Reset()
		if err := appendJSONValidString(&out, s, "", "string"); err != nil {
			t.Fatalf("appendJSONValidString(%q) failed: %v", s, err)
		}
		if out.String() != string(want) {
			t.Fatalf("appendJSONValidString(%q) = %q, want %q", s, out.String(), string(want))
		}
	}
	for _, bad := range []string{"\xff", "ok\x80", "\"escaped\"\xff"} {
		var out bytes.Buffer
		if err := appendJSONValidString(&out, bad, "/p", "string"); err == nil {
			t.Fatalf("appendJSONValidString(%q) accepted invalid UTF-8", bad)
		}
	}
}
