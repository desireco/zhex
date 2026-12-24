package lang

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

// Defer (#348): a deferred call runs in LIFO order at the enclosing word's
// exit (normal tail, explicit return, try propagation, console.exit/fail),
// with eager argument evaluation and a handler-capture snapshot.

func runDefer(t *testing.T, source string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := Run("defer.zhex", source, strings.NewReader(""), &out)
	return out.String(), err
}

func TestDeferLIFOOrder(t *testing.T) {
	src := `word note(s: String) -> Unit
    print(s)

word work() -> Unit
    defer note("a")
    defer note("b")
    defer note("c")
    print("body")

work()
`
	got, err := runDefer(t, src)
	if err != nil || got != "body\nc\nb\na\n" {
		t.Errorf("output %q, error %v; want body\\nc\\nb\\na\\n", got, err)
	}
}

func TestDeferRunsOnNormalExit(t *testing.T) {
	src := `word cleanup() -> Unit
    print("cleanup")

word unit-word() -> Unit
    defer cleanup()
    print("unit-body")

word value-word() -> Int
    defer cleanup()
    print("value-body")
    42

unit-word()
let v = value-word()
print(int.to-string(v))
defer cleanup()
print("top")
`
	got, err := runDefer(t, src)
	want := "unit-body\ncleanup\nvalue-body\ncleanup\n42\ntop\ncleanup\n"
	if err != nil || got != want {
		t.Errorf("output %q, error %v; want %q", got, err, want)
	}
}

func TestDeferRunsOnExplicitReturn(t *testing.T) {
	src := `word cleanup() -> Unit
    print("cleanup")

word ok-word() -> Result<Int, Error>
    defer cleanup()
    return ok(7)

word err-word() -> Result<Int, Error>
    defer cleanup()
    return err(error.new("bad", "failed"))

let a = ok-word() try
print(int.to-string(a))
let b = err-word() catch e
    print(error.code(e))
    0
print(int.to-string(b))
`
	got, err := runDefer(t, src)
	want := "cleanup\n7\ncleanup\nbad\n0\n"
	if err != nil || got != want {
		t.Errorf("output %q, error %v; want %q", got, err, want)
	}
}

func TestDeferRunsOnTryPropagation(t *testing.T) {
	src := `word cleanup(label: String) -> Unit
    print(label)

word risky() -> Result<Int, Error>
    return err(error.new("boom", "failed"))

word inner() -> Result<Int, Error>
    defer cleanup("inner")
    let n = risky() try
    return ok(n)

word outer() -> Result<Int, Error>
    defer cleanup("outer")
    let n = inner() try
    return ok(n)

let v = outer() catch e
    print(error.code(e))
    0
print(int.to-string(v))
`
	got, err := runDefer(t, src)
	want := "inner\nouter\nboom\n0\n"
	if err != nil || got != want {
		t.Errorf("output %q, error %v; want %q", got, err, want)
	}
}

func TestDeferTopLevel(t *testing.T) {
	t.Run("normal exit", func(t *testing.T) {
		src := `word cleanup() -> Unit
    print("cleanup")

defer cleanup()
print("top")
`
		got, err := runDefer(t, src)
		if err != nil || got != "top\ncleanup\n" {
			t.Errorf("output %q, error %v; want top\\ncleanup\\n", got, err)
		}
	})
	t.Run("before unhandled try failure", func(t *testing.T) {
		src := `word cleanup() -> Unit
    print("cleanup")

word risky() -> Result<Int, Error>
    return err(error.new("boom", "failed"))

defer cleanup()
let n = risky() try
print(int.to-string(n))
`
		got, err := runDefer(t, src)
		if got != "cleanup\n" {
			t.Errorf("output %q, want cleanup printed before failure", got)
		}
		if err == nil || !strings.Contains(err.Error(), "boom") {
			t.Errorf("error %v, want the unhandled failure reported after cleanup", err)
		}
	})
}

func TestDeferEagerArgumentEvaluation(t *testing.T) {
	src := `word note(n: Int) -> Unit
    print(int.to-string(n))

word work() -> Unit
    var n = 1
    defer note(n)
    n = 2
    defer note(n)
    n = 3
    print("body")

work()
`
	got, err := runDefer(t, src)
	want := "body\n2\n1\n"
	if err != nil || got != want {
		t.Errorf("output %q, error %v; want %q", got, err, want)
	}
}

