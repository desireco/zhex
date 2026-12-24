package lang

import (
	"bytes"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
	"zhex/internal/zhexrt"
)

type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestHeartbeatReportsWaitingOnReadLine(t *testing.T) {
	pr, pw := io.Pipe()
	src := `let line = read-line("") try
print(line)
`
	var out, hb safeBuffer
	done := make(chan error, 1)
	go func() {
		done <- RunWithModulesOptions("wait.zhex", src, pr, &out, RunOptions{
			Heartbeat:         &hb,
			HeartbeatInterval: 15 * time.Millisecond,
		}, nil)
	}()

	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(hb.String(), "waiting on read-line at wait.zhex:1") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(hb.String(), "waiting on read-line at wait.zhex:1") {
		_ = pw.Close()
		<-done
		t.Fatalf("expected waiting heartbeat, got %q", hb.String())
	}
	_, _ = io.WriteString(pw, "hello\n")
	_ = pw.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if out.String() != "hello\n" {
		t.Fatalf("output %q", out.String())
	}
}

func TestHeartbeatReportsWaitingOnDurationSleep(t *testing.T) {
	src := `duration.sleep(duration.from-milliseconds(5000)) catch problem
    print("caught:" + error.code(problem))
`
	var out, hb safeBuffer
	cancel := zhexrt.NewCancel()
	done := make(chan error, 1)
	go func() {
		done <- RunWithModulesOptions("sleep.zhex", src, strings.NewReader(""), &out, RunOptions{
			Heartbeat:         &hb,
			HeartbeatInterval: 15 * time.Millisecond,
			Cancel:            cancel,
		}, nil)
	}()

	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(hb.String(), "waiting on duration.sleep at sleep.zhex:1") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(hb.String(), "waiting on duration.sleep at sleep.zhex:1") {
		cancel.Signal()
		<-done
		t.Fatalf("expected waiting heartbeat, got %q", hb.String())
	}
	cancel.Signal()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if out.String() != "caught:cancelled\n" {
		t.Fatalf("output %q", out.String())
	}
}

func TestHeartbeatReportsActiveWordAndCalls(t *testing.T) {
	src := `word bump(n: Int) -> Int
    n + 1

var i = 0
while i < 80000
    i = bump(i)
print(i)
`
	var out, hb safeBuffer
	err := RunWithModulesOptions("spin.zhex", src, strings.NewReader(""), &out, RunOptions{
		Heartbeat:         &hb,
		HeartbeatInterval: 5 * time.Millisecond,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != "80000\n" {
		t.Fatalf("output %q", out.String())
	}
	if !strings.Contains(hb.String(), "heartbeat ") || !strings.Contains(hb.String(), "word calls") {
		t.Fatalf("expected active heartbeat line, got %q", hb.String())
	}
}

func TestFormatUintCommas(t *testing.T) {
	for _, tc := range []struct {
		in   uint64
		want string
	}{
		{0, "0"},
		{999, "999"},
		{1000, "1,000"},
		{1204318, "1,204,318"},
	} {
		if got := formatUintCommas(tc.in); got != tc.want {
			t.Errorf("formatUintCommas(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
