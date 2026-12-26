package lang

import (
	"os"
	"strings"
	"testing"
)

func TestExportLeanLawFromCheckedImport(t *testing.T) {
	const lawSource = `use math

word allows(n: Int) -> Bool
    n != -170141183460469231731687303715884105728

word expects(n: Int, result: Int) -> Bool
    if n < 0
        result >= 0 and result == 0 - n
    else
        result == n
`
	const path = "../../examples/modules/math.zhex"
	math, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	law := Law{Word: "math.abs", Requires: "allows", Expects: "expects"}
	export := func(source string) string {
		t.Helper()
		p, err := CompileModules("absolute-law.zhex", lawSource, func(name string) (ModuleSource, bool) {
			return ModuleSource{Path: path, Source: source}, name == "math"
		})
		if err != nil {
			t.Fatal(err)
		}
		out, err := p.ExportLeanLaw(law)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	first := export(string(math))
	if second := export(string(math)); second != first {
		t.Fatal("export is not deterministic")
	}
	if strings.Contains(first, "math.gcd") || strings.Contains(first, "math.lcm") {
		t.Fatalf("unrelated definitions were exported:\n%s", first)
	}
	for _, part := range []string{"def «word:math.abs»", "Laws.sub", "Laws.inRange input0", "«word:math.abs» 0 input0 = .ok result", "«word:expects» 0 input0 result = .ok true"} {
		if !strings.Contains(first, part) {
			t.Errorf("missing %q in export:\n%s", part, first)
		}
	}
	changed := export(strings.Replace(string(math), "if n < 0 then 0 - n else n", "if n < 0 then 0 - n else 0", 1))
	if changed == first {
		t.Fatal("change to imported implementation did not change the export")
	}
}

func TestExportLeanLawRejectsUnsupportedDependencies(t *testing.T) {
	const entry = `use dependency

word requires(n: Int) -> Bool
    true

word expects(n: Int, result: Int) -> Bool
    n == result
`
	for _, tc := range []struct{ name, dependency, want string }{
		{"host call", "word target(n: Int) -> Int\n    console.args-count()\n", "call to console.args-count"},
		{"host sync", "word target(n: Int) -> Int\n    file.sync(int.to-string(n)) try\n    1\n", "laws: expression type"},
		{"named order", "word target(n: Int) -> Int\n    add(b: n + 1, a: n * 2)\nword add(a: Int, b: Int = 2, c: Int = 3) -> Int\n    a + b + c\n", "laws: named argument out of the parameters' order"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := CompileModules("law.zhex", entry, func(name string) (ModuleSource, bool) {
				return ModuleSource{Path: "dependency.zhex", Source: tc.dependency}, name == "dependency"
			})
			if err != nil {
				t.Fatal(err)
			}
			out, err := p.ExportLeanLaw(Law{Word: "dependency.target", Requires: "requires", Expects: "expects"})
			if out != "" || err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "dependency.zhex:2:") {
				t.Fatalf("export = %q, error = %v", out, err)
			}
		})
	}
}

// A checked read selects a Result, and the model's list failures are
// uncatchable faults, so the exporter refuses it the way it refuses a
// checked list.first. The index case read the call-only flag and exported a
// handler around the plain read, which Lean rejected inside the generated
// model instead of refusing here with a position.
func TestExportLeanLawRejectsCheckedIndexReads(t *testing.T) {
	const entry = `word requires(xs: List<Int>, i: Int) -> Bool
    true

word expects(xs: List<Int>, i: Int, result: Int) -> Bool
    true
`
	for _, tc := range []struct{ name, target string }{
		{"catch", "word target(xs: List<Int>, i: Int) -> Int\n    xs[i] catch 0\n"},
		{"try", "word target(xs: List<Int>, i: Int)\n    xs[i] try\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Compile("law.zhex", entry+tc.target)
			if err != nil {
				t.Fatal(err)
			}
			out, err := p.ExportLeanLaw(Law{Word: "target", Requires: "requires", Expects: "expects"})
			// the position is the index expression's own: its bracket, the
			// column the interpreter reports for an out-of-range read
			if out != "" || err == nil || !strings.Contains(err.Error(), "laws: index on List<Int>") || !strings.Contains(err.Error(), "law.zhex:7:7") {
				t.Fatalf("export = %q, error = %v", out, err)
			}
		})
	}
	// the plain read keeps its model
	p, err := Compile("law.zhex", entry+"word target(xs: List<Int>, i: Int) -> Int\n    xs[i]\n")
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.ExportLeanLaw(Law{Word: "target", Requires: "requires", Expects: "expects"})
	if err != nil || !strings.Contains(out, "Laws.listGet") {
		t.Fatalf("plain index read: export = %q, error = %v", out, err)
	}
}

