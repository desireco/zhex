package lang

import (
	"bytes"
	"strings"
	"testing"
)

// The optional details map on error.new and error.wrap (#396).

func runSource(t *testing.T, source string) string {
	t.Helper()
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatalf("run failed: %v\noutput so far: %q", err, out.String())
	}
	return out.String()
}

func TestErrorDetails(t *testing.T) {
	wantOutput(t, runSource(t, `var found: Map<String, String> = {"reason": "used", "path": "a"}
let made = error.new("app-bad", "bad", found)
map.put(found, "reason", "changed")
map.put(found, "extra", "late")
print(error.detail(made, "reason"))
print(error.detail(made, "path"))
print("[" + error.detail(made, "extra") + "]")
print("[" + error.detail(error.new("app-bad", "bad"), "reason") + "]")
print("[" + error.detail(error.new("app-bad", "bad", {}), "reason") + "]")
let wrapped = error.wrap("app-outer", "outer", made, {"reason": "outer-reason"})
print(error.detail(wrapped, "reason"))
print("[" + error.detail(wrapped, "path") + "]")
match error.cause(wrapped)
    case Option.Some(cause)
        print(error.detail(cause, "reason"))
    case Option.None
        print("no cause")
let bare = error.wrap("app-outer", "outer", made)
print("[" + error.detail(bare, "reason") + "]")
print(error.operation(made))
`), "used\na\n[]\n[]\n[]\nouter-reason\n[]\nused\n[]\nerror.new\n")
}

// Omitted details stay deferred in partials, and the word's parameters and
// results are inferred through the third argument.
func TestErrorDetailsPartialsFlowsAndInference(t *testing.T) {
	wantOutput(t, runSource(t, `word make(details) -> Error
    error.new("app-bad", "bad", details)

word show(build: (String) -> Error)
    print(error.detail(build("m"), "reason"))

word full(build: (String, Map<String, String>) -> Error)
    print(error.detail(build("m", {"reason": "hole"}), "reason"))

show(error.new("app-bad", _))
show(error.new("app-bad", _, {"reason": "captured"}))
full(error.new("app-bad", _, _))
print(error.detail(make({"reason": "inferred"}), "reason"))
let flowed = "app-bad" |> error.new("bad", {"reason": "flowed"})
print(error.detail(flowed, "reason"))
`), "\ncaptured\nhole\ninferred\nflowed\n")
}

func TestErrorDetailsChecks(t *testing.T) {
	for _, c := range []struct{ source, want string }{
		{"var m: Map<String, Int> = {}\nlet e = error.new(\"a\", \"b\", m)", "argument 3 of error.new requires type Map<String, String>, found Map<String, Int>"},
		{`let e = error.new("a", "b", "used")`, "argument 3 of error.new requires type Map<String, String>, found String"},
		{`let e = error.new("a", "b", {}, "x")`, "error.new requires 2 to 3 arguments, found 4"},
		{"let c = error.new(\"a\", \"b\")\nvar m: Map<Int, String> = {}\nlet e = error.wrap(\"a\", \"b\", c, m)", "argument 4 of error.wrap requires type Map<String, String>, found Map<Int, String>"},
		{`let e = error.wrap("a", "b")`, "error.wrap requires 3 to 4 arguments, found 2"},
	} {
		_, err := Compile("test.zhex", c.source+"\n")
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.source, err, c.want)
		}
	}
}

// Details are program data that may be sensitive: no report surface prints
// them, traces included (the details argument of the two words is left out).
func TestErrorDetailsStayOffReports(t *testing.T) {
	source := `word propagate(problem: Error) -> Result<Int, Error>
    err(problem)

let made = error.new("app-bad", "bad", {"token": "SEC" + "RET-ONE"})
let wrapped = error.wrap("app-outer", "outer", made, {"token": "SEC" + "RET-TWO"})
let n = propagate(wrapped) try
`
	var out, trace bytes.Buffer
	err := RunWithTrace("test.zhex", source, strings.NewReader(""), &out, &trace)
	if err == nil {
		t.Fatal("expected the unhandled failure")
	}
	report, _ := Report(err)
	for name, text := range map[string]string{"text": err.Error(), "json": report, "trace": trace.String(), "stdout": out.String()} {
		if strings.Contains(text, "SECRET") {
			t.Errorf("%s shows a detail:\n%s", name, text)
		}
	}
	if !strings.Contains(trace.String(), `"word":"error.new","file":"test.zhex","line":4,"args":["app-bad","bad"]`) {
		t.Errorf("trace (%v):\n%s", err, trace.String())
	}
}

// The Laws model has no details: a law that passes them is refused by name.
func TestErrorDetailsLawsFence(t *testing.T) {
	p, err := Compile("law.zhex", `word checked(a: Int) -> Result<Int, Error>
    err(error.new("app-bad", "bad", {"reason": "used"}))

word req(a: Int) -> Bool
    true

word exp(a: Int, outcome: Option<Int>) -> Bool
    true
`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.ExportLeanLaw(Law{Word: "checked", Requires: "req", Expects: "exp"})
	if err == nil || !strings.Contains(err.Error(), "laws: call to error.new with details") {
		t.Fatalf("export: %v", err)
	}
}
