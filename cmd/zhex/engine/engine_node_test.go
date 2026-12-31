package main

// The browser engine's Node-driven gate (#91): the module built from this
// package (GOOS=js GOARCH=wasm) runs under Node through testdata/engine.cjs,
// and every assertion is differential — the interpreter in this process is
// the oracle. It runs under `go test ./...`, so `just test` gates it.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"zhex/internal/lang"
)

// engineRow pins one examples/ file's gate membership, mirroring
// internal/wasm's corpusTable discipline: every .zhex file under examples/
// must have exactly one row. boundary marks the files that use a fence word
// (file.* filesystem words, file.stream, console.arg, env.load) — they run,
// but their output legitimately differs from a filesystem-equipped zhex run,
// so the gate asserts no trap and a coded report instead of byte identity.
// stdin copies the site manifest's values (tools/site-data exampleSpecs);
// keep both in sync when an example's inputs change.
type engineRow struct {
	stdin    string
	boundary bool
}

var engineTable = map[string]engineRow{
	// boundary users: filesystem words, console.arg, and processes
	"cleanup.zhex":        {boundary: true},
	"mini-agent.zhex":     {boundary: true},
	"run-command.zhex":    {boundary: true},
	"sse/client.zhex":     {boundary: true},
	"sse/server.zhex":     {boundary: true},
	"env-config.zhex":     {boundary: true},
	"file-work.zhex":      {boundary: true},
	"file-write.zhex":     {boundary: true},
	"filter.zhex":         {boundary: true},
	"todo/todo.zhex":      {boundary: true},
	"todo/todo.test.zhex": {boundary: true},
	"text-stats.zhex":     {boundary: true},

	// qualifying: output must be byte-identical to the interpreter
	"bytes.zhex":                       {},
	"event-stream.zhex":                {},
	"todo/commands.zhex":               {},
	"todo/days.zhex":                   {},
	"todo/tasks.zhex":                  {},
	"calls.zhex":                       {},
	"choices.zhex":                     {},
	"collatz.zhex":                     {},
	"adventure.zhex":                   {stdin: "east\ntake matches\nwest\nnorth\ntake oil\ninventory\nup\nlight\n"},
	"collections.zhex":                 {},
	"composition.zhex":                 {},
	"demos/acorn.zhex":                 {},
	"demos/diehard.zhex":               {},
	"demos/gun.zhex":                   {},
	"edit-distance.zhex":               {},
	"exit-status.zhex":                 {stdin: "0\n"},
	"factorial.zhex":                   {stdin: "5\n"},
	"fibonacci.zhex":                   {stdin: "10\n"},
	"fizzbuzz.zhex":                    {stdin: "15\n"},
	"gcd.zhex":                         {stdin: "48\n18\n"},
	"hello.zhex":                       {stdin: "Ada\n"},
	"json-config.zhex":                 {},
	"json-tree.zhex":                   {},
	"life.zhex":                        {},
	"line-filter.zhex":                 {},
	"maps.zhex":                        {},
	"modules/html-page/html.zhex":      {},
	"modules/html-page/main.zhex":      {},
	"modules/main.zhex":                {stdin: "48\n18\n"},
	"modules/math.test.zhex":           {},
	"modules/math.zhex":                {},
	"modules/md-report/main.zhex":      {},
	"modules/md-report/md.test.zhex":   {},
	"modules/md-report/md.zhex":        {},
	"modules/epub-book/main.zhex":      {},
	"modules/epub-book/epub.test.zhex": {},
	"modules/epub-book/epub.zhex":      {},
	"modules/epub-book/zip.test.zhex":  {},
	"modules/epub-book/zip.zhex":       {},
	"modules/pdf-doc/main.zhex":        {boundary: true},
	"modules/pdf-doc/pdf.test.zhex":    {},
	"modules/pdf-doc/pdf.zhex":         {},
	"modules/text-diff/diff.test.zhex": {},
	"modules/text-diff/diff.zhex":      {},
	"modules/text-diff/main.zhex":      {},
	"modules/writer/main.zhex":         {},
	"modules/writer/md.zhex":           {},
	"modules/writer/writer.test.zhex":  {},
	"modules/site-gen/html.zhex":       {},
	"modules/site-gen/main.zhex":       {boundary: true},
	"modules/site-gen/md.zhex":         {},
	"modules/site-gen/site.test.zhex":  {boundary: true},
	"modules/site-gen/site.zhex":       {},
	"palindrome.zhex":                  {stdin: "racecar\n"},
	"partials.zhex":                    {},
	"paths.zhex":                       {},
	"records.zhex":                     {},
	"recovery.zhex":                    {},
	"score-report.zhex":                {},
	"slug.zhex":                        {stdin: "Small words. Big ideas!\n"},
	"sorting.zhex":                     {},
	"temporal.zhex":                    {},
	"times-table.zhex":                 {stdin: "7\n"},
	"with-blocks.zhex":                 {},
	"word-defaults.zhex":               {},
	"xml-config.zhex":                  {},
}

// The build needs the go toolchain and its lib/wasm/wasm_exec.js; the runs
// need node. Each missing piece skips the gate, matching internal/wasm's
// requireTool convention.
var (
	enginePath string
	wasmExecJS string
	engineErr  error
	engineSkip string
)

func TestMain(m *testing.M) {
	if goBin, err := exec.LookPath("go"); err == nil {
		goroot, err := exec.Command(goBin, "env", "GOROOT").Output()
		if err != nil {
			engineErr = err
		} else {
			execJS := filepath.Join(strings.TrimSpace(string(goroot)), "lib", "wasm", "wasm_exec.js")
			if _, statErr := os.Stat(execJS); statErr != nil {
				engineSkip = "wasm_exec.js is not in the Go install"
			} else {
				wasmExecJS = execJS
				build, err := os.MkdirTemp("", "zhex-engine")
				if err != nil {
					engineErr = err
				} else {
					module := filepath.Join(build, "zhex-engine.wasm")
					cmd := exec.Command(goBin, "build", "-o", module, "./cmd/zhex/engine")
					cmd.Dir = filepath.Join("..", "..", "..")
					cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
					if out, err := cmd.CombinedOutput(); err != nil {
						engineErr = fmt.Errorf("GOOS=js go build: %v\n%s", err, out)
						os.RemoveAll(build)
					} else {
						enginePath = module
					}
				}
			}
		}
	}
	code := m.Run()
	if enginePath != "" {
		os.RemoveAll(filepath.Dir(enginePath))
	}
	os.Exit(code)
}

func engineModule(t *testing.T) {
	t.Helper()
	switch {
	case engineSkip != "":
		t.Skipf("%s; skipping", engineSkip)
	case engineErr != nil:
		t.Fatal(engineErr)
	case enginePath == "":
		t.Skip("the engine module was not built; skipping")
	}
}

// runEngineRaw executes the Node driver and returns its stdout.
func runEngineRaw(t *testing.T, mode string, args ...string) []byte {
	t.Helper()
	engineModule(t)
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed; skipping")
	}
	driver := append([]string{filepath.Join("testdata", "engine.cjs"), wasmExecJS, enginePath, mode}, args...)
	cmd := exec.Command(node, driver...)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("engine driver (%s): %v\n%s", mode, err, stderr.String())
	}
	return out.Bytes()
}

// TestEngineDifferentialExamples is the acceptance gate (#91 criterion 1):
// every examples/ file without a boundary word runs one-shot in the module
// with stdout and exit status byte-identical to the interpreter; boundary
// users must come back coded, never trapped.
func TestEngineDifferentialExamples(t *testing.T) {
	engineModule(t)
	root := filepath.Join("..", "..", "..", "examples")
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
	pinned := map[string]bool{}
	for rel := range engineTable {
		pinned[rel] = true
	}
	for _, rel := range files {
		if !pinned[rel] {
			t.Errorf("examples/%s is not classified in engineTable; classify it with its site stdin", rel)
		}
		delete(pinned, rel)
	}
	for rel := range pinned {
		t.Errorf("engineTable row examples/%s has no file on disk", rel)
	}
	if t.Failed() {
		t.Fatal("examples walk and engineTable disagree — see the errors above")
	}

	for _, rel := range files {
		row := engineTable[rel]
		t.Run(rel, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(root, filepath.FromSlash(rel))
			source, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var interpreted bytes.Buffer
			runErr := lang.RunWithModules(path, string(source), strings.NewReader(row.stdin), &interpreted, nil, nil, siblingResolve(path))
			wantOut, wantCode := interpreted.String(), exitStatus(runErr)

			dir := t.TempDir()
			stdinPath := filepath.Join(dir, "stdin.txt")
			if err := os.WriteFile(stdinPath, []byte(row.stdin), 0o600); err != nil {
				t.Fatal(err)
			}
			var result struct {
				Output string `json:"output"`
				Report string `json:"report"`
				Trace  string `json:"trace"`
				Exit   int    `json:"exit"`
			}
			if err := json.Unmarshal(runEngineRaw(t, "run", path, stdinPath), &result); err != nil {
				t.Fatal(err)
			}
			if !row.boundary {
				if result.Output != wantOut {
					t.Fatalf("engine output %q, want interpreter output %q", result.Output, wantOut)
				}
				if result.Exit != wantCode {
					t.Fatalf("engine exit %d, want interpreter exit %d", result.Exit, wantCode)
				}
				return
			}
			if result.Exit != 0 && result.Exit != 1 {
				t.Fatalf("boundary example exited %d with report %q", result.Exit, result.Report)
			}
			if result.Report != "" {
				var parsed struct{ Code string }
				if err := json.Unmarshal([]byte(result.Report), &parsed); err != nil {
					t.Fatalf("report %q is not JSON: %v", result.Report, err)
				}
				if !knownCode(parsed.Code) {
					t.Fatalf("report code %q is not in the diagnostic catalog", parsed.Code)
				}
			}
		})
	}
}

