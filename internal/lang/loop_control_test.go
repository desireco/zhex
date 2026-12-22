package lang

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// Loop control (#347): break exits the innermost loop, continue skips to the
// next pass; traversal guards release and stream files close on every exit.

func runLoopControl(t *testing.T, source string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := Run("loop-control.zhex", source, strings.NewReader(""), &out)
	return out.String(), err
}

func TestBreakAndContinueSemantics(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"break exits while", "var n = 0\nwhile true\n    n = n + 1\n    if n == 3\n        break\nprint(int.to-string(n))\n", "3\n"},
		{"continue skips while pass", "var n = 0\nvar seen = 0\nwhile n < 6\n    n = n + 1\n    if n % 2 == 0\n        continue\n    seen = seen + 1\nprint(int.to-string(seen))\n", "3\n"},
		{"break exits range loop", "var last = -1\nfor n in range(0, 10)\n    if n == 4\n        break\n    last = n\nprint(int.to-string(last))\n", "3\n"},
		{"continue skips range pass", "var total = 0\nfor n in range(0, 5)\n    if n == 2\n        continue\n    total = total + n\nprint(int.to-string(total))\n", "8\n"},
		{"break in list loop", "var found = \"\"\nfor name in [\"ada\", \"grace\", \"linus\"]\n    if name == \"grace\"\n        found = name\n        break\nprint(found)\n", "grace\n"},
		{"nested: break targets innermost", "var hits = 0\nfor a in range(0, 3)\n    for b in range(0, 3)\n        if b == 1\n            break\n        hits = hits + 1\nprint(int.to-string(hits))\n", "3\n"},
		{"nested: continue targets innermost", "var hits = 0\nfor a in range(0, 2)\n    for b in range(0, 2)\n        if b == 0\n            continue\n        hits = hits + 1\nprint(int.to-string(hits))\n", "2\n"},
		{"break releases list traversal guard", "let xs = [1, 2, 3]\nfor x in xs\n    if x == 2\n        break\nlist.append(xs, 4)\nprint(int.to-string(list.length(xs)))\n", "4\n"},
		{"untaken break still releases list guard", "let xs = [1, 2, 3]\nvar total = 0\nfor x in xs\n    if x == 99\n        break\n    total = total + x\nlist.append(xs, 4)\nprint(int.to-string(total))\nprint(int.to-string(list.length(xs)))\n", "6\n4\n"},
		{"continue keeps guard through pass", "let xs = [1, 2, 3]\nvar total = 0\nfor x in xs\n    if x == 1\n        continue\n    total = total + x\nlist.append(xs, 4)\nprint(int.to-string(total))\n", "5\n"},
		{"map loop break", "let m = {\"a\": 1, \"b\": 2}\nvar count = 0\nfor k, v in m\n    if k == \"a\"\n        count = count + v\n        break\nprint(int.to-string(count))\n", "1\n"},
		{"if arm ends in break", "var n = 0\nwhile true\n    n = n + 1\n    if n > 2\n        break\nprint(int.to-string(n))\n", "3\n"},
		{"continue then tail still runs after loop", "var n = 0\nfor i in range(0, 4)\n    if i == 1\n        continue\n    n = n + i\nprint(int.to-string(n))\n", "5\n"},
	}
	for _, c := range cases {
		got, err := runLoopControl(t, c.src)
		if err != nil || got != c.want {
			t.Errorf("%s: output %q, error %v; want %q", c.name, got, err, c.want)
		}
	}
}

func TestBreakFileStreamClosesOnBreak(t *testing.T) {
	// break inside a file.stream loop closes the file: after the loop the
	// same path opens again for writing (a still-open handle would fail).
	path := t.TempDir() + "/stream.txt"
	if err := os.WriteFile(path, []byte("a\nb\nc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := "for line in file.stream(\"" + path + "\")\n    if line == \"b\"\n        break\nfile.write(\"z\", \"" + path + "\") try\nprint(\"closed\")\n"
	got, err := runLoopControl(t, src)
	if err != nil || got != "closed\n" {
		t.Errorf("output %q, error %v; want closed", got, err)
	}
}

func TestFileStreamClosesWithoutBreak(t *testing.T) {
	// A break statement in the body that never runs must still close the
	// stream on normal EOF.
	path := t.TempDir() + "/stream.txt"
	if err := os.WriteFile(path, []byte("a\nb\nc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := "for line in file.stream(\"" + path + "\")\n    if line == \"never\"\n        break\nfile.write(\"z\", \"" + path + "\") try\nprint(\"closed\")\n"
	got, err := runLoopControl(t, src)
	if err != nil || got != "closed\n" {
		t.Errorf("output %q, error %v; want closed", got, err)
	}
}

func TestLoopControlRejections(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"break\n", "loop-control"},
		{"continue\n", "loop-control"},
		{"word f() -> Unit\n    break\n", "loop-control"},
		{"if true\n    break\n", "loop-control"},
		// Inside a collect block the parser rejects the statement form
		// before the loop-control scope check runs.
		{"let x = [1]\nfor v in x\n    collect\n        break\n", ""},
	} {
		got, err := runLoopControl(t, tc.src)
		if err == nil {
			t.Errorf("%q: no diagnostic; want %s", tc.src, tc.want)
			continue
		}
		if tc.want == "" {
			continue // any compile-time rejection satisfies this row
		}
		report, ok := Report(err)
		if !ok || !strings.Contains(report, `"code":"`+tc.want+`"`) {
			t.Errorf("%q: error %v; want code %s", tc.src, err, tc.want)
		}
		if got != "" {
			t.Errorf("%q: output %q with a diagnostic", tc.src, got)
		}
	}
}

func TestLoopControlNotBindingRHS(t *testing.T) {
	for _, src := range []string{
		"let x = break\n",
		"var y = 1\ny = continue\n",
	} {
		if _, err := Compile("rej.zhex", src); err == nil {
			t.Errorf("%q: compiled; want a diagnostic", src)
		}
	}
}
