package lang

import (
	"bytes"
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var traceTimeRe = regexp.MustCompile(`,"t":(\d+)\}$`)

// stripTraceTimestamps verifies every non-empty trace line ends with a
// non-negative, monotonically non-decreasing "t" field and strips it for
// deterministic structural assertions.
func stripTraceTimestamps(t *testing.T, trace string) string {
	t.Helper()
	if trace == "" {
		return ""
	}
	lines := strings.Split(strings.TrimSuffix(trace, "\n"), "\n")
	var prev int64 = -1
	out := make([]string, len(lines))
	for i, line := range lines {
		m := traceTimeRe.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("trace line %d missing trailing \"t\" field: %s", i, line)
		}
		v, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil || v < 0 {
			t.Fatalf("trace line %d invalid \"t\": %s", i, line)
		}
		if v < prev {
			t.Fatalf("trace line %d timestamp went backwards (%d < %d): %s", i, v, prev, line)
		}
		prev = v
		out[i] = traceTimeRe.ReplaceAllString(line, "}")
	}
	return strings.Join(out, "\n") + "\n"
}

func runTraced(t *testing.T, name, input string) (string, string) {
	t.Helper()
	path := "../../examples/" + name + ".zhex"
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out, trace bytes.Buffer
	if err := RunWithTrace(path, string(src), strings.NewReader(input), &out, &trace); err != nil {
		t.Fatal(err)
	}
	return out.String(), trace.String()
}

