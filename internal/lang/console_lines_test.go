package lang

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"zhex/internal/zhexrt"
)

const consoleEcho = `for line in console.lines()
    print("[" + line + "]")
print("end")
`

// runConsole runs source over stdin and returns stdout and the run's error.
func runConsole(source string, stdin io.Reader) (string, error) {
	var out bytes.Buffer
	err := Run("lines.zhex", source, stdin, &out)
	return out.String(), err
}

func TestConsoleLines(t *testing.T) {
	long := strings.Repeat("é", 100_000)
	for _, c := range []struct{ name, source, stdin, want string }{
		{"empty input", consoleEcho, "", "end\n"},
		{"endings, blank lines, partial last line", consoleEcho, "a\r\nb\n\n\r\nc", "[a]\n[b]\n[]\n[]\n[c]\nend\n"},
		{"bare carriage return is text", consoleEcho, "a\rb\r", "[a\rb\r]\nend\n"},
		{"long line", consoleEcho, long + "\nz\n", "[" + long + "]\n[z]\nend\n"},
		{"after read-line", "let first = read-line(\"\") try\n" + consoleEcho, "a\nb\nc\n", "[b]\n[c]\nend\n"},
		{"break leaves the rest", `for line in console.lines()
    print("first " + line)
    break
let next = read-line("") try
print("next " + next)
for line in console.lines()
    print("rest " + line)
`, "a\nb\nc\nd\n", "first a\nnext b\nrest c\nrest d\n"},
		{"early return leaves the rest", `word header() -> String
    for line in console.lines()
        return line
    "none"

print(header())
print(header())
for line in console.lines()
    print("body " + line)
print(header())
`, "a\nb\nc\n", "a\nb\nbody c\nnone\n"},
		{"read-line inside the loop", `for line in console.lines()
    let value = read-line("") catch "-"
    print(line + "=" + value)
`, "a\n1\nb\n2\nc\n", "a=1\nb=2\nc=-\n"},
		{"nested loops share input", `for outer in console.lines()
    print("outer " + outer)
    for inner in console.lines()
        if inner == ""
            break
        print("inner " + inner)
`, "a\n1\n2\n\nb\n3\n", "outer a\ninner 1\ninner 2\nouter b\ninner 3\n"},
		{"continue", `for line in console.lines()
    if line == ""
        continue
    print(line)
`, "a\n\nb\n", "a\nb\n"},
		{"defer in a word", `word each() -> Unit
    defer print("done")
    for line in console.lines()
        print(line)

each()
`, "a\n", "a\ndone\n"},
		{"main word", `word main
    for line in console.lines()
        print(line)
`, "a\n", "a\n"},
		{"a binding may still be named lines", "for lines in console.lines()\n    print(lines)\n", "a\n", "a\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := runConsole(c.source, strings.NewReader(c.stdin))
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("output = %q, want %q", got, c.want)
			}
		})
	}
}

// TestConsoleLinesReadsAsItGoes: each pass runs before the next line exists.
func TestConsoleLinesReadsAsItGoes(t *testing.T) {
	for _, cancel := range []*zhexrt.Cancel{nil, zhexrt.NewCancel()} {
		pr, pw := io.Pipe()
		out, done := startCancellableRun(t, consoleEcho, pr, cancel, RunOptions{})
		for _, line := range []string{"a", "b"} {
			if _, err := io.WriteString(pw, line+"\n"); err != nil {
				t.Fatal(err)
			}
			waitForOutput(t, out, "["+line+"]\n")
		}
		pw.Close()
		if err := waitRun(t, done); err != nil {
			t.Fatal(err)
		}
		pr.Close()
		if got, want := out.String(), "[a]\n[b]\nend\n"; got != want {
			t.Fatalf("output = %q, want %q", got, want)
		}
	}
}

// consoleDiagnostic runs a program that must fail and returns its report.
func consoleDiagnostic(t *testing.T, source string, stdin io.Reader) (string, *diagnostic) {
	t.Helper()
	out, err := runConsole(source, stdin)
	var d *diagnostic
	if !errors.As(err, &d) {
		t.Fatalf("want a diagnostic, got %v", err)
	}
	return out, d
}

// TestConsoleLinesFailuresAreHard: as with file.stream, a failed read and
// text that is not UTF-8 stop the program; defers still run.
func TestConsoleLinesFailuresAreHard(t *testing.T) {
	source := `word each() -> Unit
    defer print("done")
    for line in console.lines()
        print(line)

each()
print("unreachable")
`
	out, d := consoleDiagnostic(t, source, strings.NewReader("a\n\xff\nb\n"))
	if out != "a\ndone\n" || d.code != CodeConsoleUTF8 || d.operation != "console.lines" || d.message != "console input is not valid UTF-8" || d.pos.line != 3 {
		t.Fatalf("utf-8: out %q, %s %s %q line %d", out, d.code, d.operation, d.message, d.pos.line)
	}
	broken := io.MultiReader(strings.NewReader("a\npart"), iotest.ErrReader(errors.New("boom")))
	out, d = consoleDiagnostic(t, source, broken)
	if out != "a\ndone\n" || d.code != CodeConsoleInput || d.operation != "console.lines" || d.message != "console input failed: boom" || d.details["reason"] != "read-failed" {
		t.Fatalf("read failure: out %q, %s %s %q %v", out, d.code, d.operation, d.message, d.details)
	}
}