// probeResult is one runSource answer.
type probeResult struct {
	Output      string `json:"output"`
	Diagnostics string `json:"diagnostics"`
	Report      string `json:"report"`
	Trace       string `json:"trace"`
	Exit        int    `json:"exit"`
}

// runProbe runs one source string through the module.
func runProbe(t *testing.T, source, stdin string, extra ...string) probeResult {
	t.Helper()
	dir := t.TempDir()
	sourcePath := filepath.Join(dir, "probe.zhex")
	if err := os.WriteFile(sourcePath, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	stdinPath := filepath.Join(dir, "stdin.txt")
	if err := os.WriteFile(stdinPath, []byte(stdin), 0o600); err != nil {
		t.Fatal(err)
	}
	var result probeResult
	if err := json.Unmarshal(runEngineRaw(t, "run", append([]string{sourcePath, stdinPath}, extra...)...), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

// TestEngineIntShifts pins #231 in the browser engine: the five bitwise
// words agree with the interpreter wherever the engine's 64-bit shift
// ruling allows (values and masks below 2^64, counts under 64), and a
// count of 64 or more fails the coded int-shift-width diagnostic — the
// owner's width ruling for this build, where the in-process interpreter
// at full width would succeed, so those rows pin the engine directly.
func TestEngineIntShifts(t *testing.T) {
	t.Parallel()
	engineModule(t)
	for _, tc := range []struct {
		name   string
		source string
		output string
	}{
		{"bits", "print(int.and(12, 10))\nprint(int.or(12, 10))\nprint(int.xor(12, 10))\nprint(int.and(-1, 255))\nprint(int.xor(-1, 5))\n", "8\n14\n6\n255\n-6\n"},
		{"shifts under sixty-four", "print(int.shift-left(21, 0))\nprint(int.shift-right(256, 1))\nprint(int.shift-left(3, 1))\nprint(int.shift-right(-9, 1))\nprint(int.shift-left(-1, 5))\nprint(int.shift-left(1, 62))\nprint(int.shift-right(4611686018427387904, 63))\n", "21\n128\n6\n-5\n-32\n4611686018427387904\n0\n"},
		{"day-twelve shape", "let code = int.or(int.shift-left(5, 3), int.shift-left(2, 6))\nprint(int.and(int.shift-right(code, 3), 7))\nlet masked = flow code\n    int.shift-right 6\n    int.and 7\nprint(masked)\n", "5\n2\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var interpreted bytes.Buffer
			if err := lang.Run("probe.zhex", tc.source, strings.NewReader(""), &interpreted); err != nil {
				t.Fatalf("interpreter run: %v", err)
			}
			result := runProbe(t, tc.source, "")
			if result.Output != interpreted.String() || result.Output != tc.output {
				t.Fatalf("engine output %q, want %q (interpreter %q)", result.Output, tc.output, interpreted.String())
			}
			if result.Exit != 0 {
				t.Fatalf("engine exit %d, want 0; diagnostics %q", result.Exit, result.Diagnostics)
			}
		})
	}
	for _, tc := range []struct {
		name    string
		source  string
		column  int
		code    string
		message string
	}{
		{"width fence at sixty-four", "print(int.shift-left(0, 64))\n", 7, "int-shift-width", "shift count of 64 or more exceeds this build's 64-bit Int width"},
		{"width fence on the right shift", "print(int.shift-right(8, 100))\n", 7, "int-shift-width", "shift count of 64 or more exceeds this build's 64-bit Int width"},
		{"negative count is coded", "print(int.shift-left(1, -1))\n", 7, "int-shift-count", "shift count is negative"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// A failed run reports through the engine's --report=json envelope
			// (the source rides as "playground"), not the console.fail channel.
			result := runProbe(t, tc.source, "")
			if result.Exit != 1 || result.Output != "" || result.Diagnostics != "" {
				t.Fatalf("engine exit %d output %q diagnostics %q, want a failed run", result.Exit, result.Output, result.Diagnostics)
			}
			var report struct {
				Code    string `json:"code"`
				File    string `json:"file"`
				Line    int    `json:"line"`
				Column  int    `json:"column"`
				Message string `json:"message"`
			}
			if err := json.Unmarshal([]byte(result.Report), &report); err != nil {
				t.Fatalf("report %q: %v", result.Report, err)
			}
			if report.Code != tc.code || report.Message != tc.message {
				t.Fatalf("report code %q message %q, want %q / %q", report.Code, report.Message, tc.code, tc.message)
			}
			if report.File != "playground" || report.Line != 1 || report.Column != tc.column {
				t.Fatalf("report position %s:%d:%d, want playground:1:%d", report.File, report.Line, report.Column, tc.column)
			}
		})
	}
}

// TestEngineBytes pins #350's Bytes value type in the browser engine: the
// interpreter-backed engine carries bytes.* and the pinned lossy vectors.
func TestEngineBytes(t *testing.T) {
	t.Parallel()
	engineModule(t)
	source := `let b = bytes.from-list([0, 255, 65, 128]) try
print(b)
print(bytes.length(b))
print(bytes.at(b, 1))
print(b[-1])
print(b[1:3])
print(bytes.concat([b, bytes.from-utf8("ok")]) try)
print(bytes.to-utf8-lossy(bytes.from-list([255, 254]) try) == "\uFFFD\uFFFD")
print(bytes.to-utf8-lossy(bytes.from-list([226, 130]) try) == "\uFFFD")
print((data: b, n: 1))
print((inner: (data: bytes.empty(), flag: true), n: 2))
let recA = (data: bytes.from-utf8("ab"), n: 1)
let recB = (data: bytes.from-utf8("ab"), n: 1)
let recC = (data: bytes.from-utf8("ac"), n: 1)
print(recA == recB)
print(recA != recB)
print(recA == recC)
print(recA != recC)
let bad = bytes.to-utf8(bytes.from-list([255]) try) catch p
    print(error.code(p))
    "bad"
print(bad)
`
	var interpreted bytes.Buffer
	if err := lang.Run("probe.zhex", source, strings.NewReader(""), &interpreted); err != nil {
		t.Fatalf("interpreter run: %v", err)
	}
	result := runProbe(t, source, "")
	if result.Output != interpreted.String() {
		t.Fatalf("engine output %q, want interpreter %q", result.Output, interpreted.String())
	}
	if result.Exit != 0 {
		t.Fatalf("engine exit %d, want 0; diagnostics %q", result.Exit, result.Diagnostics)
	}
}

// TestEngineBufferUnifiedAccumulator pins #342's byte-backed Buffer in the
// browser engine: the interpreter-backed engine carries the accumulator
// words, the Result to-text, the line views, and the UTF-8 failures.
func TestEngineBufferUnifiedAccumulator(t *testing.T) {
	t.Parallel()
	engineModule(t)
	source := `let b = buffer.new()
buffer.append(b, "hello ")
buffer.append-bytes(b, bytes.from-list([32, 255]) try)
print(buffer.byte-length(b))
print(buffer.to-text-lossy(b) == "hello \uFFFD")
print(buffer.to-text(b) catch "binary")
print(buffer.to-bytes(b))
buffer.clear(b)
buffer.add-line(b, "")
buffer.add-line(b, "x")
print(buffer.line-count(b))
print(buffer.to-text(b) try)
buffer.append(b, "y")
print(buffer.line(b, 0) try)
buffer.set-line(b, 1, "z") try
print(buffer.to-text(b) try)
print(buffer.line(b, 9) catch "range")
print(buffer.byte-length(buffer.clear(b)))
`
	var interpreted bytes.Buffer
	if err := lang.Run("probe.zhex", source, strings.NewReader(""), &interpreted); err != nil {
		t.Fatalf("interpreter run: %v", err)
	}
	result := runProbe(t, source, "")
	if result.Output != interpreted.String() {
		t.Fatalf("engine output %q, want interpreter %q", result.Output, interpreted.String())
	}
	if result.Exit != 0 {
		t.Fatalf("engine exit %d, want 0; diagnostics %q", result.Exit, result.Diagnostics)
	}
}

// TestEngineSetWords pins #235a in the browser engine: the six set words
// flow through the evaluator (no engine code of their own), so the
// differential oracle covers build, dedupe, remove, contains, length,
// insertion-order values, the print braces, and the REPL-style echo path
// stays out of run mode.
func TestEngineSetWords(t *testing.T) {
	t.Parallel()
	engineModule(t)
	source := "var s: Set<Int> = set.new()\nvar i = 0\nwhile i < 50\n    set.add(s, i % 17)\n    i = i + 1\nprint(set.length(s))\nprint(set.contains(s, 16))\nset.remove(s, 16)\nprint(set.contains(s, 16))\nvar total = 0\nlet xs = set.values(s)\nvar j = 0\nwhile j < list.length(xs)\n    total = total + xs[j]\n    j = j + 1\nprint(total)\nprint(s)\nvar names: Set<String> = set.new()\nset.add(names, \"Ada\")\nset.add(names, \"Bo\")\nset.add(names, \"Ada\")\nprint(set.length(names))\nprint(names)\nvar flags: Set<Bool> = set.new()\nset.add(flags, true)\nset.add(flags, false)\nset.add(flags, true)\nprint(set.length(flags))\nprint(flags)\nlet empty: Set<Int> = set.new()\nprint(set.length(empty))\nprint(set.contains(empty, 1))\nprint(empty)\n"
	var interpreted bytes.Buffer
	if err := lang.Run("probe.zhex", source, strings.NewReader(""), &interpreted); err != nil {
		t.Fatalf("interpreter run: %v", err)
	}
	result := runProbe(t, source, "")
	if result.Output != interpreted.String() {
		t.Fatalf("engine output %q, want %q", result.Output, interpreted.String())
	}
	if result.Exit != 0 {
		t.Fatalf("engine exit %d, want 0; diagnostics %q", result.Exit, result.Diagnostics)
	}
}

// TestEngineLoaderWorkerBranch pins the loader in a classic Web Worker
// (#224), where there is no `document` for a script tag: loadEngine runs the
// runtime file through importScripts, fetches the module, and returns the
// running engine — the playground's worker loads through this one loader,
// never a copy of its steps.
func TestEngineLoaderWorkerBranch(t *testing.T) {
	t.Parallel()
	engineModule(t)
	dir := t.TempDir()
	shipped := func(source, name string) string {
		t.Helper()
		data, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(dir, name)
		if err := os.WriteFile(target, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return target
	}
	wantExec := shipped(wasmExecJS, "zhex-engine-exec.js")
	wantWasm := shipped(enginePath, "zhex-engine.wasm")
	var result struct {
		Imported                   []string `json:"imported"`
		Fetched                    []string `json:"fetched"`
		Deduped                    bool     `json:"deduped"`
		Output                     string   `json:"output"`
		Missing                    string   `json:"missing"`
		HTTPErr                    string   `json:"httpErr"`
		RunReject                  string   `json:"runReject"`
		CloneCalls                 int      `json:"cloneCalls"`
		ReadyHookCleared           bool     `json:"readyHookCleared"`
		NonWasmReady               bool     `json:"nonWasmReady"`
		RunThrow                   string   `json:"runThrow"`
		ReadyHookClearedAfterThrow bool     `json:"readyHookClearedAfterThrow"`
	}
	if err := json.Unmarshal(runEngineRaw(t, "loader", dir), &result); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.Imported, []string{wantExec}) || !reflect.DeepEqual(result.Fetched, []string{wantWasm}) {
		t.Fatalf("loader asked importScripts for %v and fetch for %v, want [%s] and [%s]", result.Imported, result.Fetched, wantExec, wantWasm)
	}
	if !result.Deduped {
		t.Fatal("concurrent loadEngine calls did not deduplicate to one fetch/instance")
	}
	if result.Output != "loader\n" {
		t.Fatalf("engine from the loader printed %q, want %q", result.Output, "loader\n")
	}
	if result.Missing == "" {
		t.Fatal("a runtime file that cannot load resolved loadEngine instead of rejecting it")
	}
	if !strings.Contains(result.HTTPErr, "HTTP 404") {
		t.Fatalf("HTTP 404 fetch error = %q, want HTTP 404", result.HTTPErr)
	}
	if !strings.Contains(result.RunReject, "boom") {
		t.Fatalf("go.run rejection = %q, want boom", result.RunReject)
	}
	if result.CloneCalls != 0 {
		t.Fatalf("loader cloned Response %d times, want 0", result.CloneCalls)
	}
	if !result.ReadyHookCleared || !result.ReadyHookClearedAfterThrow {
		t.Fatalf("__zhexReady hook was not cleared (reject=%v throw=%v)", result.ReadyHookCleared, result.ReadyHookClearedAfterThrow)
	}
	if !result.NonWasmReady {
		t.Fatal("non-application/wasm Response fallback with __zhexReady did not resolve cleanly")
	}
	if !strings.Contains(result.RunThrow, "sync boom") {
		t.Fatalf("synchronous go.run throw = %q, want sync boom", result.RunThrow)
	}
}

func TestEngineJSGuardsAndSessionClose(t *testing.T) {
	t.Parallel()
	var got struct {
		Echo      string `json:"echo"`
		Alive     string `json:"alive"`
		HasHandle bool   `json:"hasHandle"`
	}
	if err := json.Unmarshal(runEngineRaw(t, "guards"), &got); err != nil {
		t.Fatal(err)
	}
	if got.Echo != "3" || got.Alive != "alive\n" || !got.HasHandle {
		t.Fatalf("guards result = %+v, want echo=3 alive=alive\\n hasHandle=true", got)
	}
}

// TestEngineRunSourceTrace pins the opt-in trace: off by default, on it
// streams the --trace JSONL vocabulary.
func TestEngineRunSourceTrace(t *testing.T) {
	t.Parallel()
	source := "let x = 1\nprint(x)\n"
	if result := runProbe(t, source, ""); result.Output != "1\n" || result.Trace != "" {
		t.Fatalf("traceless run gave %+v", result)
	}
	result := runProbe(t, source, "", "--trace")
	if result.Output != "1\n" || !strings.Contains(result.Trace, `"event":"binding"`) {
		t.Fatalf("traced run gave output %q trace %q", result.Output, result.Trace)
	}
}

// TestEngineBoundaryWords pins each fence: every fenced word fails one-shot
// with code not-available-in-build, file.stream the same, while the catch
// path, the lexical path words, and read-line against the supplied stdin
// keep working.
func TestEngineBoundaryWords(t *testing.T) {
	t.Parallel()
	run := func(t *testing.T, source, stdin string) (output, report string, exit int) {
		t.Helper()
		result := runProbe(t, source, stdin)
		return result.Output, result.Report, result.Exit
	}
	reportCode := func(t *testing.T, report string) string {
		t.Helper()
		var parsed struct{ Code string }
		if err := json.Unmarshal([]byte(report), &parsed); err != nil {
			t.Fatalf("report %q is not JSON: %v", report, err)
		}
		return parsed.Code
	}
	fenced := map[string]string{
		"file.read":        `let v = file.read("x") try`,
		"file.open":        `let v = file.open("x") try`,
		"file.write":       `let v = file.write("x", "x") try`,
		"file.write-bytes": `let v = file.write-bytes(bytes.empty(), "x", true) try`,
		"file.list":        `let v = file.list("x") try`,
		"file.exists":      `let v = file.exists("x") try`,
		"file.size":        `let v = file.size("x") try`,
		"file.modified":    `let v = file.modified("x") try`,
		"file.free-space":  `let v = file.free-space("x") try`,
		"file.make-folder": `let v = file.make-folder("x") try`,
		"file.delete":      `let v = file.delete("x") try`,
		"file.delete-tree": `let v = file.delete-tree("x") try`,
		"file.move":        `let v = file.move("x", "y") try`,
		"file.sync":        `let v = file.sync("x") try`,
		// #340: permission bits and advisory locking are interpreter/native
		// words; file.unlock fences through a Lock-typed helper word
		"file.set-mode":            `let v = file.set-mode("x", 0o600) try`,
		"file.write-private":       `let v = file.write-private("c", "x") try`,
		"file.make-folder-private": `let v = file.make-folder-private("x") try`,
		"file.make-temp-folder":    `let v = file.make-temp-folder("p-") try`,
		"file.lock":                `let l = file.lock("x") try`,
		// file.unlock cannot be reached at runtime here: file.lock fences
		// first, so no Lock value can exist in this build — the word stays
		// in engineBoundaryWords with the other #340 fences.
		"console.arg":   `let v = console.arg(0) try`,
		"env.load":      `let v = env.load("x") try`,
		"env.all":       `let v = env.all()`,
		"proc.open-url": `let v = proc.open-url("https://example.com") try`,
		"proc.run":      "let m: Map<String, String> = {}\nlet v = proc.run([\"true\"], \".\", 1000, \"\", 1000, false, true, m) try",
		// #352 streaming child processes: no process host subset in the
		// engine build, so no Proc value can exist here either —
		// proc.close-stdin and proc.kill stay in the pinned boundary list
		// without a reachable runtime row.
		"proc.spawn": `let v = proc.spawn(["true"], ".", true, {"A": "1"}, "discard") try`,
		"proc.write-line": `let child = proc.spawn(["true"], ".", true, {"A": "1"}, "discard") try
let v = proc.write-line(child, "x") try`,
		"proc.write-bytes": `let child = proc.spawn(["true"], ".", true, {"A": "1"}, "discard") try
let v = proc.write-bytes(child, bytes.from-list([1]) try) try`,
		"proc.read-line": `let child = proc.spawn(["true"], ".", true, {"A": "1"}, "discard") try
let v = proc.read-line(child) try`,
		"proc.wait": `let child = proc.spawn(["true"], ".", true, {"A": "1"}, "discard") try
let v = proc.wait(child) try`,
		"proc.ended": `let child = proc.spawn(["true"], ".", true, {"A": "1"}, "discard") try
let v = proc.ended(child)`,
		// #335 byte reads: no byte-read host subset in the engine build. A
		// File can only come from a fenced opener, so the read-chunk row
		// opens through one; the pinned boundary list proves each name.
		"file.read-bytes": `let v = file.read-bytes("x") try`,
		"file.read-lossy": `let v = file.read-lossy("x") try`,
		"file.open-bytes": `let v = file.open-bytes("x") try`,
		"file.read-chunk": `let v = file.read-chunk(file.open-bytes("x") try) try`,
		// #334: a blocking timer would stall the synchronous worker, and no
		// OS signal can interrupt it here
		"duration.sleep": `let v = duration.sleep(duration.new(0)) try`,
		// #331: the net HTTP client seam has no networking path in the browser
		"net.fetch": `let empty: Map<String, List<String>> = {}
let v = net.fetch("GET", "http://127.0.0.1:1/x", empty, bytes.empty()) try`,
		// #341: no server sockets in the browser engine — the seam words
		// fence by name. net.listen is the one word reachable without a
		// listener or request; the rest cannot be constructed here (no
		// NetListener/NetRequest value can exist), and all stay in
		// engineBoundaryWords with the other fences.
		"net.listen": `let v = net.listen("127.0.0.1", 0) try`,
		// #332: the streaming body readers fence with the seam. A NetStream
		// can only come from a fenced fetch, so each reader row reaches the
		// fence through one; partial creation itself dispatches nothing (the
		// pinned boundary list proves each name).
		"net.read-line": `let empty: Map<String, List<String>> = {}
let v = net.read-line(net.response-stream(net.fetch("GET", "http://127.0.0.1:1/x", empty, bytes.empty()) try)) try`,
		"net.read-chunk": `let empty: Map<String, List<String>> = {}
let v = net.read-chunk(net.response-stream(net.fetch("GET", "http://127.0.0.1:1/x", empty, bytes.empty()) try)) try`,
		"net.used": `let empty: Map<String, List<String>> = {}
let v = net.used(net.response-stream(net.fetch("GET", "http://127.0.0.1:1/x", empty, bytes.empty()) try))`,
		"net.close": `let empty: Map<String, List<String>> = {}
net.close(net.response-stream(net.fetch("GET", "http://127.0.0.1:1/x", empty, bytes.empty()) try))`}
	for word, statement := range fenced {
		t.Run(word, func(t *testing.T) {
			_, report, _ := run(t, statement+"\n", "")
			if code := reportCode(t, report); code != "not-available-in-build" {
				t.Fatalf("report code = %q, want not-available-in-build: %s", code, report)
			}
		})
	}
	t.Run("file.stream", func(t *testing.T) {
		_, report, _ := run(t, "for line in file.stream(\"x.txt\")\n    print(line)\n", "")
		if code := reportCode(t, report); code != "not-available-in-build" {
			t.Fatalf("report code = %q, want not-available-in-build", code)
		}
	})
	t.Run("catch selects the fallback", func(t *testing.T) {
		output, _, exit := run(t, "let t = file.read(\"x\") catch \"none\"\nprint(t)\n", "")
		if output != "none\n" || exit != 0 {
			t.Fatalf("catch run gave output %q exit %d", output, exit)
		}
	})
	t.Run("env.all is a hard diagnostic", func(t *testing.T) {
		output, report, exit := run(t, "let m = env.all()\nprint(map.length(m))\n", "")
		if output != "" || exit != 1 {
			t.Fatalf("env.all gave output %q exit %d, want a failed run", output, exit)
		}
		if code := reportCode(t, report); code != "not-available-in-build" {
			t.Fatalf("report code = %q, want not-available-in-build", code)
		}
	})
	t.Run("proc.spawn fence is catchable", func(t *testing.T) {
		output, _, exit := run(t, "word start()\n    let child = proc.spawn([\"true\"], \".\", true, {\"A\": \"1\"}, \"discard\") try\n    proc.kill(child)\nstart() catch problem\n    print(\"fenced:\" + error.code(problem))\n", "")
		if output != "fenced:not-available-in-build\n" || exit != 0 {
			t.Fatalf("caught proc.spawn fence gave output %q exit %d", output, exit)
		}
	})
	t.Run("proc.open-url fence is catchable", func(t *testing.T) {
		output, _, exit := run(t, "let u = proc.open-url(\"https://example.com\") catch problem\n    print(\"fenced:\" + error.code(problem))\n", "")
		if output != "fenced:not-available-in-build\n" || exit != 0 {
			t.Fatalf("caught proc.open-url fence gave output %q exit %d", output, exit)
		}
	})
	t.Run("a fenced net.listen is catchable", func(t *testing.T) {
		output, _, exit := run(t, "let l = net.listen(\"127.0.0.1\", 0) catch problem\n    print(\"fenced:\" + error.code(problem))\n    console.exit(0)\n", "")
		if output != "fenced:not-available-in-build\n" || exit != 0 {
			t.Fatalf("caught net.listen fence gave output %q exit %d", output, exit)
		}
	})
	t.Run("lexical path words work", func(t *testing.T) {
		output, _, exit := run(t, "print(file.join(\"a\", \"b\"))\n", "")
		if output != "a/b\n" || exit != 0 {
			t.Fatalf("file.join run gave output %q exit %d", output, exit)
		}
	})
	t.Run("a fenced sleep is catchable", func(t *testing.T) {
		output, _, exit := run(t, "duration.sleep(duration.from-milliseconds(10)) catch problem\n    print(\"fenced:\" + error.code(problem))\nprint(\"after\")\n", "")
		if output != "fenced:not-available-in-build\nafter\n" || exit != 0 {
			t.Fatalf("caught sleep fence gave output %q exit %d", output, exit)
		}
	})
	t.Run("a fenced net.fetch is catchable", func(t *testing.T) {
		output, _, exit := run(t, "word status() -> Int\n    let empty: Map<String, List<String>> = {}\n    let r = net.fetch(\"GET\", \"http://127.0.0.1:1/x\", empty, bytes.empty()) try\n    net.status(r)\nlet code = status() catch problem\n    print(\"fenced:\" + error.code(problem))\n    -1\nprint(code)\nprint(\"after\")\n", "")
		if output != "fenced:not-available-in-build\n-1\nafter\n" || exit != 0 {
			t.Fatalf("caught net fence gave output %q exit %d", output, exit)
		}
	})
	t.Run("the pure duration words keep working", func(t *testing.T) {
		output, _, exit := run(t, "print(duration.to-string(duration.from-milliseconds(250)))\nprint(duration.to-milliseconds(duration.from-milliseconds(-1500)))\n", "")
		if output != "250ms\n-1500\n" || exit != 0 {
			t.Fatalf("duration millisecond words gave output %q exit %d", output, exit)
		}
	})
	t.Run("read-line reads the supplied stdin", func(t *testing.T) {
		output, _, exit := run(t, "let name = read-line(\"\") try\nprint(name)\n", "Ada\n")
		if output != "Ada\n" || exit != 0 {
			t.Fatalf("read-line run gave output %q exit %d", output, exit)
		}
	})
	t.Run("read-line past the stdin fails coded end-of-input", func(t *testing.T) {
		output, report, exit := run(t, "let a = read-line(\"\") try\nlet b = read-line(\"\") try\nprint(a)\n", "Ada\n")
		if output != "" || exit != 1 {
			t.Fatalf("second read-line gave output %q exit %d", output, exit)
		}
		if code := reportCode(t, report); code != "console-input" {
			t.Fatalf("report code = %q, want console-input", code)
		}
	})
}

// TestEngineDurationMillisecondWords pins temporal parity for the
// millisecond words (#334) in the interpreter-backed browser engine: the
// values, the round trip, partials, and the out-of-range diagnostic match
// the interpreter exactly.
func TestEngineDurationMillisecondWords(t *testing.T) {
	t.Parallel()
	engineModule(t)
	source := `print(duration.to-string(duration.from-milliseconds(0)))
print(duration.to-string(duration.from-milliseconds(1)))
print(duration.to-string(duration.from-milliseconds(-1)))
print(duration.to-string(duration.from-milliseconds(1500)))
print(duration.to-string(duration.from-milliseconds(9223372036854)))
print(duration.to-milliseconds(duration.from-milliseconds(-9223372036854)))
print(duration.to-string(duration.from-milliseconds(duration.to-milliseconds(duration.parse("-2m3.5s") try))))
let ms = duration.from-milliseconds _
print(duration.to-string(ms(3)))
`
	var interpreted bytes.Buffer
	if err := lang.Run("probe.zhex", source, strings.NewReader(""), &interpreted); err != nil {
		t.Fatalf("interpreter run: %v", err)
	}
	result := runProbe(t, source, "")
	if result.Output != interpreted.String() {
		t.Fatalf("engine output %q, want interpreter %q", result.Output, interpreted.String())
	}
	if result.Exit != 0 {
		t.Fatalf("engine exit %d, want 0; diagnostics %q", result.Exit, result.Diagnostics)
	}
	// the out-of-range shape is the interpreter's temporal-range diagnostic
	// (the engine keeps the 128-bit Int, so the literal is refused exactly
	// as zhex run refuses it)
	bad := "print(\"before\")\nlet d = duration.from-milliseconds(9223372036855)\n"
	var badInterpreted bytes.Buffer
	badErr := lang.Run("probe.zhex", bad, strings.NewReader(""), &badInterpreted)
	if badErr == nil {
		t.Fatal("interpreter accepted an out-of-range millisecond count")
	}
	badResult := runProbe(t, bad, "")
	if badResult.Output != badInterpreted.String() || badResult.Exit != 1 {
		t.Fatalf("engine out-of-range run gave output %q exit %d, want %q exit 1", badResult.Output, badResult.Exit, badInterpreted.String())
	}
	var report struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(badResult.Report), &report); err != nil {
		t.Fatalf("report %q: %v", badResult.Report, err)
	}
	if report.Code != "temporal-range" || report.Message != "duration is outside the supported range" {
		t.Fatalf("report = %+v", report)
	}
}

