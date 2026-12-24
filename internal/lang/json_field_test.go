package lang

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
)

const jsonFieldSample = `let reply = json.parse("{\"name\":\"Ada\",\"age\":36,\"ok\":true,\"none\":null,\"ratio\":1.5,\"tags\":[\"a\",\"b\"],\"message\":{\"content\":\"hi\"},\"héllo wörld\":\"u\"}") try
`

// TestJSONFieldWordsReadOneMember (#397): each typed word answers the member
// as its own type, and json.field answers it as Option<Json>.
func TestJSONFieldWordsReadOneMember(t *testing.T) {
	source := jsonFieldSample + `print(json.text(reply, "name") try)
print(json.int(reply, "age") try)
print(json.bool(reply, "ok") try)
print(json.text(json.object(reply, "message") try, "content") try)
print(json.text(reply, "héllo wörld") try)
for tag in json.list(reply, "tags") try
    print(json.encode(tag) try)
let name = json.text(reply, "missing") catch "nobody"
print(name)
let content = flow reply
    json.object "message" try
    json.text "content" try
print(content)
let again = flow reply
with json
    text "name" try
print(again)
for key in ["none", "age", "absent"]
    match json.field(reply, key)
        case Option.Some(value)
            print(key + " " + (json.encode(value) try))
        case Option.None
            print(key + " is absent")
match json.field(Json.List([Json.Null]), "name")
    case Option.Some(value)
        print("some")
    case Option.None
        print("no member of a list")
let read = json.text _, "name"
print(read(reply) try)
let pick = json.field reply, _
match pick("ok")
    case Option.Some(value)
        print(json.encode(value) try)
    case Option.None
        print("none")
`
	want := "Ada\n36\ntrue\nhi\nu\n\"a\"\n\"b\"\nnobody\nhi\nAda\nnone null\nage 36\nabsent is absent\nno member of a list\nAda\ntrue\n"
	if got := runTree(t, source); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// TestJSONListDoesNotChangeTheTree: the returned list is the caller's; the
// values inside it are still the tree's own.
func TestJSONListDoesNotChangeTheTree(t *testing.T) {
	source := `let doc = json.parse("{\"xs\":[1,{\"a\":1}]}") try
var xs = json.list(doc, "xs") try
list.append(xs, Json.Null)
xs[0] = Json.Bool(true)
print(json.encode(doc) try)
match xs[1]
    case Json.Object(fields)
        map.put(fields, "b", Json.Null)
    case _
        print("no")
print(json.encode(doc) try)
`
	want := "{\"xs\":[1,{\"a\":1}]}\n{\"xs\":[1,{\"a\":1,\"b\":null}]}\n"
	if got := runTree(t, source); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// jsonFieldFailures pins code, details, and message for every failure; the
// member's value never appears.
var jsonFieldFailures = []struct{ name, call, doc, want string }{
	{"missing", `json.text(doc, "name")`, `{}`, "json-field|json.text|missing|name|missing JSON field \"name\""},
	{"number-for-string", `json.text(doc, "name")`, `{"name":12345}`, "json-field|json.text|wrong-type|name|JSON field \"name\" is a number, not a string"},
	{"null-for-string", `json.text(doc, "name")`, `{"name":null}`, "json-field|json.text|wrong-type|name|JSON field \"name\" is null, not a string"},
	{"string-for-bool", `json.bool(doc, "ok")`, `{"ok":"secret"}`, "json-field|json.bool|wrong-type|ok|JSON field \"ok\" is a string, not a boolean"},
	{"bool-for-list", `json.list(doc, "xs")`, `{"xs":true}`, "json-field|json.list|wrong-type|xs|JSON field \"xs\" is a boolean, not a list"},
	{"list-for-object", `json.object(doc, "m")`, `{"m":[]}`, "json-field|json.object|wrong-type|m|JSON field \"m\" is a list, not an object"},
	{"object-for-int", `json.int(doc, "n")`, `{"n":{}}`, "json-field|json.int|wrong-type|n|JSON field \"n\" is an object, not an integer in Int range"},
	{"fraction", `json.int(doc, "n")`, `{"n":1.5}`, "json-field|json.int|wrong-type|n|JSON field \"n\" is a number, not an integer in Int range"},
	{"integral-fraction", `json.int(doc, "n")`, `{"n":2.0}`, "json-field|json.int|wrong-type|n|JSON field \"n\" is a number, not an integer in Int range"},
	{"exponent", `json.int(doc, "n")`, `{"n":1e2}`, "json-field|json.int|wrong-type|n|JSON field \"n\" is a number, not an integer in Int range"},
	{"too-big", `json.int(doc, "n")`, `{"n":170141183460469231731687303715884105728}`, "json-field|json.int|wrong-type|n|JSON field \"n\" is a number, not an integer in Int range"},
	{"not-an-object", `json.text(doc, "name")`, `["secret"]`, "json-field|json.text|wrong-type|name|cannot read JSON field \"name\": the value is a list, not an object"},
	{"null-document", `json.int(doc, "n")`, `null`, "json-field|json.int|wrong-type|n|cannot read JSON field \"n\": the value is null, not an object"},
	{"quoted-name", `json.text(doc, "a \"b\"\né")`, `{}`, "json-field|json.text|missing|a \"b\"\né|missing JSON field \"a \\\"b\\\"\\né\""},
}

func TestJSONFieldFailures(t *testing.T) {
	for _, tc := range jsonFieldFailures {
		t.Run(tc.name, func(t *testing.T) {
			// every arm needs the word's own type; print from the handler and leave
			source := "let doc = json.parse(" + strconv.Quote(tc.doc) + ") try\n" +
				"word report(problem: Error)\n    print(error.code(problem) + \"|\" + error.operation(problem) + \"|\" + error.detail(problem, \"reason\") + \"|\" + error.detail(problem, \"field\") + \"|\" + error.message(problem))\n" +
				"word attempt(doc: Json)\n    " + tc.call + " try\n    pass\n" +
				"attempt(doc) catch problem\n    report(problem)\n"
			if got := runTree(t, source); got != tc.want+"\n" {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// Duplicate keys never reach a field word: json.parse refuses the document.
func TestJSONFieldDuplicateKeysAreRefusedByParse(t *testing.T) {
	source := `word name() -> Result<String, Error>
    let doc = json.parse("{\"a\":\"1\",\"a\":\"2\"}") try
    ok(json.text(doc, "a") try)
let got = name() catch problem
    error.detail(problem, "reason")
print(got)
`
	if got := runTree(t, source); got != "duplicate\n" {
		t.Fatalf("got %q", got)
	}
}

// A hand-built number must be a JSON integer literal to read as an Int.
func TestJSONIntRefusesMalformedLiterals(t *testing.T) {
	source := `for literal in ["007", "+5", " 5", "", "-", "abc", "0x10", "1_000", "-0", "-12"]
    var fields: Map<String, Json> = {}
    map.put(fields, "n", Json.Number(literal))
    let n = json.int(Json.Object(fields), "n") catch -1
    print(n)
`
	if got := runTree(t, source); got != "-1\n-1\n-1\n-1\n-1\n-1\n-1\n-1\n0\n-12\n" {
		t.Fatalf("got %q", got)
	}
}

func TestJSONFieldArgumentTypes(t *testing.T) {
	for source, want := range map[string]string{
		`print(json.text("x", "name") try)`:                                   "argument 1 of json.text",
		"let d = json.parse(\"{}\") try\nprint(json.int(d, 1) try)":           "argument 2 of json.int",
		"let d = json.parse(\"{}\") try\nprint(json.field(d))":                "json.field",
		"let d = json.parse(\"{}\") try\nlet n: String = json.text(d, \"a\")": "Result",
	} {
		var out bytes.Buffer
		err := Run("test.zhex", source, strings.NewReader(""), &out)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", source, err, want)
		}
	}
}

// A step's last literal hands its try to the step, on a line or a block, and
// the word around it infers its Result.
func TestJSONFieldFlowSteps(t *testing.T) {
	source := `word content(reply: Json)
    flow reply
        json.object "message" try
        json.text "content" try

word piped(reply: Json)
    reply |> json.object "message" try |> json.text "content" try

let reply = json.parse("{\"message\":{\"content\":\"hi\"}}") try
print(content(reply) try)
print(piped(reply) try)
print(content(Json.Null) catch "none")
`
	if got := runTree(t, source); got != "hi\nhi\nnone\n" {
		t.Fatalf("got %q", got)
	}
}

// A boolean is a fallback, not an error binding's name: json.bool's usual
// default reads as written.
func TestCatchABooleanFallback(t *testing.T) {
	source := `word flag(doc: Json) -> Bool
    json.bool(doc, "on") catch false

let doc = json.parse("{}") try
print(flag(doc))
let on = json.bool(doc, "on") catch true
print(on)
print((json.bool(doc, "on") catch true) and on)
`
	if got := runTree(t, source); got != "false\ntrue\ntrue\n" {
		t.Fatalf("got %q", got)
	}
}
