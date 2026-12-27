package main

import (
	"bytes"
	"strings"
	"testing"
)

// --needs limits a program from outside, before anything runs (#554).
func TestNeedsFlag(t *testing.T) {
	file := writeZhex(t, t.TempDir(), "main.zhex", "print(\"ran\")\nlet at = instant.now()\nprint(instant.to-string(at) == \"\")\n")
	for _, test := range []struct {
		args []string
		code int
		out  string
		err  string
	}{
		{[]string{"run", "--needs=console,clock", file}, 0, "ran\nfalse\n", ""},
		{[]string{"run", "--needs=console", file}, 1, "", ":2:10: instant.now needs clock, and this run allows console\n"},
		{[]string{"run", "--needs=console", "--report=json", file}, 1, "", `"code":"needs-limit"`},
		{[]string{"run", "--needs=disk", file}, 2, "", "\"disk\" is none"},
		{[]string{"run", file, "--", "--needs=file"}, 0, "ran\nfalse\n", ""},
		{[]string{"check", "--needs=console,clock", file}, 0, "", ""},
		{[]string{"check", "--needs=nothing", file}, 1, "", ":1:1: print needs console, and this run allows nothing\n"},
		{[]string{"check", "--needs=", file}, 2, "", "\"\" is none"},
	} {
		var out, diagnostics bytes.Buffer
		code := run(test.args, strings.NewReader(""), &out, &diagnostics)
		if code != test.code || out.String() != test.out || !strings.Contains(diagnostics.String(), test.err) || test.err == "" && diagnostics.Len() > 0 {
			t.Errorf("%v: code %d, stdout %q, stderr %q", test.args, code, out.String(), diagnostics.String())
		}
	}
}