// TestEngineSessionLaws drives scripted entries through the module's session
// seam and through the interpreter's own Session, requiring identical law:
// echo values, the redefined note in the output buffer, module adoption
// through the host resolve hook, stdin reads, survival past a runtime
// failure, and a requested exit.
func TestEngineSessionLaws(t *testing.T) {
	t.Parallel()
	mathPath, err := filepath.Abs(filepath.Join("..", "..", "..", "examples", "modules", "math.zhex"))
	if err != nil {
		t.Fatal(err)
	}
	entries := []map[string]any{
		{"source": "word double(n: Int) -> Int\n    n * 2\n"},
		{"source": "double(21)\n"},
		{"source": "use math\n"},
		{"source": "math.gcd(48, 18)\n"},
		{"source": "word double(n: Int) -> Int\n    n * 3\n", "words": true},
		{"source": "double(21)\n"},
		{"source": "let n = read-line(\"> \") try\nprint(n)\n"},
		{"source": "1 / 0\n"},
		{"source": "2 + 2\n"},
		{"source": "console.exit(3)\n"},
	}
	dir := t.TempDir()
	jobPath := filepath.Join(dir, "job.json")
	job, err := json.Marshal(map[string]any{"stdin": "41\n", "modules": map[string]string{"math": mathPath}, "entries": entries})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jobPath, job, 0o600); err != nil {
		t.Fatal(err)
	}

	// the oracle: the same entries against the interpreter's own session
	var out, diagnostics bytes.Buffer
	oracle := lang.NewSession(strings.NewReader("41\n"), &out, nil, func(name string) (lang.ModuleSource, bool) {
		if name != "math" {
			return lang.ModuleSource{}, false
		}
		source, err := os.ReadFile(mathPath)
		if err != nil {
			return lang.ModuleSource{}, false
		}
		return lang.ModuleSource{Path: mathPath, Source: string(source)}, true
	})
	oracle.SetDiagnostics(&diagnostics)
	var want []map[string]any
	for _, entry := range entries {
		echo, err := oracle.Enter(entry["source"].(string))
		result := map[string]any{"echo": echo, "error": "", "report": nil, "exit": nil, "output": out.String(), "diagnostics": diagnostics.String()}
		out.Reset()
		diagnostics.Reset()
		if err != nil {
			var requested *lang.ExitError
			if errors.As(err, &requested) {
				result["exit"] = requested.Status
			} else {
				result["error"] = err.Error()
				if report, ok := lang.Report(err); ok {
					result["report"] = report
				}
			}
		}
		if _, capture := entry["words"]; capture {
			result["words"] = oracle.Words()
		}
		want = append(want, result)
	}
	wantJSON, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	got := runEngineRaw(t, "session", jobPath)
	if !jsonEqual(t, got, wantJSON) {
		t.Fatalf("session results differ:\nengine:      %s\ninterpreter: %s", got, wantJSON)
	}
	joined := fmt.Sprint(want[4]["words"])
	if !strings.Contains(joined, "double(n: Int) -> Int") || !strings.Contains(joined, "math.gcd(a: Int, b: Int) -> Int") {
		t.Fatalf("words listing after adoption misses entries: %v", want[4]["words"])
	}
}