func TestExportLeanLawPassesActiveDepthToDirectCalls(t *testing.T) {
	const source = `word identity(n: Int) -> Int
    n

word wrap(n: Int) -> Int
    let result = identity(n)
    result

word requires(n: Int) -> Bool
    true

word expects(n: Int, result: Int) -> Bool
    n == result
`
	p, err := Compile("depth-law.zhex", source)
	if err != nil {
		t.Fatal(err)
	}
	model, err := p.ExportLeanLaw(Law{Word: "wrap", Requires: "requires", Expects: "expects"})
	if err != nil {
		t.Fatal(err)
	}
	callee := strings.Index(model, "def «word:identity»")
	caller := strings.Index(model, "def «word:wrap»")
	if callee < 0 || caller <= callee || !strings.Contains(model[caller:], "«word:identity» _activeDepth ") {
		t.Fatalf("wrapper must pass its current depth to the exported callee:\n%s", model)
	}
}

func TestExportLeanLawBoundedRecursionAndMutual(t *testing.T) {
	const src = `word is-even(n: Int) -> Bool
    if n == 0
        true
    else
        is-odd(n - 1)

word is-odd(n: Int) -> Bool
    if n == 0
        false
    else
        is-even(n - 1)

word countdown(n: Int) -> Int
    if n <= 0
        0
    else
        countdown(n - 1)

word req(n: Int) -> Bool
    n >= 0 and n <= 10

word exp(n: Int, r: Bool) -> Bool
    r == (countdown(n) == 0 and (n % 2 == 0))
`
	p, err := Compile("rec-law.zhex", src)
	if err != nil {
		t.Fatal(err)
	}
	model, err := p.ExportLeanLaw(Law{Word: "is-even", Requires: "req", Expects: "exp"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"mutual\n",
		"def «word:is-even#fuel» : Nat → Int → Laws.Outcome Bool",
		"def «word:is-odd#fuel» : Nat → Int → Laws.Outcome Bool",
		"def «word:countdown#fuel» : Nat → Int → Laws.Outcome Int",
		"«word:is-even#fuel» (256 - depth)",
		"«word:countdown#fuel» (256 - depth)",
		"«word:is-odd#fuel» _fuel",
		"«word:countdown#fuel» _fuel",
	} {
		if !strings.Contains(model, want) {
			t.Errorf("missing %q in export:\n%s", want, model)
		}
	}
}

func TestExportLeanLawLoopsAndVarBindings(t *testing.T) {
	const src = `word sum-evens(n: Int) -> Int
    var total = 0
    var count = 0
    for i in range(0, n)
        if i % 2 == 0
            total = total + i
            count = count + 1
    total + count

word req(n: Int) -> Bool
    n >= 0 and n <= 100

word exp(n: Int, r: Int) -> Bool
    r >= 0
`
	p, err := Compile("loop-law.zhex", src)
	if err != nil {
		t.Fatal(err)
	}
	model, err := p.ExportLeanLaw(Law{Word: "sum-evens", Requires: "req", Expects: "exp"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Laws.forRange",
		"Laws.rem",
		"Laws.add",
	} {
		if !strings.Contains(model, want) {
			t.Errorf("missing %q in export:\n%s", want, model)
		}
	}

	// Unbounded while loops remain explicitly rejected.
	const whileSrc = `word spin(n: Int) -> Int
    var x = n
    while x > 0
        x = x - 1
    x

word req(n: Int) -> Bool
    true

word exp(n: Int, r: Int) -> Bool
    r == 0
`
	wp, err := Compile("while-law.zhex", whileSrc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wp.ExportLeanLaw(Law{Word: "spin", Requires: "req", Expects: "exp"}); err == nil || !strings.Contains(err.Error(), `statement "while"`) {
		t.Fatalf("expected while rejection, got: %v", err)
	}
}

// TestExportLeanLawRejectsDefer (#348): the Laws subset fences defer
// explicitly at the statement's position; unrelated words still export.
func TestExportLeanLawRejectsDefer(t *testing.T) {
	const entry = `word requires(n: Int) -> Bool
    true

word expects(n: Int, result: Int) -> Bool
    true

word good(n: Int) -> Int
    n + 1

`
	for _, tc := range []struct{ name, body, want string }{
		{"leading", "word target(n: Int) -> Int\n    defer print(\"x\")\n    n\n", "law.zhex:11:5: laws: defer statement"},
		{"after-let", "word target(n: Int) -> Int\n    let x = n\n    defer print(\"x\")\n    x\n", "law.zhex:12:5: laws: defer statement"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Compile("law.zhex", entry+tc.body)
			if err != nil {
				t.Fatal(err)
			}
			out, err := p.ExportLeanLaw(Law{Word: "target", Requires: "requires", Expects: "expects"})
			if out != "" || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("export = %q, error = %v, want %q", out, err, tc.want)
			}
			// The unrelated pure word still exports.
			good, err := p.ExportLeanLaw(Law{Word: "good", Requires: "requires", Expects: "expects"})
			if err != nil || !strings.Contains(good, "def «word:good»") {
				t.Fatalf("good export = %q, error = %v", good, err)
			}
		})
	}
}

// TestLawsRejectsBuffer (#342): the byte-backed Buffer stays an opaque
// resource the Laws subset fences by name, like every other non-scalar
// type; no model change ships with its new words.
func TestLawsRejectsBuffer(t *testing.T) {
	for _, tc := range []struct{ name, source, want string }{
		{"parameter", `word requires(b: Buffer) -> Bool
    true

word expects(b: Buffer, result: Int) -> Bool
    true

word target(b: Buffer) -> Int
    1
`, "parameter type Buffer in target"},
		{"result", `word requires() -> Bool
    true

word expects(result: Buffer) -> Bool
    true

word target() -> Buffer
    buffer.new()
`, "return type Buffer in target"},
		{"expression", `word requires() -> Bool
    true

word expects(result: Int) -> Bool
    true

word target() -> Int
    let b = buffer.new()
    buffer.append(b, "x")
    buffer.byte-length(b)
`, "expression type Buffer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Compile("law.zhex", tc.source)
			if err != nil {
				t.Fatal(err)
			}
			out, err := p.ExportLeanLaw(Law{Word: "target", Requires: "requires", Expects: "expects"})
			if out != "" || err == nil || !strings.Contains(err.Error(), "laws:") || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("export = %q, error = %v, want %q", out, err, tc.want)
			}
		})
	}
}

