package lang

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// The inference pass must not preempt the checking pass's own diagnostics:
// print's rejection stays with the checker (print-type), and flow steps plus
// callable bindings narrate argument mismatches exactly as a direct call does.

// compareDiagnostics pins that adding an inference-triggering word to a
// program leaves the checker's diagnostic untouched: same code, message,
// hint, and span. The probe is appended so positions cannot shift.
func compareDiagnostics(t *testing.T, base, probe string) {
	t.Helper()
	_, original := Compile("test.zhex", base)
	_, combined := Compile("test.zhex", base+probe)
	first, ok1 := original.(*diagnostic)
	second, ok2 := combined.(*diagnostic)
	if !ok1 || !ok2 {
		t.Fatalf("original %v, combined %v", original, combined)
	}
	if first.code != second.code || first.message != second.message || first.hint != second.hint ||
		first.spanStart.line != second.spanStart.line || first.spanStart.column != second.spanStart.column ||
		first.spanEnd.line != second.spanEnd.line || first.spanEnd.column != second.spanEnd.column {
		t.Fatalf("original %v, combined %v", original, combined)
	}
}

func TestInferenceAcceptsPrintableSets(t *testing.T) {
	source := `word probe(v)
    v + 1
word main() -> Unit
    let s: Set<Int> = set.new()
    set.add(s, 2)
    print(s)
    print(probe(1))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "{2}\n2\n" {
		t.Fatal(out.String())
	}
}

func TestInferenceLeavesPrintRejectionToChecker(t *testing.T) {
	base := "word main() -> Unit\n    print([1, 2])\n"
	compareDiagnostics(t, base, "word probe(v)\n    v + 1\n")
	got := runError(t, "word probe(v)\n    v + 1\nword main() -> Unit\n    print([1, 2])\n")
	if !strings.HasPrefix(got, "bad.zhex:4:5: print does not support type List<Int>") {
		t.Fatalf("first line changed: %q", got)
	}
	if !strings.Contains(got, "errors.html#print-type") {
		t.Fatalf("missing print-type learn URL: %q", got)
	}
	if strings.Contains(got, "argument-type") || strings.Contains(got, "is not supported") {
		t.Fatalf("inference preempted the checker's print diagnostic: %q", got)
	}
}

func TestInferenceNarratesFlowStepArgumentMismatch(t *testing.T) {
	base := "word main() -> Unit\n    let n = flow [3, 1]\n        text.upper\n    print(n)\n"
	compareDiagnostics(t, base, "word probe(v)\n    v + 1\n")
	got := runError(t, "word probe(v)\n    v + 1\nword main() -> Unit\n    let n = flow [3, 1]\n        text.upper\n    print(n)\n")
	if !strings.HasPrefix(got, "bad.zhex:5:9: argument 1 of text.upper requires type String, found List<Int>") {
		t.Fatalf("first line changed: %q", got)
	}
	if !strings.Contains(got, "            text.upper\n            ^^^^^^^^^^\n") {
		t.Fatalf("caret must span the step: %q", got)
	}
	if strings.Contains(got, "incompatible inferred types") || strings.Contains(got, "return annotation") {
		t.Fatalf("generic inference diagnostic survived: %q", got)
	}
}

func TestInferenceNarratesWithStepArgumentMismatch(t *testing.T) {
	base := "word main() -> Unit\n    let n = flow 5\n    with text\n        upper\n    print(n)\n"
	compareDiagnostics(t, base, "word probe(v)\n    v + 1\n")
	got := runError(t, "word probe(v)\n    v + 1\nword main() -> Unit\n    let n = flow 5\n    with text\n        upper\n    print(n)\n")
	if !strings.HasPrefix(got, "bad.zhex:6:9: argument 1 of text.upper requires type String, found Int") {
		t.Fatalf("first line changed: %q", got)
	}
	if !strings.Contains(got, "            upper\n            ^^^^^\n") {
		t.Fatalf("caret must span the step: %q", got)
	}
}

// A try or catch on a value that is not a Result is the checker's
// try-input diagnostic, first line and caret span alike, whether or not
// the inference pass runs: its own mismatch used to arrive first (#286).
func TestInferenceLeavesMisplacedTryAndCatchToChecker(t *testing.T) {
	probe := "word probe(v)\n    v + 1\n"
	for _, tc := range []struct{ name, base, first, caret string }{
		{
			name:  "try on a call",
			base:  "word unit() -> Unit\n    print(1)\nword main() -> Unit\n    unit() try\n",
			first: "bad.zhex:4:12: try requires a Result, found Unit",
			caret: "        unit() try\n        ^^^^^^^^^^\n",
		},
		{
			name:  "try on a name",
			base:  "word main() -> Unit\n    let n = 1\n    n try\n",
			first: "bad.zhex:3:7: try requires a Result, found Int",
			caret: "        n try\n        ^^^^^\n",
		},
		{
			name:  "try at a binding",
			base:  "word unit() -> Unit\n    print(1)\nlet x = unit() try\n",
			first: "bad.zhex:3:16: try requires a Result, found Unit",
			caret: "    let x = unit() try\n            ^^^^^^^^^^\n",
		},
		{
			name:  "catch with a one-line fallback",
			base:  "word seven() -> Int\n    7\nword main() -> Unit\n    let n = seven() catch 0\n    print(n)\n",
			first: "bad.zhex:4:21: catch requires a Result or an Option, found Int",
			caret: "        let n = seven() catch 0\n                ^^^^^^^^^^^^^\n",
		},
		{
			name:  "catch with a block",
			base:  "word seven() -> Int\n    7\nword main() -> Unit\n    seven() catch\n        0\n",
			first: "bad.zhex:4:13: catch requires a Result or an Option, found Int",
			caret: "        seven() catch\n        ^^^^^^^^^^^^^\n",
		},
		{
			name:  "catch with a named error",
			base:  "word seven() -> Int\n    7\nword main() -> Unit\n    let n = seven() catch problem\n        0\n    print(n)\n",
			first: "bad.zhex:4:21: catch requires a Result or an Option, found Int",
			caret: "        let n = seven() catch problem\n                ^^^^^^^^^^^^^\n",
		},
		{
			name:  "a flow step marked try",
			base:  "word main() -> Unit\n    flow 1\n        int.to-string try\n        print(_)\n",
			first: "bad.zhex:3:9: try requires a Result, found String",
			caret: "            int.to-string try\n            ^\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			compareDiagnostics(t, tc.base, probe)
			got := runError(t, tc.base+probe)
			if !strings.HasPrefix(got, tc.first) {
				t.Fatalf("first line changed: %q", got)
			}
			if !strings.Contains(got, tc.caret) {
				t.Fatalf("caret must match the checker's: %q", got)
			}
			if !strings.Contains(got, "errors.html#try-input") {
				t.Fatalf("missing try-input learn URL: %q", got)
			}
			if strings.Contains(got, "incompatible inferred types") || strings.Contains(got, "return annotation") {
				t.Fatalf("generic inference diagnostic survived: %q", got)
			}
		})
	}
}

func TestInferenceNarratesCallableBindingArgumentMismatch(t *testing.T) {
	got := runError(t, "word main() -> Unit\n    var f: (Int) -> String = int.to-string(_)\n    print(f(\"x\"))\n")
	if !strings.HasPrefix(got, "bad.zhex:3:11: argument 1 of f requires type Int, found String") {
		t.Fatalf("first line changed: %q", got)
	}
	if !strings.Contains(got, "errors.html#argument-type") {
		t.Fatalf("missing argument-type learn URL: %q", got)
	}
	if !strings.Contains(got, "        print(f(\"x\"))\n                ^^^\n") {
		t.Fatalf("caret must span the argument: %q", got)
	}
	if strings.Contains(got, "incompatible inferred types") || strings.Contains(got, "return annotation") {
		t.Fatalf("generic inference diagnostic survived: %q", got)
	}
}

// ok(made(x)) around a call that can fail would put a Result inside a
// Result (#490): the message names the call, and the hint spells the fix,
// whether made's Result type is written or inferred — the inference pass
// must not preempt it with its own mismatch, as #286 ruled for try.
func TestInferenceNamesOkAroundFallibleCall(t *testing.T) {
	const made = `type Item = record
    count: Int = 0

word made(x: Int)%s
    let item = json.decode("{}", Item()) try
    %s

`
	const message = "made(x) can fail, so ok would put a Result inside a Result"
	for _, madeForm := range [][2]string{{"", "item"}, {" -> Result<Item, Error>", "ok(item)"}} {
		for _, body := range []string{
			"    if x == 1\n        return ok(made(x))\n    ok(Item(1))\n",
			"    ok(made(x))\n",
		} {
			source := fmt.Sprintf(made, madeForm[0], madeForm[1]) + "word step(x: Int) -> Result<Item, Error>\n" + body
			got := runError(t, source)
			if first := strings.SplitN(got, "\n", 2)[0]; !strings.HasSuffix(first, ": "+message) {
				t.Fatalf("first line: want %q, got:\n%s", message, got)
			}
			if !strings.Contains(got, "hint: write ok(made(x) try)\n") {
				t.Fatalf("hint must spell the fix, got:\n%s", got)
			}
			if strings.Contains(got, "incompatible inferred types") || strings.Contains(got, "return annotation") {
				t.Fatalf("generic inference diagnostic survived: %q", got)
			}
			compareDiagnostics(t, source, "word probe(v)\n    v + 1\n")
			fixed := strings.Replace(source, "ok(made(x))", "ok(made(x) try)", 1)
			if _, err := Compile("t.zhex", fixed); err != nil {
				t.Fatalf("suggested fix does not compile: %v\n%s", err, fixed)
			}
		}
	}
}

// ok(ok(1)) and ok(err(...)) build the inner Result themselves: nothing there
// can fail, so the message about a missing try is not theirs.
func TestInferenceKeepsOkAroundOkAndErr(t *testing.T) {
	for _, inner := range []string{"ok(1)", `err(error.new("no", "no"))`} {
		got := runError(t, "word two() -> Result<Int, Error>\n    ok("+inner+")\n\nprint(two() try)\n")
		if strings.Contains(got, "can fail") || strings.Contains(got, "hint: write ok(") {
			t.Fatalf("ok(%s): got %q", inner, got)
		}
	}
}

// A catch handler for a Unit Result gives no value, with an inferred word
// result as with a declared one (#475): its last line may be a call of any
// type, a computed value fails unused-value, and a handler that has to give a
// value keeps its diagnostic.
func TestInferenceUnitCatchHandlerGivesNoValue(t *testing.T) {
	helpers := "word failing() -> Result<Unit, Error>\n    err(error.new(\"x\", \"boom\"))\nword inferred-fail()\n    failing() try\n"
	for _, result := range []string{"", " -> Unit"} {
		for _, call := range []string{"failing()", "inferred-fail()"} {
			head := helpers + "word g()" + result + "\n    " + call + " catch problem\n"
			out, err := runDefer(t, head+"        list.append([\"a\"], \"b\")\n    print(\"after\")\ng()\n")
			if err != nil || out != "after\n" {
				t.Errorf("g()%s, %s, a call: %q, %v", result, call, out, err)
			}
			got := runError(t, head+"        error.code(problem) + \"!\"\n    print(\"after\")\ng()\n")
			if !strings.Contains(got, "this value is not used") {
				t.Errorf("g()%s, %s, a computed value: %q", result, call, got)
			}
		}
		got := runError(t, "word h(raw: String)"+strings.Replace(result, "Unit", "Int", 1)+"\n    text.to-int(raw) catch problem\n        list.append([\"a\"], \"b\")\nprint(h(\"x\"))\n")
		if strings.Contains(got, "not used") || got == "" {
			t.Errorf("h(raw)%s must keep its own diagnostic: %q", result, got)
		}
	}
}