// interactiveResult is one interactive harness answer.
type interactiveResult struct {
	Chunks         []string `json:"chunks"`
	ChunksAtSettle []string `json:"chunksAtSettle"`
	LoopLagMs      int      `json:"loopLagMs"`
	LateDeliverMs  int      `json:"lateDeliverMs"`
	Result         struct {
		Output      string `json:"output"`
		Diagnostics string `json:"diagnostics"`
		Report      string `json:"report"`
		Trace       string `json:"trace"`
		Exit        int    `json:"exit"`
	} `json:"result"`
}

// runInteractiveJob drives the module's interactive mode and decodes it.
func runInteractiveJob(t *testing.T, job map[string]any) interactiveResult {
	t.Helper()
	dir := t.TempDir()
	jobPath := filepath.Join(dir, "job.json")
	encoded, err := json.Marshal(job)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jobPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	var result interactiveResult
	if err := json.Unmarshal(runEngineRaw(t, "interactive", jobPath), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

// TestEngineInteractiveRun is the #122 acceptance: a program that reads
// mid-run parks on delivered input — the prompt is written while no line has
// been delivered (the park is observable), the JS loop stays free during the
// wait (no busy-wait), and the joined output and exit status are
// byte-identical to the same program piped through the interpreter.
func TestEngineInteractiveRun(t *testing.T) {
	t.Parallel()
	source := "let a = read-line(\"> \") try\nprint(a)\nlet b = read-line(\"> \") try\nprint(text.length(b))\n"
	var interpreted bytes.Buffer
	runErr := lang.Run("interactive.zhex", source, strings.NewReader("Ada\nfour\n"), &interpreted)
	if runErr != nil {
		t.Fatalf("interpreter run failed: %v", runErr)
	}
	assert := func(t *testing.T, got interactiveResult) {
		t.Helper()
		if joined := strings.Join(got.Chunks, ""); joined != interpreted.String() {
			t.Fatalf("engine output %q, want interpreter output %q", joined, interpreted.String())
		}
		if got.Result.Output != interpreted.String() {
			t.Fatalf("engine result output %q, want %q", got.Result.Output, interpreted.String())
		}
		if got.Result.Exit != 0 {
			t.Fatalf("engine exit %d, want 0", got.Result.Exit)
		}
		if len(got.Chunks) < 4 {
			t.Fatalf("output arrived as %d chunk(s) (%v) — writes must stream as they happen", len(got.Chunks), got.Chunks)
		}
	}
	t.Run("delivered after the park", func(t *testing.T) {
		got := runInteractiveJob(t, map[string]any{"source": source, "lines": []string{"Ada", "four"}, "settleMs": 50})
		if joined := strings.Join(got.ChunksAtSettle, ""); joined != "> " {
			t.Fatalf("output before the first delivery = %q, want the parked prompt \"> \"", joined)
		}
		if got.LoopLagMs > 2000 {
			t.Fatalf("event loop lagged %dms while the program waited — the park spins", got.LoopLagMs)
		}
		assert(t, got)
	})
	t.Run("delivered eagerly before the park", func(t *testing.T) {
		assert(t, runInteractiveJob(t, map[string]any{"source": source, "lines": []string{"Ada", "four"}, "eager": true}))
	})
}

// TestEngineInteractiveRunEOF pins the close contract: ending the delivered
// stream drives the same end-of-file law as piped stdin running out — the
// reason detail surfaces byte-identically, and an unhandled read past close
// fails with the coded console-input report and exit 1.
func TestEngineInteractiveRunEOF(t *testing.T) {
	t.Parallel()
	t.Run("close yields the end-of-file reason", func(t *testing.T) {
		source := "let first = read-line(\"\") try\nprint(first)\nlet second = read-line(\"\") catch e\n    error.detail(e, \"reason\")\nprint(second)\n"
		var interpreted bytes.Buffer
		if err := lang.Run("eof.zhex", source, strings.NewReader("a\n"), &interpreted); err != nil {
			t.Fatal(err)
		}
		got := runInteractiveJob(t, map[string]any{"source": source, "lines": []string{"a"}})
		if joined := strings.Join(got.Chunks, ""); joined != interpreted.String() || joined != "a\nend-of-file\n" {
			t.Fatalf("engine output %q, want interpreter output %q", joined, interpreted.String())
		}
		if got.Result.Exit != 0 {
			t.Fatalf("engine exit %d, want 0", got.Result.Exit)
		}
	})
	t.Run("unhandled read past close fails coded", func(t *testing.T) {
		source := "let first = read-line(\"\") try\nprint(first)\nlet second = read-line(\"\") try\nprint(second)\n"
		var interpreted bytes.Buffer
		runErr := lang.Run("eof.zhex", source, strings.NewReader("a\n"), &interpreted)
		got := runInteractiveJob(t, map[string]any{"source": source, "lines": []string{"a"}})
		if joined := strings.Join(got.Chunks, ""); joined != interpreted.String() {
			t.Fatalf("engine output %q, want interpreter output %q", joined, interpreted.String())
		}
		if got.Result.Exit != exitStatus(runErr) || got.Result.Exit != 1 {
			t.Fatalf("engine exit %d, want %d", got.Result.Exit, exitStatus(runErr))
		}
		var parsed struct{ Code string }
		if err := json.Unmarshal([]byte(got.Result.Report), &parsed); err != nil {
			t.Fatalf("report %q is not JSON: %v", got.Result.Report, err)
		}
		if parsed.Code != "console-input" {
			t.Fatalf("report code %q, want console-input", parsed.Code)
		}
	})
}

// TestEngineInteractiveLateDeliverNeverParks pins the end-of-life laws of
// the handle: a deliver that arrives after the run finished — or after
// close() — returns instead of parking its goroutine on the full line
// channel (a parked js.FuncOf callback blocks the JS event loop forever),
// and the deliver/close wrappers are Released at run end and at close, so
// each run's functions stop leaking for the module's lifetime.
func TestEngineInteractiveLateDeliverNeverParks(t *testing.T) {
	t.Parallel()
	late := func(t *testing.T, got interactiveResult) {
		t.Helper()
		if got.LateDeliverMs > 2000 {
			t.Fatalf("late deliver took %dms — it parked", got.LateDeliverMs)
		}
	}
	t.Run("deliver after the run finished returns", func(t *testing.T) {
		got := runInteractiveJob(t, map[string]any{"source": "print(\"done\")\n", "lines": []string{}, "close": false, "lateDeliver": 20, "settleMs": 50})
		if joined := strings.Join(got.Chunks, ""); joined != "done\n" {
			t.Fatalf("engine output %q, want done", joined)
		}
		if got.Result.Exit != 0 {
			t.Fatalf("engine exit %d, want 0", got.Result.Exit)
		}
		late(t, got)
	})
	t.Run("deliver after close returns", func(t *testing.T) {
		got := runInteractiveJob(t, map[string]any{"source": "let a = read-line(\"\") try\nprint(a)\n", "lines": []string{"a"}, "lateDeliver": 20})
		if joined := strings.Join(got.Chunks, ""); joined != "a\n" {
			t.Fatalf("engine output %q, want a", joined)
		}
		if got.Result.Exit != 0 {
			t.Fatalf("engine exit %d, want 0", got.Result.Exit)
		}
		late(t, got)
	})
}

// TestEngineProbes compares the module's continuation probes against the
// interpreter's own IsIncomplete/DelimiterIndent/LastStatementIndent on the
// same sources — the CLI REPL's editable-indentation law.
func TestEngineProbes(t *testing.T) {
	t.Parallel()
	sources := []string{
		"word f() -> Int\n",
		"1 + 1\n",
		"let x = [1,\n",
		"let x = [1]\n",
		"word f() -> Int\n    42\n",
		"let a = 1\nprint(a)\n",
		"let xs: List<Int> = collect\n",
		"let xs: List<Int> = collect\n\n",
		"let xs = collect\n    1\n",
		"let ys = [x for x in xs\n",
		"let ys = [x for x in [1, 2]]\n",
	}
	want := make([]map[string]any, 0, len(sources))
	for _, source := range sources {
		_, err := lang.Compile("repl", source)
		indent, open := lang.DelimiterIndent(source, err)
		last, has := lang.LastStatementIndent(source)
		want = append(want, map[string]any{
			"incomplete":          lang.IsIncomplete(err),
			"delimiterIndent":     nullableInt(indent, open),
			"lastStatementIndent": nullableInt(last, has),
		})
	}
	inputJSON, err := json.Marshal(sources)
	if err != nil {
		t.Fatal(err)
	}
	wantJSON, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sourcesPath := filepath.Join(dir, "sources.json")
	if err := os.WriteFile(sourcesPath, inputJSON, 0o600); err != nil {
		t.Fatal(err)
	}
	got := runEngineRaw(t, "probes", sourcesPath)
	if !jsonEqual(t, got, wantJSON) {
		t.Fatalf("probe results differ:\nengine:      %s\ninterpreter: %s", got, wantJSON)
	}
}

// siblingResolve mirrors the CLI's module reader for the oracle runs.
func siblingResolve(entryPath string) func(string) (lang.ModuleSource, bool) {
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

func nullableInt(value int, ok bool) any {
	if !ok {
		return nil
	}
	return value
}

func exitStatus(err error) int {
	var requested *lang.ExitError
	if errors.As(err, &requested) {
		return requested.Status
	}
	if err != nil {
		return 1
	}
	return 0
}

func knownCode(code string) bool {
	for _, known := range lang.DiagnosticCodes() {
		if known == code {
			return true
		}
	}
	return false
}

func jsonEqual(t *testing.T, a, b []byte) bool {
	t.Helper()
	var va, vb any
	if err := json.Unmarshal(a, &va); err != nil {
		t.Fatalf("engine JSON %q: %v", a, err)
	}
	if err := json.Unmarshal(b, &vb); err != nil {
		t.Fatalf("oracle JSON %q: %v", b, err)
	}
	return reflect.DeepEqual(va, vb)
}

// TestEngineBranchStatementOrdinaryLines pins #226 in the browser engine:
// a branch on an ordinary line drops what its arms produce, so the arms
// may end with any type - in a loop body, at the top level, nested in an
// arm, and as every line of a Unit word. Every run is differential against
// the interpreter in this process.
func TestEngineBranchStatementOrdinaryLines(t *testing.T) {
	t.Parallel()
	engineModule(t)
	cases := []struct {
		name   string
		source string
		output string
	}{
		{"loop", "let xs = [1]\nfor n in range(0, 4)\n    if n > 1\n        list.append xs, n\nprint(int.to-string(list.length(xs)))\n", "3\n"},
		{"arms", "let xs = [1]\nif xs[0] == 1\n    list.append(xs, 9)\n    print(1)\nelse\n    print(\"one\")\nprint(int.to-string(list.length(xs)))\n", "1\n2\n"},
		{"match", "type Shape = choice\n    Dot\n    Ring(radius: Int)\n\nlet shapes = [Shape.Dot, Shape.Ring(3)]\nlet seen: List<Shape> = []\nfor s in shapes\n    match s\n        case Shape.Dot\n            print(\"dot\")\n        case Shape.Ring(radius)\n            list.append(seen, Shape.Dot)\n            print(int.to-string(radius))\nprint(int.to-string(list.length(seen)))\n", "dot\n3\n1\n"},
		{"unit words", "word store(xs: List<Int>, keep: Bool) -> Unit\n    if keep\n        list.append(xs, 7)\n    else\n        print(\"dropped\")\n\nlet xs = [1]\nstore(xs, true)\nstore(xs, false)\nword fill(xs: List<Int>) -> Unit\n    list.append(xs, 5)\nfill(xs)\nword unit() -> Unit\n    int.to-string(1)\nunit()\nprint(int.to-string(list.length(xs)))\n", "dropped\n3\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var interpreted bytes.Buffer
			runErr := lang.Run("probe.zhex", tc.source, strings.NewReader(""), &interpreted)
			wantOut, wantCode := interpreted.String(), exitStatus(runErr)
			if runErr != nil {
				t.Fatalf("interpreter run: %v", runErr)
			}
			result := runProbe(t, tc.source, "")
			if result.Output != wantOut || result.Output != tc.output {
				t.Fatalf("engine output %q, want %q (interpreter %q)", result.Output, tc.output, wantOut)
			}
			if result.Exit != wantCode {
				t.Fatalf("engine exit %d, want %d", result.Exit, wantCode)
			}
		})
	}
}

// TestEngineListEnds pins #159's surviving end words in the browser
// engine: first/last read the ends without changing the list, and the
// empty-list failure comes back coded (family list-range), never
// trapped. Every run is differential against the interpreter in this
// process.
func TestEngineListEnds(t *testing.T) {
	t.Parallel()
	engineModule(t)
	cases := []struct {
		name   string
		source string
		output string
	}{
		{"ends", "let xs = [1, 2, 3]\nprint(list.first(xs))\nprint(list.last(xs))\nprint(list.length(xs))\nlet words = [\"a\", \"b\", \"c\"]\nprint(list.last(words))\nprint(list.length(words))\n", "1\n3\n3\nc\n3\n"},
		{"grow only", "let xs: List<Int> = list.new()\nfor n in [1, 2, 3]\n    list.append(xs, n)\nprint(list.first(xs))\nprint(list.last(xs))\nprint(list.length(xs))\n", "1\n3\n3\n"},
		{"empty first coded", "let xs: List<Int> = []\nlet head = list.first(xs) catch problem\n    print(error.code(problem))\n    0\nprint(head)\n", "list-range\n0\n"},
		{"empty last coded", "let xs: List<String> = []\nlet tail = list.last(xs) catch problem\n    print(error.code(problem))\n    \"\"\nprint(tail)\n", "list-range\n\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var interpreted bytes.Buffer
			runErr := lang.Run("probe.zhex", tc.source, strings.NewReader(""), &interpreted)
			wantOut, wantCode := interpreted.String(), exitStatus(runErr)
			if runErr != nil {
				t.Fatalf("interpreter run: %v", runErr)
			}
			result := runProbe(t, tc.source, "")
			if result.Output != wantOut || result.Output != tc.output {
				t.Fatalf("engine output %q, want %q (interpreter %q)", result.Output, tc.output, wantOut)
			}
			if result.Exit != wantCode {
				t.Fatalf("engine exit %d, want %d", result.Exit, wantCode)
			}
		})
	}
}

func TestEngineComprehensions(t *testing.T) {
	t.Parallel()
	engineModule(t)
	source := `let ys = [x * 10 + y for x in [1, 2, 3] if x > 1 for y in [4, 5] if y > 4]
print(list.length(ys))
print(ys[0])
print(ys[1])
let flat = [...row for row in [[1, 2], [3]]]
print(list.length(flat))
print(flat[2])
let m: Map<Int, String> = {2: "b", 1: "a"}
let labels = [int.to-string(k) + ":" + v for k, v in m if k > 0]
print(labels[0])
print(labels[1])
let doubled = [[x * 2 for x in row] for row in [[1, 2], [3]]]
print(doubled[0][1])
`
	var interpreted bytes.Buffer
	if err := lang.Run("probe.zhex", source, strings.NewReader(""), &interpreted); err != nil {
		t.Fatalf("interpreter run: %v", err)
	}
	result := runProbe(t, source, "")
	if result.Output != interpreted.String() {
		t.Fatalf("engine output %q, want %q", result.Output, interpreted.String())
	}
	if result.Exit != 0 {
		t.Fatalf("engine exit %d; diagnostics %q", result.Exit, result.Diagnostics)
	}
}

func TestEngineStdModule(t *testing.T) {
	t.Parallel()
	engineModule(t)
	result := runProbe(t, "use std/math\nprint(int.to-string(math.clamp(12, 0, 10)))\n", "")
	if result.Output != "10\n" || result.Exit != 0 || result.Diagnostics != "" {
		t.Fatalf("engine output %q diagnostics %q exit %d", result.Output, result.Diagnostics, result.Exit)
	}

	missing := runProbe(t, "use std/mathx\nprint(1)\n", "")
	if missing.Exit != 1 || missing.Output != "" || missing.Diagnostics != "" {
		t.Fatalf("missing engine output %q diagnostics %q exit %d", missing.Output, missing.Diagnostics, missing.Exit)
	}
	var report struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Hint    string `json:"hint"`
	}
	if err := json.Unmarshal([]byte(missing.Report), &report); err != nil {
		t.Fatalf("report %q: %v", missing.Report, err)
	}
	if report.Code != "use-missing" ||
		!strings.Contains(report.Message, "is not a shipped standard module") ||
		!strings.Contains(report.Hint, `did you mean "std/math"?`) {
		t.Fatalf("missing report %+v", report)
	}
}