func TestDeferWordDefaultEvaluatesEagerly(t *testing.T) {
	src := `word stamp() -> String
    print("stamp")
    "> "

word note(s: String, prefix: String = stamp()) -> Unit
    print(prefix + s)

word work() -> Unit
    defer note("bye")
    print("body")

work()
`
	got, err := runDefer(t, src)
	want := "stamp\nbody\n> bye\n"
	if err != nil || got != want {
		t.Errorf("output %q, error %v; want %q", got, err, want)
	}
}

func TestDeferUnreachedBranchDefersNothing(t *testing.T) {
	src := `word cleanup(label: String) -> Unit
    print(label)

word branch(flag: Bool) -> Unit
    if flag
        defer cleanup("then")
    else
        defer cleanup("else")
    print("branch")

branch(false)

word zero() -> Unit
    for i in range(0, 0)
        defer cleanup("loop")
    print("zero")

zero()

word early(flag: Bool) -> Result<Int, Error>
    if flag
        return ok(1)
    defer cleanup("after")
    return ok(2)

let v = early(true) try
print(int.to-string(v))
`
	got, err := runDefer(t, src)
	want := "branch\nelse\nzero\n1\n"
	if err != nil || got != want {
		t.Errorf("output %q, error %v; want %q", got, err, want)
	}
}

func TestDeferInLoopRunsAtWordExit(t *testing.T) {
	src := `word note(n: Int) -> Unit
    print(int.to-string(n))

word work() -> Unit
    for i in range(0, 3)
        defer note(i)
    print("after")

work()
`
	got, err := runDefer(t, src)
	want := "after\n2\n1\n0\n"
	if err != nil || got != want {
		t.Errorf("output %q, error %v; want %q", got, err, want)
	}
}

func TestDeferBreakAndContinueDoNotDrain(t *testing.T) {
	src := `word note(s: String) -> Unit
    print(s)

word work() -> Unit
    for i in range(0, 5)
        if i == 1
            continue
        if i == 3
            break
        defer note(int.to-string(i))
    print("after-loop")

work()
`
	got, err := runDefer(t, src)
	want := "after-loop\n2\n0\n"
	if err != nil || got != want {
		t.Errorf("output %q, error %v; want %q", got, err, want)
	}
}

func TestDeferCatchHandlesFailure(t *testing.T) {
	src := `word risky() -> Result<Unit, Error>
    return err(error.new("boom", "failed"))

word work() -> Unit
    defer risky() catch e
        print("caught " + error.code(e))
    print("body")

work()

word work2() -> Unit
    defer risky() catch print("fallback")
    print("body2")

work2()
`
	got, err := runDefer(t, src)
	want := "body\ncaught boom\nbody2\nfallback\n"
	if err != nil || got != want {
		t.Errorf("output %q, error %v; want %q", got, err, want)
	}
}

func TestDeferHandlerCapturesBindingsAtDeferTime(t *testing.T) {
	src := `word risky() -> Result<Unit, Error>
    return err(error.new("boom", "failed"))

word work() -> Unit
    var label = "first"
    defer risky() catch e
        print(label + " " + error.code(e))
    label = "second"
    print("body")

work()
`
	got, err := runDefer(t, src)
	want := "body\nfirst boom\n"
	if err != nil || got != want {
		t.Errorf("output %q, error %v; want %q", got, err, want)
	}
}

