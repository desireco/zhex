package native

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// duration.sleep and duration.from-milliseconds on the native target (#334):
// the diff rows pin byte parity with the interpreter, and the subprocess
// rows pin the cancellation runtime zhexrt.Run installs (#337) over the
// timer select.

func TestNativeTemporalFromMilliseconds(t *testing.T) {
	diffCase(t, "temporal_from_ms", `print(duration.to-string(duration.from-milliseconds(0)))
print(duration.to-string(duration.from-milliseconds(1)))
print(duration.to-string(duration.from-milliseconds(-1)))
print(duration.to-string(duration.from-milliseconds(250)))
print(duration.to-string(duration.from-milliseconds(1500)))
print(int.to-string(duration.to-milliseconds(duration.from-milliseconds(9223372036854))))
print(int.to-string(duration.to-milliseconds(duration.from-milliseconds(-9223372036854))))
print(duration.to-string(duration.from-milliseconds(duration.to-milliseconds(duration.new(1500000000)))))
print(duration.to-string(duration.from-milliseconds(7)) == duration.to-string(duration.new(7000000)))
let ms = duration.from-milliseconds _
print(duration.to-string(ms(3)))
let typed: Duration = duration.from-milliseconds(9)
type Pace = record
    step: Duration

let pace = Pace(duration.from-milliseconds(5))
print(duration.to-string(pace.step))
flow duration.from-milliseconds(5)
    duration.to-string
    print
let spans: List<Duration> = [duration.from-milliseconds(1), duration.from-milliseconds(2)]
print(duration.to-string(spans[1]))
`, "")
	for _, tc := range []struct{ name, source string }{
		{"from_ms_range", "let d = duration.from-milliseconds(9223372036855)\n"},
		{"from_ms_range_negative", "let d = duration.from-milliseconds(-9223372036855)\n"},
		{"from_ms_range_int64", "let d = duration.from-milliseconds(9223372036854775807)\n"},
		{"from_ms_range_wide", "let d = duration.from-milliseconds(170141183460469231731687303715884105727)\n"},
		{"from_ms_range_wide_negative", "let d = duration.from-milliseconds(-170141183460469231731687303715884105728)\n"},
		{"from_ms_range_computed", "let base = 9223372036854\nlet d = duration.from-milliseconds(base + 1)\n"},
		{"from_ms_range_after_output", "print(\"before\")\nlet d = duration.from-milliseconds(9223372036855)\nprint(\"after\")\n"},
		{"from_ms_boundary_max", "print(duration.to-string(duration.from-milliseconds(9223372036854)))\n"},
		{"from_ms_boundary_min", "print(duration.to-string(duration.from-milliseconds(-9223372036854)))\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			diffCase(t, "temporal_"+tc.name, tc.source, "")
		})
	}
}

func TestNativeSleepZeroNegativeAndPositive(t *testing.T) {
	diffCase(t, "temporal_sleep_zero", `duration.sleep(duration.new(0)) try
duration.sleep(duration.new(-1)) try
duration.sleep(duration.from-milliseconds(-5)) try
let unit: Unit = duration.sleep(duration.from-milliseconds(0)) try
duration.sleep(duration.new(-5)) catch problem
    print("caught:" + error.code(problem))
word nap(ms: Int) -> Unit
    duration.sleep(duration.from-milliseconds(ms)) try
nap(10) try
let snooze = duration.sleep _
snooze(duration.from-milliseconds(10)) try
flow duration.from-milliseconds(10)
    duration.sleep try
print("done")
`, "")
	// the elapsed lower bound: four short sleeps cannot finish in under
	// their sum, native or interpreted
	binary := compileAndBuild(t, "sleep_bounds", `duration.sleep(duration.from-milliseconds(25)) try
duration.sleep(duration.from-milliseconds(25)) try
print("done")
`)
	start := time.Now()
	out, stderr, code := runBinary(t, binary, "")
	elapsed := time.Since(start)
	if code != 0 || stderr != "" || out != "done\n" {
		t.Fatalf("run: code=%d stdout=%q stderr=%q", code, out, stderr)
	}
	if elapsed < 40*time.Millisecond || elapsed > 5*time.Second {
		t.Fatalf("two 25 ms sleeps took %v", elapsed)
	}
}