// TestEngineSSE pins std/sse in the browser engine (#344): the pure codec
// works with no sibling sse.zhex beside the probe, and a stream cannot be
// opened there.
func TestEngineSSE(t *testing.T) {
	t.Parallel()
	engineModule(t)
	source := "use std/http\nuse std/sse\n" + `let frame = sse.format(sse.Event("add", "a\nb", "7"))
for ev in sse.parse(text.split(frame, "\n"))
    print(ev.event + "|" + text.replace(ev.data, "\n", "+") + "|" + ev.id)
let refused = http.fetch(http.Request("http://127.0.0.1:1/x")) catch problem
    print("fenced:" + error.code(problem))
    http.Response(0)
let none = sse.next(http.body-from-text("data: x")) catch problem
    print(error.code(problem))
    Option.None
`
	result := runProbe(t, source, "")
	want := "add|a+b|7\nfenced:not-available-in-build\nhttp-body\n"
	if result.Output != want || result.Exit != 0 || result.Diagnostics != "" {
		t.Fatalf("engine output %q diagnostics %q exit %d, want %q exit 0", result.Output, result.Diagnostics, result.Exit, want)
	}
}

// TestEngineConsoleWritesAndTerminalFence pins the terminal story in the
// browser engine (#338): console.write and console.err-write reach the
// engine's output and diagnostics buffers with no newline, while every
// terminal.* word fences with not-available-in-build — the plain Bool/Unit
// words as hard runtime diagnostics, the Result words catchable inside
// their own Result.
// TestEngineJSONRPC pins std/jsonrpc in the browser engine (#353): the
// engine is the full interpreter, so the pure codec — envelopes, encode,
// strict parse with its application error code, and id matching — works
// with no sibling jsonrpc.zhex beside the probe, proving embedded
// resolution.
func TestEngineJSONRPC(t *testing.T) {
	t.Parallel()
	engineModule(t)
	source := "use std/jsonrpc\n" + `print(jsonrpc.encode-request(jsonrpc.Request(jsonrpc.Id.Int(1), "ping")) try)
let m = jsonrpc.parse("[]") catch problem
    print(error.code(problem))
    print(error.message(problem))
    jsonrpc.Message.Notification(jsonrpc.Notification("#err"))
print(jsonrpc.id-equal(jsonrpc.Id.Int(1), jsonrpc.Id.Text("1")))
`
	result := runProbe(t, source, "")
	want := "{\"jsonrpc\":\"2.0\",\"method\":\"ping\",\"id\":1}\n" +
		"jsonrpc-invalid-request\n" +
		"JSON-RPC batch arrays are not supported; send one message per line\n" +
		"false\n"
	if result.Output != want || result.Exit != 0 || result.Diagnostics != "" {
		t.Fatalf("engine output %q diagnostics %q exit %d, want %q exit 0", result.Output, result.Diagnostics, result.Exit, want)
	}
}

