package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zhex/internal/lang"
)

func runZhexDoc(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, diagnostics bytes.Buffer
	code := run(append([]string{"doc"}, args...), strings.NewReader(""), &out, &diagnostics)
	return code, out.String(), diagnostics.String()
}

func TestDocCommandRendersPublicDeclarationsDocsAndDoctests(t *testing.T) {
	dir := t.TempDir()
	file := writeZhex(t, dir, "sample.zhex", `## Retry count.
const retries = 3

## Adds one.
## > add-one(2)
## 3
word add-one(n: Int) -> Int
    n + 1

## Greets with a default.
word greet(name: String = "Ada") -> String
    "Hello, " + name

## Parses a number.
## > parse("4") try
## 4
word parse(raw: String) -> Int
    text.to-int(raw) try

word _hidden() -> Int
    1

word undocumented() -> Int
    2
`)
	code, out, diagnostics := runZhexDoc(t, file)
	if code != 0 {
		t.Fatalf("code %d, stdout %q stderr %q", code, out, diagnostics)
	}
	for _, want := range []string{
		"# sample\n",
		"## `const sample.retries: Int = 3`\n\nRetry count.\n",
		"## `sample.add-one(n: Int) -> Int`\n\nAdds one.\n\n```text\n> add-one(2)\n3\n```\n",
		"## `sample.greet(name: String = ...) -> String`\n\nGreets with a default.\n",
		"## `sample.parse(raw: String) -> Result<Int, Error>`\n\nParses a number.\n\n```text\n> parse(\"4\") try\n4\n```\n",
		"## `sample.undocumented() -> Int`\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("stdout misses %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "_hidden") {
		t.Fatalf("private word leaked into docs:\n%s", out)
	}
	if diagnostics != file+": word undocumented has no doc\n" {
		t.Fatalf("gaps stderr %q", diagnostics)
	}
}

func TestDocCommandFencesBackticksInDoctestOutput(t *testing.T) {
	dir := t.TempDir()
	file := writeZhex(t, dir, "fence.zhex", "## Shows a fence.\n## > show()\n## ```zhex\n## let x = 1\n## ```\nword show() -> Unit\n    print(\"x\")\n")
	code, out, diagnostics := runZhexDoc(t, file)
	if code != 0 || diagnostics != "" {
		t.Fatalf("code %d stdout %q stderr %q", code, out, diagnostics)
	}
	want := "````text\n> show()\n```zhex\nlet x = 1\n```\n````\n"
	if !strings.Contains(out, want) {
		t.Fatalf("stdout misses fenced doctest:\n%s", out)
	}
}

func TestDocCommandRendersShippedModules(t *testing.T) {
	cases := []struct {
		file string
		want []string
		omit []string
	}{
		{
			"math.zhex",
			[]string{
				"## `const math.min-input: Int = 1`\n\nSmallest valid positive input.\n",
				"## `math.abs(n: Int) -> Int`\n\nAbsolute value of n.\n\n```text\n> abs(0 - 7)\n7\n```\n",
				"## `math.gcd(a: Int, b: Int) -> Int`\n",
				"## `math.lcm(a: Int, b: Int) -> Int`\n",
			},
			[]string{"_normalize"},
		},
		{
			"md-report/md.zhex",
			[]string{
				"## `md.parse(text: String) -> Doc`\n",
				"## `md.section(doc: Doc, index: Int) -> Result<Doc, Error>`\n",
				"## `md.insert-block(doc: Doc, at: Int, block: Block) -> Result<Doc, Error>`\n",
			},
			[]string{"_table-text", "_is-blank"},
		},
		{
			"epub-book/zip.zhex",
			[]string{
				"## `zip.crc32(data: Bytes) -> Int`\n\n",
				"```text\n> crc32(bytes.from-utf8(\"123456789\"))\n3421780262\n```\n",
				"## `zip.archive(entries: List<Entry>) -> Bytes`\n",
			},
			[]string{"_table-row", "_local-header"},
		},
		{
			"epub-book/epub.zhex",
			[]string{
				"## `epub.utf8(text: String) -> Bytes`\n",
				"## `epub.book(title: String, author: String, chapters: List<Chapter>) -> Bytes`\n",
			},
			[]string{"_xml-esc"},
		},
		{
			"text-diff/diff.zhex",
			[]string{
				"## `diff.lines(a: String, b: String) -> List<Change>`\n",
				"## `diff.apply(text: String, changes: List<Change>) -> Result<String, Error>`\n",
				"```text\n> (apply(\"x\\n\", [Change.Delete(\"y\")]) catch \"failed\")\nfailed\n```\n",
			},
			[]string{"_split-lines", "_backtrack"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			file := filepath.Join("..", "..", "examples", "modules", tc.file)
			code, out, diagnostics := runZhexDoc(t, file)
			if code != 0 {
				t.Fatalf("code %d stdout %q stderr %q", code, out, diagnostics)
			}
			for _, want := range tc.want {
				if !strings.Contains(out, want) {
					t.Fatalf("stdout misses %q:\n%s", want, out)
				}
			}
			for _, omit := range tc.omit {
				if strings.Contains(out, omit) {
					t.Fatalf("private name %q leaked into docs:\n%s", omit, out)
				}
			}
		})
	}
}