func TestDeferFileCloseOnError(t *testing.T) {
	path := t.TempDir() + "/defer.txt"
	if err := os.WriteFile(path, []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := `word work(f: File) -> Result<Int, Error>
    defer file.close(f)
    let n = text.to-int("nope") try
    return ok(n)

let f = file.open("` + path + `") try
let r = work(f) catch e
    print(error.code(e))
    -1
print(int.to-string(r))
let line = file.read-line(f) catch problem
    print(error.detail(problem, "reason"))
    Option.None
match line
    case Option.None
        print("none")
    case Option.Some(text)
        print(text)
`
	got, err := runDefer(t, src)
	want := "text-to-int\n-1\nclosed\nnone\n"
	if err != nil || got != want {
		t.Errorf("output %q, error %v; want %q", got, err, want)
	}
}

func TestDeferConsoleExitRunsCleanup(t *testing.T) {
	t.Run("console.exit in word", func(t *testing.T) {
		src := `word cleanup() -> Unit
    print("cleanup")

word stop() -> Unit
    defer cleanup()
    console.exit(3)

stop()
`
		got, err := runDefer(t, src)
		var exit *ExitError
		if !errors.As(err, &exit) || exit.Status != 3 {
			t.Fatalf("error %v, want exit status 3", err)
		}
		if got != "cleanup\n" {
			t.Fatalf("output %q, want cleanup\\n", got)
		}
	})
	t.Run("console.fail in word", func(t *testing.T) {
		src := `word cleanup() -> Unit
    print("cleanup")

word halt() -> Unit
    defer cleanup()
    console.fail("halted")

halt()
`
		var out, diag bytes.Buffer
		p, err := Compile("defer.zhex", src)
		if err != nil {
			t.Fatal(err)
		}
		err = p.RunWithOptions(strings.NewReader(""), &out, RunOptions{Diagnostics: &diag})
		var exit *ExitError
		if !errors.As(err, &exit) || exit.Status != 1 {
			t.Fatalf("error %v, want exit status 1", err)
		}
		if out.String() != "cleanup\n" || diag.String() != "halted\n" {
			t.Fatalf("output %q diagnostics %q", out.String(), diag.String())
		}
	})
	t.Run("top-level console.exit", func(t *testing.T) {
		src := `word cleanup() -> Unit
    print("cleanup")

defer cleanup()
console.exit(4)
`
		got, err := runDefer(t, src)
		var exit *ExitError
		if !errors.As(err, &exit) || exit.Status != 4 {
			t.Fatalf("error %v, want exit status 4", err)
		}
		if got != "cleanup\n" {
			t.Fatalf("output %q, want cleanup\\n", got)
		}
	})
}

func TestDeferWordReturnInference(t *testing.T) {
	src := `word work()
    defer print("cleanup")
    "done"

print(work())
`
	got, err := runDefer(t, src)
	want := "cleanup\ndone\n"
	if err != nil || got != want {
		t.Errorf("output %q, error %v; want %q", got, err, want)
	}
}

func TestDeferPlainResultDropped(t *testing.T) {
	src := `word maker() -> Int
    7

word work() -> Unit
    defer maker()
    defer text.upper("x")
    print("body")

work()
`
	got, err := runDefer(t, src)
	want := "body\n"
	if err != nil || got != want {
		t.Errorf("output %q, error %v; want %q", got, err, want)
	}
}

func TestDeferCheckRejections(t *testing.T) {
	risky := `word risky() -> Result<Unit, Error>
    return err(error.new("boom", "failed"))

`
	for _, tc := range []struct{ name, src, code string }{
		{"result-escape", risky + "word work() -> Unit\n    defer risky()\n", "defer-result"},
		{"explicit-result-escape", "defer text.to-int(\"1\")\n", "defer-result"},
		{"try-in-defer", risky + "word work() -> Result<Unit, Error>\n    defer risky() try\n    return ok(0)\n", "defer-result"},
		{"try-in-defer-argument", "defer print(text.to-int(\"x\") try)\n", "defer-result"},
		{"return-in-defer", risky + "word work() -> Result<Unit, Error>\n    defer risky() catch e\n        return ok(0)\n    return ok(0)\n", "defer-location"},
		{"break-in-defer", risky + "word work() -> Unit\n    for i in range(0, 2)\n        defer risky() catch e\n            break\n", "defer-location"},
		{"continue-in-defer", risky + "word work() -> Unit\n    for i in range(0, 2)\n        defer risky() catch e\n            continue\n", "defer-location"},
		{"nested-defer", risky + "word work() -> Unit\n    defer risky() catch e\n        defer print(\"x\")\n", "defer-location"},
		{"non-call", "let x = 1\ndefer x\n", "defer-location"},
		{"non-call-expression", "defer 1 + 2\n", "defer-location"},
		{"partial", "word add(a: Int, b: Int) -> Int\n    a + b\ndefer add _, 1\n", "defer-location"},
		{"constructor", "type P = record\n    x: Int\ndefer P(1)\n", "defer-location"},
		{"collect-entry", "let xs = collect\n    defer print(\"x\")\n", "expected-expression"},
		{"empty-defer", "word work() -> Unit\n    defer\n    print(\"x\")\n", "expected-expression"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := runDefer(t, tc.src)
			if err == nil {
				t.Fatalf("no diagnostic; want %s", tc.code)
			}
			report, ok := Report(err)
			if !ok || !strings.Contains(report, `"code":"`+tc.code+`"`) {
				t.Fatalf("error %v; want code %s", err, tc.code)
			}
			if got != "" {
				t.Fatalf("output %q with a diagnostic", got)
			}
		})
	}
	t.Run("defer-in-module-top-level", func(t *testing.T) {
		_, err := CompileModules("main.zhex", "use math\n", mapResolver(map[string]string{
			"math.zhex": "defer print(1)\n",
		}))
		if err == nil {
			t.Fatal("no diagnostic; want module-body")
		}
		report, ok := Report(err)
		if !ok || !strings.Contains(report, `"code":"module-body"`) {
			t.Fatalf("error %v; want module-body", err)
		}
	})
	// Pin the diagnostic voice for the two defer codes.
	t.Run("voice", func(t *testing.T) {
		_, err := runDefer(t, risky+"word work() -> Unit\n    defer risky()\n")
		if err == nil || !strings.Contains(err.Error(), "deferred call yields Result<Unit, Error>") ||
			!strings.Contains(err.Error(), "hint: handle the failure with catch inside the defer, or call a helper word returning Unit") {
			t.Fatalf("defer-result diagnostic %v", err)
		}
		_, err = runDefer(t, "defer 1 + 2\n")
		if err == nil || !strings.Contains(err.Error(), "defer takes one call") {
			t.Fatalf("defer-location diagnostic %v", err)
		}
		_, err = runDefer(t, "word work() -> Unit\n    defer\n")
		if err == nil || !strings.Contains(err.Error(), "expected an expression") || !strings.Contains(err.Error(), "hint:") {
			t.Fatalf("empty defer diagnostic %v", err)
		}
	})
}

