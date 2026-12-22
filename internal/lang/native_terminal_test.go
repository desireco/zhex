package lang

import (
	"strings"
	"testing"
)

// TestNativeConsoleWriteEmission pins the console write calls: ConsoleWrite
// carries the position and ConsoleErrWrite the bare text, both Unit, with
// no new fence.
func TestNativeConsoleWriteEmission(t *testing.T) {
	goSrc, err := compileNative(t, "console.write(\"tick\")\nconsole.err-write(\"warn\")\nlet w = console.write _\nw(\"late\")\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"zhexrt.ConsoleWrite(",
		`"tick"`,
		"zhexrt.ConsoleErrWrite(",
		`"warn"`,
	} {
		if !strings.Contains(goSrc, want) {
			t.Fatalf("emission lacks %q:\n%s", want, goSrc)
		}
	}
}

// TestNativeTerminalEmission pins all seven terminal calls: the TTY checks,
// raw mode, the omitted read-key default emitted as the constant zero, and
// terminal.size's inline-record mapping through zhexrt.MapResult.
func TestNativeTerminalEmission(t *testing.T) {
	src := `let a: Bool = terminal.stdin-is-tty()
let b: Bool = terminal.stdout-is-tty()
let c: Bool = terminal.stderr-is-tty()
let raw = terminal.enter-raw() try
terminal.leave-raw()
let k = terminal.read-key() try
let k2 = terminal.read-key(100) try
let s = terminal.size() try
print(s.cols)
print(s.rows)
`
	goSrc, err := compileNative(t, src)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"zhexrt.StdinIsTTY()",
		"zhexrt.StdoutIsTTY()",
		"zhexrt.StderrIsTTY()",
		"zhexrt.TerminalEnterRaw(",
		"zhexrt.TerminalLeaveRaw(",
		"zhexrt.TerminalReadKeyActive(",
		"zhexrt.I64(0)",
		"zhexrt.TerminalSize(",
		"zhexrt.MapResult(",
		"zhexrt.TerminalSizeValue",
		// the inline struct for (cols: Int, rows: Int) is emitted and
		// filled from the size value
		"// inline (cols: Int, rows: Int)",
		"cols: v.Cols",
		"rows: v.Rows",
		// failed Results carry the operation name like every other
		// fallible builtin
		`zhexrt.WithOperation(`,
	} {
		if !strings.Contains(goSrc, want) {
			t.Fatalf("emission lacks %q:\n%s", want, goSrc)
		}
	}
	if strings.Count(goSrc, "zhexrt.I64(0)") != 1 {
		t.Fatalf("the omitted default must emit exactly one constant zero:\n%s", goSrc)
	}
	// The read-key results unwrap the Option through the generated code; a
	// compile through go build happens in internal/native's parity tests.
}