func TestExportLeanLawRejectsInlineNamedRecords(t *testing.T) {
	cases := []struct {
		name, source, want string
	}{
		{
			name: "parameter",
			source: `word requires(s: (cols: Int, rows: Int)) -> Bool
    true

word expects(s: (cols: Int, rows: Int), result: Int) -> Bool
    true

word target(s: (cols: Int, rows: Int)) -> Int
    s.cols
`,
			want: "law.zhex:7:13: laws: inline named record type (cols: Int, rows: Int)",
		},
		{
			name: "return",
			source: `word requires(n: Int) -> Bool
    true

word expects(n: Int, result: (cols: Int, rows: Int)) -> Bool
    true

word target(n: Int) -> (cols: Int, rows: Int)
    (cols: n, rows: 1)
`,
			want: "law.zhex:7:6: laws: inline named record type (cols: Int, rows: Int)",
		},
		{
			name: "expression",
			source: `word requires(n: Int) -> Bool
    true

word expects(n: Int, result: Int) -> Bool
    true

word target(n: Int) -> Int
    let s: (cols: Int, rows: Int) = (cols: n, rows: 1)
    s.cols
`,
			want: "law.zhex:8:37: laws: inline named record type (cols: Int, rows: Int)",
		},
		{
			name: "const",
			source: `const size: (cols: Int, rows: Int) = (cols: 80, rows: 24)

word requires(n: Int) -> Bool
    true

word expects(n: Int, result: Int) -> Bool
    true

word target(n: Int) -> Int
    size.cols + n
`,
			want: "law.zhex:10:5: laws: inline named record type (cols: Int, rows: Int)",
		},
		{
			name: "destructuring",
			source: `word requires(n: Int) -> Bool
    true

word expects(n: Int, result: Int) -> Bool
    true

word target(n: Int) -> Int
    let (cols, rows) = (cols: n, rows: 1)
    cols + rows
`,
			want: "law.zhex:8:5: laws: inline named record type (cols: Int, rows: Int)",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Compile("law.zhex", tc.source)
			if err != nil {
				t.Fatal(err)
			}
			out, err := p.ExportLeanLaw(Law{Word: "target", Requires: "requires", Expects: "expects"})
			if out != "" || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("export = %q, error = %v, want %q", out, err, tc.want)
			}
			info, ok := UnwrapDiagnostic(err)
			if !ok || info.Code != string(CodeUnsupportedCode) {
				t.Fatalf("fence = %v (info %+v)", err, info)
			}
		})
	}
}

