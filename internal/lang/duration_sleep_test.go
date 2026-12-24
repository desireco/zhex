package lang

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"zhex/internal/zhexrt"
)

// The two duration words of #334: duration.from-milliseconds, a plain
// constructor over whole milliseconds, and duration.sleep, the first
// timer-based interruptible host word over the #337 cancellation contract.

func TestDurationFromMillisecondsConstructorAndRoundTrip(t *testing.T) {
	source := `print(duration.to-string(duration.from-milliseconds(0)))
print(duration.to-string(duration.from-milliseconds(1)))
print(duration.to-string(duration.from-milliseconds(-1)))
print(duration.to-string(duration.from-milliseconds(250)))
print(duration.to-string(duration.from-milliseconds(1500)))
let typed: Duration = duration.from-milliseconds(3)
print(duration.to-string(typed))
print(int.to-string(duration.to-milliseconds(duration.from-milliseconds(9223372036854))))
print(int.to-string(duration.to-milliseconds(duration.from-milliseconds(-9223372036854))))
print(duration.to-string(duration.from-milliseconds(duration.to-milliseconds(duration.new(1500000000)))))
check.equal(duration.from-milliseconds(7), duration.new(7000000))
check.equal(duration.from-milliseconds(-7), duration.new(-7000000))
let spans: List<Duration> = [duration.from-milliseconds(1), duration.from-milliseconds(2)]
print(duration.to-string(spans[1]))
flow 50
    duration.from-milliseconds
    duration.to-string
    print
let ms = duration.from-milliseconds _
print(duration.to-string(ms(3)))
word whole(ms: Int)
    duration.from-milliseconds(ms)
print(duration.to-string(whole(4)))
type Pace = record
    step: Duration

let pace = Pace(duration.from-milliseconds(5))
print(duration.to-string(pace.step))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	want := "0s\n1ms\n-1ms\n250ms\n1.5s\n3ms\n" +
		"9223372036854\n-9223372036854\n" +
		"1.5s\n2ms\n50ms\n3ms\n4ms\n5ms\n"
	if got := out.String(); got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
	// a whole-millisecond Duration round-trips through both words
	for _, ns := range []int64{0, 1_000_000, -1_000_000, 250_000_000, 9223372036854000000, -9223372036854000000} {
		source := "print(int.to-string(duration.to-milliseconds(duration.from-milliseconds(duration.to-milliseconds(duration.new(" + zhexrt.Str(zhexrt.I64(ns)) + "))))))\n"
		var out bytes.Buffer
		if err := Run("roundtrip.zhex", source, strings.NewReader(""), &out); err != nil {
			t.Fatalf("ns %d: %v", ns, err)
		}
		if got, wantMs := strings.TrimSpace(out.String()), zhexrt.Str(zhexrt.DurationToMilliseconds(zhexrt.Duration(ns))); got != wantMs {
			t.Errorf("round trip of %d ns = %s ms, want %s", ns, got, wantMs)
		}
	}
}

func TestDurationFromMillisecondsOutOfRangeFailsTemporalRange(t *testing.T) {
	for _, tc := range []struct {
		name, source string
	}{
		{"one past max", "let d = duration.from-milliseconds(9223372036855)\n"},
		{"one past min", "let d = duration.from-milliseconds(-9223372036855)\n"},
		{"int64 max", "let d = duration.from-milliseconds(9223372036854775807)\n"},
		{"wide positive", "let d = duration.from-milliseconds(170141183460469231731687303715884105727)\n"},
		{"wide negative", "let d = duration.from-milliseconds(-170141183460469231731687303715884105728)\n"},
		{"computed overflow", "let base = 9223372036854\nlet d = duration.from-milliseconds(base + 1)\n"},
		{"after a handled failure", "let d = duration.parse(\"nope\") catch e\n    duration.new(0)\nlet bad = duration.from-milliseconds(-9223372036855)\nprint(duration.to-string(d))\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			err := Run("range.zhex", tc.source, strings.NewReader(""), &out)
			if err == nil {
				t.Fatalf("accepted out-of-range milliseconds:\n%s", tc.source)
			}
			d, ok := err.(*diagnostic)
			if !ok {
				t.Fatalf("error type %T: %v", err, err)
			}
			if string(d.code) != "temporal-range" || d.operation != "duration.from-milliseconds" || d.message != "duration is outside the supported range" {
				t.Fatalf("diagnostic = code %q operation %q message %q", d.code, d.operation, d.message)
			}
			if d.pos.line < 1 || d.pos.column < 1 {
				t.Fatalf("diagnostic carries no source position: %+v", d.pos)
			}
			report, ok := Report(err)
			if !ok {
				t.Fatal("Report failed")
			}
			var parsed struct {
				Code    string `json:"code"`
				Message string `json:"message"`
				URL     string `json:"url"`
				Line    int    `json:"line"`
				Column  int    `json:"column"`
			}
			if jsonErr := json.Unmarshal([]byte(report), &parsed); jsonErr != nil {
				t.Fatal(jsonErr)
			}
			if parsed.Code != "temporal-range" || parsed.Message != "duration is outside the supported range" || parsed.URL != "https://desireco.github.io/zhex/errors.html#temporal-range" {
				t.Fatalf("report = %s", report)
			}
			if !strings.HasSuffix(err.Error(), "learn: https://desireco.github.io/zhex/errors.html#temporal-range") {
				t.Fatalf("rendered error missing learn line: %q", err.Error())
			}
		})
	}
	// the unhandled first line names the call's position
	var out bytes.Buffer
	err := Run("range.zhex", "print(\"before\")\nlet d = duration.from-milliseconds(9223372036855)\n", strings.NewReader(""), &out)
	if err == nil || !strings.HasPrefix(err.Error(), "range.zhex:2:9: duration is outside the supported range") {
		t.Fatalf("unhandled from-milliseconds = %v", err)
	}
	if got := out.String(); got != "before\n" {
		t.Fatalf("output before the failure = %q", got)
	}

	// the boundaries themselves are accepted
	for _, source := range []string{
		"let d = duration.from-milliseconds(9223372036854)\n",
		"let d = duration.from-milliseconds(-9223372036854)\n",
	} {
		if err := Run("range.zhex", source, strings.NewReader(""), &bytes.Buffer{}); err != nil {
			t.Errorf("boundary rejected: %v\n%s", err, source)
		}
	}

	// a hard failure: try and catch are rejected at check time, like duration.new
	for _, tc := range []struct{ name, source, want string }{
		{"try", "let d = duration.from-milliseconds(5) try\n", "try requires a Result, found Duration"},
		{"catch", "let d = duration.from-milliseconds(5) catch e\n    duration.new(0)\n", "catch requires a Result, found Duration"},
	} {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			_, err := Compile("range.zhex", tc.source)
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "#try-input") {
				t.Fatalf("%s = %v", tc.name, err)
			}
		})
	}
}

func TestDurationSleepZeroAndNegativeReturnOkImmediately(t *testing.T) {
	source := `duration.sleep(duration.new(0)) try
duration.sleep(duration.new(-1)) try
duration.sleep(duration.from-milliseconds(-1)) try
let unit: Unit = duration.sleep(duration.from-milliseconds(0)) try
print("done")
`
	var out bytes.Buffer
	start := time.Now()
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("non-positive sleeps blocked for %v", elapsed)
	}
	if got, want := out.String(), "done\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
	// a catch handler is not invoked for a non-positive sleep
	source = `duration.sleep(duration.new(-5)) catch problem
    print("caught:" + error.code(problem))
print("done")
`
	out.Reset()
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "done\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestDurationSleepPositiveElapsedBounds(t *testing.T) {
	source := `print("before")
duration.sleep(duration.from-milliseconds(25)) try
print("after")
word nap(ms: Int) -> Unit
    duration.sleep(duration.from-milliseconds(ms)) try
nap(10) try
let snooze = duration.sleep _
snooze(duration.from-milliseconds(10)) try
flow duration.from-milliseconds(10)
    duration.sleep try
print("done")
`
	var out bytes.Buffer
	start := time.Now()
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)
	if got, want := out.String(), "before\nafter\ndone\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
	if elapsed < 25*time.Millisecond {
		t.Fatalf("four sleeps of 10-25 ms returned after %v; a timer fired early", elapsed)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("sleeps returned after %v; the upper bound is 5 s", elapsed)
	}
}

func TestDurationSleepPendingCancellationConsumesBeforeEarlyReturn(t *testing.T) {
	// A cancellation pending before the call fails the sleep at once for
	// every duration — zero, negative, and a five-second wait — and the
	// consumption resets the flag so the next sleep succeeds.
	for _, tc := range []struct {
		name, sleep, want string
	}{
		{"zero", "duration.sleep(duration.new(0)) catch problem", "cancelled\n"},
		{"negative", "duration.sleep(duration.from-milliseconds(-5)) catch problem", "cancelled\n"},
		{"five seconds", "duration.sleep(duration.from-milliseconds(5000)) catch problem", "cancelled\n"},
	} {
		t.Run(tc.name+" sleep consumes a pre-signalled cancellation", func(t *testing.T) {
			cancel := zhexrt.NewCancel()
			cancel.Signal()
			source := tc.sleep + "\n    print(error.code(problem))\n    print(error.operation(problem))\n    print(error.message(problem))\n" +
				"duration.sleep(duration.new(0)) try\nprint(\"next ok\")\n"
			var out safeBuffer
			start := time.Now()
			if err := RunWithModulesOptions("pending.zhex", source, strings.NewReader(""), &out, RunOptions{Cancel: cancel}, nil); err != nil {
				t.Fatal(err)
			}
			if elapsed := time.Since(start); elapsed > time.Second {
				t.Fatalf("a pre-cancelled sleep blocked for %v", elapsed)
			}
			want := "cancelled\nduration.sleep\nduration.sleep was cancelled\nnext ok\n"
			if got := out.String(); got != want {
				t.Fatalf("output = %q, want %q", got, want)
			}
			if cancel.Pending() {
				t.Fatal("pending flag must be reset after consumption")
			}
		})
	}

	// A signal arriving between calls (outside any blocking word) stays
	// pending until the next sleep consumes it, before that sleep's early
	// return; the marker-file loops hold the program between turns.
	dir := t.TempDir()
	goMarker, stopMarker := filepath.Join(dir, "go"), filepath.Join(dir, "stop")
	cancel := zhexrt.NewCancel()
	cancel.Signal()
	source := fmt.Sprintf(`duration.sleep(duration.new(0)) catch problem
    print("zero:" + error.code(problem))
print("spin")
while not file.exists(%q)
    1 + 1
duration.sleep(duration.from-milliseconds(-5)) catch problem
    print("neg:" + error.code(problem))
duration.sleep(duration.new(0)) try
print("third ok")
print("spin2")
while not file.exists(%q)
    1 + 1
duration.sleep(duration.from-milliseconds(5000)) catch problem
    print("pos:" + error.code(problem))
print("done")
`, goMarker, stopMarker)
	out, done := startCancellableRun(t, source, strings.NewReader(""), cancel, RunOptions{})
	waitForOutput(t, out, "zero:cancelled")
	if cancel.Pending() {
		t.Fatal("the zero sleep must consume the pre-signalled cancellation")
	}
	waitForOutput(t, out, "spin\n")
	cancel.Signal()
	if err := os.WriteFile(goMarker, []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitForOutput(t, out, "spin2\n")
	cancel.Signal()
	start := time.Now()
	if err := os.WriteFile(stopMarker, []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := waitRun(t, done); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("a pre-cancelled five second sleep blocked for %v", elapsed)
	}
	want := "zero:cancelled\nspin\nneg:cancelled\nthird ok\nspin2\npos:cancelled\ndone\n"
	if got := out.String(); got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
	if cancel.Pending() {
		t.Fatal("pending flag must be reset after the last consumption")
	}
}

func TestDurationSleepInterruptibleByCancellation(t *testing.T) {
	cancel := zhexrt.NewCancel()
	source := `print("sleeping")
duration.sleep(duration.from-milliseconds(5000)) catch problem
    print("caught " + error.code(problem) + " " + error.operation(problem) + " " + error.message(problem))
print("awake")
duration.sleep(duration.from-milliseconds(5000)) catch problem
    print("caught2 " + error.code(problem))
duration.sleep(duration.from-milliseconds(5000)) try
print("unreachable")
`
	start := time.Now()
	out, done := startCancellableRun(t, source, strings.NewReader(""), cancel, RunOptions{})
	waitForOutput(t, out, "sleeping\n")
	cancel.Signal()
	waitForOutput(t, out, "awake\n")
	cancel.Signal()
	waitForOutput(t, out, "caught2 cancelled\n")
	cancel.Signal()
	err := waitRun(t, done)
	if err == nil {
		t.Fatal("the third cancellation is unhandled and must fail the run")
	}
	d, ok := err.(*diagnostic)
	if !ok || string(d.code) != "cancelled" || d.operation != "duration.sleep" || d.message != "duration.sleep was cancelled" {
		t.Fatalf("diagnostic = %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("three cancelled five second sleeps took %v", elapsed)
	}
	want := "sleeping\ncaught cancelled duration.sleep duration.sleep was cancelled\nawake\ncaught2 cancelled\n"
	if got := out.String(); got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestDurationSleepUnhandledCancellationDiagnostic(t *testing.T) {
	cancel := zhexrt.NewCancel()
	cancel.Signal()
	var out safeBuffer
	start := time.Now()
	err := RunWithModulesOptions("sleep.zhex", "duration.sleep(duration.from-milliseconds(5000)) try\n", strings.NewReader(""), &out, RunOptions{Cancel: cancel}, nil)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("a pre-cancelled sleep blocked for %v", elapsed)
	}
	if err == nil {
		t.Fatal("expected unhandled cancellation")
	}
	d, ok := err.(*diagnostic)
	if !ok {
		t.Fatalf("error type %T: %v", err, err)
	}
	if string(d.code) != "cancelled" || d.operation != "duration.sleep" || d.message != "duration.sleep was cancelled" {
		t.Fatalf("diagnostic = %+v", d)
	}
	if !strings.HasPrefix(err.Error(), "sleep.zhex:1:1: duration.sleep was cancelled") {
		t.Fatalf("rendered error %q", err.Error())
	}
	if !strings.HasSuffix(err.Error(), "learn: https://desireco.github.io/zhex/errors.html#cancelled") {
		t.Fatalf("rendered error missing learn line: %q", err.Error())
	}
	report, ok := Report(err)
	if !ok {
		t.Fatal("Report failed")
	}
	var parsed struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		URL     string `json:"url"`
		Line    int    `json:"line"`
		Column  int    `json:"column"`
	}
	if jsonErr := json.Unmarshal([]byte(report), &parsed); jsonErr != nil {
		t.Fatal(jsonErr)
	}
	if parsed.Code != "cancelled" || parsed.Message != "duration.sleep was cancelled" || parsed.URL != "https://desireco.github.io/zhex/errors.html#cancelled" {
		t.Fatalf("report = %s", report)
	}
	if parsed.Line != 1 || parsed.Column != 1 {
		t.Fatalf("report position = %d:%d, want 1:1", parsed.Line, parsed.Column)
	}
	// try propagates the cancellation unchanged through a word
	cancel = zhexrt.NewCancel()
	cancel.Signal()
	source := `word snooze(ms: Int)
    duration.sleep(duration.from-milliseconds(ms)) try

snooze(5000) try
print("unreachable")
`
	var propagateOut safeBuffer
	err = RunWithModulesOptions("propagate.zhex", source, strings.NewReader(""), &propagateOut, RunOptions{Cancel: cancel}, nil)
	d, ok = err.(*diagnostic)
	if !ok || string(d.code) != "cancelled" || d.operation != "duration.sleep" || d.message != "duration.sleep was cancelled" {
		t.Fatalf("propagated diagnostic = %v", err)
	}
	if !strings.HasPrefix(err.Error(), "propagate.zhex:2:5: duration.sleep was cancelled") {
		t.Fatalf("propagated diagnostic names the sleep's position: %q", err.Error())
	}
}

func TestDurationSleepNoCancelBlocksPlainly(t *testing.T) {
	source := `print("before")
duration.sleep(duration.from-milliseconds(25)) try
print("after")
`
	var out bytes.Buffer
	start := time.Now()
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)
	if got, want := out.String(), "before\nafter\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
	if elapsed < 20*time.Millisecond || elapsed > 5*time.Second {
		t.Fatalf("plain 25 ms sleep took %v", elapsed)
	}
	// a Run without cancellation never reports cancelled, even when the
	// host had signalled a cancel the run does not use
	unused := zhexrt.NewCancel()
	unused.Signal()
	out.Reset()
	if err := RunWithModulesOptions("plain.zhex", source, strings.NewReader(""), &out, RunOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "before\nafter\n" {
		t.Fatalf("output = %q", got)
	}
}

func TestDurationSleepTypingAndPartials(t *testing.T) {
	for _, tc := range []struct{ name, source, want string }{
		{"bare sleep", "duration.sleep(duration.new(1))\n", "Result must be handled or propagated"},
		{"bare from-milliseconds is fine", "duration.from-milliseconds(1)\n", ""},
		{"sleep of an Int", "duration.sleep(5) try\n", "argument 1 of duration.sleep requires type Duration, found Int"},
		{"sleep of a String", "duration.sleep(\"5\") try\n", "argument 1 of duration.sleep requires type Duration, found String"},
		{"sleep with no arguments", "duration.sleep() try\n", "duration.sleep requires 1 argument, found 0"},
		{"sleep with two arguments", "duration.sleep(duration.new(1), duration.new(2)) try\n", "duration.sleep requires 1 argument, found 2"},
		{"from-milliseconds of a Duration", "duration.from-milliseconds(duration.new(1))\n", "argument 1 of duration.from-milliseconds requires type Int, found Duration"},
		{"from-milliseconds of a String", "duration.from-milliseconds(\"1\")\n", "argument 1 of duration.from-milliseconds requires type Int, found String"},
		{"from-milliseconds with two arguments", "duration.from-milliseconds(1, 2)\n", "duration.from-milliseconds requires 1 argument, found 2"},
		{"from-milliseconds with no arguments", "duration.from-milliseconds()\n", "duration.from-milliseconds requires 1 argument, found 0"},
		{"catch fallback must be Unit", "duration.sleep(duration.new(0)) catch 5\n", "catch fallback must have type Unit, found Int"},
		{"sleep result is Unit", "let unit: Int = duration.sleep(duration.new(0)) try\n", "binding unit has type Unit; declared Int"},
		{"from-milliseconds result is Duration", "let d: Int = duration.from-milliseconds(1)\n", "binding d has type Duration; declared Int"},
		{"double try", "duration.sleep(duration.new(0)) try try\n", "try requires a Result, found Unit"},
		{"partial of a partial", "let nap = duration.sleep _\nlet again = nap _\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Compile("typing.zhex", tc.source)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("rejected: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}

	// the inference table and the checking pass agree on both signatures
	for _, tc := range []struct {
		name   string
		params string
		result valueType
	}{
		{"duration.from-milliseconds", "Int", durationType},
		{"duration.sleep", "Duration", valueTypeResultUnitError},
	} {
		sig, ok := inferenceBuiltins[tc.name]
		if !ok {
			t.Fatalf("%s missing from the inference table", tc.name)
		}
		if sig.result != tc.result || len(sig.params) != 1 || string(sig.params[0]) != tc.params {
			t.Errorf("%s inference = (%v) -> %s, want (%s) -> %s", tc.name, sig.params, sig.result, tc.params, tc.result)
		}
	}

	// a partial carries the Result-returning function type
	var out bytes.Buffer
	source := `let nap = duration.sleep _
let ms = duration.from-milliseconds _
nap(ms(0)) try
print(duration.to-string(ms(3)))
`
	if err := Run("partial.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "3ms\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
	_, err := Compile("partial.zhex", "let nap = duration.sleep _\nprint(nap)\n")
	if err == nil || !strings.Contains(err.Error(), "print does not support type (Duration) -> Result<Unit, Error>; nap comes from duration.sleep") {
		t.Fatalf("partial type = %v", err)
	}

	// an explicit Result<Unit, Error> word and an inferred one
	source = `word snooze(d: Duration) -> Result<Unit, Error>
    ok(duration.sleep(d) try)

word nap(ms: Int)
    duration.sleep(duration.from-milliseconds(ms)) try

word pause(d: Duration)
    duration.sleep(d) try

snooze(duration.new(0)) try
nap(0) try
pause(duration.new(0)) try
print("done")
`
	out.Reset()
	if err := Run("words.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "done\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
	p, err := Compile("words.zhex", source)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct{ name, result string }{
		// an escaping try gives the word the effective Result signature, and
		// the success type stays what the annotation or tail says
		{"snooze", "Result<Unit, Error>"},
		{"nap", "Result<Unit, Error>"},
		{"pause", "Result<Unit, Error>"},
	} {
		var found *word
		for _, w := range p.words {
			if w.name == want.name {
				found = w
			}
		}
		if found == nil || string(found.result) != want.result {
			t.Errorf("%s result = %v, want %s", want.name, found, want.result)
		}
	}
}

// TestDurationWordsAreHostWordsAndComplete: both words are host vocabulary,
// so the did-you-mean pool, HostWords, and LSP completions carry them.
func TestDurationWordsAreHostWordsAndComplete(t *testing.T) {
	for _, name := range []string{"duration.from-milliseconds", "duration.sleep"} {
		if !HostWord(name) {
			t.Errorf("%s is not a host word", name)
		}
	}
	names := HostWords()
	for _, name := range []string{"duration.from-milliseconds", "duration.sleep"} {
		found := false
		for _, candidate := range names {
			if candidate == name {
				found = true
			}
		}
		if !found {
			t.Errorf("HostWords() misses %s", name)
		}
	}
	info, err := Inspect("/proj/probe.zhex", "let d = duration.new(0)\n", nil)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	items := info.CompletionsAt(2, 1, "duration.")
	got := map[string]string{}
	for _, item := range items {
		if item.Kind == "function" {
			got[item.Detail] = item.Label
		}
	}
	for _, name := range []string{"duration.from-milliseconds", "duration.sleep", "duration.new", "duration.to-milliseconds"} {
		if got[name] == "" {
			t.Errorf("dot completions after duration. miss %s: %v", name, got)
		}
	}
	if got["duration.from-milliseconds"] != "from-milliseconds" || got["duration.sleep"] != "sleep" {
		t.Errorf("dot completion labels = %q %q", got["duration.from-milliseconds"], got["duration.sleep"])
	}
	// a typo still suggests the closest host word
	_, err = Compile("probe.zhex", "duration.slep(duration.new(0)) try\n")
	if err == nil || !strings.Contains(err.Error(), `did you mean "duration.sleep"?`) {
		t.Fatalf("did-you-mean = %v", err)
	}
}

func TestDurationSleepCancellationRunsDeferCleanup(t *testing.T) {
	t.Run("caught", func(t *testing.T) {
		cancel := zhexrt.NewCancel()
		cancel.Signal()
		source := `word cleanup(label: String) -> Unit
    print("cleanup " + label)

word run() -> Unit
    defer cleanup("word")
    duration.sleep(duration.from-milliseconds(5000)) catch problem
        print("caught " + error.code(problem))
    print("after")

run()
`
		var out safeBuffer
		if err := RunWithModulesOptions("defer.zhex", source, strings.NewReader(""), &out, RunOptions{Cancel: cancel}, nil); err != nil {
			t.Fatal(err)
		}
		want := "caught cancelled\nafter\ncleanup word\n"
		if got := out.String(); got != want {
			t.Fatalf("output = %q, want %q", got, want)
		}
	})
	t.Run("propagated", func(t *testing.T) {
		cancel := zhexrt.NewCancel()
		cancel.Signal()
		source := `word cleanup() -> Unit
    print("cleanup")

word run() -> Result<Int, Error>
    defer cleanup()
    duration.sleep(duration.new(0)) try
    return ok(1)

let value = run() try
print(value)
`
		var out safeBuffer
		err := RunWithModulesOptions("defer.zhex", source, strings.NewReader(""), &out, RunOptions{Cancel: cancel}, nil)
		if err == nil {
			t.Fatal("expected unhandled cancellation")
		}
		if got, want := out.String(), "cleanup\n"; got != want {
			t.Fatalf("output = %q, want %q", got, want)
		}
	})
	t.Run("top level before the diagnostic", func(t *testing.T) {
		cancel := zhexrt.NewCancel()
		cancel.Signal()
		source := `defer print("cleanup")
duration.sleep(duration.new(0)) try
`
		var out safeBuffer
		err := RunWithModulesOptions("defer.zhex", source, strings.NewReader(""), &out, RunOptions{Cancel: cancel}, nil)
		if err == nil {
			t.Fatal("expected unhandled cancellation")
		}
		if got, want := out.String(), "cleanup\n"; got != want {
			t.Fatalf("output = %q, want %q", got, want)
		}
	})
	t.Run("console.exit from the catch keeps its status", func(t *testing.T) {
		cancel := zhexrt.NewCancel()
		cancel.Signal()
		source := `word cleanup() -> Unit
    print("cleanup")

word run() -> Unit
    defer cleanup()
    duration.sleep(duration.from-milliseconds(5000)) catch problem
        console.exit(3)

run()
`
		var out safeBuffer
		err := RunWithModulesOptions("defer.zhex", source, strings.NewReader(""), &out, RunOptions{Cancel: cancel}, nil)
		var exit *ExitError
		if err == nil || !errors.As(err, &exit) || exit.Status != 3 {
			t.Fatalf("exit = %v, want status 3", err)
		}
		if got, want := out.String(), "cleanup\n"; got != want {
			t.Fatalf("output = %q, want %q", got, want)
		}
		if cancel.Pending() {
			t.Fatal("the consumed cancellation must not stay pending")
		}
	})
}

func TestSessionSleepCancellationKeepsSessionAlive(t *testing.T) {
	var out safeBuffer
	s := NewSession(strings.NewReader(""), &out, nil, nil)
	cancel := zhexrt.NewCancel()
	s.SetCancel(cancel)
	done := make(chan error, 1)
	go func() {
		_, err := s.Enter("duration.sleep(duration.from-milliseconds(5000)) catch problem\n    print(\"caught:\" + error.code(problem))\n")
		done <- err
	}()
	// let the entry reach the sleep, then interrupt it; a signal landing
	// before the sleep is consumed by its pending check instead
	time.Sleep(50 * time.Millisecond)
	cancel.Signal()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("entry: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled sleep entry timed out")
	}
	if !strings.Contains(out.String(), "caught:cancelled") {
		t.Fatalf("output = %q", out.String())
	}
	echo, err := s.Enter("1 + 1")
	if err != nil || echo != "2" {
		t.Fatalf("session did not survive: echo=%q err=%v", echo, err)
	}
	// an unhandled cancellation reports and the session still survives
	cancel.Signal()
	if _, err := s.Enter("duration.sleep(duration.new(0)) try\n"); err == nil {
		t.Fatal("expected unhandled cancellation")
	} else if d, ok := err.(*diagnostic); !ok || string(d.code) != "cancelled" || d.operation != "duration.sleep" {
		t.Fatalf("diagnostic = %v", err)
	}
	if echo, err := s.Enter("2 + 2"); err != nil || echo != "4" {
		t.Fatalf("session did not survive the unhandled cancellation: echo=%q err=%v", echo, err)
	}
}

// TestSessionSynchronousInputKeepsReadsSyncButSleepWakes pins the interactive
// REPL's wiring (#334 over #337): with SetSynchronousInput a program
// read-line never goes through the line pump — none is ever created (the
// editor stays the sole terminal reader) and a signal during the blocked
// read only marks pending, so the typed line still returns — while
// cancellation keeps its ordinary law on both words: a signal already
// pending is consumed before the prompt or the early return, and
// duration.sleep wakes on the same cancel.
func TestSessionSynchronousInputKeepsReadsSyncButSleepWakes(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	defer pr.Close()
	var out safeBuffer
	s := NewSession(pr, &out, nil, nil)
	defer s.Close()
	cancel := zhexrt.NewCancel()
	s.SetCancel(cancel)
	s.SetSynchronousInput()
	if !s.SynchronousInput() {
		t.Fatal("SetSynchronousInput must be reported by SynchronousInput")
	}

	// a signal during a blocked read marks pending without waking it
	done := make(chan error, 1)
	go func() {
		_, err := s.Enter("let line = read-line(\"wait> \") try\nprint(line)\n")
		done <- err
	}()
	waitForOutput(t, &out, "wait> ")
	cancel.Signal()
	select {
	case err := <-done:
		t.Fatalf("a synchronous read must not be woken by a signal: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	if !cancel.Pending() {
		t.Fatal("the signal must stay pending through the synchronous read")
	}
	writeDone := make(chan error, 1)
	go func() {
		_, err := io.WriteString(pw, "hello\n")
		writeDone <- err
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := <-writeDone; err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), "hello\n") {
		t.Fatalf("output = %q, want the typed line to return", out.String())
	}

	// the CLI clears a pending signal at the entry boundary; a sleep would
	// otherwise consume it before its early return (pinned below)
	cancel.Consume()
	done = make(chan error, 1)
	go func() {
		_, err := s.Enter("duration.sleep(duration.from-milliseconds(5000)) catch problem\n    print(\"caught:\" + error.code(problem))\n")
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	cancel.Signal()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("sleep entry: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("a synchronous-input session's sleep did not wake on the signal")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("the sleep took %v to wake", elapsed)
	}
	if !strings.Contains(out.String(), "caught:cancelled") {
		t.Fatalf("output = %q", out.String())
	}
	// a pending signal is consumed before a zero sleep's early return
	cancel.Signal()
	if _, err := s.Enter("duration.sleep(duration.new(0)) try\n"); err == nil {
		t.Fatal("expected the pending cancellation to fail the zero sleep")
	} else if d, ok := err.(*diagnostic); !ok || string(d.code) != "cancelled" || d.operation != "duration.sleep" {
		t.Fatalf("diagnostic = %v", err)
	}
	if cancel.Pending() {
		t.Fatal("the sleep must consume the pending cancellation")
	}
	// a signal already pending is consumed before a synchronous read, as
	// before any read-line: no prompt, the cancelled error, the flag reset
	cancel.Signal()
	before := out.String()
	if _, err := s.Enter("let line = read-line(\"next> \") try\nprint(line)\n"); err == nil {
		t.Fatal("expected the pending cancellation to fail the synchronous read")
	} else if d, ok := err.(*diagnostic); !ok || string(d.code) != "cancelled" || d.operation != "read-line" {
		t.Fatalf("diagnostic = %v", err)
	}
	if cancel.Pending() {
		t.Fatal("the read must consume the pending cancellation")
	}
	if got := out.String(); got != before {
		t.Fatalf("a cancelled read must not prompt: output = %q", got)
	}
	// with nothing pending the synchronous read proceeds on the session's reader
	writeDone = make(chan error, 1)
	go func() {
		_, err := io.WriteString(pw, "later\n")
		writeDone <- err
	}()
	if _, err := s.Enter("let line = read-line(\"next> \") try\nprint(line)\n"); err != nil {
		t.Fatalf("synchronous read: %v", err)
	}
	if err := <-writeDone; err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), "later\n") {
		t.Fatalf("output = %q, want the synchronous read to succeed", out.String())
	}
	if s.pump != nil && s.pump.pump != nil {
		t.Fatal("synchronous input must never create a line pump")
	}
}