func TestDocCommandUsageAndErrors(t *testing.T) {
	if code, _, diagnostics := runZhexDoc(t); code != 2 || !strings.Contains(diagnostics, "usage:") {
		t.Fatalf("no args: code=%d stderr=%q", code, diagnostics)
	}
	if code, _, diagnostics := runZhexDoc(t, "a.zhex", "b.zhex"); code != 2 || !strings.Contains(diagnostics, "usage:") {
		t.Fatalf("extra args: code=%d stderr=%q", code, diagnostics)
	}
	if code, _, diagnostics := runZhexDoc(t, "--nope"); code != 2 || !strings.Contains(diagnostics, "usage:") {
		t.Fatalf("flag: code=%d stderr=%q", code, diagnostics)
	}
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.zhex")
	if code, out, diagnostics := runZhexDoc(t, missing); code != 1 || out != "" || !strings.Contains(diagnostics, "missing.zhex") {
		t.Fatalf("missing file: code=%d stdout=%q stderr=%q", code, out, diagnostics)
	}
	broken := writeZhex(t, dir, "broken.zhex", "word broken( -> Int\n    1\n")
	if code, out, diagnostics := runZhexDoc(t, broken); code != 1 || out != "" || diagnostics == "" {
		t.Fatalf("broken file: code=%d stdout=%q stderr=%q", code, out, diagnostics)
	}
}

func TestDocCommandReadsSiblingModules(t *testing.T) {
	dir := t.TempDir()
	writeZhex(t, dir, "helper.zhex", "word twice(n: Int) -> Int\n    n + n\n")
	file := writeZhex(t, dir, "main.zhex", "use helper\n\n## Uses the helper.\n## > call(2)\n## 4\nword call(n: Int) -> Int\n    helper.twice(n)\n")
	code, out, diagnostics := runZhexDoc(t, file)
	if code != 0 || diagnostics != "" {
		t.Fatalf("code %d stdout %q stderr %q", code, out, diagnostics)
	}
	if !strings.Contains(out, "## `main.call(n: Int) -> Int`\n") {
		t.Fatalf("stdout missing word:\n%s", out)
	}
}

func TestDocCommandOutputEndsWithNewline(t *testing.T) {
	dir := t.TempDir()
	file := writeZhex(t, dir, "empty.zhex", "word _private() -> Int\n    1\n")
	code, out, diagnostics := runZhexDoc(t, file)
	if code != 0 || diagnostics != "" {
		t.Fatalf("code %d stdout %q stderr %q", code, out, diagnostics)
	}
	if out != "# empty\n" {
		t.Fatalf("stdout %q, want title only", out)
	}
}

func TestDocCommandRendersInlineRecordSignature(t *testing.T) {
	dir := t.TempDir()
	file := writeZhex(t, dir, "records.zhex", `## Window size.
const size-c: (cols: Int, rows: Int) = (cols: 80, rows: 24)

## Computes a size.
word size() -> (rows: Int, cols: Int)
    (cols: 80, rows: 24)

## Area of a size.
word area(s: (cols: Int, rows: Int)) -> Int
    s.cols * s.rows
`)
	code, out, diagnostics := runZhexDoc(t, file)
	if code != 0 || diagnostics != "" {
		t.Fatalf("code %d stdout %q stderr %q", code, out, diagnostics)
	}
	for _, want := range []string{
		"## `const records.size-c: (cols: Int, rows: Int) = (cols: 80, rows: 24)`\n",
		"## `records.size() -> (cols: Int, rows: Int)`\n",
		"## `records.area(s: (cols: Int, rows: Int)) -> Int`\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("stdout misses %q:\n%s", want, out)
		}
	}
}

