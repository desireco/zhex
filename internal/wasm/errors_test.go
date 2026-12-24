package wasm

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zhex/internal/lang"
)

// errorShow prints everything a program can read off an Error: the fields,
// and each detail key any failure carries (#378).
const errorShow = `word show(e: Error) -> Unit
    var out = error.code(e) + " | " + error.message(e) + " | " + error.operation(e) + " | " + error.file(e) + ":" + error.line(e) + ":" + error.column(e)
    for key in ["path", "target", "reason", "phase", "expected", "actual", "offset", "line", "column", "index", "length", "line-count", "field"]
        let v = error.detail(e, key)
        if v != ""
            out = out + " | " + key + "=" + v
    print(out)
    match error.cause(e)
        case Option.Some(cause)
            show(cause)
        case Option.None
            pass

`

// zhexString quotes text as a Zhex string literal.
func zhexString(text string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`).Replace(text) + `"`
}

// errorRoot seeds the files the failing file words meet.
func errorRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range map[string]string{
		"ok.txt": "one\n", "other.txt": "two\n", "latin1.txt": "caf\xe9\n", "bad.env": "FINE=1\nnot an assignment\n", "dir/inner.txt": "x",
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// assertSameErrors runs source interpreted and compiled under both skins,
// each in its own seeded folder, and returns the interpreter's output.
func assertSameErrors(t *testing.T, source, stdin string) string {
	t.Helper()
	return assertSameModuleErrors(t, source, stdin, nil)
}

func assertSameModuleErrors(t *testing.T, source, stdin string, resolve func(string) (lang.ModuleSource, bool)) string {
	t.Helper()
	requireTool(t, "wasm-tools")
	wasmDir := t.TempDir()
	modules := map[lang.WatSkin]string{}
	for _, skin := range []lang.WatSkin{lang.WatSkinBrowser, lang.WatSkinWASI} {
		out := filepath.Join(wasmDir, map[lang.WatSkin]string{lang.WatSkinBrowser: "browser.wasm", lang.WatSkinWASI: "wasi.wasm"}[skin])
		if err := Compile("errors.zhex", source, out, resolve, skin); err != nil {
			t.Fatal(err)
		}
		modules[skin] = out
	}
	stdinPath := filepath.Join(wasmDir, "stdin")
	if err := os.WriteFile(stdinPath, []byte(stdin), 0o600); err != nil {
		t.Fatal(err)
	}

	var interpreted bytes.Buffer
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(errorRoot(t)); err != nil {
		t.Fatal(err)
	}
	failure := runProgram(source, stdin, resolve, &interpreted)
	if err := os.Chdir(previous); err != nil {
		t.Fatal(err)
	}
	if failure != nil {
		t.Fatalf("interpreter: %v", failure)
	}
	// The one place the targets differ by design: compiled Int is 64 bits.
	want := strings.ReplaceAll(interpreted.String(), "signed 128-bit", "signed 64-bit")
	compare := func(out string) string { return out }
	if olderJSONDecoder() {
		compare = withoutJSONSyntax
	}

	for skin, module := range modules {
		var stdout, stderr string
		var code int
		if skin == lang.WatSkinBrowser {
			stdout, stderr, code = runNode(t, module, "--root", errorRoot(t), "--stdin", stdinPath)
		} else {
			stdout, stderr, code = runWasmtime(t, module, errorRoot(t), stdinPath, nil)
		}
		if code != 0 || stderr != "" {
			t.Errorf("skin %v: code=%d stderr=%q", skin, code, stderr)
		}
		if compare(stdout) != compare(want) {
			t.Errorf("skin %v differs:\n%s", skin, lineDiff(compare(want), compare(stdout)))
		}
	}
	return want
}

// olderJSONDecoder reports whether this toolchain's encoding/json predates the
// Go 1.27 decoder, whose syntax messages and offsets the compiled parser
// follows. The floor toolchain's interpreter words them differently.
func olderJSONDecoder() bool {
	decoder := json.NewDecoder(strings.NewReader("["))
	if _, err := decoder.Token(); err != nil {
		return false
	}
	_, err := decoder.Token()
	return errors.Is(err, io.EOF)
}

func withoutJSONSyntax(out string) string {
	var kept []string
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, "json-syntax | ") {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

func lineDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	var out strings.Builder
	shown := 0
	for i := 0; i < max(len(w), len(g)) && shown < 25; i++ {
		var a, b string
		if i < len(w) {
			a = w[i]
		}
		if i < len(g) {
			b = g[i]
		}
		if a != b {
			out.WriteString("interpreted: " + a + "\ncompiled:    " + b + "\n")
			shown++
		}
	}
	return out.String()
}

// builtinFailures triggers every built-in failure compiled WebAssembly can
// produce, short of those that need millions of values.
const builtinFailures = `type Server = record
    host: String
    port: Int
    tls: Option<Bool>

type Fleet = record
    servers: List<Server>
    weights: Map<String, Int>

` + errorShow + `word line(prompt: String) -> Unit
    let text = read-line(prompt) catch e
        show(e)
        ""
    print(text)

word number(raw: String) -> Unit
    let n = text.to-int(raw) catch e
        show(e)
        0

word duration-of(raw: String) -> Unit
    let d = duration.parse(raw) catch e
        show(e)
        duration.new(0)

word read(path: String) -> Unit
    let text = file.read(path) catch e
        show(e)
        ""

word opened(path: String) -> Unit
    match file-handle(path)
        case Option.Some(f)
            file.close(f)
        case Option.None
            pass

word file-handle(path: String) -> Option<File>
    let f = file.open(path) catch e
        show(e)
        return Option.None
    Option.Some(f)

word lines-of(path: String, closed: Bool) -> Unit
    let f = file.open(path) try
    if closed
        file.close(f)
    var more = true
    while more
        let next = file.read-line(f) catch e
            show(e)
            Option.None
        match next
            case Option.Some(text)
                print(text)
            case Option.None
                more = false
    file.close(f)

word write(path: String) -> Unit
    file.write("x", path) catch e
        show(e)
    file.write("x", path, true) catch e
        show(e)
    file.write-bytes(bytes.from-utf8("x"), path) catch e
        show(e)

word listed(path: String) -> Unit
    let names = file.list(path) catch e
        show(e)
        list.new()

word sized(path: String) -> Unit
    let n = file.size(path) catch e
        show(e)
        0

word folder(path: String, parents: Bool) -> Unit
    file.make-folder(path, parents) catch e
        show(e)

word removed(path: String) -> Unit
    file.delete(path) catch e
        show(e)

word moved(from: String, to: String, overwrite: Bool) -> Unit
    file.move(from, to, overwrite) catch e
        show(e)

word loaded(path: String) -> Unit
    env.load(path) catch e
        show(e)

word index(at: Int) -> Unit
    let numbers = [1, 2]
    let flags = [true]
    let names = ["a"]
    let n = numbers[at] catch e
        show(e)
        0
    let b = flags[at] catch e
        show(e)
        false
    let s = names[at] catch e
        show(e)
        ""

word byte-at(at: Int) -> Unit
    let data = bytes.from-utf8("ab")
    let x = bytes.at(data, at) catch e
        show(e)
        0
    let y = data[at] catch e
        show(e)
        0

word bytes-of(values: List<Int>) -> Unit
    let data = bytes.from-list(values) catch e
        show(e)
        bytes.empty()

word too-many-bytes() -> Unit
    var chunk = bytes.from-utf8("x")
    for i in range(0, 20)
        chunk = bytes.concat([chunk, chunk])
    var chunks = [chunk]
    for i in range(0, 64)
        list.append(chunks, chunk)
    let all = bytes.concat(chunks) catch e
        show(e)
        bytes.empty()
    let one = buffer.new()
    for i in range(0, 64)
        buffer.append-bytes(one, chunk)
    buffer.set-line(one, 0, "y") catch e
        print("unexpected")
        one
    buffer.clear(one)
    for i in range(0, 63)
        buffer.append-bytes(one, chunk)
    buffer.add-line(one, "")
    let grown = buffer.set-line(one, 1, bytes.to-utf8-lossy(bytes.concat([chunk, chunk]))) catch e
        show(e)
        one

word utf8() -> Unit
    let raw = bytes.slice(bytes.from-utf8("é"), 0, 1)
    let text = bytes.to-utf8(raw) catch e
        show(e)
        ""
    let b = buffer.new()
    buffer.append-bytes(b, raw)
    let t = buffer.to-text(b) catch e
        show(e)
        ""
    let l = buffer.line(b, 0) catch e
        show(e)
        ""
    let w = buffer.set-line(b, 0, "x") catch e
        show(e)
        b

word ranged(at: Int) -> Unit
    let b = buffer.new()
    buffer.add-line(b, "only")
    let l = buffer.line(b, at) catch e
        show(e)
        ""
    let w = buffer.set-line(b, at, "x") catch e
        show(e)
        b

word parse(raw: String) -> Unit
    let tree = json.parse(raw) catch e
        show(e)
        Json.Null

word decode(raw: String) -> Unit
    let fleet = json.decode(raw, Fleet(servers: [], weights: {})) catch e
        show(e)
        Fleet(servers: [], weights: {})

word decode-server(raw: String) -> Unit
    let server = json.decode(raw, Server("h", 80, Option.None)) catch e
        show(e)
        Server("h", 80, Option.None)

word encode(tree: Json) -> Unit
    let text = json.encode(tree) catch e
        show(e)
        ""

word fields(raw: String) -> Unit
    let tree = json.parse(raw) catch e
        show(e)
        Json.Null
    let a = json.text(tree, "a") catch e
        show(e)
        ""
    let b = json.int(tree, "a") catch e
        show(e)
        0
    let c = json.bool(tree, "b") catch e
        show(e)
        false
    let d = json.list(tree, "a") catch e
        show(e)
        list.new()
    let f = json.object(tree, "a") catch e
        show(e)
        Json.Null

word xml(raw: String) -> Unit
    let server = xml.decode(raw, Server("h", 80, Option.None)) catch e
        show(e)
        Server("h", 80, Option.None)

word xml-fleet(raw: String) -> Unit
    let fleet = xml.decode(raw, Fleet(servers: [], weights: {})) catch e
        show(e)
        Fleet(servers: [], weights: {})

word deep(open: String, close: String, xml-too: Bool) -> Unit
    var head = ""
    var tail = ""
    for i in range(0, 300)
        head = head + open
        tail = tail + close
    if xml-too
        xml(head + tail)
    else
        parse(head + tail)
        decode(head + tail)

line("")
line("")
number("x1")
number("é\"")
duration-of("")
duration-of("5 parsecs")
read("absent.txt")
read("latin1.txt")
read("dir")
opened("absent.txt")
lines-of("ok.txt", true) catch e
    show(e)
lines-of("latin1.txt", false) catch e
    show(e)
write("absent/x.txt")
write("dir")
listed("absent")
listed("ok.txt")
sized("absent")
folder("dir", false)
folder("absent/deeper", false)
folder("ok.txt/under", true)
removed("absent")
removed("dir")
moved("absent", "elsewhere", false)
moved("ok.txt", "other.txt", false)
moved("ok.txt", "dir", true)
moved("ok.txt", "absent/ok.txt", false)
loaded("absent.env")
loaded("dir")
loaded("bad.env")
index(2)
index(-3)
byte-at(2)
byte-at(-3)
bytes-of([1, 256])
bytes-of([-1])
too-many-bytes()
utf8()
ranged(1)
ranged(-2)
fields("[1]")
fields("{}")
fields("{\"a\": 1, \"b\": 2}")
fields("{\"a\": \"t\", \"b\": null}")
decode("{")
decode("[]")
decode("{\"servers\": 1, \"weights\": {}}")
decode("{\"servers\": [], \"weights\": []}")
decode("{\"servers\": [], \"weights\": {\"a/b~\": \"x\"}}")
decode("{\"servers\": [], \"weights\": {\"a\": 1.5}}")
decode("{\"servers\": [{\"host\": 1}], \"weights\": {}}")
decode("{\"servers\": [{\"host\": \"h\", \"port\": true}], \"weights\": {}}")
decode("{\"servers\": [{\"host\": \"h\", \"tls\": \"yes\"}], \"weights\": {}}")
decode("{\"servers\": [{\"port\": 1, \"extra\": 1}], \"weights\": {}}")
decode("{\"servers\": [{}], \"weights\": {}}")
decode("{\"servers\": [null], \"weights\": {}}")
decode-server("{\"host\": null}")
decode-server("{} x")
encode(Json.Number("01"))
encode(Json.List([Json.Number("1e")]))
deep("[", "]", false)
xml("")
xml("<a>")
xml("<a></b>")
xml("<a>\n  <host>h</host>\n  <é></a>")
xml("<a x=1></a>")
xml("<a><!-- -- --></a>")
xml("<!DOCTYPE a>")
xml("<?xml version=\"2.0\"?><a/>")
xml("<?xml encoding=\"latin1\"?><a/>")
xml("<a/><?pi ?>")
xml("<a/><b/>")
xml("<p:a/>")
xml("<a p:x=\"1\"/>")
xml("<a xmlns=\"u\"/>")
xml("<a>&nope;</a>")
xml("<a>é</a ></a>")
xml("<a><host>h</host><port>x</port></a>")
xml("<a><host>h</host><port>99999999999999999999999999999999999999999</port></a>")
xml("<a><host>h</host><tls>maybe</tls></a>")
xml("<a><host><b/></host></a>")
xml("<a><host x=\"1\">h</host></a>")
xml("<a nope=\"1\"/>")
xml("<a><nope/></a>")
xml("<a host=\"h\"><host>h</host></a>")
xml("<a><host>h</host><host>h</host></a>")
xml("<a>text<host>h</host></a>")
xml("<a/>")
xml-fleet("<f><servers x=\"1\"/></f>")
xml-fleet("<f><weights><a>1</a><a>2</a></weights></f>")
xml-fleet("<f><weights x=\"1\"/></f>")
xml-fleet("<f><weights>t<a>1</a></weights></f>")
xml-fleet("<f>t</f>")
deep("<a>", "</a>", true)
`

// jsonSyntax are the malformed documents whose offsets and messages follow
// Go 1.27's decoder.
var jsonSyntax = []string{
	``, `  `, `{`, `[`, `[1`, `[1,`, `[1,]`, `[,]`, `[1,,2]`, `[1}`, `[}`, `[01]`, `[1.5.]`, `{]`,
	`{"a"`, `{"a" `, `{"a":`, `{"a": `, `{"a":1`, `{"a":1,`, `{"a":1,}`, `{a:1}`, `{"a" 1}`, `{"a"::1}`, `{"a":1]`, `{"a":1 "b":2}`,
	`{,}`, `{1:2}`, `{true:1}`, `{tru`, `{"a":1,true}`, `{"a":1,1}`, `{"a":1,[`, `{[`, `{{`, `{x`, `{"a":1,x`, `{"`, `{"a":1,"b`,
	`[1 2]`, `["é" é]`, `tru`, `trux`, `  nulx`, `[  nulx]`, `nul `, `[tru`, `[1,tru`, `{"a":tru`, `{"a":{"b":tru`, `[[],tru`,
	`"abc`, `["abc`, `[1,"a`, `{"a":"x`, `"é`, `["é", "x\q"]`, `"\u12"`, `"\u12zz"`, `"\uzz`, `"\u`, `"\u1`, `["\u12`, `"a\`, "\"a\x01\"",
	`01`, `-`, `-x`, `[-`, `1.`, `[1.`, `[1.]`, `{"é": 1.}`, `1.x`, `1e`, `1ex`, `x`, ` é`, `é`, `[x]`, `{"a":x}`, `]`, `}`, `,`, `:`,
	`[1,x`, `[1,]x`, `[[`, `[{`, `[{},`, `{"a":{`, `{"a":[1,`, `{"a":[],`, `[ `, `{ `, `[1 ,`,
	`1 2`, `-01`, `1 [1]`, `{} x`, `{}}`, `[] ]`, `1 x`, `[1]é`, `{} ,`, `{} :`, `{} "ab`, `{} tru`, `{} true`, `{} {`, `{} [x`, `[] -`, `[] -x`,
	`{"a":}`, `{"a": }`, `{"a":]`, `{"a": ]`, `[{"a":}]`, `{"a":1,"b":}`, `{"a":,}`,
	`{} 12.5`, `{} "é"`, `{} "a\q"`, `{} nulx`, `2 {}`, `"a" "`,
	`"\ud800"`, `"é\udc00"`, `"\ud800x"`, `{"é":1,"é":2}`,
}

// TestDifferentialBuiltinErrors: every Error a built-in hands a compiled
// program reads the same as the interpreter's, on both skins.
func TestDifferentialBuiltinErrors(t *testing.T) {
	var syntax strings.Builder
	syntax.WriteString(builtinFailures)
	for _, raw := range jsonSyntax {
		syntax.WriteString("parse(" + zhexString(raw) + ")\n")
	}
	out := assertSameErrors(t, syntax.String(), "caf\xe9\n")

	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		code, _, _ := strings.Cut(line, " | ")
		seen[code] = true
	}
	// Past a million values, or a host read that breaks midway.
	unreached := map[string]bool{"collection-limit": true}
	for _, code := range lang.CompiledErrorCodes() {
		if !seen[code] && !unreached[code] {
			t.Errorf("no fixture produces %s", code)
		}
	}
}

// userErrors builds, stores, moves, and reads errors the ways a program can.
const userErrors = `type Failure = record
    problem: Error
    note: String

type Outcome = choice
    Good(n: Int)
    Bad(problem: Error)

` + errorShow + `word config() -> Error
    var details: Map<String, String> = {"reason": "missing", "path": "a.json"}
    let made = error.new("config-missing", "no config", details)
    map.put(details, "path", "changed")
    map.put(details, "field", "added later")
    made

word wrapped() -> Error
    error.wrap("app-start", "cannot start", config(), {"field": "outer"})

word failing(n: Int) -> Result<Int, Error>
    if n > 0
        return ok(n)
    err(error.new("low", "too low: " + n))

word through(n: Int) -> Int
    failing(n) try

word parsed(raw: String) -> Int
    text.to-int(raw) try

word rewrapped(raw: String) -> Result<Int, Error>
    let n = parsed(raw) catch e
        return err(error.wrap("bad-input", "input was bad", e))
    ok(n)

word report(r: Int)
    print(r)

word cleanup()
    defer text.to-int("in-defer") catch e
        show(e)
        0
    defer bytes.at(bytes.empty(), 3) catch e
        show(e)
        0
    let convert = text.to-int _
    defer convert("deferred-partial") catch e
        show(e)
        0
    defer failing(0) catch e
        show(e)
        0
    print("body")

word apply(f: (String) -> Result<Int, Error>, raw: String)
    let n = f(raw) catch e
        show(e)
        0

word make-with(f: (String) -> Error, message: String) -> Error
    f(message)

show(config())
show(wrapped())
show(error.wrap("third", "three deep", wrapped()))
show(error.new("bare", "no details"))
show(error.new("", ""))

let kept = Failure(config(), "n")
show(kept.problem)
let many = [config(), wrapped()]
for one in many
    show(one)
let table: Map<String, Error> = {"a": error.new("in-map", "m")}
for name, one in table
    print(name)
    show(one)
match Outcome.Bad(wrapped())
    case Outcome.Good(n)
        print(n)
    case Outcome.Bad(problem)
        show(problem)
let maybe = Option.Some(config())
match maybe
    case Option.Some(problem)
        show(problem)
    case Option.None
        pass
match error.cause(config())
    case Option.Some(cause)
        show(cause)
    case Option.None
        print("no cause")

let low = through(0) catch e
    show(e)
    1
report(low)
let bad = rewrapped("zz") catch e
    show(e)
    2
report(bad)
cleanup()

let convert = text.to-int _
apply(convert, "first")
apply(convert, "second")
let held = convert("direct") catch e
    show(e)
    0
let re = convert(_)
apply(re, "again")

let build = error.new("made", _)
show(build("by partial"))
show(make-with(build, "passed along"))
let wrap = error.wrap("outer", "o", _)
show(wrap(config()))
let code = error.code _
print(code(config()))
let line-of = error.line _
print(line-of(config()))
let detail = error.detail(_, "path")
print(detail(config()))

let results = list.try-map(["1", "x"], text.to-int(_)) catch e
    show(e)
    list.new()
for made in list.map(["p", "q"], error.new("mapped", _))
    show(made)
for note in [error.message(problem) + "@" + error.column(problem) for problem in [config(), wrapped()]]
    print(note)
let codes = [config()] |> list.map error.code(_)
print(text.join(codes, ","))
word flowed() -> Int
    flow "flowed"
        text.to-int try

let after = flowed() catch e
    show(e)
    0
let message = flow config()
    error.message
print(message)
`

// TestDifferentialUserErrors: error.new, error.wrap, and every reader.
func TestDifferentialUserErrors(t *testing.T) {
	assertSameErrors(t, userErrors, "")
}

// TestDifferentialModuleErrors: a failure inside an imported module is placed
// in that module's file. No shipped standard module that can fail compiles
// yet, so a sibling module stands in: both take their positions from the
// declaring file.
func TestDifferentialModuleErrors(t *testing.T) {
	modules := map[string]lang.ModuleSource{"checks": {Path: "checks.zhex", Source: `word number(raw: String) -> Int
    text.to-int(raw) try

word refuse() -> Error
    error.new("refused", "no")
`}}
	out := assertSameModuleErrors(t, "use checks\n\n"+errorShow+`let n = checks.number("x") catch e
    show(e)
    0
show(checks.refuse())
`, "", func(name string) (lang.ModuleSource, bool) {
		module, ok := modules[name]
		return module, ok
	})
	if strings.Count(out, "checks.zhex:") != 2 {
		t.Errorf("the failures are not placed in the module:\n%s", out)
	}
}

// TestCompiledUnplacedErrors: a program that reads no operation or position
// is not stamped, and its errors still read.
func TestCompiledUnplacedErrors(t *testing.T) {
	assertSameErrors(t, `let n = text.to-int("x") catch e
    print(error.code(e) + " " + error.message(e))
    0
let made = error.wrap("b", "outer", error.new("a", "inner"))
print(error.code(made))
match error.cause(made)
    case Option.Some(cause)
        print(error.message(cause))
    case Option.None
        print("none")
`, "")
}

func runProgram(source, stdin string, resolve func(string) (lang.ModuleSource, bool), out io.Writer) error {
	program, err := lang.CompileModules("errors.zhex", source, resolve)
	if err != nil {
		return err
	}
	return program.Run(strings.NewReader(stdin), out)
}
