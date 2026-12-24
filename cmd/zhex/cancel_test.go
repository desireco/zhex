package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type cancelProc struct {
	t        *testing.T
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	out      *syncBuffer
	diag     *syncBuffer
	waitDone chan struct{}
	waitErr  error
}

func startCancelProc(t *testing.T, args ...string) *cancelProc {
	t.Helper()
	cmd := exec.Command(zhexBinary(t), args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	p := &cancelProc{
		t:        t,
		cmd:      cmd,
		stdin:    stdin,
		out:      &syncBuffer{},
		diag:     &syncBuffer{},
		waitDone: make(chan struct{}),
	}
	cmd.Stdout = p.out
	cmd.Stderr = p.diag
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		p.waitErr = cmd.Wait()
		close(p.waitDone)
	}()
	t.Cleanup(func() {
		select {
		case <-p.waitDone:
		default:
			_ = p.cmd.Process.Kill()
			<-p.waitDone
		}
		_ = p.stdin.Close()
	})
	return p
}

func (p *cancelProc) signal(sig os.Signal) {
	p.t.Helper()
	if err := p.cmd.Process.Signal(sig); err != nil {
		p.t.Fatalf("signal %v: %v", sig, err)
	}
}

func (p *cancelProc) write(text string) {
	p.t.Helper()
	if _, err := io.WriteString(p.stdin, text); err != nil {
		p.t.Fatalf("write stdin: %v", err)
	}
}

func (p *cancelProc) waitExit(timeout time.Duration) error {
	p.t.Helper()
	select {
	case <-p.waitDone:
		return p.waitErr
	case <-time.After(timeout):
		p.t.Fatalf("process did not exit within %v\nstdout:\n%s\nstderr:\n%s", timeout, p.out.String(), p.diag.String())
		return nil
	}
}

func (p *cancelProc) stillRunning(d time.Duration) bool {
	select {
	case <-p.waitDone:
		return false
	case <-time.After(d):
		return true
	}
}

