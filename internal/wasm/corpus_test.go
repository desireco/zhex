package wasm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zhex/internal/lang"
)

// corpusRow pins one examples/ file's gate membership (DESIGN-M4 §6): in =
// compile and byte-compare stdout plus exit status against the interpreter;
// out = emission refuses with code not-available-in-build and names one of
// the row's blockers. stdin copies tools/site-data's exampleSpecs — the
// manifest is the human-facing matrix, this table is the enforced one; keep
// both in sync when an example's inputs change.
type corpusRow struct {
	in       bool
	stdin    string
	blockers []string
}

// corpusTable walks with the gate: every .zhex file under examples/ must
// have exactly one row, and every row must name a file on disk — a new
// corpus file breaks the gate until classified here (zero silently-skipped
// files). Blocker spellings are the emitter's fence names, prefix-matched
// because some carry a dynamic suffix (e.g. "generic choice Maybe").
var corpusTable = map[string]corpusRow{
	// in-subset (DESIGN-M4 §1 after M4): 27 files, no args, stdin per the
	// manifest; xml-config flipped in with xml.decode and the checked list
	// read (DESIGN-M4 §1 "In-subset after M4 — +1"); the demos/*.zhex rows
	// are the demos page's runs (#116, trimmed by #118) — demos, not
	// examples-page cards
	"adventure.zhex":              {in: true, stdin: "east\ntake matches\nwest\nnorth\ntake oil\ninventory\nup\nlight\n"},
	"calls.zhex":                  {in: true},
	"collatz.zhex":                {in: true},
	"composition.zhex":            {in: true},
	"demos/acorn.zhex":            {in: true},
	"demos/diehard.zhex":          {in: true},
	"demos/gun.zhex":              {in: true},
	"edit-distance.zhex":          {in: true},
	"event-stream.zhex":           {in: true},
	"factorial.zhex":              {in: true, stdin: "5\n"},
	"file-write.zhex":             {in: true},
	"fibonacci.zhex":              {in: true, stdin: "10\n"},
	"fizzbuzz.zhex":               {in: true, stdin: "15\n"},
	"gcd.zhex":                    {in: true, stdin: "48\n18\n"},
	"hello.zhex":                  {in: true, stdin: "Ada\n"},
	"json-config.zhex":            {in: true},
	"json-tree.zhex":              {in: true},
	"life.zhex":                   {in: true},
	"line-filter.zhex":            {in: true},
	"maps.zhex":                   {in: true},
	"modules/main.zhex":           {in: true, stdin: "48\n18\n"},
	"modules/math.zhex":           {in: true},
	"modules/html-page/html.zhex": {in: true},
	"modules/html-page/main.zhex": {in: true},
	"modules/md-report/main.zhex": {in: true},
	"modules/md-report/md.zhex":   {in: true},
	"palindrome.zhex":             {in: true, stdin: "racecar\n"},
	"paths.zhex":                  {in: true},
	"records.zhex":                {in: true},
	"recovery.zhex":               {in: true},
	"score-report.zhex":           {in: true},
	"slug.zhex":                   {in: true, stdin: "Small words. Big ideas!\n"},
	"sorting.zhex":                {in: true},
	"times-table.zhex":            {in: true, stdin: "7\n"},
	"with-blocks.zhex":            {in: true},
	"word-defaults.zhex":          {in: true},
	"xml-config.zhex":             {in: true},

	// out-of-subset (DESIGN-M4 §1 table): the first fence the emitter hits
	// must name one of the row's blockers — emission order picks which
	"choices.zhex":     {blockers: []string{"generic choice"}},
	"collections.zhex": {blockers: []string{"checked list.append", "array.shape", "array.resize"}},
	"env-config.zhex":  {blockers: []string{"console.arg"}},
	"bytes.zhex":       {blockers: []string{"hash.sha256"}},
	"cleanup.zhex":     {blockers: []string{"file.unlock"}},
	"mini-agent.zhex":  {blockers: []string{"proc.run"}},
	"run-command.zhex": {blockers: []string{"proc.run"}},
	"sse/client.zhex":  {blockers: []string{"NetStream"}},
	"sse/server.zhex":  {blockers: []string{"NetStream"}},
	"exit-status.zhex": {blockers: []string{"console.exit"}},
	"file-work.zhex":   {blockers: []string{"console.arg", "file.free-space"}},
	"filter.zhex":      {blockers: []string{"console.args-count", "console.fail", "console.arg"}},
	"partials.zhex":    {blockers: []string{"list.append"}},
	"temporal.zhex":    {blockers: []string{"timezone.load", "zoned.", "date.new", "time.new"}},
	"text-stats.zhex":  {blockers: []string{"console.arg", "console.args-count"}},
	// the todo app works on real files with programs beside it
	"todo/commands.zhex":             {blockers: []string{"checked file.exists", "process.run"}},
	"todo/days.zhex":                 {blockers: []string{"date.parse"}},
	"todo/tasks.zhex":                {blockers: []string{"text.code-at", "date.parse"}},
	"todo/todo.test.zhex":            {blockers: []string{"console.err", "check."}},
	"todo/todo.zhex":                 {blockers: []string{"console.fail", "console.args-count"}},
	"modules/math.test.zhex":         {blockers: []string{"check.equal"}},
	"modules/md-report/md.test.zhex": {blockers: []string{"check.equal"}},
	// the epub-book modules now use Bytes and bytes.* (compiled), but their
	// checked failure helpers call console.fail, still outside the wasm
	// subset; the test files add check.equal
	"modules/epub-book/main.zhex":      {blockers: []string{"console.fail", "check.equal"}},
	"modules/epub-book/epub.zhex":      {blockers: []string{"console.fail", "check.equal"}},
	"modules/epub-book/epub.test.zhex": {blockers: []string{"console.fail", "check.equal"}},
	"modules/epub-book/zip.zhex":       {blockers: []string{"console.fail", "check.equal"}},
	"modules/epub-book/zip.test.zhex":  {blockers: []string{"console.fail", "check.equal"}},
	"modules/pdf-doc/main.zhex":        {blockers: []string{"text.to-code-points", "text.from-code-points", "text.wrap"}},
	"modules/pdf-doc/pdf.zhex":         {blockers: []string{"text.to-code-points", "text.from-code-points", "text.wrap"}},
	"modules/pdf-doc/pdf.test.zhex":    {blockers: []string{"text.to-code-points", "text.from-code-points", "text.wrap", "check.equal"}},
	// the diff module builds its result with list.insert, outside the
	// compiled subset; the test files add check.equal
	"modules/text-diff/main.zhex":      {blockers: []string{"list.insert"}},
	"modules/text-diff/diff.zhex":      {blockers: []string{"list.insert"}},
	"modules/text-diff/diff.test.zhex": {blockers: []string{"list.insert", "check.equal"}},
	// the showcase's sentence pass needs text.sentences, still outside
	// the compiled host subset; the test files add check.equal; the
	// co-located md copy stays in-subset like its md-report twin
	"modules/writer/main.zhex":        {blockers: []string{"text.repeat", "text.sentences"}},
	"modules/writer/md.zhex":          {in: true},
	"modules/writer/writer.test.zhex": {blockers: []string{"text.sentences", "check.equal"}},
	// site-gen's library modules stay in-subset; main.zhex builds on disk
	// via file.make-temp-folder and site.test.zhex uses check.equal/check.files.
	"modules/site-gen/html.zhex":      {in: true},
	"modules/site-gen/md.zhex":        {in: true},
	"modules/site-gen/site.zhex":      {in: true},
	"modules/site-gen/main.zhex":      {blockers: []string{"file.make-temp-folder", "console.args-count"}},
	"modules/site-gen/site.test.zhex": {blockers: []string{"check.equal"}},
}