func TestTraceComposition(t *testing.T) {
	out, trace := runTraced(t, "composition", "")
	if out != "32\n32\n32\n32\n33\n" {
		t.Fatalf("output %q", out)
	}
	want := strings.Join([]string{
		`{"event":"flow-step","word":"square","value":"4","file":"../../examples/composition.zhex","line":9}`,
		`{"event":"word-call","word":"square","file":"../../examples/composition.zhex","line":9,"args":["4"]}`,
		`{"event":"binding","name":"n","value":"4","file":"../../examples/composition.zhex","line":1}`,
		`{"event":"binding","name":"result","value":"16","file":"../../examples/composition.zhex","line":2}`,
		`{"event":"word-return","word":"square","value":"16","file":"../../examples/composition.zhex","line":1}`,
		`{"event":"flow-step","word":"double","value":"16","file":"../../examples/composition.zhex","line":10}`,
		`{"event":"word-call","word":"double","file":"../../examples/composition.zhex","line":10,"args":["16"]}`,
		`{"event":"binding","name":"n","value":"16","file":"../../examples/composition.zhex","line":5}`,
		`{"event":"word-return","word":"double","value":"32","file":"../../examples/composition.zhex","line":5}`,
		`{"event":"flow-step","word":"print","value":"32","file":"../../examples/composition.zhex","line":11}`,
		`{"event":"word-call","word":"print","file":"../../examples/composition.zhex","line":11,"args":["32"]}`,
		`{"event":"word-return","word":"print","value":"","file":"../../examples/composition.zhex","line":11}`,
		// The block with a pipe-separated step line emits the same events:
		// every segment an ordinary step on its own line, so double and
		// print both report line 15 (#242).
		`{"event":"flow-step","word":"square","value":"4","file":"../../examples/composition.zhex","line":14}`,
		`{"event":"word-call","word":"square","file":"../../examples/composition.zhex","line":14,"args":["4"]}`,
		`{"event":"binding","name":"n","value":"4","file":"../../examples/composition.zhex","line":1}`,
		`{"event":"binding","name":"result","value":"16","file":"../../examples/composition.zhex","line":2}`,
		`{"event":"word-return","word":"square","value":"16","file":"../../examples/composition.zhex","line":1}`,
		`{"event":"flow-step","word":"double","value":"16","file":"../../examples/composition.zhex","line":15}`,
		`{"event":"word-call","word":"double","file":"../../examples/composition.zhex","line":15,"args":["16"]}`,
		`{"event":"binding","name":"n","value":"16","file":"../../examples/composition.zhex","line":5}`,
		`{"event":"word-return","word":"double","value":"32","file":"../../examples/composition.zhex","line":5}`,
		`{"event":"flow-step","word":"print","value":"32","file":"../../examples/composition.zhex","line":15}`,
		`{"event":"word-call","word":"print","file":"../../examples/composition.zhex","line":15,"args":["32"]}`,
		`{"event":"word-return","word":"print","value":"","file":"../../examples/composition.zhex","line":15}`,
		// The one-line flow on line 17 emits the same events: each step a
		// flow-step on the pipe's own line (#240).
		`{"event":"flow-step","word":"square","value":"4","file":"../../examples/composition.zhex","line":17}`,
		`{"event":"word-call","word":"square","file":"../../examples/composition.zhex","line":17,"args":["4"]}`,
		`{"event":"binding","name":"n","value":"4","file":"../../examples/composition.zhex","line":1}`,
		`{"event":"binding","name":"result","value":"16","file":"../../examples/composition.zhex","line":2}`,
		`{"event":"word-return","word":"square","value":"16","file":"../../examples/composition.zhex","line":1}`,
		`{"event":"flow-step","word":"double","value":"16","file":"../../examples/composition.zhex","line":17}`,
		`{"event":"word-call","word":"double","file":"../../examples/composition.zhex","line":17,"args":["16"]}`,
		`{"event":"binding","name":"n","value":"16","file":"../../examples/composition.zhex","line":5}`,
		`{"event":"word-return","word":"double","value":"32","file":"../../examples/composition.zhex","line":5}`,
		`{"event":"flow-step","word":"print","value":"32","file":"../../examples/composition.zhex","line":17}`,
		`{"event":"word-call","word":"print","file":"../../examples/composition.zhex","line":17,"args":["32"]}`,
		`{"event":"word-return","word":"print","value":"","file":"../../examples/composition.zhex","line":17}`,
		// Parenthesized expression pipes on lines 19 and 20 emit flow-step
		// events for each step on their own line (#241).
		`{"event":"flow-step","word":"square","value":"4","file":"../../examples/composition.zhex","line":19}`,
		`{"event":"word-call","word":"square","file":"../../examples/composition.zhex","line":19,"args":["4"]}`,
		`{"event":"binding","name":"n","value":"4","file":"../../examples/composition.zhex","line":1}`,
		`{"event":"binding","name":"result","value":"16","file":"../../examples/composition.zhex","line":2}`,
		`{"event":"word-return","word":"square","value":"16","file":"../../examples/composition.zhex","line":1}`,
		`{"event":"flow-step","word":"double","value":"16","file":"../../examples/composition.zhex","line":19}`,
		`{"event":"word-call","word":"double","file":"../../examples/composition.zhex","line":19,"args":["16"]}`,
		`{"event":"binding","name":"n","value":"16","file":"../../examples/composition.zhex","line":5}`,
		`{"event":"word-return","word":"double","value":"32","file":"../../examples/composition.zhex","line":5}`,
		`{"event":"word-call","word":"print","file":"../../examples/composition.zhex","line":19,"args":["32"]}`,
		`{"event":"word-return","word":"print","value":"","file":"../../examples/composition.zhex","line":19}`,
		`{"event":"flow-step","word":"square","value":"4","file":"../../examples/composition.zhex","line":20}`,
		`{"event":"word-call","word":"square","file":"../../examples/composition.zhex","line":20,"args":["4"]}`,
		`{"event":"binding","name":"n","value":"4","file":"../../examples/composition.zhex","line":1}`,
		`{"event":"binding","name":"result","value":"16","file":"../../examples/composition.zhex","line":2}`,
		`{"event":"word-return","word":"square","value":"16","file":"../../examples/composition.zhex","line":1}`,
		`{"event":"flow-step","word":"double","value":"16","file":"../../examples/composition.zhex","line":20}`,
		`{"event":"word-call","word":"double","file":"../../examples/composition.zhex","line":20,"args":["16"]}`,
		`{"event":"binding","name":"n","value":"16","file":"../../examples/composition.zhex","line":5}`,
		`{"event":"word-return","word":"double","value":"32","file":"../../examples/composition.zhex","line":5}`,
		`{"event":"word-call","word":"print","file":"../../examples/composition.zhex","line":20,"args":["33"]}`,
		`{"event":"word-return","word":"print","value":"","file":"../../examples/composition.zhex","line":20}`,
	}, "\n") + "\n"
	if got := stripTraceTimestamps(t, trace); got != want {
		t.Fatalf("trace:\n%s\nwant:\n%s", got, want)
	}
}