// TestExportLeanLawRejectsDurationSleepAndFromMilliseconds (#334): the two
// duration words and the Duration type stay outside the Laws subset with the
// ordinary positioned laws: refusals — the call's value type has no model,
// and neither does a Duration parameter — with no model or proof change.
func TestExportLeanLawRejectsDurationSleepAndFromMilliseconds(t *testing.T) {
	const entry = `word requires(n: Int) -> Bool
    true

word expects(n: Int, result: Int) -> Bool
    true

`
	for _, tc := range []struct{ name, source, want, at string }{
		{"sleep call", entry + "word target(n: Int) -> Int\n    duration.sleep(duration.new(0)) try\n    n\n", "laws: expression type Unit", "law.zhex:8:37"},
		{"from-milliseconds call", entry + "word target(n: Int) -> Int\n    let d = duration.from-milliseconds(n)\n    duration.to-milliseconds(d)\n", "laws: expression type Duration", "law.zhex:8:13"},
		// a Duration parameter or return refuses the target once the law's
		// own words mirror its signature
		{"duration parameter", "word requires(d: Duration) -> Bool\n    true\n\nword expects(d: Duration, result: Int) -> Bool\n    true\n\nword target(d: Duration) -> Int\n    1\n", "laws: parameter type Duration in target", "law.zhex:7:13"},
		{"duration return", "word requires(n: Int) -> Bool\n    true\n\nword expects(n: Int, result: Duration) -> Bool\n    true\n\nword target(n: Int) -> Duration\n    duration.new(n)\n", "laws: return type Duration in target", "law.zhex:7:6"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Compile("law.zhex", tc.source)
			if err != nil {
				t.Fatal(err)
			}
			out, err := p.ExportLeanLaw(Law{Word: "target", Requires: "requires", Expects: "expects"})
			if out != "" || err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), tc.at+": ") {
				t.Fatalf("export = %q, error = %v", out, err)
			}
		})
	}
}

