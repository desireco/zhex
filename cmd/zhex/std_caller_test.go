package main

import (
	"bytes"
	"strings"
	"testing"
)

const callerProgram = "use std/process\nprocess.open-url(\"file:///x\") try\n"

const callerJSON = `"caller_line":2,"caller_column":1}`

// run, bench, and test render the same report, so each names the line that
// called the standard module (#401).
func TestCommandsNameTheCaller(t *testing.T) {
	dir := t.TempDir()
	program := writeZhex(t, dir, "program.zhex", callerProgram)
	called := "\ncalled from " + program + ":2:1\n    process.open-url(\"file:///x\") try\n    ^\nlearn: "
	for _, args := range [][]string{{"run", program}, {"bench", program, "-n", "1"}} {
		var out, diagnostics bytes.Buffer
		if code := run(args, strings.NewReader(""), &out, &diagnostics); code != 1 || !strings.Contains(diagnostics.String(), called) {
			t.Fatalf("%v: code %d, stderr %q", args, code, diagnostics.String())
		}
		diagnostics.Reset()
		run(append(args, "--report=json"), strings.NewReader(""), &out, &diagnostics)
		if !strings.Contains(diagnostics.String(), `"caller_file":"`+program+`",`+callerJSON) {
			t.Fatalf("%v --report=json: stderr %q", args, diagnostics.String())
		}
	}

	suite := writeZhex(t, dir, "open.test.zhex", "use std/process\n\nword test-open()\n    process.open-url(\"file:///x\") try\n")
	_, _, diagnostics := runZhexTest(t, []string{"test", suite})
	if want := "\ncalled from " + suite + ":4:5\n"; !strings.Contains(diagnostics, want) {
		t.Fatalf("test: stderr %q", diagnostics)
	}
	_, _, diagnostics = runZhexTest(t, []string{"test", suite, "--report=json"})
	if want := `"caller_file":"` + suite + `","caller_line":4,"caller_column":5}`; !strings.Contains(diagnostics, want) {
		t.Fatalf("test --report=json: stderr %q", diagnostics)
	}
}
