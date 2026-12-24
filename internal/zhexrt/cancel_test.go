package zhexrt

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCancelFirstSignalMarksPendingAndClosesWait(t *testing.T) {
	c := NewCancel()
	if c.Pending() {
		t.Fatal("fresh cancel must not be pending")
	}
	wait := c.Wait()
	select {
	case <-wait:
		t.Fatal("fresh wait channel must be open")
	default:
	}
	if force := c.Signal(); force {
		t.Fatal("first signal must not report force")
	}
	if !c.Pending() {
		t.Fatal("first signal must mark pending")
	}
	select {
	case <-wait:
	default:
		t.Fatal("first signal must close the current wait channel")
	}
}

func TestCancelConsumeResetsAndRearmsWait(t *testing.T) {
	c := NewCancel()
	oldWait := c.Wait()
	c.Signal()
	if !c.Consume() {
		t.Fatal("Consume must report the pending cancellation")
	}
	if c.Pending() {
		t.Fatal("Consume must clear pending")
	}
	fresh := c.Wait()
	if fresh == oldWait {
		t.Fatal("Consume must arm a fresh wait channel")
	}
	select {
	case <-fresh:
		t.Fatal("fresh wait channel must be open")
	default:
	}
	if force := c.Signal(); force {
		t.Fatal("signal after Consume must be a fresh first signal")
	}
}

func TestCancelSecondSignalWhilePendingReportsForce(t *testing.T) {
	c := NewCancel()
	if c.Signal() {
		t.Fatal("first signal must not force")
	}
	if !c.Signal() {
		t.Fatal("second signal while pending must report force")
	}
	c.Consume()
	if c.Signal() {
		t.Fatal("signal after Consume must not report force")
	}
}

func TestCancelConsumeWhenNotPendingIsNoOp(t *testing.T) {
	c := NewCancel()
	wait := c.Wait()
	if c.Consume() {
		t.Fatal("Consume with nothing pending must report false")
	}
	if c.Wait() != wait {
		t.Fatal("Consume with nothing pending must not churn the wait channel")
	}
	if c.Pending() {
		t.Fatal("pending must stay false")
	}
}

func TestCancelledErrorShape(t *testing.T) {
	err := CancelledError(At("f.zhex", 1, 1), "duration.sleep")
	if err.Code != "cancelled" || err.Operation != "duration.sleep" || err.Message != "duration.sleep was cancelled" {
		t.Fatalf("unexpected cancelled error: %+v", err)
	}
	res := CancelledResult[string](At("f.zhex", 1, 1), "duration.sleep")
	if res.Err == nil || res.Err.Code != "cancelled" || res.Err.Operation != "duration.sleep" || res.Err.Message != "duration.sleep was cancelled" {
		t.Fatalf("unexpected cancelled result: %+v", res.Err)
	}
}

func TestLinePumpReadsLinesCRLFPartialAndEOF(t *testing.T) {
	p := NewLinePump(strings.NewReader("a\r\nb\npartial"))
	for _, want := range []struct {
		line string
		err  error
	}{
		{"a\r\n", nil},
		{"b\n", nil},
		{"partial", io.EOF},
		{"", io.EOF},
	} {
		line, err, cancelled := p.ReadLine(nil)
		if cancelled {
			t.Fatal("nil cancel must never report cancelled")
		}
		if line != want.line || err != want.err {
			t.Fatalf("ReadLine = %q, %v; want %q, %v", line, err, want.line, want.err)
		}
	}
}

func waitForQueued(t *testing.T, p *LinePump, n int) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		p.mu.Lock()
		got := len(p.queue)
		p.mu.Unlock()
		if got == n {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d queued requests", n)
}

type startedReader struct {
	r       io.Reader
	started chan struct{}
	once    sync.Once
}

func (r *startedReader) Read(p []byte) (int, error) {
	r.once.Do(func() { close(r.started) })
	return r.r.Read(p)
}