func TestNativeSIGINTInterruptsSleep(t *testing.T) {
	binary := compileAndBuild(t, "sleepsigint", `print("sleeping")
duration.sleep(duration.from-milliseconds(5000)) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.message(problem))
print("awake")
`)
	p := startNativeCancelProc(t, binary)
	waitForNativeOutput(t, p.out, "sleeping\n")
	start := time.Now()
	p.signal(os.Interrupt)
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("SIGINT took %v to interrupt the sleep", elapsed)
	}
	want := "sleeping\ncancelled\nduration.sleep\nduration.sleep was cancelled\nawake\n"
	if got := p.out.String(); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	if p.diag.String() != "" {
		t.Fatalf("stderr = %q", p.diag.String())
	}
}

func TestNativeSIGTERMInterruptsSleep(t *testing.T) {
	requireTermSignal(t)
	binary := compileAndBuild(t, "sleepsigterm", `duration.sleep(duration.from-milliseconds(5000)) catch problem
    print("caught:" + error.code(problem))
`)
	p := startNativeCancelProc(t, binary)
	// never signal before the entry installed its handler; 300 ms is far
	// inside the five second wait
	if p.stillRunning(300 * time.Millisecond) {
		p.signal(termSignal())
	}
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	if got, want := p.out.String(), "caught:cancelled\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestNativeSleepSecondTurnCancelledAgain(t *testing.T) {
	binary := compileAndBuild(t, "sleepturns", `print("sleeping")
let first = duration.sleep(duration.from-milliseconds(5000)) catch problem
    print("caught1:" + error.code(problem))
let second = duration.sleep(duration.from-milliseconds(5000)) catch problem
    print("caught2:" + error.code(problem))
print("done")
`)
	p := startNativeCancelProc(t, binary)
	waitForNativeOutput(t, p.out, "sleeping\n")
	p.signal(os.Interrupt)
	waitForNativeOutput(t, p.out, "caught1:cancelled\n")
	p.signal(os.Interrupt)
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	want := "sleeping\ncaught1:cancelled\ncaught2:cancelled\ndone\n"
	if got := p.out.String(); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestNativeSleepPendingSignalConsumedByZeroSleep(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "go")
	binary := compileAndBuild(t, "sleeppending", fmt.Sprintf(`let marker = %q
print("spin")
while not file.exists(marker)
    1 + 1
duration.sleep(duration.new(0)) catch problem
    print(error.code(problem))
    print(error.operation(problem))
duration.sleep(duration.from-milliseconds(5000)) catch problem
    print("awake:" + error.code(problem))
print("done")
`, marker))
	p := startNativeCancelProc(t, binary)
	waitForNativeOutput(t, p.out, "spin\n")
	p.signal(os.Interrupt)
	if !p.stillRunning(300 * time.Millisecond) {
		t.Fatalf("a signal outside a blocking word must stay pending, not exit\nstderr:\n%s", p.diag.String())
	}
	// the marker releases the loop; the zero sleep consumes the pending
	// signal, and with nothing pending the five second sleep would block —
	// so it is cancelled by a fresh signal once it is reached
	if err := os.WriteFile(marker, []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitForNativeOutput(t, p.out, "duration.sleep\n")
	p.signal(os.Interrupt)
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	want := "spin\ncancelled\nduration.sleep\nawake:cancelled\ndone\n"
	if got := p.out.String(); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestNativeUnhandledSleepCancellationExitsNonzero(t *testing.T) {
	binary := compileAndBuild(t, "sleepunhandled", `print("sleeping")
duration.sleep(duration.from-milliseconds(5000)) try
print("unreachable")
`)
	p := startNativeCancelProc(t, binary)
	waitForNativeOutput(t, p.out, "sleeping\n")
	p.signal(os.Interrupt)
	err := p.waitExit(5 * time.Second)
	if code := nativeExitCode(err); code != 1 {
		t.Fatalf("exit code = %d, want 1 (err=%v)\nstdout:\n%s\nstderr:\n%s", code, err, p.out.String(), p.diag.String())
	}
	stderr := p.diag.String()
	if !strings.Contains(stderr, "duration.sleep was cancelled") {
		t.Fatalf("stderr missing cancellation message:\n%s", stderr)
	}
	if !strings.Contains(stderr, "learn: https://desireco.github.io/zhex/errors.html#cancelled") {
		t.Fatalf("stderr missing learn URL:\n%s", stderr)
	}
	if strings.Contains(stderr, "goroutine ") || strings.Contains(stderr, "panic:") {
		t.Fatalf("raw Go panic leaked:\n%s", stderr)
	}
	if got, want := p.out.String(), "sleeping\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	// the diagnostic renders exactly as zhex run's, position included
	if !strings.HasPrefix(stderr, "sleepunhandled.zhex:2:1: duration.sleep was cancelled\n") {
		t.Fatalf("stderr first line = %q", strings.SplitN(stderr, "\n", 2)[0])
	}
}

func TestNativeSleepCancellationRunsDeferCleanup(t *testing.T) {
	t.Run("caught", func(t *testing.T) {
		binary := compileAndBuild(t, "sleepdefercaught", `print("sleeping")
word cleanup() -> Unit
    print("cleanup")

word run() -> Unit
    defer cleanup()
    duration.sleep(duration.from-milliseconds(5000)) catch problem
        print("caught " + error.code(problem))
    print("after")

run()
`)
		p := startNativeCancelProc(t, binary)
		waitForNativeOutput(t, p.out, "sleeping\n")
		p.signal(os.Interrupt)
		if err := p.waitExit(5 * time.Second); err != nil {
			t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
		}
		want := "sleeping\ncaught cancelled\nafter\ncleanup\n"
		if got := p.out.String(); got != want {
			t.Fatalf("stdout = %q, want %q", got, want)
		}
	})
	t.Run("propagated", func(t *testing.T) {
		binary := compileAndBuild(t, "sleepdeferprop", `word cleanup() -> Unit
    print("cleanup")

word run() -> Result<Int, Error>
    defer cleanup()
    duration.sleep(duration.from-milliseconds(5000)) try
    return ok(0)

let value = run() try
print(value)
`)
		p := startNativeCancelProc(t, binary)
		if p.stillRunning(300 * time.Millisecond) {
			p.signal(os.Interrupt)
		}
		err := p.waitExit(5 * time.Second)
		if nativeExitCode(err) != 1 {
			t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
		}
		if got, want := p.out.String(), "cleanup\n"; got != want {
			t.Fatalf("stdout = %q, want %q", got, want)
		}
		if !strings.Contains(p.diag.String(), "duration.sleep was cancelled") {
			t.Fatalf("stderr missing cancellation message:\n%s", p.diag.String())
		}
	})
	t.Run("console.exit from the catch keeps its status", func(t *testing.T) {
		binary := compileAndBuild(t, "sleepdeferexit", `print("sleeping")
word cleanup() -> Unit
    print("cleanup")

word run() -> Unit
    defer cleanup()
    duration.sleep(duration.from-milliseconds(5000)) catch problem
        console.exit(3)

run()
`)
		p := startNativeCancelProc(t, binary)
		waitForNativeOutput(t, p.out, "sleeping\n")
		p.signal(os.Interrupt)
		err := p.waitExit(5 * time.Second)
		if nativeExitCode(err) != 3 {
			t.Fatalf("exit = %v, want status 3\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
		}
		if got, want := p.out.String(), "sleeping\ncleanup\n"; got != want {
			t.Fatalf("stdout = %q, want %q", got, want)
		}
	})
}

// TestNativeSleepBinaryCarriesNoExtraDependencies pins the zero-cost shape:
// a sleeping program links the plain runtime (no time/tzdata, no regexp),
// exactly like a non-temporal one.
func TestNativeSleepBinaryCarriesNoExtraDependencies(t *testing.T) {
	requireGo(t)
	for _, tc := range []struct{ name, source string }{
		{"sleep", "duration.sleep(duration.from-milliseconds(1)) try\nprint(\"done\")\n"},
		{"from_ms", "print(duration.to-string(duration.from-milliseconds(250)))\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			binary := compileAndBuild(t, "deps_sleep_"+tc.name, tc.source)
			deps := nativeProgramDeps(t, binary)
			for _, forbidden := range []string{"regexp", "regexp/syntax", "time/tzdata"} {
				if deps[forbidden] {
					t.Errorf("%s binary depends on %s", tc.name, forbidden)
				}
			}
		})
	}
}