// corpusResolve mirrors the CLI's module reader: `use name` resolves the
// sibling name.zhex next to the entry file, in the real examples tree.
func corpusResolve(entryPath string) func(string) (lang.ModuleSource, bool) {
	dir := filepath.Dir(entryPath)
	return func(name string) (lang.ModuleSource, bool) {
		path := filepath.Join(dir, name+".zhex")
		source, err := os.ReadFile(path)
		if err != nil {
			return lang.ModuleSource{}, false
		}
		return lang.ModuleSource{Path: path, Source: string(source)}, true
	}
}

// fenceSuffix terminates every fence diagnostic; the text before it names
// the fenced construct (watFence in internal/lang/wat.go).
const fenceSuffix = " is not available in this build"

// fenceMatches reports whether the named construct is a member of the row's
// blocker set: equal, or a blocker spelling used as a prefix ("generic
// choice" matches the named "generic choice Maybe").
func fenceMatches(named string, blockers []string) bool {
	for _, b := range blockers {
		if named == b || strings.HasPrefix(named, b) {
			return true
		}
	}
	return false
}

// TestCorpusGate (DESIGN-M4 §6) walks every .zhex file under examples/ and
// asserts the pinned membership: in-subset files compile to both skins and
// match the interpreter's stdout bytes and exit status under the browser
// host (and wasmtime, skip-safe); out-of-subset files fail emission with
// code not-available-in-build naming a row blocker.
func TestCorpusGate(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	root := filepath.Join("..", "..", "examples")

	var files []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(path, ".zhex") {
			files = append(files, filepath.ToSlash(strings.TrimPrefix(strings.TrimPrefix(path, root), "/")))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatalf("no .zhex files under %s", root)
	}
	pinned := map[string]bool{}
	for rel := range corpusTable {
		pinned[rel] = true
	}
	for _, rel := range files {
		if !pinned[rel] {
			t.Errorf("examples/%s is not classified in corpusTable; classify it per DESIGN-M4 §1", rel)
		}
		delete(pinned, rel)
	}
	for rel := range pinned {
		t.Errorf("corpusTable row examples/%s has no file on disk", rel)
	}
	if t.Failed() {
		t.Fatal("corpus walk and table disagree — see the errors above")
	}

	for _, rel := range files {
		row := corpusTable[rel]
		t.Run(rel, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(root, filepath.FromSlash(rel))
			source, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !row.in {
				outPath := filepath.Join(t.TempDir(), "out.wasm")
				err := Compile(path, string(source), outPath, corpusResolve(path), lang.WatSkinBrowser)
				if err == nil {
					t.Fatalf("out-of-subset file compiled; expected a not-available-in-build fence naming one of %v", row.blockers)
				}
				reportJSON, ok := lang.Report(err)
				if !ok {
					t.Fatalf("fence error is not a diagnostic: %v", err)
				}
				var report struct{ Code, Message string }
				if err := json.Unmarshal([]byte(reportJSON), &report); err != nil {
					t.Fatal(err)
				}
				if report.Code != "not-available-in-build" {
					t.Fatalf("fence code = %q, want not-available-in-build (%v)", report.Code, err)
				}
				named := strings.TrimSuffix(report.Message, fenceSuffix)
				if named == report.Message {
					t.Fatalf("diagnostic is not a fence: %q", report.Message)
				}
				if !fenceMatches(named, row.blockers) {
					t.Fatalf("fence names %q; want one of %v", named, row.blockers)
				}
				return
			}

			// the oracle: interpreter with the manifest stdin, no args
			var interpreted strings.Builder
			runErr := lang.RunWithModules(path, string(source), strings.NewReader(row.stdin), &interpreted, nil, nil, corpusResolve(path))
			wantOut, wantCode := interpreted.String(), exitCode(runErr)

			dir := t.TempDir()
			stdinPath := filepath.Join(dir, "stdin.txt")
			if err := os.WriteFile(stdinPath, []byte(row.stdin), 0o600); err != nil {
				t.Fatal(err)
			}

			browser := filepath.Join(dir, "browser.wasm")
			if err := Compile(path, string(source), browser, corpusResolve(path), lang.WatSkinBrowser); err != nil {
				t.Fatalf("compile browser skin: %v", err)
			}
			out, _, code := runNode(t, browser, "--stdin", stdinPath)
			if out != wantOut || code != wantCode {
				t.Fatalf("browser skin: code=%d (want %d)\ninterpreted: %q\ncompiled:    %q", code, wantCode, wantOut, out)
			}

			wasi := filepath.Join(dir, "wasi.wasm")
			if err := Compile(path, string(source), wasi, corpusResolve(path), lang.WatSkinWASI); err != nil {
				t.Fatalf("compile wasi skin: %v", err)
			}
			out, _, code = runWasmtime(t, wasi, t.TempDir(), stdinPath, nil)
			if out != wantOut || code != wantCode {
				t.Fatalf("wasi skin: code=%d (want %d)\ninterpreted: %q\ncompiled:    %q", code, wantCode, wantOut, out)
			}
		})
	}
}

