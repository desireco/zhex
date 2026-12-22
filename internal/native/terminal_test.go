package native

import (
	"testing"

	"zhex/internal/zhexrt"
)

// TestNativeConsoleWriteAndErrWriteNoNewline pins the console writes on the
// native target: raw stdout text with no newline (byte-identical to the
// interpreter's stdout), stderr text on the native binary's stderr, and the
// Unit-returning partial.
func TestNativeConsoleWriteAndErrWriteNoNewline(t *testing.T) {
	source := "console.write(\"a\")\nconsole.write(\"\")\nconsole.write(\"é𝄞\")\nconsole.err-write(\"warn\")\nconsole.err-write(\" now\")\nlet w = console.write _\nw(\"b\")\nprint(\"c\")\n"
	wantOut, _, wantCode := interpret(t, "console-write", source, "")
	binary := compileAndBuild(t, "console-write", source)
	out, stderr, code := runBinary(t, binary, "")
	if out != wantOut || code != wantCode {
		t.Fatalf("native stdout %q code %d, want %q code %d", out, code, wantOut, wantCode)
	}
	if wantOut != "aé𝄞bc\n" {
		t.Fatalf("interpreter stdout = %q, want %q", wantOut, "aé𝄞bc\n")
	}
	if stderr != "warn now" {
		t.Fatalf("native stderr = %q, want %q with no newline", stderr, "warn now")
	}
}

// TestNativeTerminalNonTTYErrors pins the non-terminal parity: every TTY
// check false, and enter-raw, size, read-key (wrong mode and negative
// timeout), and leave-raw matching the interpreter's output, codes,
// operations, reasons, and messages byte for byte.
func TestNativeTerminalNonTTYErrors(t *testing.T) {
	requireGo(t)
	if zhexrt.StdinIsTTY() || zhexrt.StdoutIsTTY() || zhexrt.StderrIsTTY() {
		t.Skip("process descriptors are terminals; the non-tty native checks need pipes")
	}
	source := `print(terminal.stdin-is-tty())
print(terminal.stdout-is-tty())
print(terminal.stderr-is-tty())
let raw = terminal.enter-raw() catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.message(problem))
    print(error.detail(problem, "reason"))
let size = terminal.size() catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.message(problem))
    print(error.detail(problem, "reason"))
    (cols: 0, rows: 0)
print(size.cols)
let key = terminal.read-key() catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    Option.None
let f = terminal.read-key _
let neg = f(-1) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    print(error.message(problem))
    Option.None
terminal.leave-raw()
print("done")
`
	diffCase(t, "terminal-nontty", source, "")
}

// TestNativeTerminalReadKeyDefaultAndPartial pins the trailing constant
// default and partial on the native target against the interpreter: both
// report not-raw off a terminal.
func TestNativeTerminalReadKeyDefaultAndPartial(t *testing.T) {
	source := `let a = terminal.read-key() catch problem
    print(error.code(problem))
    Option.None
let f = terminal.read-key _
let b = f(0) catch problem
    print(error.code(problem))
    Option.None
print("ok")
`
	diffCase(t, "terminal-defaults", source, "")
}

// TestNativeTerminalSizeInlineRecord pins the size inline record's
// destructuring, field reads, print form, and equality through the
// interpreter fallback path (the pty test exercises the live query).
func TestNativeTerminalSizeInlineRecord(t *testing.T) {
	source := `let sz = terminal.size() catch problem
    (cols: 80, rows: 24)
let (cols, rows) = terminal.size() catch problem
    (cols: 7, rows: 3)
print(sz)
print(sz.cols)
print(sz.rows)
print(sz == (cols: 80, rows: 24))
print(cols + rows)
`
	diffCase(t, "terminal-size-fallback", source, "")
}