func waitForProcOutput(t *testing.T, buf *syncBuffer, want string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(buf.String(), want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %q in output:\n%s", want, buf.String())
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	return -2
}

const caughtReadLine = `let line = read-line("wait> ") catch e
    print(error.code(e))
    print(error.operation(e))
    print(error.message(e))
    ""
print("done")
`

func TestRunSIGINTInterruptsReadLine(t *testing.T) {
	dir := t.TempDir()
	file := writeZhex(t, dir, "wait.zhex", caughtReadLine)
	p := startCancelProc(t, "run", file)
	waitForProcOutput(t, p.out, "wait> ")
	p.signal(os.Interrupt)
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	want := "wait> cancelled\nread-line\nread-line was cancelled\ndone\n"
	if got := p.out.String(); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	if p.diag.String() != "" {
		t.Fatalf("stderr = %q", p.diag.String())
	}
}

func TestRunSIGTERMInterruptsReadLine(t *testing.T) {
	requireTermSignal(t)
	dir := t.TempDir()
	file := writeZhex(t, dir, "wait.zhex", caughtReadLine)
	p := startCancelProc(t, "run", file)
	waitForProcOutput(t, p.out, "wait> ")
	p.signal(termSignal())
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	want := "wait> cancelled\nread-line\nread-line was cancelled\ndone\n"
	if got := p.out.String(); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestRunSecondTurnReadLineCancelledAgain(t *testing.T) {
	dir := t.TempDir()
	file := writeZhex(t, dir, "turns.zhex", `let first = read-line("first> ") catch e
    print("caught1:" + error.code(e))
    ""
let second = read-line("second> ") catch e
    print("caught2:" + error.code(e))
    ""
print("done")
`)
	p := startCancelProc(t, "run", file)
	waitForProcOutput(t, p.out, "first> ")
	p.signal(os.Interrupt)
	waitForProcOutput(t, p.out, "caught1:cancelled")
	waitForProcOutput(t, p.out, "second> ")
	p.signal(os.Interrupt)
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	want := "first> caught1:cancelled\nsecond> caught2:cancelled\ndone\n"
	if got := p.out.String(); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestRunSecondSignalWhilePendingForceExits(t *testing.T) {
	requireForceExitSignal(t)
	for _, sig := range []os.Signal{os.Interrupt, termSignal()} {
		t.Run(sig.String(), func(t *testing.T) {
			dir := t.TempDir()
			file := writeZhex(t, dir, "spin.zhex", `print("spin")
while true
    1 + 1
`)
			p := startCancelProc(t, "run", file)
			waitForProcOutput(t, p.out, "spin\n")
			p.signal(sig)
			if !p.stillRunning(300 * time.Millisecond) {
				t.Fatalf("first signal exited the process; it should only mark cancellation pending\nstderr:\n%s", p.diag.String())
			}
			p.signal(sig)
			err := p.waitExit(5 * time.Second)
			if err == nil {
				t.Fatal("second signal while pending must terminate the process")
			}
			requireSignaledWith(t, err, sig)
		})
	}
}

func TestRunSignalOutsideBlockingReadStaysPending(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "go")
	file := writeZhex(t, dir, "pending.zhex", fmt.Sprintf(`let marker = %q
print("spin")
while not file.exists(marker)
    1 + 1
let line = read-line("") catch e
    print(error.code(e))
    ""
print("done")
`, marker))
	p := startCancelProc(t, "run", file)
	waitForProcOutput(t, p.out, "spin\n")
	p.signal(os.Interrupt)
	if !p.stillRunning(300 * time.Millisecond) {
		t.Fatalf("signal outside a blocking call must stay pending, not exit\nstderr:\n%s", p.diag.String())
	}
	if err := os.WriteFile(marker, []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	if got, want := p.out.String(), "spin\ncancelled\ndone\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestRunUnhandledCancellationExitsNonzero(t *testing.T) {
	dir := t.TempDir()
	file := writeZhex(t, dir, "unhandled.zhex", "let line = read-line(\"wait> \") try\nprint(line)\n")
	p := startCancelProc(t, "run", file)
	waitForProcOutput(t, p.out, "wait> ")
	p.signal(os.Interrupt)
	err := p.waitExit(5 * time.Second)
	if code := exitCode(err); code != 1 {
		t.Fatalf("exit code = %d, want 1 (err=%v)\nstdout:\n%s\nstderr:\n%s", code, err, p.out.String(), p.diag.String())
	}
	stderr := p.diag.String()
	if !strings.Contains(stderr, "read-line was cancelled") {
		t.Fatalf("stderr missing cancellation message:\n%s", stderr)
	}
	if !strings.Contains(stderr, "learn: https://desireco.github.io/zhex/errors.html#cancelled") {
		t.Fatalf("stderr missing learn URL:\n%s", stderr)
	}
	if strings.Contains(stderr, "goroutine ") || strings.Contains(stderr, "panic:") {
		t.Fatalf("raw Go panic leaked:\n%s", stderr)
	}
}

func TestRunUnhandledCancellationReportsJSON(t *testing.T) {
	dir := t.TempDir()
	file := writeZhex(t, dir, "unhandled.zhex", "let line = read-line(\"wait> \") try\nprint(line)\n")
	p := startCancelProc(t, "run", "--report=json", file)
	waitForProcOutput(t, p.out, "wait> ")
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
		Code    string `json:"code"`
		Message string `json:"message"`
		URL     string `json:"url"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &report); err != nil {
		t.Fatalf("report JSON: %v\n%s", err, lines[0])
	}
	if report.Code != "cancelled" || report.Message != "read-line was cancelled" || report.URL != "https://desireco.github.io/zhex/errors.html#cancelled" {
		t.Fatalf("report = %+v", report)
	}
}

func TestReplSIGINTCancelsBlockedReadLineAndSurvives(t *testing.T) {
	p := startCancelProc(t, "repl")
	waitForProcOutput(t, p.out, "zhex> ")
	p.write("let x = read-line(\"wait> \") catch e\n    print(\"caught:\" + error.code(e))\n    \"\"\n\n")
	waitForProcOutput(t, p.out, "wait> ")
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
}

func TestReplUncaughtCancellationKeepsSessionAlive(t *testing.T) {
	p := startCancelProc(t, "repl")
	waitForProcOutput(t, p.out, "zhex> ")
	p.write("read-line(\"wait> \") try\n")
	waitForProcOutput(t, p.out, "wait> ")
	p.signal(os.Interrupt)
	waitForProcOutput(t, p.diag, "read-line was cancelled")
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

func TestReplSecondSignalWhilePendingForceExits(t *testing.T) {
	requireForceExitSignal(t)
	p := startCancelProc(t, "repl")
	waitForProcOutput(t, p.out, "zhex> ")
	// The looping entry prints the marker itself: a signal between two entries
	// is cleared at the boundary.
	p.write("word spin() -> Unit\n    print(\"spin\")\n    while true\n        1 + 1\n\nspin()\n")
	waitForProcOutput(t, p.out, "spin\n")
	p.signal(os.Interrupt)
	if !p.stillRunning(300 * time.Millisecond) {
		t.Fatalf("first signal exited the REPL; it should only mark cancellation pending\nstderr:\n%s", p.diag.String())
	}
	p.signal(os.Interrupt)
	err := p.waitExit(5 * time.Second)
	if err == nil || exitCode(err) == 0 {
		t.Fatalf("second signal while pending must force-exit, got %v", err)
	}
	requireSignaledWith(t, err, os.Interrupt)
}

func TestErrorsCommandCancelled(t *testing.T) {
	var out, diag strings.Builder
	code := run([]string{"errors", "cancelled"}, strings.NewReader(""), &out, &diag)
	if code != 0 || diag.String() != "" {
		t.Fatalf("code=%d stderr=%q", code, diag.String())
	}
	text := out.String()
	for _, want := range []string{"cancelled", "SIGINT", "SIGTERM", "catch", "https://desireco.github.io/zhex/errors.html#cancelled"} {
		if !strings.Contains(text, want) {
			t.Errorf("zhex errors cancelled missing %q:\n%s", want, text)
		}
	}
	var jsonOut, jsonDiag strings.Builder
	if code := run([]string{"errors", "--json"}, strings.NewReader(""), &jsonOut, &jsonDiag); code != 0 {
		t.Fatalf("errors --json code=%d stderr=%q", code, jsonDiag.String())
	}
	var rows []struct {
		Code string `json:"code"`
		URL  string `json:"url"`
	}
	if err := json.Unmarshal([]byte(jsonOut.String()), &rows); err != nil {
		t.Fatalf("errors --json: %v", err)
	}
	found := false
	for _, row := range rows {
		if row.Code == "cancelled" && row.URL == "https://desireco.github.io/zhex/errors.html#cancelled" {
			found = true
		}
	}
	if !found {
		t.Fatal("errors --json missing cancelled row with learn URL")
	}
}

func TestReplPendingCancellationClearedAtEntryBoundary(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "go")
	p := startCancelProc(t, "repl")
	waitForProcOutput(t, p.out, "zhex> ")
	p.write("let x = read-line(\"wait> \") catch e\n    print(\"caught:\" + error.code(e))\n    \"\"\n\n")
	waitForProcOutput(t, p.out, "wait> ")
	p.signal(os.Interrupt)
	waitForProcOutput(t, p.out, "caught:cancelled")
	p.write(fmt.Sprintf("let marker = %q\nprint(\"spin\")\nwhile not file.exists(marker)\n    1 + 1\nprint(\"done\")\n\n", marker))
	waitForProcOutput(t, p.out, "spin\n")
	// Signal during the pure loop: cancellation stays pending as the entry
	// finishes, and the REPL entry boundary must clear it.
	p.signal(os.Interrupt)
	time.Sleep(200 * time.Millisecond)
	if err := os.WriteFile(marker, []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitForProcOutput(t, p.out, "done\n")
	// Wait for the prompt that follows "done\n" (earlier prompts are already in p.out).
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		out := p.out.String()
		if _, after, ok := strings.Cut(out, "done\n"); ok && strings.Contains(after, "zhex> ") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, after, ok := strings.Cut(p.out.String(), "done\n"); !ok || !strings.Contains(after, "zhex> ") {
		t.Fatalf("timed out waiting for prompt after done\nstdout:\n%s", p.out.String())
	}
	p.write("let next = read-line(\"next> \") try\n")
	waitForProcOutput(t, p.out, "next> ")
	p.write("hello\n")
	time.Sleep(100 * time.Millisecond)
	p.write("print(next)\n")
	waitForProcOutput(t, p.out, "hello")
	p.write("bye()\n")
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("REPL exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
}

func TestLegacyTestChildDoesNotInstallSignalHandlers(t *testing.T) {
	requireTermSignal(t)
	dir := t.TempDir()
	file := writeZhex(t, dir, "legacy.test.zhex", caughtReadLine)
	cmd := exec.Command(zhexBinary(t), "run", file)
	cmd.Env = append(os.Environ(), "ZHEX_INTERNAL_LEGACY_TEST=1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	out := &syncBuffer{}
	cmd.Stdout = out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitForProcOutput(t, out, "wait> ")
	if err := cmd.Process.Signal(termSignal()); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("legacy test child exited 0 after SIGTERM; signal handler should not be installed")
		}
		requireSignaledWith(t, err, termSignal())
		if strings.Contains(out.String(), "cancelled") {
			t.Fatalf("legacy test child caught cancellation instead of exiting on signal:\n%s", out.String())
		}
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("legacy test child ignored SIGTERM")
	}
}