// TestEngineHTTP pins std/http in the browser engine (#343): the engine is
// the full interpreter, so the pure Headers/Body model works with no
// sibling http.zhex beside the probe, while every word that reaches the
// net.* seams fences with the engine's not-available-in-build boundary —
// catchable inside its own Result, like the net.* rows.
func TestEngineHTTP(t *testing.T) {
	t.Parallel()
	engineModule(t)
	source := "use std/http\n" + `let h = http.header-append(http.header-set(http.headers-new(), "Set-Cookie", "a=1"), "set-cookie", "b=2")
print(text.join(http.header-values(h, "SET-COOKIE"), "|"))
print(http.is-ok(http.Response(204)))
print(http.body-text(http.body-from-text("hi")) try)
let refused = http.fetch(http.Request("http://127.0.0.1:1/x")) catch problem
    print("fenced:" + error.code(problem))
    http.Response(0)
let l = http.listen("127.0.0.1", 0) catch problem
    print("fenced:" + error.code(problem))
    console.exit(0)
`
	result := runProbe(t, source, "")
	want := "a=1|b=2\n" +
		"true\n" +
		"hi\n" +
		"fenced:not-available-in-build\n" +
		"fenced:not-available-in-build\n"
	if result.Output != want || result.Exit != 0 || result.Diagnostics != "" {
		t.Fatalf("engine output %q diagnostics %q exit %d, want %q exit 0", result.Output, result.Diagnostics, result.Exit, want)
	}
}