func TestDeferNotBindingRHS(t *testing.T) {
	// A defer statement cannot stand as a binding or assignment right-hand
	// side: the parser rejects the reserved keyword in expression position.
	for _, src := range []string{
		"let x = defer print(\"a\")\n",
		"var y = 1\ny = defer print(\"a\")\n",
	} {
		_, err := Compile("rej.zhex", src)
		if err == nil {
			t.Errorf("%q: compiled; want a diagnostic", src)
			continue
		}
		report, ok := Report(err)
		if !ok || !strings.Contains(report, `"code":"expected-expression"`) {
			t.Errorf("%q: error %v; want expected-expression", src, err)
		}
	}
}

func TestDeferReservedKeyword(t *testing.T) {
	for _, src := range []string{
		"word defer() -> Unit\n    print(1)\n",
		"word f(defer: Int) -> Int\n    defer\n",
		"let defer = 1\n",
		"const defer = 1\n",
	} {
		_, err := Compile("rej.zhex", src)
		if err == nil {
			t.Errorf("%q: compiled; want a diagnostic", src)
			continue
		}
		report, ok := Report(err)
		if !ok || !strings.Contains(report, `"code":"expected-name"`) {
			t.Errorf("%q: error %v; want expected-name", src, err)
		}
	}
}

func TestDeferFunctionValueCall(t *testing.T) {
	src := `word note(s: String) -> Unit
    print(s)

word risky(n: Int) -> Result<Unit, Error>
    if n == 0
        return err(error.new("zero", "zero is not allowed"))
    print(int.to-string(n))
    return ok(print("ok"))

word work() -> Unit
    let say = note(_)
    defer say("value")
    let guard = risky(_)
    defer guard(0) catch e
        print("caught " + error.code(e))
    defer guard(5) catch e
        print("caught " + error.code(e))
    print("body")

work()
`
	got, err := runDefer(t, src)
	// LIFO: guard(5) prints 5 then ok, guard(0) fails and its handler runs,
	// then say("value") prints value.
	want := "body\n5\nok\ncaught zero\nvalue\n"
	if err != nil || got != want {
		t.Errorf("output %q, error %v; want %q", got, err, want)
	}
}

func TestDeferHandlerCapturedFunctionValueCall(t *testing.T) {
	src := `word say-first(s: String) -> Unit
    print("first:" + s)

word say-second(s: String) -> Unit
    print("second:" + s)

word risky(n: Int) -> Result<Unit, Error>
    return err(error.new("boom", "failed"))

word direct() -> Unit
    var f = say-first(_)
    defer risky(1) catch e
        f("caught")
    f = say-second(_)

word mixed() -> Unit
    var f = say-first(_)
    defer risky(1) catch e
        let g = f
        f("direct")
        g("snap")
    f = say-second(_)

direct()
mixed()
`
	got, err := runDefer(t, src)
	want := "first:caught\nfirst:direct\nfirst:snap\n"
	if err != nil || got != want {
		t.Errorf("output %q, error %v; want %q", got, err, want)
	}
}

func TestDeferRuntimeFailureInBodyRunsCleanup(t *testing.T) {
	src := `word cleanup() -> Unit
    print("cleanup")

word work() -> Unit
    defer cleanup()
    print("body")
    let n = 1 / 0
    print(int.to-string(n))

work()
`
	got, err := runDefer(t, src)
	if err == nil {
		t.Fatal("no diagnostic; want division-zero")
	}
	report, ok := Report(err)
	if !ok || !strings.Contains(report, `"code":"division-zero"`) {
		t.Fatalf("error %v; want division-zero", err)
	}
	if want := "body\ncleanup\n"; got != want {
		t.Errorf("output %q, want %q", got, want)
	}
}

