package zhexrt

import (
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"testing"
	"time"
)

// spawnShell runs one sh script as a child and kills it in cleanup.
func spawnShell(t *testing.T, script string) *Proc {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	res := ProcSpawn(Pos{}, &List[string]{Items: []string{"sh", "-c", script}}, ".", true, nil, "discard", nil)
	if res.Err != nil {
		t.Fatalf("spawn: %v", res.Err)
	}
	t.Cleanup(func() { ProcKill(res.Value) })
	return res.Value
}

func wantTooLarge(t *testing.T, p *Proc, maxBytes int64) {
	t.Helper()
	line, _, rerr := readLine(t, p, 0, maxBytes)
	if rerr == nil || rerr.Details["reason"] != "too-large" {
		t.Fatalf("cap %d: got %q / %v, want too-large", maxBytes, line, rerr)
	}
}

// Lines the child wrote before exiting stay readable however late the
// caller asks for them.
func TestProcReadLineKeepsLinesAfterChildExit(t *testing.T) {
	p := spawnShell(t, `printf 'a\nb\nc'`)
	if got := mustReadLine(t, p, 0, 100); got != "a" {
		t.Fatalf("got %q, want a", got)
	}
	waitFor(t, func() bool { return ProcWaitDone(p) }, "child exit")
	// Give a read-ahead the chance to see end of file; correctness does not
	// depend on it.
	time.Sleep(50 * time.Millisecond)
	for _, want := range []string{"b", "c"} {
		if got := mustReadLine(t, p, 0, 100); got != want {
			t.Fatalf("got %q, want %s", got, want)
		}
	}
	for i := 0; i < 2; i++ {
		if line, some, rerr := readLine(t, p, 0, 100); some || rerr != nil {
			t.Fatalf("after the tail = %q %v, want sticky None", line, rerr)
		}
	}
}

// max-bytes belongs to the call that returns the line, not to whichever call
// was waiting when the bytes arrived.
func TestProcReadLineCapBelongsToTheReadingCall(t *testing.T) {
	const script = `printf 'a\n0123456789012345678901234567890123456789\nz\n'`
	p := spawnShell(t, script)
	mustReadLine(t, p, 0, 1000)
	time.Sleep(50 * time.Millisecond) // lets a read-ahead happen
	wantTooLarge(t, p, 5)
	if got := mustReadLine(t, p, 0, 5); got != "z" {
		t.Fatalf("resync got %q, want z", got)
	}

	p = spawnShell(t, script)
	mustReadLine(t, p, 0, 10)
	time.Sleep(50 * time.Millisecond)
	if got := mustReadLine(t, p, 0, 1000); len(got) != 40 {
		t.Fatalf("raised cap got %q, want the 40-byte line", got)
	}
}

// The carriage return of a CRLF pair does not count against max-bytes, as in
// net.read-line.
func TestProcReadLineCapIgnoresTheCarriageReturn(t *testing.T) {
	p := spawnShell(t, `printf '12345\r\n123456\r\nz\n'`)
	if got := mustReadLine(t, p, 0, 5); got != "12345" {
		t.Fatalf("got %q, want 12345", got)
	}
	wantTooLarge(t, p, 5)
	if got := mustReadLine(t, p, 0, 5); got != "z" {
		t.Fatalf("resync got %q, want z", got)
	}
}

// An over-cap line with no terminator yet is dropped up to its newline.
func TestProcReadLineOverCapPartialResyncs(t *testing.T) {
	p := spawnShell(t, `printf '0123456789'; read go; printf 'more\nz\n'`)
	wantTooLarge(t, p, 4)
	if res := ProcWriteLine(Pos{}, p, "go", nil); res.Err != nil {
		t.Fatal(res.Err)
	}
	if got := mustReadLine(t, p, 0, 4); got != "z" {
		t.Fatalf("resync got %q, want z", got)
	}
}

func TestProcKillLeavesNoReaderBehind(t *testing.T) {
	before := runtime.NumGoroutine()
	for i := 0; i < 10; i++ {
		// More output than one read, so the reader has something it cannot
		// hand over.
		p := spawnShell(t, `yes | head -c 300000; read hold`)
		mustReadLine(t, p, 0, 100)
		ProcKill(p)
	}
	waitFor(t, func() bool { return runtime.NumGoroutine() <= before+2 }, "reader goroutines to end")
}

func TestProcSpawnFailureClosesTheStderrLog(t *testing.T) {
	openFiles := func() int {
		entries, err := os.ReadDir("/proc/self/fd")
		if err != nil {
			t.Skip("needs /proc/self/fd")
		}
		return len(entries)
	}
	defer debug.SetGCPercent(debug.SetGCPercent(-1)) // no finalizer may help
	dir := t.TempDir()
	before := openFiles()
	argv := &List[string]{Items: []string{"true"}}
	for i := 0; i < 20; i++ {
		res := ProcSpawn(Pos{}, argv, filepath.Join(dir, "missing"), true, nil, "file:"+filepath.Join(dir, "log"), nil)
		if res.Err == nil || res.Err.Details["reason"] != "workdir" {
			t.Fatalf("want a workdir failure, got %v", res.Err)
		}
	}
	if after := openFiles(); after > before+2 {
		t.Fatalf("open files grew from %d to %d over 20 failed spawns", before, after)
	}
}

// The rest of an over-cap line is dropped without another read, so a child
// still writing it gets on with its work.
func TestProcReadLineDiscardsOverCapLineBetweenCalls(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "wrote")
	// Far more than a pipe holds, so the write only ends if someone reads.
	p := spawnShell(t, `head -c 2000000 /dev/zero | tr '\0' x; : > '`+marker+`'; printf '\nnext\n'; sleep 30`)
	wantTooLarge(t, p, 100)
	waitFor(t, func() bool { _, err := os.Stat(marker); return err == nil }, "the child to finish its long line")
	if got := mustReadLine(t, p, 0, 100); got != "next" {
		t.Fatalf("got %q, want next", got)
	}
}