// TestExportLeanLawRejectsEncodingHashRandom classifies the #336 words for
// Laws: they are host words over Bytes, percent codecs, digests, and the OS
// CSPRNG, none of which the Lean model carries, so a law that reaches one
// is refused with a positioned unsupported-code fence naming the call — or
// the Bytes type it would have to carry. Unrelated pure words still export.
func TestExportLeanLawRejectsEncodingHashRandom(t *testing.T) {
	const textEntry = `word requires(s: String) -> Bool
    true

word expects(s: String, result: String) -> Bool
    s == result

word good(s: String) -> String
    s + "!"

`
	const bytesEntry = `word requires(b: Bytes) -> Bool
    true

word expects(b: Bytes, result: Int) -> Bool
    true

`
	for _, tc := range []struct{ name, entry, target, want string }{
		{"string encoder", textEntry, "word target(s: String) -> String\n    encoding.url-encode(s)\n", "call to encoding.url-encode"},
		{"string decoder under try", textEntry, "word target(s: String) -> String\n    encoding.form-decode(s) try\n", "call to encoding.form-decode"},
		{"zero-argument host call", textEntry, "word target(s: String) -> String\n    let id = random.uuid() try\n    id\n", "call to random.uuid"},
		{"bytes-producing call", textEntry, "word target(s: String) -> String\n    encoding.hex-encode(hash.sha256(bytes.from-utf8(s)))\n", "call to encoding.hex-encode"},
		{"flow step", textEntry, "word target(s: String) -> String\n    flow s\n        encoding.url-encode\n", "call to encoding.url-encode"},
		{"bytes parameter", bytesEntry, "word target(b: Bytes) -> Int\n    text.length(encoding.hex-encode(b))\n", "parameter type Bytes in target"},
		{"bytes result", textEntry + "word requires2(n: Int) -> Bool\n    true\n\nword expects2(n: Int, result: Bytes) -> Bool\n    true\n\n", "word target(n: Int) -> Bytes\n    hash.sha256(bytes.from-utf8(\"a\"))\n", "return type Bytes in target"},
		{"result of bytes result", textEntry + "word requires2(n: Int) -> Bool\n    true\n\nword expects2(n: Int, result: Bytes) -> Bool\n    true\n\n", "word target(n: Int) -> Bytes\n    random.secure-bytes(16) try\n", "return type Result<Bytes, Error> in target"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Compile("law.zhex", tc.entry+tc.target)
			if err != nil {
				t.Fatal(err)
			}
			law := Law{Word: "target", Requires: "requires", Expects: "expects"}
			if tc.name == "bytes result" || tc.name == "result of bytes result" {
				law.Requires, law.Expects = "requires2", "expects2"
			}
			out, err := p.ExportLeanLaw(law)
			if out != "" || err == nil || !strings.Contains(err.Error(), "laws: "+tc.want) || !strings.Contains(err.Error(), "law.zhex:") {
				t.Fatalf("export = %q, error = %v", out, err)
			}
			if code, _ := codeOf(t, err); code != "unsupported-code" {
				t.Fatalf("code = %s, want unsupported-code", code)
			}
			// The unrelated pure word still exports.
			if tc.name == "string encoder" || tc.name == "flow step" {
				good, err := p.ExportLeanLaw(Law{Word: "good", Requires: "requires", Expects: "expects"})
				if err != nil || !strings.Contains(good, "def «word:good»") {
					t.Fatalf("good export = %q, error = %v", good, err)
				}
			}
		})
	}
}

// TestExportLeanLawRejectsLock (#340): the Laws subset is checked words
// over pure values, so a Lock parameter or a file.lock call is refused
// with a position; a pure word beside it still exports.
func TestExportLeanLawRejectsLock(t *testing.T) {
	const entry = `word requires(n: Int) -> Bool
    true

word expects(n: Int, result: Int) -> Bool
    n == result

word good(n: Int) -> Int
    n + 1

word holds(l: Lock) -> Int
    1

word lockRequires(l: Lock) -> Bool
    true

word lockExpects(l: Lock, result: Int) -> Bool
    true

word grabs(n: Int) -> Int
    let l = file.lock("x.lock") try
    file.unlock(l)
    n
`
	p, err := Compile("law.zhex", entry)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, want string }{
		{"file.lock call", "law.zhex:20:33: laws: expression type Lock"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := p.ExportLeanLaw(Law{Word: "grabs", Requires: "requires", Expects: "expects"})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("export error = %v, want %q", err, tc.want)
			}
		})
	}
	if _, err := p.ExportLeanLaw(Law{Word: "holds", Requires: "lockRequires", Expects: "lockExpects"}); err == nil || !strings.Contains(err.Error(), "law.zhex:10:12: laws: parameter type Lock in holds") {
		t.Fatalf("a Lock-typed parameter exported: %v", err)
	}
	// The unrelated pure word still exports.
	good, err := p.ExportLeanLaw(Law{Word: "good", Requires: "requires", Expects: "expects"})
	if err != nil || !strings.Contains(good, "def «word:good»") {
		t.Fatalf("good export = %q, error = %v", good, err)
	}
}