func TestTraceGCD(t *testing.T) {
	out, trace := runTraced(t, "gcd", "48\n18\n")
	if out != "First number: Second number: 6\n" {
		t.Fatalf("output %q", out)
	}
	want := strings.Join([]string{
		`{"event":"word-call","word":"read-line","file":"../../examples/gcd.zhex","line":10,"args":["First number: "]}`,
		`{"event":"word-return","word":"read-line","value":"ok(\"48\")","file":"../../examples/gcd.zhex","line":10}`,
		`{"event":"binding","name":"a-line","value":"48","file":"../../examples/gcd.zhex","line":10}`,
		`{"event":"word-call","word":"text.to-int","file":"../../examples/gcd.zhex","line":11,"args":["48"]}`,
		`{"event":"word-return","word":"text.to-int","value":"ok(\"48\")","file":"../../examples/gcd.zhex","line":11}`,
		`{"event":"binding","name":"a","value":"48","file":"../../examples/gcd.zhex","line":11}`,
		`{"event":"word-call","word":"read-line","file":"../../examples/gcd.zhex","line":12,"args":["Second number: "]}`,
		`{"event":"word-return","word":"read-line","value":"ok(\"18\")","file":"../../examples/gcd.zhex","line":12}`,
		`{"event":"binding","name":"b-line","value":"18","file":"../../examples/gcd.zhex","line":12}`,
		`{"event":"word-call","word":"text.to-int","file":"../../examples/gcd.zhex","line":13,"args":["18"]}`,
		`{"event":"word-return","word":"text.to-int","value":"ok(\"18\")","file":"../../examples/gcd.zhex","line":13}`,
		`{"event":"binding","name":"b","value":"18","file":"../../examples/gcd.zhex","line":13}`,
		`{"event":"word-call","word":"gcd","file":"../../examples/gcd.zhex","line":18,"args":["48","18"]}`,
		`{"event":"binding","name":"a","value":"48","file":"../../examples/gcd.zhex","line":4}`,
		`{"event":"binding","name":"b","value":"18","file":"../../examples/gcd.zhex","line":4}`,
		`{"event":"word-call","word":"gcd","file":"../../examples/gcd.zhex","line":8,"args":["18","12"]}`,
		`{"event":"binding","name":"a","value":"18","file":"../../examples/gcd.zhex","line":4}`,
		`{"event":"binding","name":"b","value":"12","file":"../../examples/gcd.zhex","line":4}`,
		`{"event":"word-call","word":"gcd","file":"../../examples/gcd.zhex","line":8,"args":["12","6"]}`,
		`{"event":"binding","name":"a","value":"12","file":"../../examples/gcd.zhex","line":4}`,
		`{"event":"binding","name":"b","value":"6","file":"../../examples/gcd.zhex","line":4}`,
		`{"event":"word-call","word":"gcd","file":"../../examples/gcd.zhex","line":8,"args":["6","0"]}`,
		`{"event":"binding","name":"a","value":"6","file":"../../examples/gcd.zhex","line":4}`,
		`{"event":"binding","name":"b","value":"0","file":"../../examples/gcd.zhex","line":4}`,
		`{"event":"word-return","word":"gcd","value":"6","file":"../../examples/gcd.zhex","line":4}`,
		`{"event":"word-return","word":"gcd","value":"6","file":"../../examples/gcd.zhex","line":4}`,
		`{"event":"word-return","word":"gcd","value":"6","file":"../../examples/gcd.zhex","line":4}`,
		`{"event":"word-return","word":"gcd","value":"6","file":"../../examples/gcd.zhex","line":4}`,
		`{"event":"flow-step","word":"print","value":"6","file":"../../examples/gcd.zhex","line":19}`,
		`{"event":"word-call","word":"print","file":"../../examples/gcd.zhex","line":19,"args":["6"]}`,
		`{"event":"word-return","word":"print","value":"","file":"../../examples/gcd.zhex","line":19}`,
	}, "\n") + "\n"
	if got := stripTraceTimestamps(t, trace); got != want {
		t.Fatalf("trace:\n%s\nwant:\n%s", got, want)
	}
}

func TestTraceForLoopBinding(t *testing.T) {
	var out, trace bytes.Buffer
	src := "for i in range(0, 2)\n    print(i)\n"
	if err := RunWithTrace("loop.zhex", src, strings.NewReader(""), &out, &trace); err != nil {
		t.Fatal(err)
	}
	if out.String() != "0\n1\n" {
		t.Fatalf("output %q", out.String())
	}
	want := strings.Join([]string{
		`{"event":"binding","name":"i","value":"0","file":"loop.zhex","line":1}`,
		`{"event":"word-call","word":"print","file":"loop.zhex","line":2,"args":["0"]}`,
		`{"event":"word-return","word":"print","value":"","file":"loop.zhex","line":2}`,
		`{"event":"binding","name":"i","value":"1","file":"loop.zhex","line":1}`,
		`{"event":"word-call","word":"print","file":"loop.zhex","line":2,"args":["1"]}`,
		`{"event":"word-return","word":"print","value":"","file":"loop.zhex","line":2}`,
	}, "\n") + "\n"
	if got := stripTraceTimestamps(t, trace.String()); got != want {
		t.Fatalf("trace:\n%s\nwant:\n%s", got, want)
	}
}

