package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"zhex/internal/lang"
)

func TestRunCommand(t *testing.T) {
	for _, tc := range []struct {
		name, source, input, output, diagnostic string
		code                                    int
	}{
		{"interactive", "let name = read-line(\"Name: \") try\nprint(name)\n", "Ada\n", "Name: Ada\n", "", 0},
		{"static error", "print(1)\nmissing(2)\n", "", "", "unknown word", 1},
		{"input error", "let n = text.to-int(read-line(\"N: \") try) try\nprint(n)\n", "abc\n", "N: ", "decimal integer", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "program.zhex")
			if err := os.WriteFile(path, []byte(tc.source), 0600); err != nil {
				t.Fatal(err)
			}
			var out, diagnostics bytes.Buffer
			code := run([]string{"run", path}, strings.NewReader(tc.input), &out, &diagnostics)
			if code != tc.code || out.String() != tc.output || tc.diagnostic != "" && !strings.Contains(diagnostics.String(), tc.diagnostic) {
				t.Fatalf("code %d, output %q, stderr %q", code, out.String(), diagnostics.String())
			}
			if tc.code == 0 && diagnostics.Len() != 0 {
				t.Fatalf("unexpected stderr %q", diagnostics.String())
			}
		})
	}
}

func TestRunStdinProgram(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		args         []string
		want         string
	}{
		{"simple", "print(\"hi\")\n", nil, "hi\n"},
		{"arguments after dash", "print(console.args-count())\nprint(console.arg(0) try)\nprint(console.arg(1) try)\n", []string{"alpha", "beta"}, "2\nalpha\nbeta\n"},
		{"double dash literal arguments", "print(console.args-count())\nprint(console.arg(0) try)\nprint(console.arg(1) try)\n", []string{"--", "--home", "x"}, "2\n--home\nx\n"},
		{"console.lines finds end at once", "for line in console.lines()\n    print(\"line \" + line)\nprint(\"end\")\n", nil, "end\n"},
		{"read-all finds end at once", "let rest = console.read-all() try\nprint(rest == \"\")\n", nil, "true\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, diagnostics bytes.Buffer
			args := append([]string{"run", "-"}, tc.args...)
			code := run(args, strings.NewReader(tc.source), &out, &diagnostics)
			if code != 0 || out.String() != tc.want || diagnostics.Len() != 0 {
				t.Fatalf("code %d, output %q, stderr %q", code, out.String(), diagnostics.String())
			}
		})
	}
}

func TestHelpMentionsStdinProgram(t *testing.T) {
	var out, diagnostics bytes.Buffer
	code := run([]string{"--help"}, strings.NewReader(""), &out, &diagnostics)
	if code != 0 || diagnostics.Len() != 0 {
		t.Fatalf("code %d, stderr %q", code, diagnostics.String())
	}
	for _, want := range []string{"zhex run <file.zhex|->", "(- reads the program from standard input)"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("help %q misses %q", out.String(), want)
		}
	}
}

func TestRunStdinProgramNamedDashInMessages(t *testing.T) {
	var out, diagnostics bytes.Buffer
	code := run([]string{"run", "-"}, strings.NewReader("print(1)\nmissing(2)\n"), &out, &diagnostics)
	if code != 1 || out.Len() != 0 {
		t.Fatalf("code %d, output %q, stderr %q", code, out.String(), diagnostics.String())
	}
	if !strings.HasPrefix(diagnostics.String(), "-:2:1: unknown word \"missing\"") {
		t.Fatalf("stderr %q, want it to name the program as -", diagnostics.String())
	}

	out.Reset()
	diagnostics.Reset()
	code = run([]string{"run", "-", "--report=json"}, strings.NewReader("print(1 / 0)\n"), &out, &diagnostics)
	if code != 1 || !strings.Contains(diagnostics.String(), `"file":"-"`) {
		t.Fatalf("json report: code %d, stderr %q", code, diagnostics.String())
	}
}

func TestRunDevStdinStillWorks(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("/dev/stdin is a Unix path")
	}
	p := startCancelProc(t, "run", "/dev/stdin")
	if _, err := p.stdin.Write([]byte("print(\"dev\")\n")); err != nil {
		t.Fatal(err)
	}
	if err := p.stdin.Close(); err != nil {
		t.Fatal(err)
	}
	if err := p.waitExit(10 * time.Second); err != nil {
		t.Fatalf("exit: %v\n%s", err, p.diag.String())
	}
	if got := p.out.String(); got != "dev\n" {
		t.Fatalf("stdout = %q, want %q", got, "dev\n")
	}
}

func TestRunCommandReportsJSON(t *testing.T) {
	for _, tc := range []struct {
		name, source, input, output, wantCode string
	}{
		{"checker error", "print(a-b)\n", "", "", "unknown-name"},
		{"runtime error", "print(1 / 0)\n", "", "", "division-zero"},
		{"input error", "let n = text.to-int(\"abc\") try\nprint(n)\n", "", "", "text-to-int"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "program.zhex")
			if err := os.WriteFile(path, []byte(tc.source), 0600); err != nil {
				t.Fatal(err)
			}
			var out, diagnostics bytes.Buffer
			code := run([]string{"run", path, "--report=json"}, strings.NewReader(tc.input), &out, &diagnostics)
			if code != 1 || out.String() != tc.output {
				t.Fatalf("code %d, output %q", code, out.String())
			}
			for _, want := range []string{`"code":"` + tc.wantCode + `"`, `"severity":"error"`, `"file":"`, `"hint":`, `"url":"https://desireco.github.io/zhex/errors.html#` + tc.wantCode + `"`} {
				if !strings.Contains(diagnostics.String(), want) {
					t.Fatalf("stderr %q misses %s", diagnostics.String(), want)
				}
			}
			if strings.Count(strings.TrimSuffix(diagnostics.String(), "\n"), "\n") != 0 {
				t.Fatalf("JSON report must be a single line: %q", diagnostics.String())
			}
		})
	}
}

func TestRunCommandRejectsMalformedReportFlag(t *testing.T) {
	for _, args := range [][]string{{"run", "--report=xml"}, {"run", "a.zhex", "--report="}, {"run", "--report=json"}} {
		var out, diagnostics bytes.Buffer
		if code := run(args, strings.NewReader(""), &out, &diagnostics); code != 2 || !strings.Contains(diagnostics.String(), "usage:") {
			t.Fatalf("args %v: code %d stderr %q", args, code, diagnostics.String())
		}
	}
}

func stripCLIEventTime(t *testing.T, line string) string {
	t.Helper()
	idx := strings.LastIndex(line, `,"t":`)
	if idx == -1 || !strings.HasSuffix(line, "}") {
		t.Fatalf("expected trailing \"t\" timestamp in %q", line)
	}
	return line[:idx] + "}"
}

func TestRunCommandTrace(t *testing.T) {
	path := "../../examples/composition.zhex"
	var out, diagnostics bytes.Buffer
	code := run([]string{"run", path, "--trace"}, strings.NewReader(""), &out, &diagnostics)
	if code != 0 || out.String() != "32\n32\n32\n32\n33\n" {
		t.Fatalf("code %d, output %q, stderr %q", code, out.String(), diagnostics.String())
	}
	// The full event stream is pinned by TestTraceComposition in internal/lang.
	lines := strings.Split(strings.TrimSuffix(diagnostics.String(), "\n"), "\n")
	if len(lines) != 58 {
		t.Fatalf("expected 58 events, got %d: %q", len(lines), diagnostics.String())
	}
	for i, want := range map[int]string{
		0:  `{"event":"flow-step","word":"square","value":"4","file":"` + path + `","line":9}`,
		9:  `{"event":"flow-step","word":"print","value":"32","file":"` + path + `","line":11}`,
		10: `{"event":"word-call","word":"print","file":"` + path + `","line":11,"args":["32"]}`,
		57: `{"event":"word-return","word":"print","value":"","file":"` + path + `","line":20}`,
	} {
		if got := stripCLIEventTime(t, lines[i]); got != want {
			t.Fatalf("event %d is %q, want %q", i, got, want)
		}
	}

	// A traced-off run is byte-identical: same stdout, nothing on stderr.
	var plainOut, plainErr bytes.Buffer
	if code := run([]string{"run", path}, strings.NewReader(""), &plainOut, &plainErr); code != 0 || plainOut.String() != "32\n32\n32\n32\n33\n" || plainErr.Len() != 0 {
		t.Fatalf("traced off: code %d, output %q, stderr %q", code, plainOut.String(), plainErr.String())
	}
}