// TestLawsRejectsProcessAndEnvAllHostWords (#333) pins the Laws fence
// classification: the process seam and the environment snapshot are pure
// runtime/host surface, so a law that reaches one refuses export with a
// positioned unsupported-code diagnostic — the value type has no model.
func TestLawsRejectsProcessAndEnvAllHostWords(t *testing.T) {
	const entry = `use dependency

word requires(n: Int) -> Bool
    true

word expects(n: Int, result: Int) -> Bool
    n >= 0
`
	for _, tc := range []struct {
		name, dependency, want string
	}{
		{"env.all", "word target(n: Int) -> Int\n    let snapshot = env.all()\n    1\n", "laws: expression type Map<String, String>"},
		{"proc.open-url", "word target(n: Int) -> Int\n    proc.open-url(\"https://example.com\") try\n    n\n", "laws: expression type Unit"},
		{"proc.run", "word target(n: Int) -> Int\n    let r = proc.run([\"true\"], \".\", 1000, \"\", 1000, false, true, {\"A\": \"1\"}) try\n    n\n", "laws: expression type Json"},
		{"proc.spawn", "word target(n: Int) -> Int\n    let child = proc.spawn([\"true\"], \".\", true, {\"A\": \"1\"}, \"discard\") try\n    proc.kill(child)\n    n\n", "laws: expression type Proc"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := CompileModules("law.zhex", entry, func(name string) (ModuleSource, bool) {
				return ModuleSource{Path: "dependency.zhex", Source: tc.dependency}, name == "dependency"
			})
			if err != nil {
				t.Fatal(err)
			}
			out, err := p.ExportLeanLaw(Law{Word: "dependency.target", Requires: "requires", Expects: "expects"})
			if out != "" || err == nil {
				t.Fatalf("export = %q, error = %v, want a fence", out, err)
			}
			if !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "dependency.zhex:2:") {
				t.Fatalf("fence error = %v, want %q positioned in the dependency", err, tc.want)
			}
			if code, _ := codeOf(t, err); code != "unsupported-code" {
				t.Fatalf("code = %s, want unsupported-code", code)
			}
		})
	}
}

// The #335 byte reads are host effects over File and Bytes, outside the
// Laws model, so no law can reach them: the exporter refuses every program
// that touches one of the four words with a positioned laws diagnostic and
// exports nothing — by call name where the surrounding types are modeled
// (file.read-lossy), and by the unmodeled Bytes or File type otherwise.
func TestExportLeanLawRejectsFileBytesReads(t *testing.T) {
	const predicates = `word requires() -> Bool
    true

word expects(result: Option<Int>) -> Bool
    true

word requires-file(f: File) -> Bool
    true

word expects-file(f: File, result: Option<Int>) -> Bool
    true
`
	for _, tc := range []struct{ name, target, requires, expects, want string }{
		{"read-bytes", "word target() -> Int\n    let b = file.read-bytes(\"p\") try\n    0\n", "requires", "expects", "laws: expression type Bytes"},
		{"read-lossy", "word target() -> Int\n    text.length(file.read-lossy(\"p\") try)\n", "requires", "expects", "laws: call to file.read-lossy"},
		{"open-bytes", "word target() -> Int\n    let f = file.open-bytes(\"p\") try\n    0\n", "requires", "expects", "laws: expression type File"},
		{"read-chunk", "word target(f: File) -> Int\n    let c = file.read-chunk(f) try\n    0\n", "requires-file", "expects-file", "laws: parameter type File in target"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Compile("law.zhex", predicates+tc.target)
			if err != nil {
				t.Fatal(err)
			}
			out, err := p.ExportLeanLaw(Law{Word: "target", Requires: tc.requires, Expects: tc.expects})
			if out != "" || err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "law.zhex:1") {
				t.Fatalf("export = %q, error = %v", out, err)
			}
		})
	}
}