func TestDeferFailurePropagates(t *testing.T) {
	// A runtime diagnostic raised inside a deferred call propagates out of
	// the word, replacing its pending result; every active defer still runs.
	src := `word boom() -> Unit
    print("boom-start")
    let n = 1 / 0
    print(int.to-string(n))

word work() -> Int
    defer print("still-runs")
    defer boom()
    print("body")
    42

print(int.to-string(work()))
`
	got, err := runDefer(t, src)
	if err == nil {
		t.Fatal("no diagnostic; want division-zero from the deferred call")
	}
	report, ok := Report(err)
	if !ok || !strings.Contains(report, `"code":"division-zero"`) {
		t.Fatalf("error %v; want division-zero", err)
	}
	want := "body\nboom-start\nstill-runs\n"
	if got != want {
		t.Errorf("output %q, want %q", got, want)
	}
}

func TestDeferInModuleWord(t *testing.T) {
	files := map[string]string{
		"util.zhex": `word show(s: String) -> Unit
    print(s)

word wrapped() -> Int
    defer show("module-cleanup")
    show("module-body")
    9
`,
	}
	var out bytes.Buffer
	err := RunWithModules("main.zhex", "use util\nprint(int.to-string(util.wrapped()))\n", strings.NewReader(""), &out, nil, nil, mapResolver(files))
	if err != nil || out.String() != "module-body\nmodule-cleanup\n9\n" {
		t.Fatalf("output %q, error %v; want module-body\\nmodule-cleanup\\n9\\n", out.String(), err)
	}
}

func TestDeferReviewRegressions(t *testing.T) {
	t.Run("flow try rejected inside defer", func(t *testing.T) {
		for _, src := range []string{
			`word work() -> Result<Unit, Error>
    defer file.read("/no/such/file") catch e
        let n = "bad" |> text.to-int try
        print(n)
        ""
    ok(unit)
`,
			`word work() -> Result<Unit, Error>
    defer print(("bad" |> text.to-int try))
    ok(unit)
`,
		} {
			_, err := runDefer(t, src)
			if err == nil {
				t.Fatalf("expected defer-result for:\n%s", src)
			}
			report, ok := Report(err)
			if !ok || !strings.Contains(report, `"code":"defer-result"`) {
				t.Fatalf("err = %v (report %q); want defer-result", err, report)
			}
		}
	})

	t.Run("defer inside collect catch drains at word exit", func(t *testing.T) {
		src := `word work() -> List<String>
    collect
        file.read("/no/such/file") catch e
            defer print("cleaned")
            "fallback"

let ys = work()
print(ys[0])
print("after")
`
		got, err := runDefer(t, src)
		if err != nil || got != "cleaned\nfallback\nafter\n" {
			t.Fatalf("output %q, err %v; want cleaned\\nfallback\\nafter\\n", got, err)
		}
		if _, err := CompileWat("defer-collect.zhex", src, nil, WatSkinWASI); err != nil {
			t.Fatalf("CompileWat failed for defer inside collect catch: %v", err)
		}
	})

	t.Run("local loop inside defer catch may break and continue", func(t *testing.T) {
		src := `word work() -> Unit
    defer text.to-int("bad") catch e
        var sum = 0
        for i in range(0, 6)
            if i == 1
                continue
            if i == 4
                break
            sum = sum + i
        print(sum)
        0

work()
`
		got, err := runDefer(t, src)
		if err != nil || got != "5\n" {
			t.Fatalf("output %q, err %v; want 5\\n", got, err)
		}
		if _, err := CompileWat("defer-local-loop.zhex", src, nil, WatSkinBrowser); err != nil {
			t.Fatalf("CompileWat failed for local loop in defer catch: %v", err)
		}
	})

	t.Run("laws stateful defer names defer statement", func(t *testing.T) {
		src := `word requires(n: Int) -> Bool
    true
word expects(n: Int, result: Int) -> Bool
    true
word note(n: Int) -> Int
    n
word target(n: Int) -> Int
    var x = n
    for i in range(0, 2)
        defer note(i)
        x = x + i
    x
`
		p, err := Compile("law.zhex", src)
		if err != nil {
			t.Fatal(err)
		}
		_, err = p.ExportLeanLaw(Law{Word: "target", Requires: "requires", Expects: "expects"})
		if err == nil || !strings.Contains(err.Error(), "defer statement") {
			t.Fatalf("err = %v; want defer statement", err)
		}
	})
}