func TestConsoleLinesCancelled(t *testing.T) {
	source := `word each() -> Unit
    defer print("done")
    for line in console.lines()
        print(line)

each()
`
	check := func(t *testing.T, out string, err error, want string) {
		t.Helper()
		var d *diagnostic
		if !errors.As(err, &d) || d.code != CodeCancelled || d.operation != "console.lines" || d.message != "console.lines was cancelled" {
			t.Fatalf("error = %v", err)
		}
		if out != want {
			t.Fatalf("output = %q, want %q", out, want)
		}
	}
	t.Run("blocked", func(t *testing.T) {
		pr, pw := io.Pipe()
		defer pw.Close()
		defer pr.Close()
		cancel := zhexrt.NewCancel()
		out, done := startCancellableRun(t, source, pr, cancel, RunOptions{})
		if _, err := io.WriteString(pw, "a\n"); err != nil {
			t.Fatal(err)
		}
		waitForOutput(t, out, "a\n")
		cancel.Signal()
		err := waitRun(t, done)
		check(t, out.String(), err, "a\ndone\n")
		if cancel.Pending() {
			t.Fatal("the cancellation was not consumed")
		}
	})
	t.Run("pending before the read", func(t *testing.T) {
		cancel := zhexrt.NewCancel()
		cancel.Signal()
		input := strings.NewReader("a\n")
		out, done := startCancellableRun(t, source, input, cancel, RunOptions{})
		err := waitRun(t, done)
		check(t, out.String(), err, "done\n")
		if input.Len() != 2 {
			t.Fatalf("a pending cancellation still read %d bytes", 2-input.Len())
		}
	})
}

func TestConsoleLinesOnlyALoopSource(t *testing.T) {
	for _, c := range []struct {
		name, source string
		code         Code
		message      string
	}{
		{"a value", "let x = console.lines()\n", CodeRangeContext, "console.lines is only available in a for loop"},
		{"an argument", "print(console.lines())\n", CodeRangeContext, "console.lines is only available in a for loop"},
		{"two bindings", "for i, line in console.lines()\n    print(line)\n", CodeRangeContext, "console.lines is only available in a for loop"},
		{"an argument given", "for line in console.lines(\"a\")\n    print(line)\n", CodeArgumentCount, "console.lines takes no arguments"},
		{"collect", "let xs = collect\n    for line in console.lines()\n        line\n", CodeRangeType, "collection loop requires a List, Array, or Map"},
		{"comprehension", "let xs = [x for x in console.lines()]\n", CodeRangeType, "collection loop requires a List, Array, or Map"},
		{"partial", "let f = console.lines(_)\n", "", ""},
		{"loop value", "for line in console.lines()\n    let n: Int = line\n", CodeAssignmentType, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := Compile("lines.zhex", c.source)
			var d *diagnostic
			if !errors.As(err, &d) {
				t.Fatalf("want a diagnostic, got %v", err)
			}
			if c.code != "" && d.code != c.code || c.message != "" && d.message != c.message {
				t.Fatalf("diagnostic = %s %q", d.code, d.message)
			}
		})
	}
}

// TestConsoleLinesWatched: trace and profile show what file.stream shows,
// and a heartbeat names the wait as it does read-line.
func TestConsoleLinesWatched(t *testing.T) {
	var trace, profile, out bytes.Buffer
	err := RunWithModulesOptions("lines.zhex", "for line in console.lines()\n    print(line)\n", strings.NewReader("a\n"), &out,
		RunOptions{Trace: &trace, Profile: &profile}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(trace.String(), `"event":"binding","name":"line","value":"\"a\""`) && !strings.Contains(trace.String(), `"name":"line"`) {
		t.Fatalf("trace lacks the loop binding:\n%s", trace.String())
	}
	if strings.Contains(trace.String(), "console.lines") || strings.Contains(profile.String(), "console.lines") {
		t.Fatalf("the loop source is not a call:\n%s\n%s", trace.String(), profile.String())
	}

	pr, pw := io.Pipe()
	defer pr.Close()
	hb := &safeBuffer{}
	done := make(chan error, 1)
	go func() {
		done <- RunWithModulesOptions("wait.zhex", "for line in console.lines()\n    print(line)\n", pr, io.Discard,
			RunOptions{Heartbeat: hb, HeartbeatInterval: time.Millisecond}, nil)
	}()
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(hb.String(), "waiting on console.lines at wait.zhex:1") {
		if time.Now().After(deadline) {
			t.Fatalf("heartbeat = %q", hb.String())
		}
		time.Sleep(time.Millisecond)
	}
	pw.Close()
	if err := waitRun(t, done); err != nil {
		t.Fatal(err)
	}
}

// TestConsoleLinesSession: a REPL entry's loop reads what follows the entry.
func TestConsoleLinesSession(t *testing.T) {
	var out bytes.Buffer
	s := NewSession(strings.NewReader("a\nb\n"), &out, nil, nil)
	defer s.Close()
	if _, err := s.Enter("for line in console.lines()\n    print(line)\n"); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "a\nb\n" {
		t.Fatalf("output = %q", got)
	}
}

func TestConsoleLinesLawsRefused(t *testing.T) {
	p, err := Compile("laws.zhex", `word requires(n: Int) -> Bool
    true

word expects(n: Int, result: Int) -> Bool
    true

word count(n: Int) -> Int
    for line in console.lines()
        print(line)
    n
`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.ExportLeanLaw(Law{Word: "count", Requires: "requires", Expects: "expects"})
	if err == nil || !strings.Contains(err.Error(), "laws.zhex:8:5: laws: console.lines reads standard input, which laws cannot model") {
		t.Fatalf("error = %v", err)
	}
}