func waitStarted(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for the pump worker to start reading")
	}
}

func TestLinePumpAbandonedReadDeliversLineToNextRead(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	defer pr.Close()
	started := make(chan struct{})
	p := NewLinePump(&startedReader{r: pr, started: started})
	c := NewCancel()
	type outcome struct {
		cancelled bool
	}
	done := make(chan outcome, 1)
	go func() {
		_, _, cancelled := p.ReadLine(c)
		done <- outcome{cancelled: cancelled}
	}()
	waitStarted(t, started)
	c.Signal()
	if out := <-done; !out.cancelled {
		t.Fatal("abandoned read must report cancelled")
	}
	if _, err := io.WriteString(pw, "hello\n"); err != nil {
		t.Fatal(err)
	}
	line, err, cancelled := p.ReadLine(nil)
	if cancelled || err != nil || line != "hello\n" {
		t.Fatalf("next read = %q, %v, cancelled=%v; want retained line", line, err, cancelled)
	}
}

func TestLinePumpSkipsQueuedAbandonedReadAndKeepsPendingLine(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	defer pr.Close()
	started := make(chan struct{})
	p := NewLinePump(&startedReader{r: pr, started: started})
	c1, c2 := NewCancel(), NewCancel()
	done1 := make(chan bool, 1)
	done2 := make(chan bool, 1)
	go func() { _, _, cancelled := p.ReadLine(c1); done1 <- cancelled }()
	waitStarted(t, started)
	go func() { _, _, cancelled := p.ReadLine(c2); done2 <- cancelled }()
	waitForQueued(t, p, 1)
	c1.Signal()
	c2.Signal()
	if !<-done1 || !<-done2 {
		t.Fatal("both abandoned requests must report cancelled")
	}
	if _, err := io.WriteString(pw, "kept\n"); err != nil {
		t.Fatal(err)
	}
	line, err, cancelled := p.ReadLine(nil)
	if cancelled || err != nil || line != "kept\n" {
		t.Fatalf("live read = %q, %v, cancelled=%v; want kept line", line, err, cancelled)
	}
}

type countingReader struct{ reads atomic.Int64 }

func (r *countingReader) Read(p []byte) (int, error) {
	r.reads.Add(1)
	return 0, io.EOF
}

func TestLinePumpCancelledBeforeStartDoesNotRead(t *testing.T) {
	reader := &countingReader{}
	p := NewLinePump(reader)
	c := NewCancel()
	c.Signal()
	_, _, cancelled := p.ReadLine(c)
	if !cancelled {
		t.Fatal("pending cancel must return cancelled")
	}
	if reader.reads.Load() != 0 {
		t.Fatalf("pending cancel issued %d reads, want 0", reader.reads.Load())
	}
}

// swapStdout redirects the package's stdout writes to a temp file and returns
// a reader for what has been written so far.
func swapStdout(t *testing.T) func() string {
	t.Helper()
	old := os.Stdout
	f, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = f
	restore := func() {
		os.Stdout = old
		_ = f.Close()
	}
	t.Cleanup(restore)
	return func() string {
		_ = f.Sync()
		b, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
}

func installTestStdin(t *testing.T, r io.Reader) *Cancel {
	t.Helper()
	oldStdin, oldPump, oldCancel := stdin, stdinPump, activeCancel
	stdin = bufio.NewReader(r)
	stdinPump = nil
	c := NewCancel()
	activeCancel = c
	t.Cleanup(func() {
		if stdinPump != nil {
			stdinPump.Close()
		}
		activeCancel = oldCancel
		stdinPump = oldPump
		stdin = oldStdin
	})
	return c
}

func TestReadLineCancelledResultCodeOperationMessage(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	defer pr.Close()
	c := installTestStdin(t, pr)
	readOut := swapStdout(t)
	type outcome struct {
		res Result[string]
	}
	done := make(chan outcome, 1)
	go func() { done <- outcome{ReadLine(At("f.zhex", 3, 1), "prompt> ")} }()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) && readOut() != "prompt> " {
		time.Sleep(time.Millisecond)
	}
	if got := readOut(); got != "prompt> " {
		t.Fatalf("prompt %q was not written before blocking", got)
	}
	c.Signal()
	out := <-done
	if out.res.Err == nil {
		t.Fatal("cancelled read-line must fail")
	}
	if out.res.Err.Code != "cancelled" || out.res.Err.Operation != "read-line" || out.res.Err.Message != "read-line was cancelled" {
		t.Fatalf("unexpected error: %+v", out.res.Err)
	}
	if out.res.Err.Pos != At("f.zhex", 3, 1) {
		t.Fatalf("position = %+v", out.res.Err.Pos)
	}
}

