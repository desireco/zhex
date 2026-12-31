package lang

import (
	"strings"
	"testing"
)

// TestWatConsoleWriteRawNoNewline pins console.write's wasm emission: the
// raw print helper without the newline composer, and no print_line call.
func TestWatConsoleWriteRawNoNewline(t *testing.T) {
	wat := watOf(t, "console.write(\"tick\")\nconsole.write(\"\")\nprint(\"done\")\n")
	if !strings.Contains(wat, "call $zhex_print_str") {
		t.Fatalf("console.write must call $zhex_print_str:\n%s", wat)
	}
	if strings.Contains(wat, "$zhex_print_line") {
		// print("done") legitimately composes a line; the raw writes must
		// not. Count: exactly one print_line for the print.
		if strings.Count(wat, "call $zhex_print_line") != 1 {
			t.Fatalf("console.write must not compose print lines:\n%s", wat)
		}
	}
	if got, want := assembleAndRun(t, wat), "tickdone\n"; got != want {
		t.Fatalf("run output %q, want %q", got, want)
	}
}

// TestWatConsoleWritePartial pins the thunked partial: console.write _ is a
// function value that writes when invoked.
func TestWatConsoleWritePartial(t *testing.T) {
	wat := watOf(t, "let w = console.write _\nlet tick = w\nconsole.write(\"a\")\ntick(\"b\")\nprint(\"c\")\n")
	if got, want := assembleAndRun(t, wat), "abc\n"; got != want {
		t.Fatalf("run output %q, want %q", got, want)
	}
}

// TestWatConsoleErrWriteFences pins the stderr write's fence: the pinned M3
// host contract has no stderr import, so console.err-write compiles to
// not-available-in-build naming the word.
func TestWatConsoleErrWriteFences(t *testing.T) {
	_, err := CompileWat("repl", "console.err-write(\"x\")\n", nil, WatSkinBrowser)
	if err == nil {
		t.Fatal("compiled; want not-available-in-build")
	}
	report, ok := Report(err)
	if !ok || !strings.Contains(report, `"code":"not-available-in-build"`) || !strings.Contains(report, "console.err-write") {
		t.Fatalf("error %v; want not-available-in-build naming console.err-write", err)
	}
	if !strings.Contains(report, "this construct is not compiled by zhex compile yet; run it with zhex run instead") {
		t.Fatalf("fence hint missing: %v", err)
	}
}

// TestWatTerminalWordsFence pins the terminal vocabulary's fence in compiled
// WebAssembly: every word, including the omitted-default read-key and the
// inline-record size, fails emission with not-available-in-build naming the
// word.
func TestWatTerminalWordsFence(t *testing.T) {
	for _, tc := range []struct{ name, source, construct string }{
		{"stdin-is-tty", "print(terminal.stdin-is-tty())\n", "terminal.stdin-is-tty"},
		{"stdout-is-tty", "print(terminal.stdout-is-tty())\n", "terminal.stdout-is-tty"},
		{"stderr-is-tty", "print(terminal.stderr-is-tty())\n", "terminal.stderr-is-tty"},
		{"enter-raw", "let a = terminal.enter-raw() try\nprint(\"x\")\n", "terminal.enter-raw"},
		{"leave-raw", "terminal.leave-raw()\n", "terminal.leave-raw"},
		{"read-key default", "let k = terminal.read-key() try\nprint(\"x\")\n", "terminal.read-key"},
		{"read-key explicit", "let k = terminal.read-key(100) try\nprint(\"x\")\n", "terminal.read-key"},
		{"size", "let s = terminal.size() try\nprint(s.cols)\n", "terminal.size"},
		{"read-key negative still fences", "let k = terminal.read-key(-1) try\nprint(\"x\")\n", "terminal.read-key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := CompileWat("repl", tc.source, nil, WatSkinBrowser)
			if err == nil {
				t.Fatalf("compiled; want not-available-in-build naming %s", tc.construct)
			}
			report, ok := Report(err)
			if !ok || !strings.Contains(report, `"code":"not-available-in-build"`) || !strings.Contains(report, tc.construct) {
				t.Fatalf("error %v; want not-available-in-build naming %s", err, tc.construct)
			}
		})
	}
}

// TestEngineBoundaryPlainWordsReturnDiagnostic pins the js build's fence
// shape for plain Bool/Unit words: the failure is a hard runtime
// diagnostic, not a Result — while the Result words keep theirs.
func TestEngineBoundaryPlainWordsReturnDiagnostic(t *testing.T) {
	for _, tc := range []struct {
		name string
		x    *expression
		hard bool
	}{
		{"stdin-is-tty", &expression{kind: "call", text: "terminal.stdin-is-tty", typ: boolType}, true},
		{"leave-raw", &expression{kind: "call", text: "terminal.leave-raw", typ: unitType}, true},
		{"enter-raw", &expression{kind: "call", text: "terminal.enter-raw", typ: valueTypeResultUnitError}, false},
		{"size", &expression{kind: "call", text: "terminal.size", typ: terminalSizeResultType}, false},
		{"read-key", &expression{kind: "call", text: "terminal.read-key", typ: terminalReadKeyResultType}, false},
		{"file.read still Results", &expression{kind: "call", text: "file.read", typ: stringFileResultType}, false},
		{"env.all is a plain Map", &expression{kind: "call", text: "env.all", typ: valueType("Map<String, String>")}, true},
		{"proc.run still Results", &expression{kind: "call", text: "proc.run", typ: valueType("Result<Json, Error>")}, false},
		{"proc.open-url still Results", &expression{kind: "call", text: "proc.open-url", typ: valueTypeResultUnitError}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fence := errorAt(position{file: "playground", line: 1, column: 1}, CodeNotAvailableInBuild, "%s is not available in this build", tc.x.text)
			v, err := boundaryError(tc.x, fence)
			if tc.hard {
				if err == nil || v.asResult() != nil {
					t.Fatalf("plain fenced word = (%v, %v); want a hard diagnostic", v, err)
				}
				d, ok := err.(*diagnostic)
				if !ok || d.code != CodeNotAvailableInBuild || !strings.Contains(d.message, tc.x.text) {
					t.Fatalf("diagnostic = %v; want not-available-in-build naming %s", err, tc.x.text)
				}
				return
			}
			if err != nil || v.asResult() == nil || v.asResult().err == nil {
				t.Fatalf("Result fenced word = (%v, %v); want a failed Result", v, err)
			}
			if code := v.asResult().err.(*diagnostic).code; code != CodeNotAvailableInBuild {
				t.Fatalf("Result fence code = %s, want not-available-in-build", code)
			}
		})
	}
}