func TestDocCommandReadsStdModules(t *testing.T) {
	dir := t.TempDir()
	file := writeZhex(t, dir, "main.zhex", "use std/math\n\n## Clamps a value.\n## > clamped(12)\n## 10\nword clamped(n: Int) -> Int\n    math.clamp(n, 0, 10)\n")
	code, out, diagnostics := runZhexDoc(t, file)
	if code != 0 || diagnostics != "" {
		t.Fatalf("code %d stdout %q stderr %q", code, out, diagnostics)
	}
	if !strings.Contains(out, "## `main.clamped(n: Int) -> Int`\n") || !strings.Contains(out, "Clamps a value.") {
		t.Fatalf("stdout missing word or doc:\n%s", out)
	}

	bad := writeZhex(t, dir, "bad.zhex", "use std/a/b\n")
	code, out, diagnostics = runZhexDoc(t, bad)
	if code != 1 || out != "" || !strings.Contains(diagnostics, "expected a module name") || !strings.Contains(diagnostics, "expected-name") {
		t.Fatalf("bad path: code %d stdout %q stderr %q", code, out, diagnostics)
	}
}

// std/<name> documents the embedded module, with no file on disk.
func TestDocCommandRendersShippedStdModules(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, name := range lang.StdModuleNames() {
		code, out, diagnostics := runZhexDoc(t, "std/"+name)
		if code != 0 || !strings.HasPrefix(out, "# "+name+"\n") || !strings.Contains(out, "\n## `") {
			t.Fatalf("std/%s: code %d, stdout %q stderr %q", name, code, out, diagnostics)
		}
	}
}

func TestDocCommandSuggestsShippedStdModule(t *testing.T) {
	t.Chdir(t.TempDir())
	code, out, diagnostics := runZhexDoc(t, "std/htp")
	want := "standard module \"std/htp\" is not a shipped standard module\nhint: did you mean \"std/http\"?\n"
	if code != 1 || out != "" || diagnostics != want {
		t.Fatalf("code %d, stdout %q stderr %q", code, out, diagnostics)
	}
}

// A file that is really at std/<something> on disk is still read.
func TestDocCommandReadsFileUnderStdFolder(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.Mkdir("std", 0o755); err != nil {
		t.Fatal(err)
	}
	writeZhex(t, dir, "std/mine", "## One.\nword one() -> Int\n    1\n")
	code, out, diagnostics := runZhexDoc(t, "std/mine")
	if code != 0 || !strings.Contains(out, "mine.one() -> Int") {
		t.Fatalf("code %d, stdout %q stderr %q", code, out, diagnostics)
	}
}

// What a word needs from outside stands under its signature, and the whole
// file's needs under the title (#553).
func TestDocCommandShowsNeeds(t *testing.T) {
	file := writeZhex(t, t.TempDir(), "notes.zhex", `## Reads a note.
word load(path: String) -> String
    file.read(path) try

## Counts letters.
word size(text: String) -> Int
    text.length(text)

word _stamp() -> Instant
    instant.now()
`)
	code, out, diagnostics := runZhexDoc(t, file)
	want := "# notes\n\n`needs file, clock`\n\n## `notes.load(path: String) -> Result<String, Error>`\n\n`needs file`\n\nReads a note.\n\n## `notes.size(text: String) -> Int`\n\nCounts letters.\n"
	if code != 0 || diagnostics != "" || out != want {
		t.Fatalf("code %d stderr %q stdout\n%s", code, diagnostics, out)
	}
	code, out, diagnostics = runZhexDoc(t, file, "--report=json")
	want = `{"module":"notes","file":"` + file + `","needs":["file","clock"],"entries":[` +
		`{"kind":"word","name":"load","signature":"notes.load(path: String) -> Result<String, Error>","needs":["file"],"doc":"Reads a note.","line":2},` +
		`{"kind":"word","name":"size","signature":"notes.size(text: String) -> Int","needs":[],"doc":"Counts letters.","line":6}]}` + "\n"
	if code != 0 || diagnostics != "" || out != want {
		t.Fatalf("code %d stderr %q stdout\n%s", code, diagnostics, out)
	}
	if code, _, _ := runZhexDoc(t, file, "--json"); code != 2 {
		t.Fatalf("an unknown flag gave status %d", code)
	}
}
