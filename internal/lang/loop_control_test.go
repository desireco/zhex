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
		{"match arm break exits while", "var n = 0\nwhile n < 5\n    n = n + 1\n    match Option.Some(n)\n        case Option.Some(v)\n            if v == 3\n                break\n        case Option.None\n            print(\"none\")\nprint(int.to-string(n))\n", "3\n"},
		{"map guard releases after break", "let m = {\"a\": 1, \"b\": 2}\nvar count = 0\nfor k, v in m\n    if k == \"a\"\n        count = count + v\n        break\nlet updated = map.put(m, \"c\", 3)\nprint(int.to-string(count))\nprint(int.to-string(map.length(updated)))\n", "1\n3\n"},
		{"array guard releases after break", "let a = array.new([3], 0)\na[0] = 1\na[1] = 2\na[2] = 3\nvar sum = 0\nfor value in a\n    if value == 2\n        break\n    sum = sum + value\na[0] = 9\nprint(int.to-string(sum))\nprint(int.to-string(a[0]))\n", "1\n9\n"},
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

func TestContinueFileStreamSkipsAndCloses(t *testing.T) {
	// continue inside a file.stream loop skips one pass and still closes the
	// file on normal EOF, so the same path opens again for writing.
	path := t.TempDir() + "/stream.txt"
	if err := os.WriteFile(path, []byte("a\nb\nc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := "for line in file.stream(\"" + path + "\")\n    if line == \"b\"\n        continue\n    print(line)\nfile.write(\"z\", \"" + path + "\") try\nprint(\"closed\")\n"
	got, err := runLoopControl(t, src)
	if err != nil || got != "a\nc\nclosed\n" {
		t.Errorf("output %q, error %v; want a\\nc\\nclosed", got, err)
	}
}

func TestLoopControlRejections(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"break\n", "loop-control"},
		{"continue\n", "loop-control"},
		{"word f() -> Unit\n    break\n", "loop-control"},
		{"if true\n    break\n", "loop-control"},
		// collect entries and comprehension clauses take expressions, so the
		// parser rejects break/continue there as expected-expression before
		// the loop-control scope check runs.
		{"let x = [1]\nfor v in x\n    collect\n        break\n", "expected-expression"},
		{"let ys = collect\n    break\n", "expected-expression"},
		{"let ys = [break for x in [1]]\n", "expected-expression"},
		{"let ys = [continue for x in [1]]\n", "expected-expression"},
	} {
		got, err := runLoopControl(t, tc.src)
		if err == nil {
			t.Errorf("%q: no diagnostic; want %s", tc.src, tc.want)
			continue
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

func TestLawsRejectsLoopControl(t *testing.T) {
	const entry = `word requires(n: Int) -> Bool
    true

word expects(n: Int, result: Int) -> Bool
    true
`
	for _, tc := range []struct{ name, body, want string }{
		{"break", "word target(n: Int) -> Int\n    var x = n\n    for i in range(0, 3)\n        if i == x\n            break\n        x = x + i\n    x\n", "law.zhex:10:13: laws: statement \"break\" here"},
		{"continue", "word target(n: Int) -> Int\n    var x = n\n    for i in range(0, 3)\n        if i == x\n            continue\n        x = x + i\n    x\n", "law.zhex:10:13: laws: statement \"continue\" here"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Compile("law.zhex", entry+tc.body)
			if err != nil {
				t.Fatal(err)
			}
			out, err := p.ExportLeanLaw(Law{Word: "target", Requires: "requires", Expects: "expects"})
			if out != "" || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("export = %q, error = %v, want %q", out, err, tc.want)
			}
			if info, ok := UnwrapDiagnostic(err); !ok || info.Code != string(CodeUnsupportedCode) {
				t.Fatalf("fence = %v (info %+v)", err, info)
			}
		})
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

func TestLoopControlInferenceAndNeverBindings(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			"inferred word return with break",
			`word first-even(xs: List<Int>)
    var found = -1
    for x in xs
        if x % 2 == 0
            found = x
            break
    found
print(first-even([1, 3, 4, 6]))
`,
			"4\n",
		},
		{
			"inferred parameter with continue and partial",
			`word id(x) -> Int
    x
var sum = 0
for i in range(0, 5)
    if i % 2 == 0
        continue
    sum = sum + id(i)
print(sum)
`,
			"4\n",
		},
		{
			"break out of collect for releases guard",
			`let inner = [1, 2, 3]
for i in range(0, 2)
    let ys = collect
        for x in inner
            text.to-int("bad") catch
                break
    print(i)
list.append(inner, 4)
print(list.length(inner))
`,
			"4\n",
		},
		{
			"annotated let and assign with all-diverging if",
			`var out = 0
for i in range(0, 3)
    if i == 1
        let x: Int = if true
            break
        else
            continue
        out = x
    if i == 0
        out = if false
            break
        else
            continue
print(out)
`,
			"0\n",
		},
	}
	for _, c := range cases {
		got, err := runLoopControl(t, c.src)
		if err != nil || got != c.want {
			t.Errorf("%s: output %q, error %v; want %q", c.name, got, err, c.want)
		}
	}
}

func TestImportedModuleTopLevelLoopControlDoesNotPanic(t *testing.T) {
	for _, stmt := range []string{"break\n", "continue\n"} {
		files := map[string]string{"bad.zhex": stmt}
		var out bytes.Buffer
		err := RunWithModules("main.zhex", "use bad\n", strings.NewReader(""), &out, nil, nil, mapResolver(files))
		if err == nil {
			t.Fatalf("%q: expected module-body diagnostic", stmt)
		}
		report, ok := Report(err)
		if !ok || !strings.Contains(report, `"code":"module-body"`) {
			t.Fatalf("%q: err = %v (report %q); want module-body", stmt, err, report)
		}
	}
}