func TestTraceAssignmentBinding(t *testing.T) {
	var out, trace bytes.Buffer
	src := "var x = 1\nx = x + 1\nprint(x)\n"
	if err := RunWithTrace("assign.zhex", src, strings.NewReader(""), &out, &trace); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\n" {
		t.Fatalf("output %q", out.String())
	}
	want := strings.Join([]string{
		`{"event":"binding","name":"x","value":"1","file":"assign.zhex","line":1}`,
		`{"event":"binding","name":"x","value":"2","file":"assign.zhex","line":2}`,
		`{"event":"word-call","word":"print","file":"assign.zhex","line":3,"args":["2"]}`,
		`{"event":"word-return","word":"print","value":"","file":"assign.zhex","line":3}`,
	}, "\n") + "\n"
	if got := stripTraceTimestamps(t, trace.String()); got != want {
		t.Fatalf("trace:\n%s\nwant:\n%s", got, want)
	}
}

func TestTraceResultBinding(t *testing.T) {
	for _, tc := range []struct{ name, binding, source, input, value, output string }{
		{"read-line ok", "line", "let line = read-line(\"x: \")\nline catch\n    \"\"\nprint(\"done\")\n", "abc\n", "ok(\"abc\")", "x: done\n"},
		{"read-line err", "line", "let line = read-line(\"x: \")\nline catch\n    \"\"\nprint(\"done\")\n", "", "err(\"end of input\")", "x: done\n"},
		{"to-int ok", "n", "let n = text.to-int(\"48\")\nn catch\n    0\nprint(\"done\")\n", "", "ok(\"48\")", "done\n"},
		{"to-int err", "n", "let n = text.to-int(\"abc\")\nn catch\n    0\nprint(\"done\")\n", "", "err(\"\\\"abc\\\" is not a signed 128-bit decimal integer\")", "done\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, trace bytes.Buffer
			if err := RunWithTrace("result.zhex", tc.source, strings.NewReader(tc.input), &out, &trace); err != nil {
				t.Fatal(err)
			}
			if out.String() != tc.output {
				t.Fatalf("output %q", out.String())
			}
			encoded, err := json.Marshal(tc.value)
			if err != nil {
				t.Fatal(err)
			}
			want := `{"event":"binding","name":"` + tc.binding + `","value":` + string(encoded) + `,"file":"result.zhex","line":1}`
			if got := stripTraceTimestamps(t, trace.String()); !strings.Contains(got, want) {
				t.Fatalf("trace missing %s:\n%s", want, got)
			}
		})
	}
}

// TestTraceResourceRenderings pins the agent-facing Buffer and File event
// renderings promised in site/llms.txt: buffer(<n> bytes) — the byte-backed
// Buffer's length, which never needs a UTF-8 decode — and file("<path>").
func TestTraceResourceRenderings(t *testing.T) {
	path := writeFile(t, "")
	var out, trace bytes.Buffer
	src := "word two() -> Buffer\n" +
		"    let b = buffer.new()\n" +
		"    buffer.add-line(b, \"one\")\n" +
		"    buffer.add-line(b, \"two\")\n" +
		"    b\n" +
		"\n" +
		"let b = two()\n" +
		"let f = file.open(\"" + path + "\") try\n"
	if err := RunWithTrace("res.zhex", src, strings.NewReader(""), &out, &trace); err != nil {
		t.Fatal(err)
	}
	fileValue, err := json.Marshal("file(\"" + path + "\")")
	if err != nil {
		t.Fatal(err)
	}
	stripped := stripTraceTimestamps(t, trace.String())
	for _, want := range []string{
		`{"event":"word-call","word":"two","file":"res.zhex","line":7,"args":[]}`,
		`{"event":"binding","name":"b","value":"buffer(0 bytes)","file":"res.zhex","line":2}`,
		`{"event":"word-return","word":"two","value":"buffer(7 bytes)","file":"res.zhex","line":1}`,
		`{"event":"binding","name":"b","value":"buffer(7 bytes)","file":"res.zhex","line":7}`,
		`{"event":"binding","name":"f","value":` + string(fileValue) + `,"file":"res.zhex","line":8}`,
	} {
		if !strings.Contains(stripped, want) {
			t.Fatalf("trace missing %s:\n%s", want, stripped)
		}
	}
}