// TestDifferentialM4 runs the DESIGN-M4 §8 fixtures: xml.decode coverage
// and its pinned failure lines, the trio witness, and both NBSP quoting
// witnesses — browser host and wasmtime (skip-safe) against the
// interpreter oracle. Failure rows pin the exact stderr after the M1
// convention (runtime error: plus the interpreter's first line minus its
// position); success rows exit 0 with empty stderr.
func TestDifferentialM4(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	for _, tc := range []struct{ name, stderr string }{
		{name: "xml"},
		{name: "trio"},
		{name: "decode-alias"},
		{name: "main-entry"},
		{name: "main-int"},
		{name: "main-fail", stderr: "runtime error: \"x\" is not a signed 64-bit decimal integer\n"},
		{name: "xml-fail", stderr: "runtime error: unknown element \"ghost\" at \"/ghost\"\n"},
		{name: "xml-syntax", stderr: "runtime error: invalid XML: XML syntax error on line 1: element <body> closed by </doc> at \"\"\n"},
		{name: "xml-entity", stderr: "runtime error: invalid XML: XML syntax error on line 1: invalid character entity &bogus; at \"\"\n"},
		{name: "xml-duplicate", stderr: "runtime error: duplicate map key at \"/b\"\n"},
		{name: "xml-dtd", stderr: "runtime error: DTD and entity declarations are rejected at \"\"\n"},
		{name: "nbsp", stderr: "runtime error: \"\\u00a0x\" is not a signed 64-bit decimal integer\n"},
		{name: "nbsp-file", stderr: "runtime error: cannot open \"\\u00a0name.txt\": open  name.txt: no such file or directory\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join("testdata", tc.name+".zhex")
			source, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var interpreted strings.Builder
			runErr := lang.Run(path, string(source), strings.NewReader(""), &interpreted)
			wantOut, wantCode := interpreted.String(), exitCode(runErr)

			dir := t.TempDir()
			stdinPath := filepath.Join(dir, "stdin.txt")
			if err := os.WriteFile(stdinPath, nil, 0o600); err != nil {
				t.Fatal(err)
			}

			browser := filepath.Join(dir, "browser.wasm")
			if err := Compile(path, string(source), browser, nil, lang.WatSkinBrowser); err != nil {
				t.Fatalf("compile browser skin: %v", err)
			}
			out, stderr, code := runNode(t, browser, "--stdin", stdinPath)
			if out != wantOut || code != wantCode || stderr != tc.stderr {
				t.Fatalf("browser skin: code=%d (want %d) stderr=%q (want %q)\ninterpreted: %q\ncompiled:    %q", code, wantCode, stderr, tc.stderr, wantOut, out)
			}

			wasi := filepath.Join(dir, "wasi.wasm")
			if err := Compile(path, string(source), wasi, nil, lang.WatSkinWASI); err != nil {
				t.Fatalf("compile wasi skin: %v", err)
			}
			out, stderr, code = runWasmtime(t, wasi, t.TempDir(), stdinPath, nil)
			if out != wantOut || code != wantCode || stderr != tc.stderr {
				t.Fatalf("wasi skin: code=%d (want %d) stderr=%q (want %q)\ninterpreted: %q\ncompiled:    %q", code, wantCode, stderr, tc.stderr, wantOut, out)
			}
		})
	}
}