func TestReadLinePendingBeforeCallConsumesWithoutReading(t *testing.T) {
	reader := &countingReader{}
	c := installTestStdin(t, reader)
	readOut := swapStdout(t)
	c.Signal()
	res := ReadLine(At("f.zhex", 1, 1), "prompt> ")
	if res.Err == nil || res.Err.Code != "cancelled" || res.Err.Operation != "read-line" || res.Err.Message != "read-line was cancelled" {
		t.Fatalf("unexpected result: %+v", res.Err)
	}
	if reader.reads.Load() != 0 {
		t.Fatalf("pending cancel read %d times, want 0", reader.reads.Load())
	}
	if got := readOut(); got != "" {
		t.Fatalf("pending cancel wrote prompt %q", got)
	}
	if c.Pending() {
		t.Fatal("pending flag must be consumed")
	}
	select {
	case <-c.Wait():
		t.Fatal("consume must arm a fresh open wait channel")
	default:
	}
}

func TestReadLineNilCancelKeepsBlockingBehavior(t *testing.T) {
	oldStdin, oldPump, oldCancel := stdin, stdinPump, activeCancel
	oldStdout := os.Stdout
	devnull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = devnull
	t.Cleanup(func() {
		os.Stdout = oldStdout
		activeCancel = oldCancel
		stdinPump = oldPump
		stdin = oldStdin
		_ = devnull.Close()
	})
	activeCancel = nil
	stdinPump = nil
	stdin = bufio.NewReader(strings.NewReader("a\r\nb\npartial"))
	for _, want := range []struct {
		value string
		err   bool
	}{
		{"a", false},
		{"b", false},
		{"partial", false},
		{"", true},
	} {
		res := ReadLine(At("f.zhex", 1, 1), "")
		if want.err {
			if res.Err == nil || res.Err.Details["reason"] != "end-of-file" {
				t.Fatalf("expected end-of-file, got %+v", res.Err)
			}
			continue
		}
		if res.Err != nil || res.Value != want.value {
			t.Fatalf("ReadLine = %q, %v; want %q", res.Value, res.Err, want.value)
		}
	}
	stdin = bufio.NewReader(strings.NewReader("\xff\n"))
	if res := ReadLine(At("f.zhex", 1, 1), ""); res.Err == nil || res.Err.Code != "console-utf8" {
		t.Fatalf("invalid UTF-8 = %+v, want console-utf8", res.Err)
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("input disconnected") }

func TestReadLinePumpPreservesEOFReadFailedAndUTF8(t *testing.T) {
	oldStdin, oldPump, oldCancel := stdin, stdinPump, activeCancel
	oldStdout := os.Stdout
	devnull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = devnull
	c := NewCancel()
	activeCancel = c
	t.Cleanup(func() {
		if stdinPump != nil {
			stdinPump.Close()
		}
		os.Stdout = oldStdout
		activeCancel = oldCancel
		stdinPump = oldPump
		stdin = oldStdin
		_ = devnull.Close()
	})
	reset := func(r io.Reader) {
		if stdinPump != nil {
			stdinPump.Close()
		}
		stdin = bufio.NewReader(r)
		stdinPump = nil
	}
	reset(strings.NewReader(""))
	if res := ReadLine(At("f.zhex", 1, 1), ""); res.Err == nil || res.Err.Code != "console-input" || res.Err.Details["reason"] != "end-of-file" {
		t.Fatalf("EOF = %+v", res.Err)
	}
	reset(failingReader{})
	if res := ReadLine(At("f.zhex", 1, 1), ""); res.Err == nil || res.Err.Code != "console-input" || res.Err.Details["reason"] != "read-failed" {
		t.Fatalf("read failure = %+v", res.Err)
	}
	reset(strings.NewReader("\xff\n"))
	if res := ReadLine(At("f.zhex", 1, 1), ""); res.Err == nil || res.Err.Code != "console-utf8" {
		t.Fatalf("invalid UTF-8 = %+v", res.Err)
	}
	reset(strings.NewReader("ok\r\n"))
	if res := ReadLine(At("f.zhex", 1, 1), ""); res.Err != nil || res.Value != "ok" {
		t.Fatalf("normal read = %q, %v", res.Value, res.Err)
	}
}

func TestRunSignalHandlerLifecycle(t *testing.T) {
	switch os.Getenv("ZHEXRT_RUN_CHILD") {
	case "normal":
		Run(func() *Error {
			if activeCancel == nil {
				panic("active cancel not installed")
			}
			return nil
		})
		if activeCancel != nil {
			panic("active cancel not cleared")
		}
		os.Exit(0)
	case "exit":
		Run(func() *Error {
			Do(7)
			return nil
		})
		os.Exit(0)
	case "stopped":
		Run(func() *Error { return nil })
		// The handler must be stopped after Run returns; the default SIGTERM
		// disposition terminates the process instead of marking cancellation.
		_ = sendSelfTerminate()
		time.Sleep(500 * time.Millisecond)
		os.Exit(0)
	}
	for _, tc := range []struct {
		mode string
		want int
	}{
		{"normal", 0},
		{"exit", 7},
	} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestRunSignalHandlerLifecycle$")
		cmd.Env = append(os.Environ(), "ZHEXRT_RUN_CHILD="+tc.mode)
		err := cmd.Run()
		code := 0
		if err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				t.Fatalf("%s: %v", tc.mode, err)
			}
			code = exit.ExitCode()
		}
		if code != tc.want {
			t.Fatalf("%s: exit %d, want %d", tc.mode, code, tc.want)
		}
	}
	if !unixSignalsAvailable() {
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestRunSignalHandlerLifecycle$")
	cmd.Env = append(os.Environ(), "ZHEXRT_RUN_CHILD=stopped")
	err := cmd.Run()
	if err == nil {
		t.Fatal("stopped handler: process survived SIGTERM; handler was not stopped")
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("stopped handler: %v", err)
	}
	if exit.ExitCode() == 0 {
		t.Fatal("stopped handler: exited 0 after SIGTERM")
	}
}