func TestTraceUnitValue(t *testing.T) {
	var out, trace bytes.Buffer
	src := "word log() -> Unit\n    print(\"hi\")\n\nlog()\n"
	if err := RunWithTrace("unit.zhex", src, strings.NewReader(""), &out, &trace); err != nil {
		t.Fatal(err)
	}
	if out.String() != "hi\n" {
		t.Fatalf("output %q", out.String())
	}
	want := strings.Join([]string{
		`{"event":"word-call","word":"log","file":"unit.zhex","line":4,"args":[]}`,
		`{"event":"word-call","word":"print","file":"unit.zhex","line":2,"args":["hi"]}`,
		`{"event":"word-return","word":"print","value":"","file":"unit.zhex","line":2}`,
		`{"event":"word-return","word":"log","value":"","file":"unit.zhex","line":1}`,
	}, "\n") + "\n"
	if got := stripTraceTimestamps(t, trace.String()); got != want {
		t.Fatalf("trace:\n%s\nwant:\n%s", got, want)
	}
}

func TestPanickingTraceWriterDoesNotChangeProgram(t *testing.T) {
	var out bytes.Buffer
	err := RunWithTrace("test.zhex", "let n = 7\nprint(n)\n", strings.NewReader(""), &out, panicWriter{})
	if err != nil || out.String() != "7\n" {
		t.Fatalf("output %q error %v", out.String(), err)
	}
}

type panicWriter struct{}

func (panicWriter) Write(p []byte) (int, error) { panic("write panicked") }

func TestTraceDeferPushAndRun(t *testing.T) {
	src := `word note(s: String) -> Unit
    print(s)

word work() -> Unit
    defer note("bye")
    print("body")

work()
`
	var out, trace bytes.Buffer
	if err := RunWithTrace("defer.zhex", src, strings.NewReader(""), &out, &trace); err != nil {
		t.Fatal(err)
	}
	if out.String() != "body\nbye\n" {
		t.Fatalf("output %q", out.String())
	}
	want := strings.Join([]string{
		`{"event":"word-call","word":"work","file":"defer.zhex","line":8,"args":[]}`,
		`{"event":"defer-push","word":"note","file":"defer.zhex","line":5}`,
		`{"event":"word-call","word":"print","file":"defer.zhex","line":6,"args":["body"]}`,
		`{"event":"word-return","word":"print","value":"","file":"defer.zhex","line":6}`,
		`{"event":"defer-run","word":"note","file":"defer.zhex","line":5}`,
		`{"event":"word-call","word":"note","file":"defer.zhex","line":5,"args":["bye"]}`,
		`{"event":"binding","name":"s","value":"bye","file":"defer.zhex","line":1}`,
		`{"event":"word-call","word":"print","file":"defer.zhex","line":2,"args":["bye"]}`,
		`{"event":"word-return","word":"print","value":"","file":"defer.zhex","line":2}`,
		`{"event":"word-return","word":"note","value":"","file":"defer.zhex","line":1}`,
		`{"event":"word-return","word":"work","value":"","file":"defer.zhex","line":4}`,
	}, "\n") + "\n"
	if got := stripTraceTimestamps(t, trace.String()); got != want {
		t.Fatalf("trace:\n%s\nwant:\n%s", got, want)
	}

	// --trace=words keeps the defer events and drops binding events.
	var wordsOut, wordsTrace bytes.Buffer
	p, err := Compile("defer.zhex", src)
	if err != nil {
		t.Fatal(err)
	}
	err = p.RunWithOptions(strings.NewReader(""), &wordsOut, RunOptions{Trace: &wordsTrace, TraceMode: TraceWords})
	if err != nil {
		t.Fatal(err)
	}
	stripped := stripTraceTimestamps(t, wordsTrace.String())
	for _, want := range []string{
		`{"event":"defer-push","word":"note","file":"defer.zhex","line":5}`,
		`{"event":"defer-run","word":"note","file":"defer.zhex","line":5}`,
	} {
		if !strings.Contains(stripped, want) {
			t.Fatalf("--trace=words missing %s:\n%s", want, stripped)
		}
	}
	if strings.Contains(stripped, `"event":"binding"`) {
		t.Fatalf("--trace=words kept a binding event:\n%s", stripped)
	}
}