// TestExportLeanLawRejectsNetHostSeam classifies the #331 net vocabulary
// for Laws: the HTTP client transport is host surface the Lean model does
// not carry, so a law that reaches net.fetch is refused with a positioned
// unsupported-code fence — the NetResponse / NetStream resource type leaves
// the expression outside the checked subset at the call site (the file.sync
// precedent), and the resource types are fenced as parameters and results.
// Unrelated pure words still export.
func TestExportLeanLawRejectsNetHostSeam(t *testing.T) {
	const netTextEntry = `word requires(s: String) -> Bool
    true

word expects(s: String, result: Bool) -> Bool
    true

word good(s: String) -> Bool
    text.length(s) > 0

`
	const responseEntry = `word requires(r: NetResponse) -> Bool
    true

word expects(r: NetResponse, result: Int) -> Bool
    true

`
	const streamEntry = `word requires(s: NetStream) -> Bool
    true

word expects(s: NetStream, result: Bool) -> Bool
    true

`
	for _, tc := range []struct {
		name, entry, target, want string
	}{
		{"fetch call", netTextEntry, "word target(s: String) -> Bool\n    let r = net.fetch(\"GET\", \"http://127.0.0.1:1/\" + s, {\"X\": [s]}, bytes.empty()) try\n    true\n", "expression type NetResponse"},
		{"response parameter", responseEntry, "word target(r: NetResponse) -> Int\n    net.status(r)\n", "parameter type NetResponse in target"},
		{"stream parameter", streamEntry, "word target(s: NetStream) -> Bool\n    true\n", "parameter type NetStream in target"},
		{"stream read call", streamEntry, "word target(s: NetStream) -> Bool\n    let line = net.read-line(s) try\n    match line\n        case Option.None\n            true\n        case Option.Some(text)\n            text.length(text) > 0\n", "parameter type NetStream in target"},
		{"response result", netTextEntry + "word requires2(n: Int) -> Bool\n    true\n\nword expects2(n: Int, result: NetResponse) -> Bool\n    true\n\n", "word target(n: Int) -> NetResponse\n    net.fetch(\"GET\", \"http://127.0.0.1:1/\", {\"X\": [int.to-string(n)]}, bytes.empty()) try\n", "return type Result<NetResponse, Error> in target"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Compile("law.zhex", tc.entry+tc.target)
			if err != nil {
				t.Fatal(err)
			}
			law := Law{Word: "target", Requires: "requires", Expects: "expects"}
			if tc.name == "response result" {
				law.Requires, law.Expects = "requires2", "expects2"
			}
			out, err := p.ExportLeanLaw(law)
			if out != "" || err == nil || !strings.Contains(err.Error(), "laws: "+tc.want) || !strings.Contains(err.Error(), "law.zhex:") {
				t.Fatalf("export = %q, error = %v", out, err)
			}
			if code, _ := codeOf(t, err); code != "unsupported-code" {
				t.Fatalf("code = %s, want unsupported-code", code)
			}
			// The unrelated pure word still exports.
			if tc.name == "fetch call" {
				good, err := p.ExportLeanLaw(Law{Word: "good", Requires: "requires", Expects: "expects"})
				if err != nil || !strings.Contains(good, "def «word:good»") {
					t.Fatalf("good export = %q, error = %v", good, err)
				}
			}
		})
	}
}

// TestExportLeanLawRejectsNetServerTypes (#341): the net server seam is a
// host socket surface — NetListener/NetRequest/NetResponseWriter/NetStream
// parameters and net.* calls are refused with a position, like Lock; no
// law example exists for a word the model cannot reason over.
func TestExportLeanLawRejectsNetServerTypes(t *testing.T) {
	const entry = `word requires(n: Int) -> Bool
    true

word expects(n: Int, result: Int) -> Bool
    n == result

word good(n: Int) -> Int
    n + 1

word holds(l: NetListener) -> Int
    1

word netRequires(l: NetListener) -> Bool
    true

word netExpects(l: NetListener, result: Int) -> Bool
    true

word grabs(n: Int) -> Int
    let l = net.listen("127.0.0.1", 0) try
    net.close-listener(l)
    n
`
	p, err := Compile("law.zhex", entry)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, want string }{
		{"net.listen call", "law.zhex:20:40: laws: expression type NetListener"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := p.ExportLeanLaw(Law{Word: "grabs", Requires: "requires", Expects: "expects"})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("export error = %v, want %q", err, tc.want)
			}
		})
	}
	if _, err := p.ExportLeanLaw(Law{Word: "holds", Requires: "netRequires", Expects: "netExpects"}); err == nil || !strings.Contains(err.Error(), "law.zhex:10:12: laws: parameter type NetListener in holds") {
		t.Fatalf("a NetListener-typed parameter exported: %v", err)
	}
	good, err := p.ExportLeanLaw(Law{Word: "good", Requires: "requires", Expects: "expects"})
	if err != nil || !strings.Contains(good, "def «word:good»") {
		t.Fatalf("good export = %q, error = %v", good, err)
	}

}

