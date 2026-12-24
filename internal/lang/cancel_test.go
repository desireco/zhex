package lang

import (
	"encoding/json"
	"io"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"zhex/internal/zhexrt"
)

func waitForOutput(t *testing.T, out *safeBuffer, want string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(out.String(), want) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for output %q in %q", want, out.String())
}

func waitRun(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for run")
		return nil
	}
}

func startCancellableRun(t *testing.T, source string, input io.Reader, cancel *zhexrt.Cancel, opts RunOptions) (*safeBuffer, chan error) {
	t.Helper()
	out := &safeBuffer{}
	opts.Cancel = cancel
	done := make(chan error, 1)
	go func() {
		done <- RunWithModulesOptions("cancel.zhex", source, input, out, opts, nil)
	}()
	return out, done
}

func TestReadLineCancelledErrorShape(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	defer pr.Close()
	cancel := zhexrt.NewCancel()
	source := `let line = read-line("prompt> ") catch e
    print(error.code(e))
    print(error.operation(e))
    print(error.message(e))
    ""
print("caught:" + line)
`
	out, done := startCancellableRun(t, source, pr, cancel, RunOptions{})
	waitForOutput(t, out, "prompt> ")
	cancel.Signal()
	if err := waitRun(t, done); err != nil {
		t.Fatal(err)
	}
	want := "prompt> cancelled\nread-line\nread-line was cancelled\ncaught:\n"
	if got := out.String(); got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}

	// The same error shape reaches the report envelope when unhandled.
	cancel2 := zhexrt.NewCancel()
	cancel2.Signal()
	var reportOut safeBuffer
	err := RunWithModulesOptions("cancel.zhex", "let line = read-line(\"\") try\n", strings.NewReader(""), &reportOut, RunOptions{Cancel: cancel2}, nil)
	if err == nil {
		t.Fatal("expected unhandled cancellation diagnostic")
	}
	report, ok := Report(err)
	if !ok {
		t.Fatalf("Report failed for %v", err)
	}
	var parsed struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		URL     string `json:"url"`
	}
	if jsonErr := json.Unmarshal([]byte(report), &parsed); jsonErr != nil {
		t.Fatal(jsonErr)
	}
	if parsed.Code != "cancelled" || parsed.Message != "read-line was cancelled" || parsed.URL != "https://desireco.github.io/zhex/errors.html#cancelled" {
		t.Fatalf("report = %s", report)
	}
	if !strings.HasSuffix(err.Error(), "learn: https://desireco.github.io/zhex/errors.html#cancelled") {
		t.Fatalf("rendered error missing learn line: %q", err.Error())
	}
}

