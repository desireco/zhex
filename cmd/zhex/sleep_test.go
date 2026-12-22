package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The CLI and REPL signal lifecycle over duration.sleep (#334), on the
// #337 harness: the first SIGINT/SIGTERM wakes the sleep with the canceled
// Result, a caught cancellation keeps the run going, a pending signal is
// consumed before a zero sleep's early return, and an unhandled one exits 1.

const caughtSleep = `print("sleeping")
duration.sleep(duration.from-milliseconds(5000)) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.message(problem))
print("awake")
`

func TestRunSIGINTInterruptsDurationSleep(t *testing.T) {
	dir := t.TempDir()
	file := writeZhex(t, dir, "nap.zhex", caughtSleep)
	p := startCancelProc(t, "run", file)
	waitForProcOutput(t, p.out, "sleeping\n")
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

func TestRunSIGTERMInterruptsDurationSleep(t *testing.T) {
	requireTermSignal(t)
	dir := t.TempDir()
	file := writeZhex(t, dir, "nap.zhex", caughtSleep)
	p := startCancelProc(t, "run", file)
	waitForProcOutput(t, p.out, "sleeping\n")
	p.signal(termSignal())
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	want := "sleeping\ncancelled\nduration.sleep\nduration.sleep was cancelled\nawake\n"
	if got := p.out.String(); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestRunDurationSleepSecondTurnCancelledAgain(t *testing.T) {
	dir := t.TempDir()
	file := writeZhex(t, dir, "turns.zhex", `print("sleeping")
let first = duration.sleep(duration.from-milliseconds(5000)) catch problem
    print("caught1:" + error.code(problem))
let second = duration.sleep(duration.from-milliseconds(5000)) catch problem
    print("caught2:" + error.code(problem))
print("done")
`)
	p := startCancelProc(t, "run", file)
	// never signal before the process installed its handler: the marker
	// line proves the run reached the first sleep
	waitForProcOutput(t, p.out, "sleeping\n")
	p.signal(os.Interrupt)
	waitForProcOutput(t, p.out, "caught1:cancelled\n")
	// the first cancellation was consumed; a fresh signal wakes the second sleep
	p.signal(os.Interrupt)
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	want := "sleeping\ncaught1:cancelled\ncaught2:cancelled\ndone\n"
	if got := p.out.String(); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	if p.diag.String() != "" {
		t.Fatalf("stderr = %q", p.diag.String())
	}
}

func TestRunPendingSignalConsumedByZeroSleep(t *testing.T) {
	for _, tc := range []struct{ name, sleep string }{
		{"zero", "duration.sleep(duration.new(0)) catch problem"},
		{"negative", "duration.sleep(duration.from-milliseconds(-1)) catch problem"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			marker := filepath.Join(dir, "go")
			file := writeZhex(t, dir, "pending.zhex", fmt.Sprintf(`let marker = %q
print("spin")
while not file.exists(marker)
    1 + 1
%s
    print(error.code(problem))
    print(error.operation(problem))
print("done")
`, marker, tc.sleep))
			p := startCancelProc(t, "run", file)
			waitForProcOutput(t, p.out, "spin\n")
			// the signal lands in the pure loop and stays pending
			p.signal(os.Interrupt)
			if !p.stillRunning(300 * time.Millisecond) {
				t.Fatalf("a signal outside a blocking word must stay pending, not exit\nstderr:\n%s", p.diag.String())
			}
			if err := os.WriteFile(marker, []byte("go"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := p.waitExit(5 * time.Second); err != nil {
				t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
			}
			if got, want := p.out.String(), "spin\ncancelled\nduration.sleep\ndone\n"; got != want {
				t.Fatalf("stdout = %q, want %q", got, want)
			}
		})
	}
}

func TestRunUnhandledSleepCancellationExitsNonzero(t *testing.T) {
	dir := t.TempDir()
	file := writeZhex(t, dir, "unhandled.zhex", "print(\"sleeping\")\nduration.sleep(duration.from-milliseconds(5000)) try\nprint(\"unreachable\")\n")
	p := startCancelProc(t, "run", file)
	waitForProcOutput(t, p.out, "sleeping\n")
	p.signal(os.Interrupt)
	err := p.waitExit(5 * time.Second)
	if code := exitCode(err); code != 1 {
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
}

func TestRunUnhandledSleepCancellationReportsJSON(t *testing.T) {
	dir := t.TempDir()
	file := writeZhex(t, dir, "unhandled.zhex", "duration.sleep(duration.from-milliseconds(5000)) try\n")
	p := startCancelProc(t, "run", "--report=json", file)
	// nothing prints before the sleep; give the process a moment to reach it,
	// where the signal wakes it (a signal landing earlier would be consumed
	// as pending — the same diagnostic either way)
	time.Sleep(300 * time.Millisecond)
	p.signal(os.Interrupt)
	err := p.waitExit(5 * time.Second)
	if code := exitCode(err); code != 1 {
		t.Fatalf("exit code = %d, want 1 (err=%v)", code, err)
	}
	lines := strings.Split(strings.TrimSpace(p.diag.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected one JSON report line, got %d:\n%s", len(lines), p.diag.String())
	}
	var report struct {
		Code     string `json:"code"`
		Message  string `json:"message"`
		URL      string `json:"url"`
		Line     int    `json:"line"`
		Column   int    `json:"column"`
		File     string `json:"file"`
		Severity string `json:"severity"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &report); err != nil {
		t.Fatalf("report JSON: %v\n%s", err, lines[0])
	}
	if report.Code != "cancelled" || report.Message != "duration.sleep was cancelled" || report.URL != "https://desireco.github.io/zhex/errors.html#cancelled" {
		t.Fatalf("report = %+v", report)
	}
	if report.Line != 1 || report.Column != 1 || !strings.HasSuffix(report.File, "unhandled.zhex") {
		t.Fatalf("report position = %s:%d:%d", report.File, report.Line, report.Column)
	}
}

func TestRunSecondSignalAfterCaughtSleepIsAFreshCancellation(t *testing.T) {
	requireForceExitSignal(t)
	// The first signal wakes the sleep and is consumed by the catch, so the
	// next signal is a fresh first cancellation, not a force-exit: it stays
	// pending through the pure loop until the second sleep consumes it.
	dir := t.TempDir()
	marker := filepath.Join(dir, "go")
	file := writeZhex(t, dir, "turns.zhex", fmt.Sprintf(`print("sleeping")
duration.sleep(duration.from-milliseconds(5000)) catch problem
    print("caught1:" + error.code(problem))
let marker = %q
print("spin")
while not file.exists(marker)
    1 + 1
duration.sleep(duration.from-milliseconds(5000)) catch problem
    print("caught2:" + error.code(problem))
print("done")
`, marker))
	p := startCancelProc(t, "run", file)
	waitForProcOutput(t, p.out, "sleeping\n")
	p.signal(os.Interrupt)
	waitForProcOutput(t, p.out, "spin\n")
	p.signal(os.Interrupt)
	if !p.stillRunning(300 * time.Millisecond) {
		t.Fatalf("a signal after a consumed cancellation must stay pending, not force-exit\nstderr:\n%s", p.diag.String())
	}
	if err := os.WriteFile(marker, []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	if got, want := p.out.String(), "sleeping\ncaught1:cancelled\nspin\ncaught2:cancelled\ndone\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	if p.diag.String() != "" {
		t.Fatalf("stderr = %q", p.diag.String())
	}
}

func TestReplSIGINTCancelsSleepAndSurvives(t *testing.T) {
	p := startCancelProc(t, "repl")
	waitForProcOutput(t, p.out, "zhex> ")
	p.write("let x = duration.sleep(duration.from-milliseconds(5000)) catch problem\n    print(\"caught:\" + error.code(problem))\n\n")
	time.Sleep(300 * time.Millisecond)
	p.signal(os.Interrupt)
	waitForProcOutput(t, p.out, "caught:cancelled")
	if !p.stillRunning(100 * time.Millisecond) {
		t.Fatalf("REPL exited after cancellation:\nstdout:\n%s\nstderr:\n%s", p.out.String(), p.diag.String())
	}
	p.write("print(\"alive\")\n")
	waitForProcOutput(t, p.out, "alive")
	p.write("bye()\n")
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("REPL exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	if p.diag.String() != "" {
		t.Fatalf("stderr = %q", p.diag.String())
	}
}

func TestReplUncaughtSleepCancellationKeepsSessionAlive(t *testing.T) {
	p := startCancelProc(t, "repl")
	waitForProcOutput(t, p.out, "zhex> ")
	p.write("duration.sleep(duration.from-milliseconds(5000)) try\n")
	time.Sleep(300 * time.Millisecond)
	p.signal(os.Interrupt)
	waitForProcOutput(t, p.diag, "duration.sleep was cancelled")
	if !p.stillRunning(100 * time.Millisecond) {
		t.Fatalf("REPL exited after unhandled cancellation:\nstdout:\n%s\nstderr:\n%s", p.out.String(), p.diag.String())
	}
	p.write("print(\"alive\")\n")
	waitForProcOutput(t, p.out, "alive")
	p.write("bye()\n")
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("REPL exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
}

func TestRunSleepZeroWithoutSignalExitsZero(t *testing.T) {
	dir := t.TempDir()
	file := writeZhex(t, dir, "zero.zhex", `duration.sleep(duration.new(0)) try
duration.sleep(duration.from-milliseconds(-5)) try
print("done")
`)
	p := startCancelProc(t, "run", file)
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	if got, want := p.out.String(), "done\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	if p.diag.String() != "" {
		t.Fatalf("stderr = %q", p.diag.String())
	}
}

func TestRunSleepSurvivesLateSignalAfterElapsed(t *testing.T) {
	// A signal arriving after a short sleep elapsed stays pending for the
	// next sleep, which consumes it before its own early return.
	requireForceExitSignal(t)
	dir := t.TempDir()
	marker := filepath.Join(dir, "go")
	file := writeZhex(t, dir, "late.zhex", fmt.Sprintf(`let marker = %q
duration.sleep(duration.from-milliseconds(20)) try
print("slept")
while not file.exists(marker)
    1 + 1
duration.sleep(duration.new(0)) catch problem
    print("next:" + error.code(problem))
print("done")
`, marker))
	p := startCancelProc(t, "run", file)
	waitForProcOutput(t, p.out, "slept\n")
	p.signal(os.Interrupt)
	if !p.stillRunning(200 * time.Millisecond) {
		t.Fatalf("a signal outside a blocking word must stay pending\nstderr:\n%s", p.diag.String())
	}
	if err := os.WriteFile(marker, []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	if got, want := p.out.String(), "slept\nnext:cancelled\ndone\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}
