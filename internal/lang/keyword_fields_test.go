package lang

import (
	"sort"
	"strings"
	"testing"
)

// keywordFieldsSource names record fields by keywords every way a field can
// be written and read (#397).
const keywordFieldsSource = `type Message = record
    type: String
    match: Int
    if: Bool = true

type Wrap = record
    use: Message
    pass: List<Message>

const fixed = Message(type: "c", match: 3)

word tag(m: Message) -> String
    m.type

word pair(size: (type: String, for: Int)) -> (type: String, for: Int)
    size

let m = Message(match: 1, type: "text")
print(m.type)
print(m.match + 1)
print(m.if)
print(tag(Message("p", 2, false)))
print(fixed.type)
let w = Wrap(use: m, pass: [m, fixed])
print(w.use.type)
print(w.pass[1].type)
print(w.pass[1].match - 1)
let both = pair((type: "x", for: 2))
print(both)
print(both.for)
let (type: kind, for: count) = both
print(kind + count)
print((word: 1, let: 2).let)
let many: List<(type: String, return: Int)> = [(return: 1, type: "a")]
print(many[0].return)
let decoded = json.decode("{\"type\":\"j\",\"match\":7,\"if\":false}", m) try
print(decoded.type)
print(json.encode(decoded) try)
let xml = xml.decode("<m type=\"x\" match=\"9\"/>", m) try
print(xml.type)
print(json.encode([m]) try)
check.equal(m.type, "text")
`

const keywordFieldsWant = "text\n2\ntrue\np\nc\ntext\nc\n2\n(for: 2, type: \"x\")\n2\nx2\n2\n1\nj\n{\"type\":\"j\",\"match\":7,\"if\":false}\nx\n[{\"type\":\"text\",\"match\":1,\"if\":true}]\n"

func TestKeywordFieldNames(t *testing.T) {
	if got := runTree(t, keywordFieldsSource); got != keywordFieldsWant {
		t.Fatalf("got %q, want %q", got, keywordFieldsWant)
	}
}

// Every keyword may name a field.
func TestEveryKeywordNamesAField(t *testing.T) {
	keywords := Keywords()
	sort.Strings(keywords)
	var declare, build, read strings.Builder
	declare.WriteString("type All = record\n")
	for i, kw := range keywords {
		if !Reserved(kw) {
			t.Fatalf("%q is listed but not reserved", kw)
		}
		declare.WriteString("    " + kw + ": Int\n")
		if i > 0 {
			build.WriteString(", ")
		}
		build.WriteString(kw + ": 1")
		read.WriteString("print(a." + kw + " + b." + kw + ")\n")
	}
	source := declare.String() + "let a = All(" + build.String() + ")\nlet b = (" + build.String() + ")\n" + read.String()
	if got, want := runTree(t, source), strings.Repeat("2\n", len(keywords)); got != want {
		t.Fatalf("got %q", got)
	}
}

func TestKeywordsStayReservedElsewhere(t *testing.T) {
	for _, source := range []string{
		"word type()\n    pass\n",
		"word f(type: Int)\n    pass\n",
		"let type = 1\n",
		"var match = 1\n",
		"const if = 1\n",
		"type use = record\n    a: Int\n",
		"use type\n",
		"type C = choice\n    type\n",
		"type C = choice\n    A(type: Int)\n",
		"let (a: type, b: c) = (a: 1, b: 2)\n",
		"for type in [1]\n    pass\n",
	} {
		_, err := parse("test.zhex", source)
		if err == nil || !strings.Contains(err.Error(), "expected a name, found keyword") {
			t.Errorf("%q: got %v", source, err)
		}
	}
}

func TestBareKeywordDestructuringHintsTheRename(t *testing.T) {
	for source, want := range map[string]string{
		"let (type, b) = (type: 1, b: 2)\n":   "bind the field to another name, as in let (type: newName, ...) = value",
		"let (a, match) = (a: 1, match: 2)\n": "bind the field to another name, as in let (match: newName, ...) = value",
	} {
		_, err := parse("test.zhex", source)
		if err == nil || !strings.Contains(err.Error(), "expected a name, found keyword") {
			t.Fatalf("%q: got %v", source, err)
		}
		if got := annotate(err, source).Error(); !strings.Contains(got, "hint: "+want) {
			t.Errorf("%q: got %s", source, got)
		}
	}
}

func TestFormatKeywordFields(t *testing.T) {
	source := `type  M = record
    type :String
    if:Bool=true

word f(xs: List<(type: String, match: Int)>) -> (for: Int, in: Int)
    let (type:kind, match:n) = xs[0]
    let m=M(type :"a",if:false)
    let less = m.type<"b"
    let negative = (not:-1, and:- 2)
    print(xs[0].type)
    (for: n-1, in: n)
`
	want := `type M = record
    type: String
    if: Bool = true

word f(xs: List<(type: String, match: Int)>) -> (for: Int, in: Int)
    let (type: kind, match: n) = xs[0]
    let m = M(type: "a", if: false)
    let less = m.type < "b"
    let negative = (not: -1, and: -2)
    print(xs[0].type)
    (for: n - 1, in: n)
`
	got, err := Format("test.zhex", source)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("got:\n%s", got)
	}
}

// The editor services treat a keyword field as any other field.
func TestInspectKeywordFields(t *testing.T) {
	source := `type Message = record
    type: String
    match: Int

word f(message: Message) -> String
    let size = (for: 1, in: 2)
    print(size.for)
    message.type
`
	info, err := Inspect("main.zhex", source, nil)
	if err != nil {
		t.Fatal(err)
	}
	for prefix, want := range map[string]string{"message.": "match,type", "message.ty": "type", "size.": "for,in"} {
		var labels []string
		for _, item := range info.CompletionsAt(8, 5, prefix) {
			labels = append(labels, item.Label)
		}
		if got := strings.Join(labels, ","); got != want {
			t.Errorf("%q: completions %q, want %q", prefix, got, want)
		}
	}
	if h, ok := info.HoverAt(8, 14); !ok || !strings.Contains(h.Contents, "String") {
		t.Errorf("hover on message.type: %v %q", ok, h.Contents)
	}
}