func TestRunCommandTraceErrorPath(t *testing.T) {
	source := "word double(n: Int) -> Int\n    n + n\n\nprint(double(2))\nprint(1 / 0)\n"
	path := filepath.Join(t.TempDir(), "program.zhex")
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	code := run([]string{"run", path, "--trace"}, strings.NewReader(""), &out, &diagnostics)
	if code != 1 || out.String() != "4\n" {
		t.Fatalf("code %d, output %q, stderr %q", code, out.String(), diagnostics.String())
	}
	lines := strings.Split(strings.TrimSuffix(diagnostics.String(), "\n"), "\n")
	if len(lines) != 9 {
		t.Fatalf("expected 5 events + 4 diagnostic lines, got %d:\n%s", len(lines), diagnostics.String())
	}
	for i, want := range []string{
		`{"event":"word-call","word":"double","file":"` + path + `","line":4,"args":["2"]}`,
		`{"event":"binding","name":"n","value":"2","file":"` + path + `","line":1}`,
		`{"event":"word-return","word":"double","value":"4","file":"` + path + `","line":1}`,
		`{"event":"word-call","word":"print","file":"` + path + `","line":4,"args":["4"]}`,
		`{"event":"word-return","word":"print","value":"","file":"` + path + `","line":4}`,
	} {
		if got := stripCLIEventTime(t, lines[i]); got != want {
			t.Fatalf("event %d is %q, want %q", i, got, want)
		}
	}
	wantDiag := strings.Join([]string{
		path + ":5:9: division or remainder by zero",
		"    print(1 / 0)",
		"            ^",
		"learn: https://desireco.github.io/zhex/errors.html#division-zero",
	}, "\n")
	if gotDiag := strings.Join(lines[5:], "\n"); gotDiag != wantDiag {
		t.Fatalf("diagnostic:\n%s\nwant:\n%s", gotDiag, wantDiag)
	}
}

func TestRunCommandTraceWithJSONReport(t *testing.T) {
	source := "word double(n: Int) -> Int\n    n + n\n\nprint(double(2))\nprint(1 / 0)\n"
	path := filepath.Join(t.TempDir(), "program.zhex")
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	code := run([]string{"run", path, "--trace", "--report=json"}, strings.NewReader(""), &out, &diagnostics)
	if code != 1 || out.String() != "4\n" {
		t.Fatalf("code %d, output %q, stderr %q", code, out.String(), diagnostics.String())
	}
	lines := strings.Split(strings.TrimSuffix(diagnostics.String(), "\n"), "\n")
	if len(lines) != 6 {
		t.Fatalf("stderr must be five events plus the report: %q", diagnostics.String())
	}
	for i, want := range []string{
		`{"event":"word-call","word":"double","file":"` + path + `","line":4,"args":["2"]}`,
		`{"event":"binding","name":"n","value":"2","file":"` + path + `","line":1}`,
		`{"event":"word-return","word":"double","value":"4","file":"` + path + `","line":1}`,
		`{"event":"word-call","word":"print","file":"` + path + `","line":4,"args":["4"]}`,
		`{"event":"word-return","word":"print","value":"","file":"` + path + `","line":4}`,
	} {
		if got := stripCLIEventTime(t, lines[i]); got != want {
			t.Fatalf("line %d is %q, want %q", i, got, want)
		}
	}
	if !strings.Contains(lines[5], `"code":"division-zero"`) || !strings.Contains(lines[5], `"severity":"error"`) {
		t.Fatalf("report line %q", lines[5])
	}
}

func TestRunCommandRejectsMalformedTraceFlag(t *testing.T) {
	for _, args := range [][]string{{"run", "a.zhex", "--trace=on"}, {"run", "--trace", "--report=xml", "a.zhex"}} {
		var out, diagnostics bytes.Buffer
		if code := run(args, strings.NewReader(""), &out, &diagnostics); code != 2 {
			t.Fatalf("args %v: code %d stderr %q", args, code, diagnostics.String())
		}
		// The usage const is the one source of the text (#279: a copied
		// literal here broke the bar for days after a subcommand was added).
		if diagnostics.String() != usage+"\n" {
			t.Fatalf("usage %q", diagnostics.String())
		}
	}
}

func TestReplSessionScript(t *testing.T) {
	script := strings.Join([]string{
		"word greet(name: String) -> String",
		"    \"Hello, \" + name + \"!\"",
		"",
		"greet(\"Ada\")",
		"word greet(name: String) -> String",
		"    \"Hi, \" + name + \"!\"",
		"",
		"greet(\"Grace\")",
		"let bad = missing(1)",
		"let who = read-line(\"Name: \") try",
		"Linus",
		"greet(who)",
	}, "\n") + "\n"
	var out, diagnostics bytes.Buffer
	code := run([]string{"repl"}, strings.NewReader(script), &out, &diagnostics)
	if code != 0 {
		t.Fatalf("code %d, stderr %q", code, diagnostics.String())
	}
	for _, want := range []string{
		"Zhex REPL — end multi-line entries with a blank line; bye() or Ctrl-D exits.\n",
		"....> ",
		"Hello, Ada!\n",
		"redefined greet\n",
		"Hi, Grace!\n",
		"Name: ",
		"Hi, Linus!\n",
	} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("stdout %q misses %q", out.String(), want)
		}
	}
	// Exactly one diagnostic — "Linus" was consumed by the entry's read-line, not the loop.
	if n := strings.Count(diagnostics.String(), "repl:"); n != 1 || !strings.Contains(diagnostics.String(), "unknown word") || strings.Contains(diagnostics.String(), "Linus") {
		t.Fatalf("stderr %q", diagnostics.String())
	}
}

func TestReplEchoesSingleLines(t *testing.T) {
	var out, diagnostics bytes.Buffer
	code := run([]string{"repl"}, strings.NewReader("1 + 1\n"), &out, &diagnostics)
	if code != 0 || !strings.Contains(out.String(), "zhex> ") || !strings.Contains(out.String(), "2\n") {
		t.Fatalf("code %d, stdout %q", code, out.String())
	}
	if diagnostics.Len() != 0 {
		t.Fatalf("unexpected stderr %q", diagnostics.String())
	}
}

func TestReplInvalidEntryKeepsSession(t *testing.T) {
	var out, diagnostics bytes.Buffer
	code := run([]string{"repl"}, strings.NewReader("missing(1)\n1 + 1\n"), &out, &diagnostics)
	if code != 0 || !strings.Contains(diagnostics.String(), "unknown word") || !strings.Contains(out.String(), "2\n") {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out.String(), diagnostics.String())
	}
}

func TestReplWordsCommand(t *testing.T) {
	script := "words\nword double(n: Int) -> Int\n    n + n\n\nwords\n"
	var out, diagnostics bytes.Buffer
	code := run([]string{"repl"}, strings.NewReader(script), &out, &diagnostics)
	if code != 0 || diagnostics.Len() != 0 {
		t.Fatalf("code %d, stderr %q", code, diagnostics.String())
	}
	for _, want := range []string{"bye() -> Unit\n", "double(n: Int) -> Int\n"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("stdout %q misses %q", out.String(), want)
		}
	}
}

// The words intercept beats a user binding of that name: `words` lists
// signatures, never the binding's value.
func TestReplWordsShadowsBinding(t *testing.T) {
	script := "word double(n: Int) -> Int\n    n + n\n\nlet words = 1\nwords\n"
	var out, diagnostics bytes.Buffer
	code := run([]string{"repl"}, strings.NewReader(script), &out, &diagnostics)
	if code != 0 || diagnostics.Len() != 0 {
		t.Fatalf("code %d, stderr %q", code, diagnostics.String())
	}
	if !strings.Contains(out.String(), "double(n: Int) -> Int\n") {
		t.Fatalf("stdout %q misses signatures", out.String())
	}
	if strings.Contains(out.String(), "1\n") {
		t.Fatalf("stdout %q echoes the binding, not the signatures", out.String())
	}
}

func TestReplWordsShowsWordDocs(t *testing.T) {
	script := "## doubles n\n## exactly.\nword double(n: Int) -> Int\n    n + n\n\nwords\n"
	var out, diagnostics bytes.Buffer
	code := run([]string{"repl"}, strings.NewReader(script), &out, &diagnostics)
	if code != 0 || diagnostics.Len() != 0 {
		t.Fatalf("code %d, stderr %q", code, diagnostics.String())
	}
	if !strings.Contains(out.String(), "double(n: Int) -> Int\n    doubles n\n    exactly.\n") {
		t.Fatalf("stdout %q misses the documented signature", out.String())
	}
}