// TestLawsRejectsStdProcess pins the Laws classification of #345: the
// std/process module is pure Zhex over the fenced proc.* host seam, so any
// law that reaches process.run or process.open-url refuses export with a
// positioned unsupported-code diagnostic inside the embedded module — the
// seam's Json result and Unit result have no Laws model.
func TestLawsRejectsStdProcess(t *testing.T) {
	const entry = `use std/process

word requires(n: Int) -> Bool
    true

word expects(n: Int, result: Int) -> Bool
    n >= 0
`
	resolve := func(name string) (ModuleSource, bool) {
		return StdModule(name)
	}
	for _, tc := range []struct {
		name, dependency, want string
	}{
		{"process.run", "word target(n: Int) -> Int\n    let r = process.run([\"true\"]) try\n    n\n", "laws: return type Result<Json, Error> in _field"},
		{"process.open-url", "word target(n: Int) -> Int\n    process.open-url(\"https://example.com\") try\n    n\n", "laws: return type Result<Unit, Error> in open-url"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := CompileModules("law.zhex", entry+"\n"+tc.dependency, resolve)
			if err != nil {
				t.Fatal(err)
			}
			out, err := p.ExportLeanLaw(Law{Word: "target", Requires: "requires", Expects: "expects"})
			if out != "" || err == nil {
				t.Fatalf("export = %q, error = %v, want a fence", out, err)
			}
			if !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "std/process.zhex:") {
				t.Fatalf("fence error = %v, want %q positioned in std/process.zhex", err, tc.want)
			}
			if code, _ := codeOf(t, err); code != "unsupported-code" {
				t.Fatalf("code = %s, want unsupported-code", code)
			}
		})
	}
}

func TestExportLeanLawOptionEquality(t *testing.T) {
	p, err := Compile("law.zhex", "word same(a: Int, value: Option<Int>) -> Bool\n    Option.Some(a) == value or value != Option.None\nword yes(a: Int, value: Option<Int>) -> Bool\n    true\nword holds(a: Int, value: Option<Int>, result: Bool) -> Bool\n    result\n")
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.ExportLeanLaw(Law{Word: "same", Requires: "yes", Expects: "holds"})
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"decide (v", "(Option.none : (Option Int))", "Option.some"} {
		if !strings.Contains(out, part) {
			t.Errorf("missing %q in export:\n%s", part, out)
		}
	}
}

// A one-line if value exports through its if statement like the block form.
func TestExportLeanLawOneLineIf(t *testing.T) {
	const source = `word target(n: Int) -> Int
    if n >= 0 then n else 0 - n

word requires(n: Int) -> Bool
    true

word expects(n: Int, result: Int) -> Bool
    n == result
`
	p, err := Compile("law.zhex", source)
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.ExportLeanLaw(Law{Word: "target", Requires: "requires", Expects: "expects"})
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"if ", " then ", " else ", "Laws.sub"} {
		if !strings.Contains(out, part) {
			t.Errorf("missing %q in export:\n%s", part, out)
		}
	}
}

// pass exports as nothing at all; a return as the last line is that line's
// value; a return that leaves early is refused where it stands.
func TestExportLeanLawReturnAndPass(t *testing.T) {
	const entry = `word requires(n: Int) -> Bool
    true

word expects(n: Int, result: Int) -> Bool
    true
`
	law := Law{Word: "target", Requires: "requires", Expects: "expects"}
	for _, tc := range []struct{ name, body, want string }{
		{"pass", "word target(n: Int) -> Int\n    var x = n\n    pass\n    for i in range(0, 3)\n        pass\n        x = x + i\n    if x > 0\n        pass\n    else\n        x = 0\n    x\n", ""},
		{"last-line-return", "word target(n: Int) -> Int\n    if n > 0\n        return n\n    else\n        return 0\n", ""},
		{"early-return", "word target(n: Int) -> Int\n    if n > 0\n        return n\n    0\n", "laws: early return inside loop or branch"},
		{"early-return-statement", "word target(n: Int) -> Int\n    return n\n    0\n", "law.zhex:7:5: laws: early return"},
		{"return-in-loop", "word target(n: Int) -> Int\n    for i in range(0, 3)\n        return i\n    0\n", "laws: early return inside loop or branch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Compile("law.zhex", entry+tc.body)
			if err != nil {
				t.Fatal(err)
			}
			out, err := p.ExportLeanLaw(law)
			if tc.want == "" {
				if err != nil || out == "" {
					t.Fatalf("export failed: %v", err)
				}
				return
			}
			if out != "" || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("export = %q, error = %v, want %q", out, err, tc.want)
			}
		})
	}
}
