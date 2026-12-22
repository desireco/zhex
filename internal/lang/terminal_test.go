package lang

import (
	"strings"
	"testing"

	"zhex/internal/zhexrt"
)

// requireNonTTY skips a non-terminal test when the process descriptors happen
// to be terminals (an interactive test run); CI and piped runs are non-TTY.
func requireNonTTY(t *testing.T) {
	t.Helper()
	if zhexrt.StdinIsTTY() || zhexrt.StdoutIsTTY() || zhexrt.StderrIsTTY() {
		t.Skip("process descriptors are terminals; the non-tty interpreter checks need pipes")
	}
}

// TestTerminalWordsTypedAndInferred pins the nine new host words' typed
// surface: Bool TTY checks, Result enter-raw, Unit leave-raw, the defaulted
// read-key, and the inferred Result signature of a word escaping a terminal
// failure.
func TestTerminalWordsTypedAndInferred(t *testing.T) {
	requireNonTTY(t)
	out, err := runFile(t, strings.Join([]string{
		"let a: Bool = terminal.stdin-is-tty()",
		"let b: Bool = terminal.stdout-is-tty()",
		"let c: Bool = terminal.stderr-is-tty()",
		"print(a)",
		"print(b)",
		"print(c)",
		"terminal.leave-raw()",
		"let raw = terminal.enter-raw() catch problem",
		"    print(error.code(problem))",
		"    print(error.operation(problem))",
		"    print(error.detail(problem, \"reason\"))",
		"word none-key(problem: Error) -> Option<String>",
		"    Option.None",
		"let key = terminal.read-key() catch problem",
		"    print(error.code(problem))",
		"    print(error.detail(problem, \"reason\"))",
		"    none-key(problem)",
		"word probe()",
		"    let size = terminal.size() try",
		"    size",
		"let got = probe() catch problem",
		"    print(error.code(problem))",
		"    print(error.detail(problem, \"reason\"))",
		"    (cols: 0, rows: 0)",
		"print(got.cols)",
		"",
	}, "\n"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := strings.Join([]string{
		"false", "false", "false",
		"terminal-raw", "terminal.enter-raw", "not-a-tty",
		"terminal-raw", "not-raw",
		"terminal-size", "not-a-tty", "0",
		"",
	}, "\n")
	if out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

// TestTerminalReadKeyDefaultTimeoutAndPartial pins the trailing constant
// default and partial application: terminal.read-key() and
// terminal.read-key(_) both exist with the timeout still deferred.
func TestTerminalReadKeyDefaultTimeoutAndPartial(t *testing.T) {
	requireNonTTY(t)
	out, err := runFile(t, strings.Join([]string{
		"word none-key(problem: Error) -> Option<String>",
		"    Option.None",
		"",
		"word is-none(k: Option<String>) -> Bool",
		"    match k",
		"        case Option.Some(key)",
		"            false",
		"        case Option.None",
		"            true",
		"",
		"let a = terminal.read-key() catch problem",
		"    print(error.detail(problem, \"reason\"))",
		"    none-key(problem)",
		"let b = terminal.read-key(0) catch problem",
		"    print(error.detail(problem, \"reason\"))",
		"    none-key(problem)",
		"let f = terminal.read-key _",
		"let c = f(0) catch problem",
		"    print(error.detail(problem, \"reason\"))",
		"    none-key(problem)",
		"print(is-none(a))",
		"print(is-none(b))",
		"print(is-none(c))",
		"",
	}, "\n"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := "not-raw\nnot-raw\nnot-raw\ntrue\ntrue\ntrue\n"
	if out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	// A negative timeout is invalid-argument, checked before raw mode.
	// is-none is shared with the defaulted/partial cases above.
	out, err = runFile(t, "let k = terminal.read-key(-5) catch problem\n    print(error.code(problem))\n    print(error.message(problem))\n    Option.Some(\"x\")\n")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "terminal-raw\nterminal.read-key timeout must be non-negative, found -5\n") {
		t.Fatalf("negative timeout output = %q", out)
	}
}

// TestTerminalSizeResultTypeAndDestructuring pins terminal.size()'s inline
// named record type through its fallback: destructuring, field reads, print
// in canonical form, equality, and the did-you-mean hint for a wrong field.
func TestTerminalSizeResultTypeAndDestructuring(t *testing.T) {
	requireNonTTY(t)
	out, err := runFile(t, strings.Join([]string{
		"let sz = terminal.size() catch problem",
		"    (cols: 80, rows: 24)",
		"print(sz)",
		"print(sz.cols)",
		"print(sz.rows)",
		"print(sz == (cols: 80, rows: 24))",
		"let (cols, rows) = terminal.size() catch problem",
		"    (cols: 7, rows: 3)",
		"print(cols + rows)",
		"let (cols: w, rows: h) = (cols: 4, rows: 2)",
		"print(w * h)",
		"",
	}, "\n"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := "(cols: 80, rows: 24)\n80\n24\ntrue\n10\n8\n"
	if out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	// A misspelled field fails with a did-you-mean naming cols.
	_, err = runFile(t, "let sz = (cols: 80, rows: 24)\nprint(sz.col)\n")
	if err == nil || !strings.Contains(err.Error(), `has no field "col"`) || !strings.Contains(err.Error(), `did you mean "cols"?`) {
		t.Fatalf("wrong field error = %v", err)
	}
}

// TestTerminalUnhandledResultRejected pins the unhandled-result rule for the
// fallible terminal words and the Unit/plain forms.
func TestTerminalUnhandledResultRejected(t *testing.T) {
	for _, tc := range []struct{ name, source, want string }{
		{"enter-raw bare", "terminal.enter-raw()\n", "Result must be handled or propagated"},
		{"read-key bare", "terminal.read-key()\n", "Result must be handled or propagated"},
		{"size bare", "terminal.size()\n", "Result must be handled or propagated"},
		{"leave-raw takes no args", "terminal.leave-raw(1)\n", "terminal.leave-raw requires 0 arguments, found 1"},
		{"is-tty no try", "print(terminal.stdin-is-tty() try)\n", "try requires a Result"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := runFile(t, tc.source)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}

// TestTerminalReservedModuleName pins terminal as a reserved module name.
func TestTerminalReservedModuleName(t *testing.T) {
	got := compileModulesError(t, "use terminal\n", mapResolver(map[string]string{
		"terminal.zhex": mathModule,
	}))
	if !strings.HasPrefix(got, `main.zhex:1:1: module name "terminal" is reserved`) {
		t.Fatalf("reserved module error = %q", got)
	}
}

// TestTerminalCodesCatalogedAndReported pins the two new codes in the
// catalog and the JSON report's learn URL.
func TestTerminalCodesCatalogedAndReported(t *testing.T) {
	requireNonTTY(t)
	codes := map[string]bool{}
	for _, code := range DiagnosticCodes() {
		codes[code] = true
	}
	for _, code := range []string{"terminal-raw", "terminal-size"} {
		if !codes[code] {
			t.Errorf("DiagnosticCodes lacks %q", code)
		}
	}
	err := Run("f.zhex", "terminal.enter-raw() try\n", strings.NewReader(""), &strings.Builder{})
	if err == nil {
		t.Fatal("enter-raw on a non-tty succeeded")
	}
	report, ok := Report(err)
	if !ok {
		t.Fatal("terminal failure does not report")
	}
	if !strings.Contains(report, `"code":"terminal-raw"`) || !strings.Contains(report, `#terminal-raw`) {
		t.Fatalf("report = %s", report)
	}
	if !strings.Contains(err.Error(), "learn: "+CodeTerminalRaw.DocsURL()) {
		t.Fatalf("rendered diagnostic lacks the learn line: %s", err.Error())
	}
}

// TestLawsRejectsTerminalHostWords pins the Laws fence: terminal host words
// are outside the checked Lean subset and refuse export with a positioned
// unsupported-code diagnostic.
func TestLawsRejectsTerminalHostWords(t *testing.T) {
	const entry = `use dependency

word requires(n: Int) -> Bool
    true

word expects(n: Int, result: Bool) -> Bool
    n >= 0
`
	for _, tc := range []struct{ name, call string }{
		{"stdin-is-tty", "terminal.stdin-is-tty()"},
		{"leave-raw", "terminal.leave-raw()"},
		{"enter-raw", "terminal.enter-raw() try"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dependency := "word target(n: Int) -> Bool\n    " + tc.call + "\n    true\n"
			p, err := CompileModules("law.zhex", entry, func(name string) (ModuleSource, bool) {
				return ModuleSource{Path: "dependency.zhex", Source: dependency}, name == "dependency"
			})
			if err != nil {
				t.Fatal(err)
			}
			out, err := p.ExportLeanLaw(Law{Word: "dependency.target", Requires: "requires", Expects: "expects"})
			if out != "" || err == nil {
				t.Fatalf("export = %q, error = %v; want a fence", out, err)
			}
			if !strings.Contains(err.Error(), "unsupported-code") && !strings.Contains(err.Error(), "laws:") {
				t.Fatalf("fence error = %v", err)
			}
			if !strings.Contains(err.Error(), "dependency.zhex:2:") {
				t.Fatalf("fence error is not positioned in the dependency: %v", err)
			}
		})
	}
}

// TestInspectTerminalCompletionsAndHover pins the editor surface: the
// terminal namespace completes its seven words, console completes the two
// new writes, and HostWords lists all nine.
func TestInspectTerminalCompletionsAndHover(t *testing.T) {
	info, err := Inspect("/proj/main.zhex", "let x = 1\n", func(string) (ModuleSource, bool) { return ModuleSource{}, false })
	if err != nil {
		t.Fatalf("Inspect failed: %v", err)
	}
	labels := func(items []CompletionItemInfo) map[string]bool {
		set := map[string]bool{}
		for _, item := range items {
			set[item.Label] = true
		}
		return set
	}
	terminal := labels(info.CompletionsAt(1, 1, "terminal."))
	for _, want := range []string{"stdin-is-tty", "stdout-is-tty", "stderr-is-tty", "enter-raw", "leave-raw", "read-key", "size"} {
		if !terminal[want] {
			t.Errorf("terminal completions lack %q", want)
		}
	}
	console := labels(info.CompletionsAt(1, 1, "console."))
	for _, want := range []string{"write", "err-write"} {
		if !console[want] {
			t.Errorf("console completions lack %q", want)
		}
	}
	host := map[string]bool{}
	for _, word := range HostWords() {
		host[word] = true
	}
	for _, want := range []string{"console.write", "console.err-write", "terminal.stdin-is-tty", "terminal.stdout-is-tty", "terminal.stderr-is-tty", "terminal.enter-raw", "terminal.leave-raw", "terminal.read-key", "terminal.size"} {
		if !host[want] {
			t.Errorf("HostWords lacks %q", want)
		}
	}
	// Hover on a terminal word renders its signature.
	src := "let t = terminal.stdin-is-tty()\nlet s = terminal.size() try\n"
	hoverInfo, err := Inspect("/proj/main.zhex", src, func(string) (ModuleSource, bool) { return ModuleSource{}, false })
	if err != nil {
		t.Fatalf("Inspect failed: %v", err)
	}
	if h, ok := hoverInfo.HoverAt(1, 12); !ok || !strings.Contains(h.Contents, "terminal.stdin-is-tty") || !strings.Contains(h.Contents, "Bool") {
		t.Errorf("hover on terminal.stdin-is-tty: ok=%v contents=%q", ok, h.Contents)
	}
	if h, ok := hoverInfo.HoverAt(2, 12); !ok || !strings.Contains(h.Contents, "terminal.size") || !strings.Contains(h.Contents, "(cols: Int, rows: Int)") {
		t.Errorf("hover on terminal.size: ok=%v contents=%q", ok, h.Contents)
	}
}