// A comment-only line never completes an entry — it must stay in the buffer
// with the line that follows, and the words command typed after one still
// lists signatures.
func TestReplWordsAfterCommentLine(t *testing.T) {
	script := "# note\nwords\n"
	var out, diagnostics bytes.Buffer
	code := run([]string{"repl"}, strings.NewReader(script), &out, &diagnostics)
	if code != 0 || diagnostics.Len() != 0 {
		t.Fatalf("code %d, stderr %q", code, diagnostics.String())
	}
	if !strings.Contains(out.String(), "bye() -> Unit\n") {
		t.Fatalf("stdout %q misses signatures", out.String())
	}
}

func TestReplEofDuringContinuationExits(t *testing.T) {
	var out, diagnostics bytes.Buffer
	code := run([]string{"repl"}, strings.NewReader("word f() -> Int\n    1\n"), &out, &diagnostics)
	if code != 0 || !strings.Contains(out.String(), "....> ") || diagnostics.Len() != 0 {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out.String(), diagnostics.String())
	}
}

func TestReplTrace(t *testing.T) {
	script := "word double(n: Int) -> Int\n    n + n\n\ndouble(21)\n"
	var out, diagnostics bytes.Buffer
	code := run([]string{"repl", "--trace"}, strings.NewReader(script), &out, &diagnostics)
	if code != 0 || !strings.Contains(out.String(), "42\n") {
		t.Fatalf("code %d, stdout %q", code, out.String())
	}
	for _, want := range []string{`{"event":"word-call","word":"double"`, `"file":"repl"`} {
		if !strings.Contains(diagnostics.String(), want) {
			t.Fatalf("stderr %q misses %q", diagnostics.String(), want)
		}
	}
}

func TestReplFinalLineWithoutNewline(t *testing.T) {
	var out, diagnostics bytes.Buffer
	code := run([]string{"repl"}, strings.NewReader("1 + 1"), &out, &diagnostics)
	if code != 0 || !strings.Contains(out.String(), "2\n") || diagnostics.Len() != 0 {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out.String(), diagnostics.String())
	}
}

func TestReplRejectsArguments(t *testing.T) {
	for _, args := range [][]string{{"repl", "extra"}, {"repl", "--report=json"}} {
		var out, diagnostics bytes.Buffer
		if code := run(args, strings.NewReader(""), &out, &diagnostics); code != 2 || !strings.Contains(diagnostics.String(), "usage:") {
			t.Fatalf("args %v: code %d, stderr %q", args, code, diagnostics.String())
		}
	}
}

func TestRunCommandForwardsArgs(t *testing.T) {
	source := "print(console.args-count())\nprint(console.arg(0) try)\nprint(console.arg(1) try)\n"
	path := filepath.Join(t.TempDir(), "program.zhex")
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	code := run([]string{"run", path, "alpha", "beta"}, strings.NewReader(""), &out, &diagnostics)
	if code != 0 || out.String() != "2\nalpha\nbeta\n" || diagnostics.Len() != 0 {
		t.Fatalf("code %d, output %q, stderr %q", code, out.String(), diagnostics.String())
	}

	// Flags keep working alongside positional program arguments; the trace
	// stream keeps flowing next to them.
	tracedPath := filepath.Join(t.TempDir(), "traced.zhex")
	if err := os.WriteFile(tracedPath, []byte("let first = console.arg(0) try\nprint(first)\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var tracedOut, tracedErr bytes.Buffer
	code = run([]string{"run", tracedPath, "--trace", "alpha", "beta"}, strings.NewReader(""), &tracedOut, &tracedErr)
	if code != 0 || tracedOut.String() != "alpha\n" {
		t.Fatalf("code %d, output %q", code, tracedOut.String())
	}
	if !strings.Contains(tracedErr.String(), `{"event":`) {
		t.Fatalf("missing trace events: %q", tracedErr.String())
	}

	// Unknown --flags stay usage errors, before or after positionals.
	for _, args := range [][]string{{"run", path, "--bogus"}, {"run", path, "alpha", "--bogus"}} {
		var out, diagnostics bytes.Buffer
		if code := run(args, strings.NewReader(""), &out, &diagnostics); code != 2 || !strings.Contains(diagnostics.String(), "usage:") {
			t.Fatalf("args %v: code %d stderr %q", args, code, diagnostics.String())
		}
	}
}

func TestRunCommandPassesOptionsAfterDoubleDash(t *testing.T) {
	source := "print(console.args-count())\nfor i in range(0, console.args-count())\n    print(console.arg(i) try)\n"
	path := filepath.Join(t.TempDir(), "program.zhex")
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}

	// Everything after a lone -- reaches the program, and -- itself does not.
	var out, diagnostics bytes.Buffer
	code := run([]string{"run", path, "--", "--home", "x"}, strings.NewReader(""), &out, &diagnostics)
	if code != 0 || out.String() != "2\n--home\nx\n" || diagnostics.Len() != 0 {
		t.Fatalf("code %d, output %q, stderr %q", code, out.String(), diagnostics.String())
	}

	// Option-looking words after -- stay program arguments, --report=json
	// included, and a second -- belongs to the program.
	out.Reset()
	diagnostics.Reset()
	code = run([]string{"run", path, "--", "--report=json", "--", "--home"}, strings.NewReader(""), &out, &diagnostics)
	if code != 0 || out.String() != "3\n--report=json\n--\n--home\n" || diagnostics.Len() != 0 {
		t.Fatalf("code %d, output %q, stderr %q", code, out.String(), diagnostics.String())
	}

	// Options before -- stay with zhex and are not forwarded, --trace included.
	out.Reset()
	diagnostics.Reset()
	code = run([]string{"run", path, "--trace", "--", "--home", "x"}, strings.NewReader(""), &out, &diagnostics)
	if code != 0 || out.String() != "2\n--home\nx\n" {
		t.Fatalf("code %d, output %q", code, out.String())
	}
	if !strings.Contains(diagnostics.String(), `{"event":`) {
		t.Fatalf("missing trace events: %q", diagnostics.String())
	}

	// A misspelled option before -- stays refused, with a line saying to put
	// it after --.
	for _, args := range [][]string{
		{"run", path, "--home", "x"},
		{"run", path, "--tracee", "--", "x"},
		{"run", path, "--home", "--", "x"},
	} {
		out.Reset()
		diagnostics.Reset()
		if code := run(args, strings.NewReader(""), &out, &diagnostics); code != 2 || out.Len() != 0 {
			t.Fatalf("args %v: code %d stdout %q stderr %q", args, code, out.String(), diagnostics.String())
		}
		lines := strings.Split(strings.TrimSuffix(diagnostics.String(), "\n"), "\n")
		if len(lines) != 2 || lines[0] != usage || !strings.HasPrefix(lines[1], "hint: ") || !strings.Contains(lines[1], "put it after --") {
			t.Fatalf("args %v: stderr %q", args, diagnostics.String())
		}
	}
}

func TestCommandUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"run"}, {"rep"}, {"run", "--bogus", "a.zhex"}, {"run", "a.zhex", "--bogus"}} {
		var out, diagnostics bytes.Buffer
		if code := run(args, strings.NewReader(""), &out, &diagnostics); code != 2 || !strings.Contains(diagnostics.String(), "usage:") {
			t.Fatalf("args %v: code %d stderr %q", args, code, diagnostics.String())
		}
	}
	var out, diagnostics bytes.Buffer
	if code := run([]string{"run", filepath.Join(t.TempDir(), "missing.zhex")}, strings.NewReader(""), &out, &diagnostics); code != 1 || !strings.Contains(diagnostics.String(), "missing.zhex") {
		t.Fatalf("missing file: code %d stderr %q", code, diagnostics.String())
	}
}