func TestLinePumpCloseReleasesIdleWorker(t *testing.T) {
	p := NewLinePump(strings.NewReader("a\n"))
	if line, err, cancelled := p.ReadLine(nil); cancelled || err != nil || line != "a\n" {
		t.Fatalf("ReadLine = %q, %v, cancelled=%v", line, err, cancelled)
	}
	p.Close()
	select {
	case <-p.done:
	case <-time.After(2 * time.Second):
		t.Fatal("pump worker did not exit after Close")
	}
}

func TestLinePumpCloseIsIdempotentAndRejectsReads(t *testing.T) {
	p := NewLinePump(strings.NewReader("a\n"))
	p.Close()
	p.Close()
	if _, err, cancelled := p.ReadLine(nil); cancelled || !errors.Is(err, ErrPumpClosed) {
		t.Fatalf("ReadLine after Close = err %v, cancelled=%v; want ErrPumpClosed", err, cancelled)
	}
}

func TestLinePumpCloseUnblocksWaitingRead(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	started := make(chan struct{})
	p := NewLinePump(&startedReader{r: pr, started: started})
	type outcome struct {
		err       error
		cancelled bool
	}
	done := make(chan outcome, 1)
	go func() {
		_, err, cancelled := p.ReadLine(nil)
		done <- outcome{err: err, cancelled: cancelled}
	}()
	waitStarted(t, started)
	p.Close()
	// Finish the in-flight read so the worker can observe Close and exit.
	_, _ = io.WriteString(pw, "late\n")
	select {
	case out := <-done:
		if out.cancelled || (out.err != nil && !errors.Is(out.err, ErrPumpClosed)) {
			t.Fatalf("waiting ReadLine after Close = err %v, cancelled=%v", out.err, out.cancelled)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waiting ReadLine did not return after Close")
	}
	select {
	case <-p.done:
	case <-time.After(2 * time.Second):
		t.Fatal("pump worker did not exit after Close")
	}
	_ = pr.Close()
}

func TestInstallSignalsStopIsIdempotent(t *testing.T) {
	c := NewCancel()
	stop := InstallSignals(c)
	stop()
	stop()
	if c.Pending() {
		t.Fatal("stopping without a signal must leave cancellation unpending")
	}
}

func TestInstallSignalsNilIsNoop(t *testing.T) {
	stop := InstallSignals(nil)
	stop()
	stop()
}

func TestLinePumpConcurrentAbandonPreservesOrder(t *testing.T) {
	pr, pw := io.Pipe()
	defer pr.Close()
	defer pw.Close()
	p := NewLinePump(pr)
	defer p.Close()

	// Enqueue two abandoned reads while the pipe blocks, then deliver two lines
	// and verify both lines arrive in strict FIFO order on live reads.
	c1 := NewCancel()
	done1 := make(chan bool, 1)
	go func() {
		_, _, cancelled := p.ReadLine(c1)
		done1 <- cancelled
	}()
	time.Sleep(15 * time.Millisecond)
	c1.Signal()
	if !<-done1 {
		t.Fatal("first read was not cancelled")
	}
	// Write two lines; the in-flight abandoned read receives line1 and must
	// retain it for the next live read without losing line2.
	go func() {
		_, _ = io.WriteString(pw, "line1\nline2\n")
	}()
	// Repeatedly race cancel against delivery across several turns.
	got := []string{}
	for len(got) < 2 {
		line, err, cancelled := p.ReadLine(nil)
		if cancelled || err != nil {
			t.Fatalf("live ReadLine: line=%q err=%v cancelled=%v", line, err, cancelled)
		}
		got = append(got, line)
	}
	if got[0] != "line1\n" || got[1] != "line2\n" {
		t.Fatalf("lines = %v, want [line1\\n line2\\n]", got)
	}
}

func TestReadLineUsesPumpAfterCancelCleared(t *testing.T) {
	pr, pw := io.Pipe()
	defer pr.Close()
	defer pw.Close()
	c := installTestStdin(t, pr)
	_ = swapStdout(t)
	done := make(chan Result[string], 1)
	go func() { done <- ReadLine(At("f.zhex", 1, 1), "") }()
	time.Sleep(15 * time.Millisecond)
	c.Signal()
	if res := <-done; res.Err == nil || res.Err.Code != "cancelled" {
		t.Fatalf("first ReadLine = %+v, want cancelled", res.Err)
	}
	// Clear activeCancel while stdinPump is already active; the next ReadLine
	// must still route through stdinPump and receive the abandoned read's line.
	activeCancel = nil
	go func() { _, _ = io.WriteString(pw, "after-clear\n") }()
	res := ReadLine(At("f.zhex", 2, 1), "")
	if res.Err != nil || res.Value != "after-clear" {
		t.Fatalf("ReadLine after cancel cleared = %q, %v; want after-clear", res.Value, res.Err)
	}
}
