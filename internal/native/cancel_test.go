package native

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type nativeCancelProc struct {
	t        *testing.T
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	out      *nativeSyncBuffer
	diag     *nativeSyncBuffer
	waitDone chan struct{}
	waitErr  error
}

func startNativeCancelProc(t *testing.T, binary string) *nativeCancelProc {
	t.Helper()
	cmd := exec.Command(binary)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, diag := &nativeSyncBuffer{}, &nativeSyncBuffer{}
	p := &nativeCancelProc{
		t:        t,
		cmd:      cmd,
		stdin:    stdin,
		out:      out,
		diag:     diag,
		waitDone: make(chan struct{}),
	}
	cmd.Stdout = out
	cmd.Stderr = diag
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

type nativeSyncBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *nativeSyncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *nativeSyncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (p *nativeCancelProc) signal(sig os.Signal) {
	p.t.Helper()
	if err := p.cmd.Process.Signal(sig); err != nil {
		p.t.Fatalf("signal %v: %v", sig, err)
	}
}

func (p *nativeCancelProc) waitExit(timeout time.Duration) error {
	p.t.Helper()
	select {
	case <-p.waitDone:
		return p.waitErr
	case <-time.After(timeout):
		p.t.Fatalf("process did not exit within %v\nstdout:\n%s\nstderr:\n%s", timeout, p.out.String(), p.diag.String())
		return nil
	}
}

func (p *nativeCancelProc) stillRunning(d time.Duration) bool {
	select {
	case <-p.waitDone:
		return false
	case <-time.After(d):
		return true
	}
}

func waitForNativeOutput(t *testing.T, buf *nativeSyncBuffer, want string) {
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

func nativeExitCode(err error) int {
	if err == nil {
		return 0
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	return -2
}

const nativeCaughtReadLine = `let line = read-line("wait> ") catch e
    print("caught:" + error.code(e))
    ""
`

func TestNativeSIGINTInterruptsReadLine(t *testing.T) {
	binary := compileAndBuild(t, "cancelsigint", nativeCaughtReadLine)
	p := startNativeCancelProc(t, binary)
	waitForNativeOutput(t, p.out, "wait> ")
	p.signal(os.Interrupt)
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	if got, want := p.out.String(), "wait> caught:cancelled\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	if p.diag.String() != "" {
		t.Fatalf("stderr = %q", p.diag.String())
	}
}

func TestNativeSIGTERMInterruptsReadLine(t *testing.T) {
	requireTermSignal(t)
	binary := compileAndBuild(t, "cancelsigterm", nativeCaughtReadLine)
	p := startNativeCancelProc(t, binary)
	waitForNativeOutput(t, p.out, "wait> ")
	p.signal(termSignal())
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	if got, want := p.out.String(), "wait> caught:cancelled\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestNativeSecondTurnReadLineCancelledAgain(t *testing.T) {
	binary := compileAndBuild(t, "cancelturns", `let first = read-line("first> ") catch e
    print("caught1:" + error.code(e))
    ""
let second = read-line("second> ") catch e
    print("caught2:" + error.code(e))
    ""
print("done")
`)
	p := startNativeCancelProc(t, binary)
	waitForNativeOutput(t, p.out, "first> ")
	p.signal(os.Interrupt)
	waitForNativeOutput(t, p.out, "caught1:cancelled")
	waitForNativeOutput(t, p.out, "second> ")
	p.signal(os.Interrupt)
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	if got, want := p.out.String(), "first> caught1:cancelled\nsecond> caught2:cancelled\ndone\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestNativeSecondSignalWhilePendingForceExits(t *testing.T) {
	requireForceExitSignal(t)
	binary := compileAndBuild(t, "cancelspin", `print("spin")
while true
    1 + 1
`)
	for _, sig := range []os.Signal{os.Interrupt, termSignal()} {
		t.Run(sig.String(), func(t *testing.T) {
			p := startNativeCancelProc(t, binary)
			waitForNativeOutput(t, p.out, "spin\n")
			p.signal(sig)
			if !p.stillRunning(300 * time.Millisecond) {
				t.Fatalf("first signal exited the process; it should only mark cancellation pending\nstderr:\n%s", p.diag.String())
			}
			p.signal(sig)
			err := p.waitExit(5 * time.Second)
			if err == nil || nativeExitCode(err) == 0 {
				t.Fatalf("second signal while pending must force-exit, got %v", err)
			}
			requireSignaledWith(t, err, sig)
		})
	}
}

func TestNativeUnhandledCancellationExitsNonzero(t *testing.T) {
	binary := compileAndBuild(t, "cancelunhandled", "let line = read-line(\"wait> \") try\nprint(line)\n")
	p := startNativeCancelProc(t, binary)
	waitForNativeOutput(t, p.out, "wait> ")
	p.signal(os.Interrupt)
	err := p.waitExit(5 * time.Second)
	if code := nativeExitCode(err); code != 1 {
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

func TestNativeSignalOutsideBlockingReadStaysPending(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "go")
	binary := compileAndBuild(t, "cancelpending", fmt.Sprintf(`let marker = %q
print("spin")
while not file.exists(marker)
    1 + 1
let line = read-line("") catch e
    print(error.code(e))
    ""
print("done")
`, marker))
	p := startNativeCancelProc(t, binary)
	waitForNativeOutput(t, p.out, "spin\n")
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

func TestNativeReadLineNormalAndEOFWithCancellationInstalled(t *testing.T) {
	diffCase(t, "readline-normal", `let first = read-line("") try
let second = read-line("") try
let third = read-line("") try
let fourth = read-line("") catch e
    error.detail(e, "reason")
print(first)
print(second)
print(third)
print(fourth)
`, "a\r\nb\npartial")
}

func TestNativeCancelledErrorOperationAndMessage(t *testing.T) {
	binary := compileAndBuild(t, "cancelerror", `let line = read-line("wait> ") catch e
    print(error.code(e))
    print(error.operation(e))
    print(error.message(e))
    ""
print("done")
`)
	p := startNativeCancelProc(t, binary)
	waitForNativeOutput(t, p.out, "wait> ")
	p.signal(os.Interrupt)
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	want := "wait> cancelled\nread-line\nread-line was cancelled\ndone\n"
	if got := p.out.String(); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestNativeDeferRunsOnCancellation(t *testing.T) {
	t.Run("caught", func(t *testing.T) {
		binary := compileAndBuild(t, "canceldefercaught", `word cleanup() -> Unit
    print("cleanup")

word run() -> Unit
    defer cleanup()
    let line = read-line("wait> ") catch e
        print("caught " + error.code(e))
        ""
    print("after")

run()
`)
		p := startNativeCancelProc(t, binary)
		waitForNativeOutput(t, p.out, "wait> ")
		p.signal(os.Interrupt)
		if err := p.waitExit(5 * time.Second); err != nil {
			t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
		}
		want := "wait> caught cancelled\nafter\ncleanup\n"
		if got := p.out.String(); got != want {
			t.Fatalf("stdout = %q, want %q", got, want)
		}
	})
	t.Run("propagated", func(t *testing.T) {
		binary := compileAndBuild(t, "canceldeferprop", `word cleanup() -> Unit
    print("cleanup")

word run() -> Result<Int, Error>
    defer cleanup()
    let line = read-line("wait> ") try
    return ok(0)

let value = run() try
print(value)
`)
		p := startNativeCancelProc(t, binary)
		waitForNativeOutput(t, p.out, "wait> ")
		p.signal(os.Interrupt)
		err := p.waitExit(5 * time.Second)
		if nativeExitCode(err) != 1 {
			t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
		}
		if got, want := p.out.String(), "wait> cleanup\n"; got != want {
			t.Fatalf("stdout = %q, want %q", got, want)
		}
		if !strings.Contains(p.diag.String(), "read-line was cancelled") {
			t.Fatalf("stderr missing cancellation message:\n%s", p.diag.String())
		}
	})
}