// TestEngineOAuth pins std/oauth in the browser engine (#339): the pure
// words work, and the words that reach the net.* seams fence.
func TestEngineOAuth(t *testing.T) {
	t.Parallel()
	engineModule(t)
	source := "use std/oauth\n" + `print(oauth.code-challenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"))
print(text.length(oauth.random-token() try))
print(json.encode(oauth.jwt-payload("e30.eyJzdWIiOiJ1MSJ9.c2ln") try) try)
let provider = oauth.Provider("https://a.example/authorize", "https://a.example/token", "c")
let tokens = oauth.refresh(provider, "r") catch problem
    print("fenced:" + error.code(problem))
    oauth.OAuthTokens("")
let other = oauth.login(provider) catch problem
    print("fenced:" + error.code(problem))
    oauth.OAuthTokens("")
`
	result := runProbe(t, source, "")
	want := "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM\n" +
		"43\n" +
		"{\"sub\":\"u1\"}\n" +
		"fenced:not-available-in-build\n" +
		"fenced:not-available-in-build\n"
	if result.Output != want || result.Exit != 0 || result.Diagnostics != "" {
		t.Fatalf("engine output %q diagnostics %q exit %d, want %q exit 0", result.Output, result.Diagnostics, result.Exit, want)
	}
}

func TestEngineConsoleWritesAndTerminalFence(t *testing.T) {
	t.Parallel()
	t.Run("console writes stream without newlines", func(t *testing.T) {
		result := runProbe(t, "console.write(\"a\")\nconsole.err-write(\"b\")\nconsole.write(\"\")\nprint(\"c\")\n", "")
		if result.Output != "ac\n" || result.Exit != 0 {
			t.Fatalf("engine output %q exit %d, want %q exit 0", result.Output, result.Exit, "ac\n")
		}
		if result.Diagnostics != "b" {
			t.Fatalf("engine diagnostics %q, want %q with no newline", result.Diagnostics, "b")
		}
	})

	hard := map[string]string{
		"stdin-is-tty":  "print(terminal.stdin-is-tty())",
		"stdout-is-tty": "print(terminal.stdout-is-tty())",
		"stderr-is-tty": "print(terminal.stderr-is-tty())",
		"leave-raw":     "terminal.leave-raw()",
	}
	for name, statement := range hard {
		t.Run("hard fence: "+name, func(t *testing.T) {
			result := runProbe(t, statement+"\n", "")
			if result.Exit != 1 {
				t.Fatalf("exit %d, want 1 for the hard fence", result.Exit)
			}
			var report struct{ Code string }
			if err := json.Unmarshal([]byte(result.Report), &report); err != nil {
				t.Fatalf("report %q: %v", result.Report, err)
			}
			if report.Code != "not-available-in-build" {
				t.Fatalf("report code %q, want not-available-in-build", report.Code)
			}
		})
	}

	resultWords := map[string]string{
		"enter-raw": "let v = terminal.enter-raw() try",
		"read-key":  "let v = terminal.read-key() try",
		"size":      "let v = terminal.size() try",
	}
	for name, statement := range resultWords {
		t.Run("result fence: "+name, func(t *testing.T) {
			result := runProbe(t, statement+"\n", "")
			if result.Exit != 1 {
				t.Fatalf("exit %d, want 1 for the unhandled fenced Result", result.Exit)
			}
			var report struct{ Code string }
			if err := json.Unmarshal([]byte(result.Report), &report); err != nil {
				t.Fatalf("report %q: %v", result.Report, err)
			}
			if report.Code != "not-available-in-build" {
				t.Fatalf("report code %q, want not-available-in-build", report.Code)
			}
		})
	}

	t.Run("the fenced Results are catchable", func(t *testing.T) {
		result := runProbe(t, "let s = terminal.size() catch problem\n    (cols: 4, rows: 2)\nprint(s.cols)\nprint(s.rows)\n", "")
		if result.Output != "4\n2\n" || result.Exit != 0 {
			t.Fatalf("catch run gave output %q exit %d", result.Output, result.Exit)
		}
	})
}