func TestReadLineCancellationResetsForSecondTurn(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	defer pr.Close()
	cancel := zhexrt.NewCancel()
	source := `let first = read-line("first> ") catch e
    print("caught1:" + error.code(e))
    ""
let second = read-line("second> ") catch e
    print("caught2:" + error.code(e))
    ""
print("done")
`
	out, done := startCancellableRun(t, source, pr, cancel, RunOptions{})
	waitForOutput(t, out, "first> ")
	cancel.Signal()
	waitForOutput(t, out, "caught1:cancelled")
	waitForOutput(t, out, "second> ")
	cancel.Signal()
	if err := waitRun(t, done); err != nil {
		t.Fatal(err)
	}
	want := "first> caught1:cancelled\nsecond> caught2:cancelled\ndone\n"
	if got := out.String(); got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestReadLinePendingSignalBeforeCallConsumesWithoutReading(t *testing.T) {
	cancel := zhexrt.NewCancel()
	cancel.Signal()
	source := `let first = read-line("first> ") catch e
    print(error.code(e))
    ""
let second = read-line("") try
print(second)
`
	var out safeBuffer
	err := RunWithModulesOptions("cancel.zhex", source, strings.NewReader("supplied\n"), &out, RunOptions{Cancel: cancel}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "cancelled\nsupplied\n"; got != want {
		t.Fatalf("output = %q, want %q (pending must consume before prompt/read)", got, want)
	}
	if cancel.Pending() {
		t.Fatal("pending flag must be reset after consumption")
	}
}

func TestReadLineCancellationCatchContinuesAndReadsNextLine(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	defer pr.Close()
	cancel := zhexrt.NewCancel()
	source := `let first = read-line("first> ") catch e
    "caught:" + error.code(e)
let second = read-line("next> ") try
print(first)
print(second)
`
	out, done := startCancellableRun(t, source, pr, cancel, RunOptions{})
	waitForOutput(t, out, "first> ")
	cancel.Signal()
	waitForOutput(t, out, "next> ")
	if _, err := io.WriteString(pw, "hello\n"); err != nil {
		t.Fatal(err)
	}
	if err := waitRun(t, done); err != nil {
		t.Fatal(err)
	}
	want := "first> next> caught:cancelled\nhello\n"
	if got := out.String(); got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestReadLineUnhandledCancellationDiagnostic(t *testing.T) {
	cancel := zhexrt.NewCancel()
	cancel.Signal()
	var out safeBuffer
	err := RunWithModulesOptions("cancel.zhex", "let line = read-line(\"\") try\nprint(line)\n", strings.NewReader(""), &out, RunOptions{Cancel: cancel}, nil)
	if err == nil {
		t.Fatal("expected unhandled cancellation")
	}
	d, ok := err.(*diagnostic)
	if !ok {
		t.Fatalf("error type %T: %v", err, err)
	}
	if string(d.code) != "cancelled" || d.operation != "read-line" || d.message != "read-line was cancelled" {
		t.Fatalf("diagnostic = %+v", d)
	}
	if !strings.Contains(err.Error(), "read-line was cancelled") {
		t.Fatalf("rendered error %q", err.Error())
	}
	report, ok := Report(err)
	if !ok {
		t.Fatal("Report failed")
	}
	var parsed struct {
		Code string `json:"code"`
		URL  string `json:"url"`
	}
	if jsonErr := json.Unmarshal([]byte(report), &parsed); jsonErr != nil {
		t.Fatal(jsonErr)
	}
	if parsed.Code != "cancelled" || parsed.URL != "https://desireco.github.io/zhex/errors.html#cancelled" {
		t.Fatalf("report = %s", report)
	}
}

func TestReadLineWithoutCancelUnchanged(t *testing.T) {
	t.Run("lines and EOF", func(t *testing.T) {
		source := `let first = read-line("") try
let second = read-line("") try
let third = read-line("") try
let fourth = read-line("") catch e
    error.detail(e, "reason")
print(first)
print(second)
print(third)
print(fourth)
`
		var out safeBuffer
		if err := RunWithModulesOptions("plain.zhex", source, strings.NewReader("a\r\nb\npartial"), &out, RunOptions{}, nil); err != nil {
			t.Fatal(err)
		}
		if got, want := out.String(), "a\nb\npartial\nend-of-file\n"; got != want {
			t.Fatalf("output = %q, want %q", got, want)
		}
	})
	t.Run("invalid UTF-8", func(t *testing.T) {
		source := `let line = read-line("") catch e
    print(error.code(e))
    ""
`
		var out safeBuffer
		if err := RunWithModulesOptions("utf8.zhex", source, strings.NewReader("\xff\n"), &out, RunOptions{}, nil); err != nil {
			t.Fatal(err)
		}
		if got, want := out.String(), "console-utf8\n"; got != want {
			t.Fatalf("output = %q, want %q", got, want)
		}
	})
	t.Run("read failure", func(t *testing.T) {
		source := `let line = read-line("") catch e
    print(error.detail(e, "reason"))
    ""
`
		var out safeBuffer
		if err := RunWithModulesOptions("fail.zhex", source, failingReader{}, &out, RunOptions{}, nil); err != nil {
			t.Fatal(err)
		}
		if got, want := out.String(), "read-failed\n"; got != want {
			t.Fatalf("output = %q, want %q", got, want)
		}
	})
}

func TestReadLineCancellationEndsHeartbeatWait(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	defer pr.Close()
	cancel := zhexrt.NewCancel()
	var hb safeBuffer
	source := `let line = read-line("wait> ") catch e
    print(error.code(e))
    ""
`
	out, done := startCancellableRun(t, source, pr, cancel, RunOptions{
		Heartbeat:         &hb,
		HeartbeatInterval: 10 * time.Millisecond,
	})
	waitForOutput(t, out, "wait> ")
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(hb.String(), "waiting on read-line") {
		time.Sleep(5 * time.Millisecond)
	}
	if !strings.Contains(hb.String(), "waiting on read-line") {
		t.Fatalf("heartbeat did not report waiting: %q", hb.String())
	}
	cancel.Signal()
	if err := waitRun(t, done); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "wait> cancelled\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestSessionCancellationMultiTurn(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	defer pr.Close()
	var out safeBuffer
	s := NewSession(pr, &out, nil, nil)
	cancel := zhexrt.NewCancel()
	s.SetCancel(cancel)
	entry := func(prompt string) string {
		return `let line = read-line("` + prompt + `") catch e
    print(error.code(e))
    ""
`
	}
	for i, prompt := range []string{"one> ", "two> "} {
		done := make(chan error, 1)
		go func() { _, err := s.Enter(entry(prompt)); done <- err }()
		waitForOutput(t, &out, prompt)
		cancel.Signal()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("entry %d: %v", i+1, err)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("entry %d timed out", i+1)
		}
	}
	if got, want := out.String(), "one> cancelled\ntwo> cancelled\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestSessionUncaughtCancellationKeepsSessionAlive(t *testing.T) {
	var out safeBuffer
	s := NewSession(strings.NewReader(""), &out, nil, nil)
	cancel := zhexrt.NewCancel()
	s.SetCancel(cancel)
	cancel.Signal()
	if _, err := s.Enter("let line = read-line(\"\") try\n"); err == nil {
		t.Fatal("expected unhandled cancellation diagnostic")
	} else if d, ok := err.(*diagnostic); !ok || string(d.code) != "cancelled" || d.operation != "read-line" {
		t.Fatalf("diagnostic = %v", err)
	}
	echo, err := s.Enter("1 + 1")
	if err != nil || echo != "2" {
		t.Fatalf("session did not survive: echo=%q err=%v", echo, err)
	}
}

func TestSessionReadLineThroughPumpPreservesInput(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	defer pr.Close()
	var out safeBuffer
	s := NewSession(pr, &out, nil, nil)
	cancel := zhexrt.NewCancel()
	s.SetCancel(cancel)
	done := make(chan error, 1)
	go func() {
		_, err := s.Enter("let line = read-line(\"prog> \") catch e\n    error.code(e)\n")
		done <- err
	}()
	waitForOutput(t, &out, "prog> ")
	cancel.Signal()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled entry timed out")
	}
	if _, err := io.WriteString(pw, "entry-line\n"); err != nil {
		t.Fatal(err)
	}
	line, err := s.ReadLine()
	if err != nil {
		t.Fatal(err)
	}
	if line != "entry-line\n" {
		t.Fatalf("prompt read = %q, want retained input line", line)
	}
	writeDone := make(chan error, 1)
	go func() {
		_, err := io.WriteString(pw, "program-line\n")
		writeDone <- err
	}()
	echo, err := s.Enter("let next = read-line(\"\") try\nprint(next)\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := <-writeDone; err != nil {
		t.Fatal(err)
	}
	_ = echo
	if !strings.HasSuffix(out.String(), "program-line\n") {
		t.Fatalf("output = %q, want program-line", out.String())
	}
}

func TestReadLineCancellationRunsDeferCleanup(t *testing.T) {
	t.Run("caught", func(t *testing.T) {
		cancel := zhexrt.NewCancel()
		cancel.Signal()
		source := `word cleanup(label: String) -> Unit
    print("cleanup " + label)

word run() -> Unit
    defer cleanup("word")
    let line = read-line("") catch e
        print("caught " + error.code(e))
        ""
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
    let line = read-line("") try
    return ok(0)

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
}

func TestCancelledCodeIsCatalogedAndReported(t *testing.T) {
	found := false
	for _, code := range DiagnosticCodes() {
		if code == "cancelled" {
			found = true
		}
	}
	if !found {
		t.Fatal("DiagnosticCodes must include cancelled")
	}
	prose := ""
	for _, entry := range CatalogEntries() {
		if entry.Code == "cancelled" {
			prose = entry.Text
		}
	}
	if prose == "" {
		t.Fatal("CatalogEntries must have a cancelled entry")
	}
	for _, want := range []string{"operation", "SIGINT", "SIGTERM", "catch", "second signal", "browser", "WASI"} {
		if !strings.Contains(prose, want) {
			t.Errorf("cancelled catalog prose missing %q: %s", want, prose)
		}
	}
	cancel := zhexrt.NewCancel()
	cancel.Signal()
	var out safeBuffer
	err := RunWithModulesOptions("cancel.zhex", "let line = read-line(\"\") try\n", strings.NewReader(""), &out, RunOptions{Cancel: cancel}, nil)
	if err == nil {
		t.Fatal("expected unhandled cancellation")
	}
	report, ok := Report(err)
	if !ok {
		t.Fatal("Report failed")
	}
	var parsed struct {
		Code string `json:"code"`
		URL  string `json:"url"`
	}
	if jsonErr := json.Unmarshal([]byte(report), &parsed); jsonErr != nil {
		t.Fatal(jsonErr)
	}
	if parsed.Code != "cancelled" || parsed.URL != "https://desireco.github.io/zhex/errors.html#cancelled" {
		t.Fatalf("report = %s", report)
	}
	if !strings.Contains(err.Error(), "learn: https://desireco.github.io/zhex/errors.html#cancelled") {
		t.Fatalf("rendered error missing learn line: %q", err.Error())
	}
}

func TestSessionSetCancelNilKeepsPumpAsSoleReader(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	defer pr.Close()
	var out safeBuffer
	s := NewSession(pr, &out, nil, nil)
	cancel := zhexrt.NewCancel()
	s.SetCancel(cancel)
	done := make(chan error, 1)
	go func() {
		_, err := s.Enter("let line = read-line(\"prog> \") catch e\n    error.code(e)\n")
		done <- err
	}()
	waitForOutput(t, &out, "prog> ")
	cancel.Signal()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled entry timed out")
	}
	// Turning cancellation off must keep the existing pump as the sole
	// reader: the abandoned read completes into the pending slot and the next
	// entry receives that line instead of racing a direct reader.
	s.SetCancel(nil)
	if _, err := io.WriteString(pw, "after-nil\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enter("let next = read-line(\"\") try\nprint(next)\n"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), "after-nil\n") {
		t.Fatalf("output = %q, want retained line after SetCancel(nil)", out.String())
	}
	s.Close()
}

func TestRunWithOptionsClosesLinePumpWorker(t *testing.T) {
	// Warm up package-level runtime state before measuring.
	var warm safeBuffer
	if err := RunWithModulesOptions("warm.zhex", "let x = read-line(\"\") try\nprint(x)\n", strings.NewReader("w\n"), &warm, RunOptions{Cancel: zhexrt.NewCancel()}, nil); err != nil {
		t.Fatal(err)
	}
	baseline := goruntime.NumGoroutine()
	for i := 0; i < 30; i++ {
		cancel := zhexrt.NewCancel()
		var out safeBuffer
		if err := RunWithModulesOptions("leak.zhex", "let x = read-line(\"\") try\nprint(x)\n", strings.NewReader("x\n"), &out, RunOptions{Cancel: cancel}, nil); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) && goruntime.NumGoroutine() > baseline+5 {
		time.Sleep(10 * time.Millisecond)
	}
	if got := goruntime.NumGoroutine(); got > baseline+5 {
		t.Fatalf("goroutines grew from %d to %d across 30 cancelled runs; line pump workers leaked", baseline, got)
	}
}