func TestExecutable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "zhex")
	build := exec.Command("go", "build", "-o", path, ".")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	cmd := exec.Command(path, "run", "../../examples/fibonacci.zhex")
	cmd.Stdin = strings.NewReader("10\n")
	output, err := cmd.CombinedOutput()
	if err != nil || string(output) != "Fibonacci index (0..92): 55\n" {
		t.Fatalf("output %q, error %v", output, err)
	}
	cmd = exec.Command(path, "run", "../../examples/fibonacci.zhex")
	cmd.Stdin = strings.NewReader("wrong\n")
	err = cmd.Run()
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
		t.Fatalf("expected exit 1, got %v", err)
	}
	exitSource := filepath.Join(t.TempDir(), "exit.zhex")
	if err := os.WriteFile(exitSource, []byte("console.exit(23)\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd = exec.Command(path, "run", exitSource)
	if err = cmd.Run(); err == nil {
		t.Fatal("expected exit 23")
	} else if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 23 {
		t.Fatalf("expected exit 23, got %v", err)
	}
	if err := os.WriteFile(exitSource, []byte("console.fail(\"failed\")\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd = exec.Command(path, "run", exitSource)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 || stdout.Len() != 0 || stderr.String() != "failed\n" {
		t.Fatalf("fail: error %v stdout %q stderr %q", err, stdout.String(), stderr.String())
	}
	cmd = exec.Command(path, "repl")
	cmd.Stdin = strings.NewReader("1 + 1\n")
	output, err = cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(output), "2") {
		t.Fatalf("repl: output %q, error %v", output, err)
	}
}

const siblingMathModule = `word gcd(a: Int, b: Int) -> Int
    if b == 0
        a
    else
        gcd(b, a % b)
word _wrap(n: Int) -> Int
    n
`

func TestRunSiblingModules(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "math.zhex"), []byte(siblingMathModule), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.zhex"), []byte("use math\nprint(math.gcd(54, 18))\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	code := run([]string{"run", filepath.Join(dir, "main.zhex")}, strings.NewReader(""), &out, &diagnostics)
	if code != 0 || out.String() != "18\n" || diagnostics.Len() != 0 {
		t.Fatalf("code %d, output %q, stderr %q", code, out.String(), diagnostics.String())
	}

	// A missing sibling names the searched path next to the program file.
	if err := os.WriteFile(filepath.Join(dir, "lonely.zhex"), []byte("use stats\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out2, diagnostics2 bytes.Buffer
	code = run([]string{"run", filepath.Join(dir, "lonely.zhex")}, strings.NewReader(""), &out2, &diagnostics2)
	if code != 1 || !strings.Contains(diagnostics2.String(), `module "stats" not found; searched `+filepath.Join(dir, "stats.zhex")) {
		t.Fatalf("code %d, stderr %q", code, diagnostics2.String())
	}
}

func TestReplUseSessionScript(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "math.zhex"), []byte(siblingMathModule), 0o600); err != nil {
		t.Fatal(err)
	}
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { os.Chdir(old) }()
	script := strings.Join([]string{
		"use math",
		"math.gcd(54, 18)",
		"math._wrap(1)",
		"words",
		"1 + 1",
	}, "\n") + "\n"
	var out, diagnostics bytes.Buffer
	code := run([]string{"repl"}, strings.NewReader(script), &out, &diagnostics)
	if code != 0 {
		t.Fatalf("code %d, stderr %q", code, diagnostics.String())
	}
	for _, want := range []string{"18\n", "math.gcd(a: Int, b: Int) -> Int\n", "2\n"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("stdout %q misses %q", out.String(), want)
		}
	}
	if strings.Contains(out.String(), "math._wrap") {
		t.Fatalf("module-private words must not be listed: %q", out.String())
	}
	if !strings.Contains(diagnostics.String(), `"_wrap" is private to module "math"`) ||
		!strings.Contains(diagnostics.String(), "hint: remove the leading underscore in math.zhex to export it") {
		t.Fatalf("stderr %q misses the private-use diagnostic", diagnostics.String())
	}
}

func TestConsoleExitReturnsRequestedStatus(t *testing.T) {
	for _, tc := range []struct {
		source string
		status int
	}{
		{"console.exit(0)\nprint(\"after\")\n", 0},
		{"word stop() -> Unit\n    console.exit(23)\nstop()\nprint(\"after\")\n", 23},
		{"let n = text.to-int(\"bad\") catch _problem\n    console.exit(255)\nprint(n)\n", 255},
	} {
		path := filepath.Join(t.TempDir(), "exit.zhex")
		if err := os.WriteFile(path, []byte(tc.source), 0600); err != nil {
			t.Fatal(err)
		}
		var out, diagnostics bytes.Buffer
		status := run([]string{"run", path, "--report=json"}, strings.NewReader(""), &out, &diagnostics)
		if status != tc.status || out.Len() != 0 || diagnostics.Len() != 0 {
			t.Fatalf("status %d, output %q, stderr %q", status, out.String(), diagnostics.String())
		}
	}
}

func TestConsoleExitRejectsInvalidStatus(t *testing.T) {
	for _, code := range []string{"-1", "256"} {
		path := filepath.Join(t.TempDir(), "exit.zhex")
		if err := os.WriteFile(path, []byte("console.exit("+code+")\n"), 0600); err != nil {
			t.Fatal(err)
		}
		var out, diagnostics bytes.Buffer
		if status := run([]string{"run", path, "--report=json"}, strings.NewReader(""), &out, &diagnostics); status != 1 || !strings.Contains(diagnostics.String(), `"code":"console-exit-status"`) {
			t.Fatalf("status %d, stderr %q", status, diagnostics.String())
		}
	}
}

func TestReplConsoleExitReturnsStatus(t *testing.T) {
	var out, diagnostics bytes.Buffer
	status := run([]string{"repl"}, strings.NewReader("console.exit(42)\nprint(\"after\")\n"), &out, &diagnostics)
	if status != 42 || strings.Contains(out.String(), "after") || diagnostics.Len() != 0 {
		t.Fatalf("status %d, output %q, stderr %q", status, out.String(), diagnostics.String())
	}
}

