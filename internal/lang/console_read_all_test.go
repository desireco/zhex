package lang

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"zhex/internal/zhexrt"
)

func TestConsoleReadAll(t *testing.T) {
	for _, tc := range []struct {
		name, source, stdin, want string
	}{
		{"empty input", "let s = console.read-all() try\nprint(s == \"\")\nprint(text.length(s))\n", "", "true\n0\n"},
		{"all text including endings", "let s = console.read-all() try\nprint(s == \"a\\nb\\r\\nc\")\nprint(text.length(s))\n", "a\nb\r\nc", "true\n6\n"},
		{"unicode", "let s = console.read-all() try\nprint(s == \"héllo\\n\")\nprint(text.length(s))\n", "héllo\n", "true\n6\n"},
		{"after read-line", "let first = read-line(\"\") try\nlet rest = console.read-all() try\nprint(first)\nprint(rest == \"b\\nc\\n\")\n", "a\nb\nc\n", "a\ntrue\n"},
		{"read-line after read-all finds end", "let s = console.read-all() try\nlet next = read-line(\"\") catch problem\n    error.code(problem) + \":\" + error.detail(problem, \"reason\")\nprint(s == \"a\\n\")\nprint(next)\n", "a\n", "true\nconsole-input:end-of-file\n"},
		{"console.lines after read-all finds end", "let s = console.read-all() try\nfor line in console.lines()\n    print(\"line \" + line)\nprint(\"done \" + int.to-string(text.length(s)))\n", "a\nb\n", "done 4\n"},
		{"large input has no smaller cap", "let s = console.read-all() try\nprint(text.length(s))\n", strings.Repeat("x", 2<<20), "2097152\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := runConsole(tc.source, strings.NewReader(tc.stdin))
			if err != nil {
				t.Fatal(err)
			}
			if out != tc.want {
				t.Fatalf("output = %q, want %q", out, tc.want)
			}
		})
	}
}

func TestConsoleReadAllInvalidUTF8(t *testing.T) {
	source := `let s = console.read-all() catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.message(problem))
    ""
print(s == "")
`
	out, err := runConsole(source, strings.NewReader("ok\xffbad"))
	if err != nil {
		t.Fatal(err)
	}
	want := "console-utf8\nconsole.read-all\nconsole input is not valid UTF-8\ntrue\n"
	if out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestConsoleReadAllReadFailure(t *testing.T) {
	source := `let s = console.read-all() catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
    print(error.message(problem))
    ""
print(s == "")
`
	broken := io.MultiReader(strings.NewReader("part"), iotest.ErrReader(errors.New("boom")))
	out, err := runConsole(source, broken)
	if err != nil {
		t.Fatal(err)
	}
	want := "console-input\nconsole.read-all\nread-failed\nconsole input failed: boom\ntrue\n"
	if out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestConsoleReadAllCancelled(t *testing.T) {
	cancel := zhexrt.NewCancel()
	cancel.Signal()
	source := `let s = console.read-all() catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.message(problem))
    ""
print(s == "")
let line = read-line("") try
print(line)
`
	var out bytes.Buffer
	err := RunWithModulesOptions("readall.zhex", source, strings.NewReader("kept\n"), &out, RunOptions{Cancel: cancel}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := "cancelled\nconsole.read-all\nconsole.read-all was cancelled\ntrue\nkept\n"
	if out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
}