func TestTraceDeferCountMode(t *testing.T) {
	src := `word note(s: String) -> Unit
    print(s)

word work() -> Unit
    defer note("bye")
    print("body")

work()
`
	var out, trace bytes.Buffer
	err := RunWithModulesOptions("defer.zhex", src, strings.NewReader(""), &out, RunOptions{
		Trace:           &trace,
		TraceMode:       TraceCount,
		TraceReportJSON: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(trace.String(), `"event":"defer-push","file"`) {
		t.Fatalf("--trace=count emitted per-event defer lines:\n%s", trace.String())
	}
	var summary traceCountSummary
	if err := json.Unmarshal(trace.Bytes(), &summary); err != nil {
		t.Fatalf("invalid JSON summary %q: %v", trace.String(), err)
	}
	counts := make(map[traceCountKey]int)
	for _, row := range summary.Counts {
		counts[traceCountKey{event: row.Event, word: row.Word}] = row.N
	}
	if counts[traceCountKey{"defer-push", "note"}] != 1 {
		t.Fatalf("defer-push count = %d, want 1", counts[traceCountKey{"defer-push", "note"}])
	}
	if counts[traceCountKey{"defer-run", "note"}] != 1 {
		t.Fatalf("defer-run count = %d, want 1", counts[traceCountKey{"defer-run", "note"}])
	}
}

// TestTraceOmittedTrailingDefaultRendering pins the appended trailing
// constant default's word-call rendering for a direct call: the runtime
// appends the default after the checked arguments, so its type comes from
// the builtin's signature and the value renders as that constant — the
// omitted timeout-ms of net.fetch renders "300000", never the empty string
// an untyped argument produced.
func TestTraceOmittedTrailingDefaultRendering(t *testing.T) {
	source := "word probe() -> Int\n" +
		"    let headers: Map<String, List<String>> = {}\n" +
		"    let r = net.fetch(\"GET\", \"http://127.0.0.1:1/x\", headers, bytes.empty()) try\n" +
		"    net.status(r)\n" +
		"let n = probe() catch problem\n" +
		"    -1\n" +
		"print(n)\n" +
		"print(text.pad-left(\"hi\", 6))\n"
	var out, trace bytes.Buffer
	if err := RunWithTrace("defaults.zhex", source, strings.NewReader(""), &out, &trace); err != nil {
		t.Fatal(err)
	}
	stripped := stripTraceTimestamps(t, trace.String())
	for _, want := range []string{
		`{"event":"word-call","word":"net.fetch","file":"defaults.zhex","line":3,"args":["GET","http://127.0.0.1:1/x","map(0 entries)","bytes(0)","300000"]}`,
		`{"event":"word-call","word":"text.pad-left","file":"defaults.zhex","line":8,"args":["hi","6"," "]}`,
	} {
		if !strings.Contains(stripped, want) {
			t.Fatalf("trace missing %s:\n%s", want, stripped)
		}
	}
}

// TestTraceFlowStepOmittedDefaultRendering pins the flow-step alignment: a
// flow step's checked arguments start with the prepended flow-value seed at
// index 0, so runtime argument i lines up with x.args[i] — including a step
// whose trailing default was appended — and each argument renders with its
// own type (the explicit width as "6", the omitted fill as " ").
func TestTraceFlowStepOmittedDefaultRendering(t *testing.T) {
	source := "let padded = flow \"hi\"\n" +
		"    text.pad-left 6\n" +
		"print(padded)\n" +
		"let explicit = flow \"hi\"\n" +
		"    text.pad-left 6, \"*\"\n" +
		"print(explicit)\n"
	var out, trace bytes.Buffer
	if err := RunWithTrace("flow.zhex", source, strings.NewReader(""), &out, &trace); err != nil {
		t.Fatal(err)
	}
	if out.String() != "    hi\n****hi\n" {
		t.Fatalf("output = %q", out.String())
	}
	stripped := stripTraceTimestamps(t, trace.String())
	for _, want := range []string{
		`{"event":"word-call","word":"text.pad-left","file":"flow.zhex","line":2,"args":["hi","6"," "]}`,
		`{"event":"word-call","word":"text.pad-left","file":"flow.zhex","line":5,"args":["hi","6","*"]}`,
	} {
		if !strings.Contains(stripped, want) {
			t.Fatalf("trace missing %s:\n%s", want, stripped)
		}
	}
}