func TestConsoleFailWritesStderrAndExits(t *testing.T) {
	for _, source := range []string{
		"print(\"before\")\nconsole.fail(\"failed\")\nprint(\"after\")\n",
		"let n = text.to-int(\"bad\") catch _problem\n    print(\"before\")\n    console.fail(\"failed\")\nprint(n)\n",
	} {
		path := filepath.Join(t.TempDir(), "fail.zhex")
		if err := os.WriteFile(path, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		var out, diagnostics bytes.Buffer
		status := run([]string{"run", path, "--report=json"}, strings.NewReader(""), &out, &diagnostics)
		if status != 1 || out.String() != "before\n" || diagnostics.String() != "failed\n" {
			t.Fatalf("status %d, stdout %q, stderr %q", status, out.String(), diagnostics.String())
		}
	}
}

func TestReplConsoleFailWritesStderrAndExits(t *testing.T) {
	var out, diagnostics bytes.Buffer
	status := run([]string{"repl"}, strings.NewReader("console.fail(\"failed\")\nprint(\"after\")\n"), &out, &diagnostics)
	if status != 1 || strings.Contains(out.String(), "after") || diagnostics.String() != "failed\n" {
		t.Fatalf("status %d, stdout %q, stderr %q", status, out.String(), diagnostics.String())
	}
}

func TestConsoleFailRequiresString(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.zhex")
	if err := os.WriteFile(path, []byte("console.fail(42)\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	if status := run([]string{"run", path}, strings.NewReader(""), &out, &diagnostics); status != 1 || !strings.Contains(diagnostics.String(), "requires type String") {
		t.Fatalf("status %d stderr %q", status, diagnostics.String())
	}
}

func TestReplAcceptsRecordDefinition(t *testing.T) {
	script := "type Customer = record\n    name: String\n\nlet c: Customer = Customer(\"Ada\")\nc.name\n"
	var out, diagnostics bytes.Buffer
	status := run([]string{"repl"}, strings.NewReader(script), &out, &diagnostics)
	if status != 0 || diagnostics.Len() != 0 || !strings.Contains(out.String(), "Ada\n") {
		t.Fatalf("status %d stdout %q stderr %q", status, out.String(), diagnostics.String())
	}
}

func TestReplByeIsOrdinaryRedefinableWord(t *testing.T) {
	var out, diagnostics bytes.Buffer
	script := "words\nbye()\nprint(\"after\")\n"
	if code := run([]string{"repl"}, strings.NewReader(script), &out, &diagnostics); code != 0 || diagnostics.Len() != 0 || !strings.Contains(out.String(), "bye() -> Unit") || strings.Contains(out.String(), "after") {
		t.Fatalf("exit %d stdout %q stderr %q", code, out.String(), diagnostics.String())
	}
	out.Reset()
	diagnostics.Reset()
	script = "word bye() -> Unit\n    print(\"custom\")\n\nbye()\n"
	if code := run([]string{"repl"}, strings.NewReader(script), &out, &diagnostics); code != 0 || diagnostics.Len() != 0 || !strings.Contains(out.String(), "redefined bye") || !strings.Contains(out.String(), "custom\n") {
		t.Fatalf("exit %d stdout %q stderr %q", code, out.String(), diagnostics.String())
	}
	if _, err := lang.Compile("file.zhex", "bye()\n"); err == nil {
		t.Fatal("bye unexpectedly available in file program")
	}
}

func TestReplBareByeExitsNormally(t *testing.T) {
	var out, diagnostics bytes.Buffer
	status := run([]string{"repl"}, strings.NewReader("bye\nprint(7)\nbye()\n"), &out, &diagnostics)
	if status != 0 || diagnostics.Len() != 0 || strings.Contains(out.String(), "7\n") {
		t.Fatalf("exit %d stdout %q stderr %q", status, out.String(), diagnostics.String())
	}
}

func TestDoctestsCommandPassesSilently(t *testing.T) {
	// The seeded math module carries the repo's doctests.
	var out, diagnostics bytes.Buffer
	code := run([]string{"doctests", "../../examples/modules/math.zhex"}, strings.NewReader(""), &out, &diagnostics)
	if code != 0 || out.Len() != 0 || diagnostics.Len() != 0 {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out.String(), diagnostics.String())
	}

	// A file without doctests passes the same way, and so does an importing
	// file whose module's doctests run with it.
	for _, path := range []string{"../../examples/hello.zhex", "../../examples/modules/main.zhex"} {
		out.Reset()
		diagnostics.Reset()
		if code := run([]string{"doctests", path}, strings.NewReader(""), &out, &diagnostics); code != 0 || out.Len() != 0 || diagnostics.Len() != 0 {
			t.Fatalf("%s: code %d, stdout %q, stderr %q", path, code, out.String(), diagnostics.String())
		}
	}
}

func TestDoctestsCommandMismatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "program.zhex")
	if err := os.WriteFile(path, []byte("## > double(2)\n## 5\nword double(n: Int) -> Int\n    n + n\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	code := run([]string{"doctests", path}, strings.NewReader(""), &out, &diagnostics)
	if code != 1 || out.Len() != 0 {
		t.Fatalf("code %d, stdout %q", code, out.String())
	}
	want := strings.Join([]string{
		path + ":1:1: doctest mismatch in double: expected 5, found 4",
		"    ## > double(2)",
		"    ^^^^^^^^^^^^^^",
		`hint: update the expected output after "## > ", or fix the word`,
		"learn: https://desireco.github.io/zhex/errors.html#doctest-mismatch",
	}, "\n") + "\n"
	if diagnostics.String() != want {
		t.Fatalf("stderr:\n%s\nwant:\n%s", diagnostics.String(), want)
	}
}

func TestDoctestsCommandFailToCheck(t *testing.T) {
	path := filepath.Join(t.TempDir(), "program.zhex")
	if err := os.WriteFile(path, []byte("## > double(\"x\")\nword double(n: Int) -> Int\n    n + n\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	code := run([]string{"doctests", path}, strings.NewReader(""), &out, &diagnostics)
	if code != 1 || !strings.HasPrefix(diagnostics.String(), path+":1:6: doctest in double failed to check: argument 1 of double requires type Int, found String") {
		t.Fatalf("code %d, stderr %q", code, diagnostics.String())
	}
}

func TestDoctestsCommandReportsJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "program.zhex")
	if err := os.WriteFile(path, []byte("## > double(2)\n## 5\nword double(n: Int) -> Int\n    n + n\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	code := run([]string{"doctests", path, "--report=json"}, strings.NewReader(""), &out, &diagnostics)
	if code != 1 {
		t.Fatalf("code %d", code)
	}
	for _, want := range []string{`"code":"doctest-mismatch"`, `"severity":"error"`, `"file":"` + path + `"`, `"line":1`, `"hint":`} {
		if !strings.Contains(diagnostics.String(), want) {
			t.Fatalf("stderr %q misses %s", diagnostics.String(), want)
		}
	}
	if strings.Count(strings.TrimSuffix(diagnostics.String(), "\n"), "\n") != 0 {
		t.Fatalf("JSON report must be a single line: %q", diagnostics.String())
	}
}

// TestPathFailuresReportJSON pins the envelope for a file the command names
// and cannot read or create: under --report=json stderr is one JSON line
// carrying the code, the path, and the operating system's reason.
func TestPathFailuresReportJSON(t *testing.T) {
	dir := t.TempDir()
	program := filepath.Join(dir, "program.zhex")
	if err := os.WriteFile(program, []byte("print(1)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "no-such-folder", "profile.pprof")
	for _, tc := range []struct {
		name, code, path string
		args             []string
	}{
		{"run entry file", "source-unreadable", "missing.zhex", []string{"run", "missing.zhex", "--report=json"}},
		{"run folder", "source-unreadable", dir, []string{"run", dir, "--report=json"}},
		{"run pprof output", "output-unwritable", output, []string{"run", program, "--profile=pprof=" + output, "--report=json"}},
		{"doctests entry file", "source-unreadable", "missing.zhex", []string{"doctests", "missing.zhex", "--report=json"}},
		{"bench program", "source-unreadable", "missing.zhex", []string{"bench", "missing.zhex", "--report=json"}},
		{"bench stdin", "source-unreadable", "missing.txt", []string{"bench", program, "--stdin", "missing.txt", "--report=json"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, diagnostics bytes.Buffer
			if code := run(tc.args, strings.NewReader(""), &out, &diagnostics); code != 1 || out.Len() != 0 {
				t.Fatalf("status %d, stdout %q, stderr %q", code, out.String(), diagnostics.String())
			}
			lines := strings.Split(strings.TrimSuffix(diagnostics.String(), "\n"), "\n")
			if len(lines) != 1 {
				t.Fatalf("stderr is not one line: %q", diagnostics.String())
			}
			var report map[string]any
			if err := json.Unmarshal([]byte(lines[0]), &report); err != nil {
				t.Fatalf("stderr is not JSON: %v: %q", err, lines[0])
			}
			for key, want := range map[string]any{
				"code": tc.code, "severity": "error", "file": tc.path, "line": float64(0), "column": float64(0),
				"url": "https://desireco.github.io/zhex/errors.html#" + tc.code,
			} {
				if report[key] != want {
					t.Errorf("%s is %v, want %v: %s", key, report[key], want, lines[0])
				}
			}
			message, _ := report["message"].(string)
			if !strings.Contains(message, tc.path) {
				t.Errorf("message %q does not name the path", message)
			}
			if tc.name != "run folder" && report["hint"] == "" {
				t.Errorf("the envelope names the fix: %s", lines[0])
			}
		})
	}
}

// TestPathFailuresKeepTheTextReport pins the text report of the same
// failures: the operating system's line alone, as before the codes existed.
func TestPathFailuresKeepTheTextReport(t *testing.T) {
	read := func(path string) func() error {
		return func() error {
			_, err := os.ReadFile(path)
			return err
		}
	}
	dir := t.TempDir()
	program := filepath.Join(dir, "program.zhex")
	if err := os.WriteFile(program, []byte("print(1)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "no-such-folder", "profile.pprof")
	for _, tc := range []struct {
		name string
		args []string
		fail func() error
	}{
		{"run entry file", []string{"run", "missing.zhex"}, read("missing.zhex")},
		{"run pprof output", []string{"run", program, "--profile=pprof=" + output}, func() error {
			file, err := os.Create(output)
			if err == nil {
				file.Close()
			}
			return err
		}},
		{"doctests entry file", []string{"doctests", "missing.zhex"}, read("missing.zhex")},
		{"bench program", []string{"bench", "missing.zhex"}, read("missing.zhex")},
		{"bench stdin", []string{"bench", program, "--stdin", "missing.txt"}, read("missing.txt")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reason := tc.fail()
			if reason == nil {
				t.Fatal("expected the operating system to fail")
			}
			var out, diagnostics bytes.Buffer
			if code := run(tc.args, strings.NewReader(""), &out, &diagnostics); code != 1 || out.Len() != 0 {
				t.Fatalf("status %d, stdout %q, stderr %q", code, out.String(), diagnostics.String())
			}
			if diagnostics.String() != reason.Error()+"\n" {
				t.Fatalf("stderr %q, want the operating system's line %q", diagnostics.String(), reason.Error())
			}
		})
	}
}

func TestDoctestsCommandUsage(t *testing.T) {
	for _, args := range [][]string{{"doctests"}, {"doctests", "--report=xml", "a.zhex"}, {"doctests", "a.zhex", "b.zhex"}} {
		var out, diagnostics bytes.Buffer
		if code := run(args, strings.NewReader(""), &out, &diagnostics); code != 2 || !strings.Contains(diagnostics.String(), "usage:") {
			t.Fatalf("args %v: code %d stderr %q", args, code, diagnostics.String())
		}
	}
	var out, diagnostics bytes.Buffer
	if code := run([]string{"doctests", filepath.Join(t.TempDir(), "missing.zhex")}, strings.NewReader(""), &out, &diagnostics); code != 1 || !strings.Contains(diagnostics.String(), "missing.zhex") {
		t.Fatalf("missing file: code %d stderr %q", code, diagnostics.String())
	}
}

// The run command never executes docs; only zhex doctests does.
func TestRunCommandIgnoresDoctests(t *testing.T) {
	path := filepath.Join(t.TempDir(), "program.zhex")
	source := "## > missing(1)\n## > 1 / 0\nword double(n: Int) -> Int\n    n + n\nprint(double(2))\n"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	if code := run([]string{"run", path}, strings.NewReader(""), &out, &diagnostics); code != 0 || out.String() != "4\n" || diagnostics.Len() != 0 {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out.String(), diagnostics.String())
	}
}

// TestErrorsCommandListsEveryCatalogCode pins the listing bijection: one
// header line carrying the errors-page URL, then exactly one line per
// catalog code, in DiagnosticCodes order with the code first.
func TestErrorsCommandListsEveryCatalogCode(t *testing.T) {
	var out, diagnostics bytes.Buffer
	if code := run([]string{"errors"}, strings.NewReader(""), &out, &diagnostics); code != 0 || diagnostics.Len() != 0 {
		t.Fatalf("code %d, stderr %q", code, diagnostics.String())
	}
	codes := lang.DiagnosticCodes()
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != len(codes)+1 {
		t.Fatalf("want a header plus %d code lines, got %d lines", len(codes), len(lines))
	}
	if !strings.Contains(lines[0], "https://desireco.github.io/zhex/errors.html") {
		t.Fatalf("header lacks the catalog URL: %q", lines[0])
	}
	for i, want := range codes {
		if !strings.HasPrefix(lines[i+1], want+"  ") {
			t.Fatalf("line %d is %q, want code %q first", i+1, lines[i+1], want)
		}
	}
}

func TestErrorsCommandPrintsOneCode(t *testing.T) {
	var out, diagnostics bytes.Buffer
	if code := run([]string{"errors", "division-zero"}, strings.NewReader(""), &out, &diagnostics); code != 0 || diagnostics.Len() != 0 {
		t.Fatalf("code %d, stderr %q", code, diagnostics.String())
	}
	want := "division-zero\nDivision or remainder by zero. Guard the divisor with a condition first.\nlearn: https://desireco.github.io/zhex/errors.html#division-zero\n"
	if out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}

// TestErrorsCommandSuggestsTheClosestCode pins the unknown-code path: a
// near miss suggests the closest catalog code, a code nothing resembles
// stays suggestion-free, and both exit 1.
func TestErrorsCommandSuggestsTheClosestCode(t *testing.T) {
	var out, diagnostics bytes.Buffer
	if code := run([]string{"errors", "division-zer"}, strings.NewReader(""), &out, &diagnostics); code != 1 || out.Len() != 0 {
		t.Fatalf("code %d, stdout %q", code, out.String())
	}
	if want := "unknown code \"division-zer\"\nhint: did you mean \"division-zero\"?\n"; diagnostics.String() != want {
		t.Fatalf("got %q, want %q", diagnostics.String(), want)
	}
	diagnostics.Reset()
	if code := run([]string{"errors", "zzzzzz"}, strings.NewReader(""), &out, &diagnostics); code != 1 {
		t.Fatalf("code %d", code)
	}
	if strings.Contains(diagnostics.String(), "did you mean") {
		t.Fatalf("a code nothing resembles must not suggest: %q", diagnostics.String())
	}
}

// TestErrorsCommandEmitsTheCatalogAsJSON pins the --json shape: one
// {code, text, url} object per catalog code, in listing order.
func TestErrorsCommandEmitsTheCatalogAsJSON(t *testing.T) {
	var out, diagnostics bytes.Buffer
	if code := run([]string{"errors", "--json"}, strings.NewReader(""), &out, &diagnostics); code != 0 || diagnostics.Len() != 0 {
		t.Fatalf("code %d, stderr %q", code, diagnostics.String())
	}
	codes := lang.DiagnosticCodes()
	if !strings.HasPrefix(out.String(), `[{"code":"`+codes[0]+`","text":`) {
		t.Fatalf("JSON must open with the first entry's code and text: %s", out.String()[:80])
	}
	var docs []struct {
		Code string `json:"code"`
		Text string `json:"text"`
		URL  string `json:"url"`
	}
	if err := json.Unmarshal(out.Bytes(), &docs); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	if len(docs) != len(codes) {
		t.Fatalf("want %d entries, got %d", len(codes), len(docs))
	}
	for i, doc := range docs {
		if doc.Code != codes[i] || doc.URL != "https://desireco.github.io/zhex/errors.html#"+doc.Code || doc.Text == "" {
			t.Fatalf("entry %d is %+v, want code %q with text and its learn URL", i, doc, codes[i])
		}
	}
}

func TestErrorsCommandUsage(t *testing.T) {
	for _, args := range [][]string{{"errors", "one", "two"}, {"errors", "--bogus"}, {"errors", "division-zero", "--json"}} {
		var out, diagnostics bytes.Buffer
		if code := run(args, strings.NewReader(""), &out, &diagnostics); code != 2 || out.Len() != 0 || !strings.Contains(diagnostics.String(), "usage:") {
			t.Fatalf("args %v: code %d, stdout %q, stderr %q", args, code, out.String(), diagnostics.String())
		}
	}
}

func TestFmtCommandStdin(t *testing.T) {
	for _, args := range [][]string{{"fmt"}, {"fmt", "-"}} {
		var out, diagnostics bytes.Buffer
		code := run(args, strings.NewReader("let x=1+2\n"), &out, &diagnostics)
		if code != 0 || out.String() != "let x = 1 + 2\n" || diagnostics.Len() != 0 {
			t.Fatalf("args %v: code %d, stdout %q, stderr %q", args, code, out.String(), diagnostics.String())
		}
	}

	// Stdin --check: fail when unformatted, pass when formatted.
	var out, diagnostics bytes.Buffer
	if code := run([]string{"fmt", "--check"}, strings.NewReader("let x=1+2\n"), &out, &diagnostics); code != 1 || out.Len() != 0 || diagnostics.Len() != 0 {
		t.Fatalf("stdin --check unformatted: code %d, stdout %q, stderr %q", code, out.String(), diagnostics.String())
	}
	out.Reset()
	diagnostics.Reset()
	if code := run([]string{"fmt", "--check"}, strings.NewReader("let x = 1 + 2\n"), &out, &diagnostics); code != 0 || out.Len() != 0 || diagnostics.Len() != 0 {
		t.Fatalf("stdin --check formatted: code %d, stdout %q, stderr %q", code, out.String(), diagnostics.String())
	}
}

func TestFmtCommandFileCheckAndWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "prog.zhex")
	if err := os.WriteFile(path, []byte("let x=1+2\n"), 0600); err != nil {
		t.Fatal(err)
	}

	// Default prints formatted output without modifying file.
	var out, diagnostics bytes.Buffer
	if code := run([]string{"fmt", path}, strings.NewReader(""), &out, &diagnostics); code != 0 || out.String() != "let x = 1 + 2\n" || diagnostics.Len() != 0 {
		t.Fatalf("fmt file: code %d, stdout %q, stderr %q", code, out.String(), diagnostics.String())
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != "let x=1+2\n" {
		t.Fatalf("fmt without -w modified file: %q", string(raw))
	}

	// --check reports unformatted file and exits 1.
	out.Reset()
	diagnostics.Reset()
	if code := run([]string{"fmt", "--check", path}, strings.NewReader(""), &out, &diagnostics); code != 1 || out.String() != path+"\n" || diagnostics.Len() != 0 {
		t.Fatalf("fmt --check fail: code %d, stdout %q, stderr %q", code, out.String(), diagnostics.String())
	}

	// -w rewrites in place and exits 0.
	out.Reset()
	diagnostics.Reset()
	if code := run([]string{"fmt", "-w", path}, strings.NewReader(""), &out, &diagnostics); code != 0 || out.Len() != 0 || diagnostics.Len() != 0 {
		t.Fatalf("fmt -w: code %d, stdout %q, stderr %q", code, out.String(), diagnostics.String())
	}
	raw, _ = os.ReadFile(path)
	if string(raw) != "let x = 1 + 2\n" {
		t.Fatalf("after -w, got %q", string(raw))
	}

	// --check now passes with exit 0.
	out.Reset()
	diagnostics.Reset()
	if code := run([]string{"fmt", "--check", path}, strings.NewReader(""), &out, &diagnostics); code != 0 || out.Len() != 0 || diagnostics.Len() != 0 {
		t.Fatalf("fmt --check pass: code %d, stdout %q, stderr %q", code, out.String(), diagnostics.String())
	}
}

func TestFmtCommandDirectoryWalk(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "nested")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	clean := filepath.Join(dir, "a.zhex")
	dirty := filepath.Join(sub, "b.zhex")
	ignored := filepath.Join(sub, "notes.txt")
	if err := os.WriteFile(clean, []byte("let a = 1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dirty, []byte("let b=2+3\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ignored, []byte("not zhex ((("), 0600); err != nil {
		t.Fatal(err)
	}

	var out, diagnostics bytes.Buffer
	if code := run([]string{"fmt", "--check", dir}, strings.NewReader(""), &out, &diagnostics); code != 1 || out.String() != dirty+"\n" || diagnostics.Len() != 0 {
		t.Fatalf("dir --check: code %d, stdout %q, stderr %q", code, out.String(), diagnostics.String())
	}

	out.Reset()
	diagnostics.Reset()
	if code := run([]string{"fmt", "--write", dir}, strings.NewReader(""), &out, &diagnostics); code != 0 || out.Len() != 0 || diagnostics.Len() != 0 {
		t.Fatalf("dir --write: code %d, stdout %q, stderr %q", code, out.String(), diagnostics.String())
	}
	raw, _ := os.ReadFile(dirty)
	if string(raw) != "let b = 2 + 3\n" {
		t.Fatalf("dirty file not formatted: %q", string(raw))
	}
}

func TestFmtCommandPreservesSymlink(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("symlinks may require elevated privileges on Windows")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "real.zhex")
	link := filepath.Join(dir, "link.zhex")
	if err := os.WriteFile(target, []byte("let x=1+2\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	if code := run([]string{"fmt", "-w", link}, strings.NewReader(""), &out, &diagnostics); code != 0 || diagnostics.Len() != 0 {
		t.Fatalf("fmt -w symlink: code %d, stderr %q", code, diagnostics.String())
	}
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("fmt -w replaced symlink with regular file: mode=%v", info.Mode())
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "let x = 1 + 2\n" {
		t.Fatalf("target content = %q, want %q", string(got), "let x = 1 + 2\n")
	}
}

func TestFmtCommandErrorsAndUsage(t *testing.T) {
	// Syntax error exits 1 with annotated diagnostic.
	var out, diagnostics bytes.Buffer
	if code := run([]string{"fmt"}, strings.NewReader("let x = (\n"), &out, &diagnostics); code != 1 || out.Len() != 0 || !strings.Contains(diagnostics.String(), "<stdin>:1:") {
		t.Fatalf("syntax error: code %d, stdout %q, stderr %q", code, out.String(), diagnostics.String())
	}

	// Bad flags exit 2 with usage.
	for _, args := range [][]string{{"fmt", "--bogus"}, {"fmt", "-x"}, {"fmt", "-w", "--check"}} {
		out.Reset()
		diagnostics.Reset()
		if code := run(args, strings.NewReader(""), &out, &diagnostics); code != 2 || out.Len() != 0 || !strings.Contains(diagnostics.String(), "usage:") {
			t.Fatalf("args %v: code %d, stdout %q, stderr %q", args, code, out.String(), diagnostics.String())
		}
	}
}

func TestLspCommandShutdownAndUsage(t *testing.T) {
	// Reject unexpected args/flags with exit 2.
	for _, args := range [][]string{{"lsp", "--stdio"}, {"lsp", "extra"}} {
		var out, diagnostics bytes.Buffer
		if code := run(args, strings.NewReader(""), &out, &diagnostics); code != 2 || out.Len() != 0 || !strings.Contains(diagnostics.String(), "usage:") {
			t.Fatalf("args %v: code %d, stdout %q, stderr %q", args, code, out.String(), diagnostics.String())
		}
	}

	// Clean shutdown + exit round-trip over stdio framing.
	shutdownReq := `{"jsonrpc":"2.0","id":1,"method":"shutdown"}`
	exitNotif := `{"jsonrpc":"2.0","method":"exit"}`
	wire := "Content-Length: " + strconvItoa(len(shutdownReq)) + "\r\n\r\n" + shutdownReq +
		"Content-Length: " + strconvItoa(len(exitNotif)) + "\r\n\r\n" + exitNotif

	var out, diagnostics bytes.Buffer
	if code := run([]string{"lsp"}, strings.NewReader(wire), &out, &diagnostics); code != 0 || diagnostics.Len() != 0 {
		t.Fatalf("lsp shutdown/exit: code %d, stderr %q", code, diagnostics.String())
	}
	if !strings.Contains(out.String(), `"id":1`) || !strings.Contains(out.String(), `"result":null`) {
		t.Fatalf("unexpected lsp response: %q", out.String())
	}

	// exit without a prior shutdown exits 1 (LSP specification).
	var outNoShutdown, diagnosticsNoShutdown bytes.Buffer
	exitWire := "Content-Length: " + strconvItoa(len(exitNotif)) + "\r\n\r\n" + exitNotif
	if code := run([]string{"lsp"}, strings.NewReader(exitWire), &outNoShutdown, &diagnosticsNoShutdown); code != 1 || outNoShutdown.Len() != 0 || diagnosticsNoShutdown.Len() != 0 {
		t.Fatalf("lsp exit without shutdown: code %d, stdout %q, stderr %q", code, outNoShutdown.String(), diagnosticsNoShutdown.String())
	}

	// EOF without exit keeps exiting 0.
	var outEOF, diagnosticsEOF bytes.Buffer
	if code := run([]string{"lsp"}, strings.NewReader(""), &outEOF, &diagnosticsEOF); code != 0 || outEOF.Len() != 0 || diagnosticsEOF.Len() != 0 {
		t.Fatalf("lsp eof without exit: code %d, stdout %q, stderr %q", code, outEOF.String(), diagnosticsEOF.String())
	}
}

func TestRunCommandTraceModesAndProfile(t *testing.T) {
	source := "word is-hash(s: String, i: Int) -> Bool\n    text.slice(s, i, i + 1) == \"#\"\n\nlet ok = is-hash(\"#.\", 0)\nprint(ok)\n"
	path := filepath.Join(t.TempDir(), "p.zhex")
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}

	// --trace=words drops bindings and keeps built-in calls.
	var out, diag bytes.Buffer
	if code := run([]string{"run", path, "--trace=words"}, strings.NewReader(""), &out, &diag); code != 0 || out.String() != "true\n" {
		t.Fatalf("--trace=words: code=%d out=%q err=%q", code, out.String(), diag.String())
	}
	if strings.Contains(diag.String(), `"event":"binding"`) || !strings.Contains(diag.String(), `"word":"text.slice"`) {
		t.Fatalf("--trace=words unexpected stderr:\n%s", diag.String())
	}

	// --trace=count prints summary table; with --report=json emits JSON summary.
	out.Reset()
	diag.Reset()
	if code := run([]string{"run", path, "--trace=count"}, strings.NewReader(""), &out, &diag); code != 0 {
		t.Fatalf("--trace=count: code=%d err=%q", code, diag.String())
	}
	if !strings.Contains(diag.String(), "text.slice") || strings.Contains(diag.String(), `{"event":`) {
		t.Fatalf("--trace=count unexpected stderr:\n%s", diag.String())
	}

	out.Reset()
	diag.Reset()
	if code := run([]string{"run", path, "--trace=count", "--report=json"}, strings.NewReader(""), &out, &diag); code != 0 {
		t.Fatalf("--trace=count --report=json: code=%d err=%q", code, diag.String())
	}
	if !strings.Contains(diag.String(), `"event":"trace-count"`) || !strings.Contains(diag.String(), `"word":"text.slice"`) {
		t.Fatalf("--trace=count --report=json unexpected stderr:\n%s", diag.String())
	}

	// --profile prints table; --profile=json prints JSON rows.
	out.Reset()
	diag.Reset()
	if code := run([]string{"run", path, "--profile"}, strings.NewReader(""), &out, &diag); code != 0 || out.String() != "true\n" {
		t.Fatalf("--profile: code=%d out=%q err=%q", code, out.String(), diag.String())
	}
	for _, want := range []string{"calls", "self µs", "total µs", "is-hash", "text.slice"} {
		if !strings.Contains(diag.String(), want) {
			t.Fatalf("--profile missing %q:\n%s", want, diag.String())
		}
	}

	out.Reset()
	diag.Reset()
	if code := run([]string{"run", path, "--profile=json"}, strings.NewReader(""), &out, &diag); code != 0 {
		t.Fatalf("--profile=json: code=%d err=%q", code, diag.String())
	}
	if !strings.Contains(diag.String(), `"word":"is-hash"`) || !strings.Contains(diag.String(), `"word":"text.slice"`) {
		t.Fatalf("--profile=json unexpected stderr:\n%s", diag.String())
	}

	// Invalid flag values exit 2 with usage.
	for _, flag := range []string{"--trace=bogus", "--profile=bogus", "--heartbeat=0", "--heartbeat=-1s", "--heartbeat=bogus"} {
		out.Reset()
		diag.Reset()
		if code := run([]string{"run", path, flag}, strings.NewReader(""), &out, &diag); code != 2 || !strings.Contains(diag.String(), "usage:") {
			t.Fatalf("%s: code=%d stderr=%q", flag, code, diag.String())
		}
	}

	// Valid --heartbeat flag accepted and produces normal output.
	out.Reset()
	diag.Reset()
	if code := run([]string{"run", path, "--heartbeat=5s"}, strings.NewReader(""), &out, &diag); code != 0 || out.String() != "true\n" {
		t.Fatalf("--heartbeat=5s: code=%d out=%q err=%q", code, out.String(), diag.String())
	}

	// --cost emits static cost note for text.slice(s, i, i + 1) without failing.
	out.Reset()
	diag.Reset()
	if code := run([]string{"run", path, "--cost"}, strings.NewReader(""), &out, &diag); code != 0 || out.String() != "true\n" {
		t.Fatalf("--cost: code=%d out=%q err=%q", code, out.String(), diag.String())
	}
	if !strings.Contains(diag.String(), "text.code-at") {
		t.Fatalf("--cost missing text.code-at note:\n%s", diag.String())
	}

	// --profile=pprof=<path> writes gzipped pprof directly to file.
	pprofPath := filepath.Join(t.TempDir(), "out.pb.gz")
	out.Reset()
	diag.Reset()
	if code := run([]string{"run", path, "--profile=pprof=" + pprofPath}, strings.NewReader(""), &out, &diag); code != 0 || out.String() != "true\n" || diag.Len() != 0 {
		t.Fatalf("--profile=pprof=file: code=%d out=%q err=%q", code, out.String(), diag.String())
	}
	if info, err := os.Stat(pprofPath); err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty pprof file: err=%v info=%v", err, info)
	}
}

func TestRunInfersZhexExtension(t *testing.T) {
	dir := t.TempDir()
	prog := filepath.Join(dir, "hello.zhex")
	if err := os.WriteFile(prog, []byte("print(\"hi\")\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stem := filepath.Join(dir, "hello")
	var out, diag bytes.Buffer
	if code := run([]string{"run", stem}, strings.NewReader(""), &out, &diag); code != 0 || out.String() != "hi\n" || diag.Len() != 0 {
		t.Fatalf("run %s: code=%d out=%q err=%q", stem, code, out.String(), diag.String())
	}

	// Missing .zhex on a .test stem still hits the test-file guard.
	testFile := filepath.Join(dir, "hello.test.zhex")
	if err := os.WriteFile(testFile, []byte("word test-ok()\n    check.true(true)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	diag.Reset()
	if code := run([]string{"run", filepath.Join(dir, "hello.test")}, strings.NewReader(""), &out, &diag); code != 2 || !strings.Contains(diag.String(), "zhex test "+testFile) {
		t.Fatalf("run hello.test: code=%d out=%q err=%q", code, out.String(), diag.String())
	}
}

func TestRunRejectsTestFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "sample.test.zhex")
	if err := os.WriteFile(file, []byte("word test-one()\n    check.true(true)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	code := run([]string{"run", file}, strings.NewReader(""), &out, &diagnostics)
	if code != 2 {
		t.Fatalf("expected exit 2, got %d (stderr: %q)", code, diagnostics.String())
	}
	if out.Len() != 0 {
		t.Fatalf("expected empty stdout, got %q", out.String())
	}
	want := file + " is a test file; run it with:\n  zhex test " + file + "\n"
	if diagnostics.String() != want {
		t.Fatalf("diagnostics = %q, want %q", diagnostics.String(), want)
	}
}

func strconvItoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestRunStdModule(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "main.zhex")
	if err := os.WriteFile(main, []byte("use std/math\nprint(math.clamp(12, 0, 10))\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	code := run([]string{"run", main}, strings.NewReader(""), &out, &diagnostics)
	if code != 0 || out.String() != "10\n" || diagnostics.Len() != 0 {
		t.Fatalf("code %d, output %q, stderr %q", code, out.String(), diagnostics.String())
	}

	missing := filepath.Join(dir, "missing.zhex")
	if err := os.WriteFile(missing, []byte("use std/mathx\nprint(1)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	diagnostics.Reset()
	code = run([]string{"run", missing}, strings.NewReader(""), &out, &diagnostics)
	if code != 1 || out.Len() != 0 {
		t.Fatalf("missing: code %d, output %q", code, out.String())
	}
	want := missing + `:1:1: standard module "std/mathx" is not a shipped standard module`
	if !strings.HasPrefix(diagnostics.String(), want) {
		t.Fatalf("stderr %q, want prefix %q", diagnostics.String(), want)
	}
	if !strings.Contains(diagnostics.String(), `hint: did you mean "std/math"?`) {
		t.Fatalf("stderr %q misses did-you-mean", diagnostics.String())
	}
}

func TestDoctestsCommandStdModule(t *testing.T) {
	dir := t.TempDir()
	pass := filepath.Join(dir, "pass.zhex")
	if err := os.WriteFile(pass, []byte("use std/math\n\n## > clamped(12)\n## 10\nword clamped(n: Int) -> Int\n    math.clamp(n, 0, 10)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	if code := run([]string{"doctests", pass}, strings.NewReader(""), &out, &diagnostics); code != 0 || out.Len() != 0 || diagnostics.Len() != 0 {
		t.Fatalf("pass: code %d, stdout %q, stderr %q", code, out.String(), diagnostics.String())
	}

	fail := filepath.Join(dir, "fail.zhex")
	if err := os.WriteFile(fail, []byte("use std/math\n\n## > clamped(12)\n## 99\nword clamped(n: Int) -> Int\n    math.clamp(n, 0, 10)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	diagnostics.Reset()
	code := run([]string{"doctests", fail}, strings.NewReader(""), &out, &diagnostics)
	if code != 1 || out.Len() != 0 || !strings.Contains(diagnostics.String(), "doctest-mismatch") {
		t.Fatalf("fail: code %d, stdout %q, stderr %q", code, out.String(), diagnostics.String())
	}
}

func TestReplStdModule(t *testing.T) {
	script := "use std/math\nmath.min(4, 9)\nwords\n"
	var out, diagnostics bytes.Buffer
	code := run([]string{"repl"}, strings.NewReader(script), &out, &diagnostics)
	if code != 0 || diagnostics.Len() != 0 {
		t.Fatalf("code %d, stderr %q", code, diagnostics.String())
	}
	if !strings.Contains(out.String(), "4\n") || !strings.Contains(out.String(), "math.min(left: Int, right: Int) -> Int\n") {
		t.Fatalf("stdout %q misses std math output or signature", out.String())
	}
	if strings.Contains(out.String(), "_less") {
		t.Fatalf("stdout %q lists private _less", out.String())
	}
}