// TestEngineStdProcessFenced pins #345 in the browser engine: use
// std/process resolves from the embedded standard library, and calls through
// the wrapper propagate proc.open-url / proc.run's catchable
// not-available-in-build boundary error unchanged.
func TestEngineStdProcessFenced(t *testing.T) {
	run := func(t *testing.T, source, stdin string) (output, report string, exit int) {
		t.Helper()
		result := runProbe(t, source, stdin)
		return result.Output, result.Report, result.Exit
	}
	t.Run("module resolves and pure words work", func(t *testing.T) {
		output, _, exit := run(t, "use std/process\nprint(process.ProcessOptions().timeout-ms)\n", "")
		if output != "120000\n" || exit != 0 {
			t.Fatalf("ProcessOptions echo gave output %q exit %d", output, exit)
		}
	})
	t.Run("process.open-url propagates the catchable boundary", func(t *testing.T) {
		output, _, exit := run(t, "use std/process\nlet u = process.open-url(\"https://example.com\") catch problem\n    print(\"fenced:\" + error.code(problem))\n", "")
		if output != "fenced:not-available-in-build\n" || exit != 0 {
			t.Fatalf("caught process.open-url fence gave output %q exit %d", output, exit)
		}
	})
	t.Run("process.run reports the boundary", func(t *testing.T) {
		output, _, exit := run(t, "use std/process\nlet r = process.run([\"true\"]) catch problem\n    print(\"fenced:\" + error.code(problem))\n    process.ProcessResult(0, false, \"\", \"\", false, 0)\n", "")
		if output != "fenced:not-available-in-build\n" || exit != 0 {
			t.Fatalf("caught process.run boundary gave output %q exit %d", output, exit)
		}
	})
}

// TestEngineFailWord pins fail(code, message) in the browser engine
// (#521): it leaves the word with the error.new error, catchable by the
// caller, exactly as the interpreter runs it.
func TestEngineFailWord(t *testing.T) {
	t.Parallel()
	engineModule(t)
	source := `word half(n: Int) -> Int
    if n % 2 != 0
        fail("odd", "odd number")
    n / 2

print(half(4) try)
let h = half(3) catch problem
    print(error.code(problem) + ": " + error.message(problem))
    0
print(h)
`
	result := runProbe(t, source, "")
	want := "2\nodd: odd number\n0\n"
	if result.Output != want || result.Exit != 0 || result.Diagnostics != "" {
		t.Fatalf("engine output %q diagnostics %q exit %d, want %q exit 0", result.Output, result.Diagnostics, result.Exit, want)
	}
}

// TestEngineErrorDetails pins the details of error.new and error.wrap in the
// browser engine (#396) against the interpreter's answers.
func TestEngineErrorDetails(t *testing.T) {
	t.Parallel()
	engineModule(t)
	source := `var found: Map<String, String> = {"reason": "used"}
let made = error.new("app-bad", "bad", found)
map.put(found, "reason", "changed")
print(error.detail(made, "reason"))
print("[" + error.detail(error.new("app-bad", "bad"), "reason") + "]")
let wrapped = error.wrap("app-outer", "outer", made, {"reason": "outer"})
print(error.detail(wrapped, "reason"))
match error.cause(wrapped)
    case Option.Some(cause)
        print(error.detail(cause, "reason"))
    case Option.None
        print("no cause")
`
	result := runProbe(t, source, "")
	want := "used\n[]\nouter\nused\n"
	if result.Output != want || result.Exit != 0 || result.Diagnostics != "" {
		t.Fatalf("engine output %q diagnostics %q exit %d, want %q exit 0", result.Output, result.Diagnostics, result.Exit, want)
	}
}
