package zhexrt

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// The helper child re-executes the test binary itself. Each mode reads
// ZHEX_PROC_HELPER; tests spawn it through ProcSpawn with explicit argv and
// always kill it in cleanup.

func TestProcHelperProcess(t *testing.T) {
	mode := os.Getenv("ZHEX_PROC_HELPER")
	if mode == "" {
		return
	}
	os.Exit(runProcHelper(mode))
}

func runProcHelper(mode string) int {
	switch mode {
	case "echo":
		buf := make([]byte, 4096)
		var pending []byte
		for {
			n, err := os.Stdin.Read(buf)
			pending = append(pending, buf[:n]...)
			for {
				i := indexByte(pending, '\n')
				if i < 0 {
					break
				}
				os.Stdout.Write([]byte("echo:"))
				os.Stdout.Write(pending[:i])
				os.Stdout.Write([]byte("\n"))
				pending = pending[i+1:]
			}
			if err != nil {
				return 0
			}
		}
	case "cat":
		buf := make([]byte, 4096)
		for {
			n, err := os.Stdin.Read(buf)
			if n > 0 {
				os.Stdout.Write(buf[:n])
			}
			if err != nil {
				os.Stdout.Write([]byte("CAT-DONE\n"))
				return 0
			}
		}
	case "write-count":
		buf := make([]byte, 4096)
		total := 0
		var sum int64
		for {
			n, err := os.Stdin.Read(buf)
			total += n
			for _, b := range buf[:n] {
				sum += int64(b)
			}
			if err != nil {
				fmt.Fprintf(os.Stdout, "count=%d sum=%d\n", total, sum)
				return 0
			}
		}
	case "lines":
		// U+2028/U+2029 inside lines, CRLF, bare CR mid-line, empty lines,
		// and an unterminated final partial — all in one burst.
		out := "a\u2028b\nc\u2029d\n\r\n\nx\rY\nz\r"
		os.Stdout.Write([]byte(out))
		return 0
	case "bytes-stdout":
		raw, err := decodeHexRows(os.Getenv("ZHEX_PROC_HEX"))
		if err != nil {
			return 3
		}
		os.Stdout.Write(raw)
		return 0
	case "slow-line":
		os.Stdout.Write([]byte("part"))
		time.Sleep(400 * time.Millisecond)
		os.Stdout.Write([]byte("ial\nnext\n"))
		time.Sleep(2 * time.Second)
		return 0
	case "trickle":
		// Emit one partial byte every 50 ms for 300 ms, then finish the line.
		for i := 0; i < 6; i++ {
			os.Stdout.Write([]byte("t"))
			time.Sleep(50 * time.Millisecond)
		}
		os.Stdout.Write([]byte("done\n"))
		time.Sleep(2 * time.Second)
		return 0
	case "line-exact":
		n := 0
		for _, r := range os.Getenv("ZHEX_PROC_N") {
			n = n*10 + int(r-'0')
		}
		os.Stdout.Write([]byte(strings.Repeat("A", n) + "\nafter\n"))
		time.Sleep(2 * time.Second)
		return 0
	case "lines-large":
		// One oversized line, then a normal line after it.
		big := strings.Repeat("A", 1<<20)
		os.Stdout.Write([]byte(big + "tail\nafter\n"))
		time.Sleep(2 * time.Second)
		return 0
	case "stderr-large":
		os.Stderr.Write([]byte(strings.Repeat("e", 200<<10)))
		time.Sleep(100 * time.Millisecond)
		os.Stdout.Write([]byte("ok\n"))
		return 0
	case "exit-fast":
		code := 0
		if v := os.Getenv("ZHEX_PROC_EXIT"); v != "" {
			for _, r := range v {
				code = code*10 + int(r-'0')
			}
		}
		return code
	case "sleep-long":
		time.Sleep(60 * time.Second)
		return 0
	case "shutdown":
		buf := make([]byte, 4096)
		var pending []byte
		for {
			n, err := os.Stdin.Read(buf)
			pending = append(pending, buf[:n]...)
			for {
				i := indexByte(pending, '\n')
				if i < 0 {
					break
				}
				line := string(pending[:i])
				pending = pending[i+1:]
				if line == "shutdown" {
					if path := os.Getenv("ZHEX_PROC_MARKER"); path != "" {
						os.WriteFile(path, []byte("alive"), 0o644)
					}
					os.Stdout.Write([]byte("ack\n"))
					return 0
				}
				os.Stdout.Write([]byte("echo:" + line + "\n"))
			}
			if err != nil {
				return 0
			}
		}
	case "grandchild":
		// Unix only: leave a sleeping grandchild behind, write its pid to a
		// file, and stay alive until stdin ends.
		pidfile := os.Getenv("ZHEX_PROC_PIDFILE")
		cmd := exec.Command("sh", "-c", "sleep 60 & echo $! > "+pidfile+"; cat > /dev/null")
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			return 4
		}
		cmd.Wait()
		return 0
	case "argv":
		fmt.Fprintf(os.Stdout, "args=%s\n", strings.Join(os.Args[1:], "|"))
		time.Sleep(2 * time.Second)
		return 0
	case "env":
		fmt.Fprintf(os.Stdout, "X=%s\n", os.Getenv("ZHEX_PROC_TEST_ENV_X"))
		time.Sleep(2 * time.Second)
		return 0
	}
	return 2
}

func indexByte(b []byte, c byte) int {
	for i, x := range b {
		if x == c {
			return i
		}
	}
	return -1
}

func decodeHexRows(hex string) ([]byte, error) {
	var out []byte
	fields := strings.Fields(hex)
	for _, f := range fields {
		if len(f)%2 != 0 {
			return nil, errors.New("odd hex")
		}
		for i := 0; i < len(f); i += 2 {
			hi, lo := hexVal(f[i]), hexVal(f[i+1])
			if hi < 0 || lo < 0 {
				return nil, errors.New("bad hex")
			}
			out = append(out, byte(hi<<4|lo))
		}
	}
	return out, nil
}

func hexVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

// helperArgv is the argv every helper child is spawned with.
func helperArgv(mode string) []string {
	return []string{os.Args[0], "-test.run=TestProcHelperProcess", "--"}
}

func helperList(mode string) *List[string] {
	return &List[string]{Items: helperArgv(mode)}
}

func helperEnv(mode string, extra map[string]string) *Map[string, string] {
	env := NewMap[string, string]()
	MapPut(env, "ZHEX_PROC_HELPER", mode)
	for k, v := range extra {
		MapPut(env, k, v)
	}
	return env
}

func spawnHelper(t *testing.T, mode string, extra map[string]string, stderrMode string) *Proc {
	t.Helper()
	res := ProcSpawn(Pos{}, helperList(mode), ".", true, helperEnv(mode, extra), stderrMode, nil)
	if res.Err != nil {
		t.Fatalf("spawn %s: %v", mode, res.Err)
	}
	p := res.Value
	t.Cleanup(func() { ProcKill(p) })
	return p
}

func readLine(t *testing.T, p *Proc, timeoutMs, maxBytes int64) (string, bool, *Error) {
	t.Helper()
	res := ProcReadLine(Pos{}, p, I64(timeoutMs), I64(maxBytes), nil)
	if res.Err != nil {
		return "", false, res.Err
	}
	return res.Value.Value, res.Value.Some, nil
}

func mustReadLine(t *testing.T, p *Proc, timeoutMs, maxBytes int64) string {
	t.Helper()
	line, some, rerr := readLine(t, p, timeoutMs, maxBytes)
	if rerr != nil {
		t.Fatalf("read-line: %v", rerr)
	}
	if !some {
		t.Fatalf("read-line: got None, want Some")
	}
	return line
}

func waitFor(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting: %s", msg)
}

func TestProcSpawnEchoMultiTurnLines(t *testing.T) {
	p := spawnHelper(t, "echo", nil, "inherit")
	for _, line := range []string{"a", "b"} {
		if res := ProcWriteLine(Pos{}, p, line, nil); res.Err != nil {
			t.Fatalf("write-line: %v", res.Err)
		}
		if got := mustReadLine(t, p, 2000, 1<<20); got != "echo:"+line {
			t.Fatalf("got %q, want echo:%s", got, line)
		}
	}
	ProcCloseStdin(p)
	ProcCloseStdin(p) // idempotent
	if res := ProcReadLine(Pos{}, p, I64(2000), I64(1<<20), nil); res.Err != nil || res.Value.Some {
		t.Fatalf("want None after close-stdin echo EOF, got %v / %v", res.Value, res.Err)
	}
	wait := ProcWait(Pos{}, p, I64(2000), nil)
	if wait.Err != nil || wait.Value.AsInt64() != 0 {
		t.Fatalf("wait = %v, %v", wait.Value, wait.Err)
	}
}

func TestProcSpawnStrictLFSplitsOnlyOnByte0A(t *testing.T) {
	p := spawnHelper(t, "lines", nil, "inherit")
	want := []string{"a\u2028b", "c\u2029d", "", "", "x\rY", "z\r"}
	for _, w := range want {
		if got := mustReadLine(t, p, 0, 1<<20); got != w {
			t.Fatalf("got %q, want %q", got, w)
		}
	}
	// EOF is sticky: repeated reads stay None.
	for i := 0; i < 2; i++ {
		res := ProcReadLine(Pos{}, p, I64(500), I64(1<<20), nil)
		if res.Err != nil || res.Value.Some {
			t.Fatalf("read %d after EOF = %v / %v, want None", i, res.Value, res.Err)
		}
	}
}

func TestProcReadLineLossyUTF8PinnedVectors(t *testing.T) {
	// #350's pinned maximal-subpart vectors, byte-for-byte on the child's
	// stdout: each raw byte run is one line here.
	cases := []struct {
		hex, want string
	}{
		{"FF FE", "\uFFFD\uFFFD"},
		{"61 C3", "a\uFFFD"},
		{"E2 82", "\uFFFD"},
		{"C0 AF", "\uFFFD\uFFFD"},
		{"E0 80 AF", "\uFFFD\uFFFD\uFFFD"},
		{"ED A0 80", "\uFFFD\uFFFD\uFFFD"},
		{"F4 90 80 80", "\uFFFD\uFFFD\uFFFD\uFFFD"},
		{"80", "\uFFFD"},
		{"F0 9F 92", "\uFFFD"},
		{"C3 A9 E2 82 AC F0 9D 84 9E", "é€𝄞"},
	}
	for _, tc := range cases {
		p := spawnHelper(t, "bytes-stdout", map[string]string{"ZHEX_PROC_HEX": tc.hex}, "inherit")
		if got := mustReadLine(t, p, 0, 1<<20); got != tc.want {
			t.Fatalf("hex %s: got %q, want %q", tc.hex, got, tc.want)
		}
	}
}

func TestProcReadLineTimeoutPreservesPartialAndRetries(t *testing.T) {
	p := spawnHelper(t, "slow-line", nil, "inherit")
	res := ProcReadLine(Pos{}, p, I64(100), I64(1<<20), nil)
	if res.Err == nil || res.Err.Code != CodeProcessIO || res.Err.Operation != "proc.read-line" {
		t.Fatalf("want process-io/proc.read-line, got %v", res.Err)
	}
	if res.Err.Details["reason"] != "timeout" {
		t.Fatalf("want reason timeout, got %q", res.Err.Details["reason"])
	}
	if got := mustReadLine(t, p, 2000, 1<<20); got != "partial" {
		t.Fatalf("retry got %q, want partial", got)
	}
	if got := mustReadLine(t, p, 2000, 1<<20); got != "next" {
		t.Fatalf("next got %q, want next", got)
	}
}

func TestProcReadLineTimeoutZeroWaitsForever(t *testing.T) {
	p := spawnHelper(t, "slow-line", nil, "inherit")
	if got := mustReadLine(t, p, 0, 1<<20); got != "partial" {
		t.Fatalf("got %q, want partial", got)
	}
}

func TestProcReadLineIdleResetTrickle(t *testing.T) {
	// Bytes trickle in every 50 ms; a 150 ms idle timeout must keep
	// resetting so the completed line arrives.
	p := spawnHelper(t, "trickle", nil, "inherit")
	if got := mustReadLine(t, p, 150, 1<<20); got != "ttttttdone" {
		t.Fatalf("got %q, want ttttttdone", got)
	}
}

func TestProcReadLineMaxBytesTooLargeAndResync(t *testing.T) {
	p := spawnHelper(t, "lines-large", nil, "inherit")
	res := ProcReadLine(Pos{}, p, I64(2000), I64(1000), nil)
	if res.Err == nil || res.Err.Details["reason"] != "too-large" || res.Err.Code != CodeProcessIO {
		t.Fatalf("want process-io too-large, got %v", res.Err)
	}
	if got := mustReadLine(t, p, 2000, 1<<20); got != "after" {
		t.Fatalf("resync got %q, want after", got)
	}
}

func TestProcReadLineMaxBytesExactLimitAccepted(t *testing.T) {
	// A line of exactly max-bytes bytes is accepted; one byte more fails
	// too-large and resynchronizes to the following line.
	p := spawnHelper(t, "line-exact", map[string]string{"ZHEX_PROC_N": "10"}, "inherit")
	if got := mustReadLine(t, p, 0, 10); got != "AAAAAAAAAA" {
		t.Fatalf("exact got %q, want 10 A's", got)
	}
	if got := mustReadLine(t, p, 0, 10); got != "after" {
		t.Fatalf("follow got %q", got)
	}
	ProcKill(p)

	p2 := spawnHelper(t, "line-exact", map[string]string{"ZHEX_PROC_N": "10"}, "inherit")
	res := ProcReadLine(Pos{}, p2, I64(0), I64(9), nil)
	if res.Err == nil || res.Err.Details["reason"] != "too-large" {
		t.Fatalf("over-cap = %v", res.Err)
	}
	if got := mustReadLine(t, p2, 0, 10); got != "after" {
		t.Fatalf("resync got %q", got)
	}
}

func TestProcReadLineValidationErrors(t *testing.T) {
	p := spawnHelper(t, "sleep-long", nil, "inherit")
	for _, tc := range []struct {
		timeout, max int64
	}{
		{200, 0},
		{200, -1},
		{-1, 1000},
	} {
		res := ProcReadLine(Pos{}, p, I64(tc.timeout), I64(tc.max), nil)
		if res.Err == nil || res.Err.Code != CodeProcessIO || res.Err.Details["reason"] != "invalid-argument" {
			t.Fatalf("read-line(%d, %d) = %v", tc.timeout, tc.max, res.Err)
		}
	}
}

func TestProcSpawnValidationErrors(t *testing.T) {
	env := NewMap[string, string]()
	MapPut(env, "BAD=KEY", "v")
	cases := []struct {
		name   string
		argv   []string
		dir    string
		env    *Map[string, string]
		stderr string
		reason string
	}{
		{"empty argv", nil, ".", nil, "inherit", "invalid-argument"},
		{"empty argv0", []string{""}, ".", nil, "inherit", "invalid-argument"},
		{"nul in argv", []string{"sh\x00"}, ".", nil, "inherit", "invalid-argument"},
		{"bad env key", []string{"true"}, ".", env, "inherit", "invalid-argument"},
		{"bad stderr mode", []string{"true"}, ".", nil, "nope", "invalid-argument"},
		{"empty stderr file", []string{"true"}, ".", nil, "file:", "invalid-argument"},
		{"missing workdir", []string{"true"}, filepath.Join(t.TempDir(), "missing"), nil, "inherit", "workdir"},
		{"file as workdir", []string{"true"}, t.TempDir() + "/f.txt", nil, "inherit", "workdir"},
	}
	if err := os.WriteFile(t.TempDir()+"/f.txt", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		res := ProcSpawn(Pos{}, &List[string]{Items: tc.argv}, tc.dir, true, tc.env, tc.stderr, nil)
		if res.Err == nil {
			ProcKill(res.Value)
			t.Fatalf("%s: want error", tc.name)
		}
		if res.Err.Code != CodeProcessSpawn || res.Err.Operation != "proc.spawn" || res.Err.Details["reason"] != tc.reason {
			t.Fatalf("%s: got %v, want process-spawn/%s", tc.name, res.Err, tc.reason)
		}
	}
}

func TestProcSpawnStderrLogFileOpenFailure(t *testing.T) {
	res := ProcSpawn(Pos{}, helperList("exit-fast"), ".", true, nil, "file:"+filepath.Join(t.TempDir(), "missing-folder", "log.txt"), nil)
	if res.Err == nil || res.Err.Details["reason"] != "other" || res.Err.Code != CodeProcessSpawn {
		t.Fatalf("want process-spawn other for unopenable log, got %v", res.Err)
	}
}

func TestProcSpawnMissingExecutableIsLaunchError(t *testing.T) {
	res := ProcSpawn(Pos{}, &List[string]{Items: []string{"zhex-missing-executable-4271"}}, ".", true, nil, "inherit", nil)
	if res.Err == nil || res.Err.Code != CodeProcessSpawn || res.Err.Details["reason"] != "launch" {
		t.Fatalf("want process-spawn launch, got %v", res.Err)
	}
}

func TestProcSpawnExplicitArgvNoShell(t *testing.T) {
	p := spawnHelper(t, "argv", nil, "inherit")
	if got := mustReadLine(t, p, 2000, 1<<20); got != "args=-test.run=TestProcHelperProcess|--" {
		t.Fatalf("got %q", got)
	}
}

func TestProcSpawnEnvInheritSetAndFalse(t *testing.T) {
	t.Setenv("ZHEX_PROC_TEST_ENV_X", "from-parent")
	p := spawnHelper(t, "env", nil, "inherit")
	if got := mustReadLine(t, p, 2000, 1<<20); got != "X=from-parent" {
		t.Fatalf("inherit got %q", got)
	}
	ProcKill(p)

	env := NewMap[string, string]()
	MapPut(env, "ZHEX_PROC_HELPER", "env")
	MapPut(env, "ZHEX_PROC_TEST_ENV_X", "override")
	res := ProcSpawn(Pos{}, helperList("env"), ".", false, env, "inherit", nil)
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	p2 := res.Value
	t.Cleanup(func() { ProcKill(p2) })
	if got := mustReadLine(t, p2, 2000, 1<<20); got != "X=override" {
		t.Fatalf("explicit env got %q", got)
	}
}

func TestProcSpawnStderrModesNoDeadlock(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "log.txt")
	// discard
	p := spawnHelper(t, "stderr-large", nil, "discard")
	if got := mustReadLine(t, p, 5000, 1<<20); got != "ok" {
		t.Fatalf("discard got %q", got)
	}
	if wait := ProcWait(Pos{}, p, I64(5000), nil); wait.Err != nil {
		t.Fatalf("discard wait: %v", wait.Err)
	}
	// file: two spawns append to the same log; both complete promptly.
	for i := 0; i < 2; i++ {
		pf := spawnHelper(t, "stderr-large", nil, "file:"+logPath)
		if got := mustReadLine(t, pf, 5000, 1<<20); got != "ok" {
			t.Fatalf("file got %q", got)
		}
		ProcWait(Pos{}, pf, I64(5000), nil)
	}
	data, err := os.ReadFile(logPath)
	if err != nil || len(data) < 200<<10 {
		t.Fatalf("log = %d bytes, err %v, want >= %d", len(data), err, 200<<10)
	}
}

func TestProcWriteBytesAndCloseStdin(t *testing.T) {
	p := spawnHelper(t, "write-count", nil, "inherit")
	if res := ProcWriteLine(Pos{}, p, "embedded\nnewline", nil); res.Err != nil {
		t.Fatalf("write-line: %v", res.Err)
	}
	payload, err := decodeHexRows("00 ff 41")
	if err != nil {
		t.Fatal(err)
	}
	if res := ProcWriteBytes(Pos{}, p, Bytes{data: payload}, nil); res.Err != nil {
		t.Fatalf("write-bytes: %v", res.Err)
	}
	ProcCloseStdin(p)
	got := mustReadLine(t, p, 2000, 1<<20)
	// 17 bytes from write-line ("embedded\nnewline" + LF, sum 1584) plus the
	// 3 raw payload bytes (sum 320), NUL and 0xFF included.
	if got != "count=20 sum=1904" {
		t.Fatalf("got %q, want count=20 sum=1904", got)
	}
	ProcWait(Pos{}, p, I64(2000), nil)
	if res := ProcWriteLine(Pos{}, p, "x", nil); res.Err == nil || res.Err.Details["reason"] != "closed" || res.Err.Code != CodeProcessIO {
		t.Fatalf("write after close-stdin = %v", res.Err)
	}
}

func TestProcWriteBrokenPipeIsWriteFailed(t *testing.T) {
	// The child exits immediately without reading; a later write fails with
	// write-failed naming the OS error (bounded, never hangs).
	p := spawnHelper(t, "exit-fast", nil, "inherit")
	ProcWait(Pos{}, p, I64(2000), nil)
	res := ProcWriteLine(Pos{}, p, "x", nil)
	if res.Err == nil || res.Err.Details["reason"] != "write-failed" || res.Err.Code != CodeProcessIO {
		t.Fatalf("want process-io write-failed, got %v", res.Err)
	}
}

func TestProcWriteLargePayloadNoDeadlockWhenChildDrains(t *testing.T) {
	// A >128 KiB payload (several OS pipe buffers) written while the child
	// drains its stdin: bounded wall time, no deadlock. (A child that
	// echoes a payload that large back without a concurrent reader would
	// deadlock both sides — the documented single-threaded pipe hazard.)
	p := spawnHelper(t, "write-count", nil, "inherit")
	big := strings.Repeat("B", 200<<10)
	if res := ProcWriteBytes(Pos{}, p, Bytes{data: []byte(big)}, nil); res.Err != nil {
		t.Fatalf("write-bytes: %v", res.Err)
	}
	ProcCloseStdin(p)
	if got := mustReadLine(t, p, 5000, 1<<20); got != fmt.Sprintf("count=%d sum=%d", 200<<10, int64(200<<10)*66) {
		t.Fatalf("got %q", got)
	}
	ProcWait(Pos{}, p, I64(5000), nil)
}

func TestProcWaitExitCodesSticky(t *testing.T) {
	p := spawnHelper(t, "exit-fast", map[string]string{"ZHEX_PROC_EXIT": "7"}, "inherit")
	res := ProcWait(Pos{}, p, I64(5000), nil)
	if res.Err != nil || res.Value.AsInt64() != 7 {
		t.Fatalf("wait = %v / %v, want 7", res.Value, res.Err)
	}
	// Sticky: repeated waits return the same code immediately.
	res = ProcWait(Pos{}, p, I64(0), nil)
	if res.Err != nil || res.Value.AsInt64() != 7 {
		t.Fatalf("re-wait = %v / %v", res.Value, res.Err)
	}
}

func TestProcEndedNonBlocking(t *testing.T) {
	p := spawnHelper(t, "sleep-long", nil, "inherit")
	defer ProcKill(p)
	if got := ProcEnded(p); got.Some {
		t.Fatalf("running child ended = Some(%d), want None", got.Value.AsInt64())
	}
	done := spawnHelper(t, "exit-fast", map[string]string{"ZHEX_PROC_EXIT": "7"}, "inherit")
	waitFor(t, func() bool {
		got := ProcEnded(done)
		return got.Some && got.Value.AsInt64() == 7
	}, "ended status 7")
	// After Some, wait gives the same status at once.
	res := ProcWait(Pos{}, done, I64(0), nil)
	if res.Err != nil || res.Value.AsInt64() != 7 {
		t.Fatalf("wait after ended = %v / %v", res.Value, res.Err)
	}
	// Kill reaps the child, so ended matches wait.
	ProcKill(p)
	ended := ProcEnded(p)
	if !ended.Some || ended.Value.AsInt64() != -1 {
		t.Fatalf("ended after kill = %+v, want Some(-1)", ended)
	}
}

func TestProcWaitTimeoutKillsGroup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process-tree rows use Unix shell semantics")
	}
	pidfile := filepath.Join(t.TempDir(), "gc.pid")
	p := spawnHelper(t, "grandchild", map[string]string{"ZHEX_PROC_PIDFILE": pidfile}, "inherit")
	waitFor(t, func() bool {
		_, err := os.Stat(pidfile)
		return err == nil
	}, "grandchild pidfile")
	res := ProcWait(Pos{}, p, I64(200), nil)
	if res.Err == nil || res.Err.Code != CodeProcessIO || res.Err.Operation != "proc.wait" || res.Err.Details["reason"] != "timeout" {
		t.Fatalf("want process-io timeout from proc.wait, got %v", res.Err)
	}
	raw, err := os.ReadFile(pidfile)
	if err != nil {
		t.Fatal(err)
	}
	var gcPid int
	fmt.Sscanf(strings.TrimSpace(string(raw)), "%d", &gcPid)
	waitFor(t, func() bool {
		return !processAlive(gcPid)
	}, "grandchild death")
	// The killed wait reports the signal death, then stays sticky.
	res = ProcWait(Pos{}, p, I64(0), nil)
	if res.Err != nil || res.Value.AsInt64() != -1 {
		t.Fatalf("wait after timeout-kill = %v / %v", res.Value, res.Err)
	}
}

func TestProcWaitValidationErrors(t *testing.T) {
	p := spawnHelper(t, "sleep-long", nil, "inherit")
	res := ProcWait(Pos{}, p, I64(-1), nil)
	if res.Err == nil || res.Err.Code != CodeProcessIO || res.Err.Operation != "proc.wait" || res.Err.Details["reason"] != "invalid-argument" {
		t.Fatalf("want process-io invalid-argument, got %v", res.Err)
	}
}

func TestProcWaitReapsChildWithoutWait(t *testing.T) {
	// The always-reap goroutine reaps an exited child nobody waited on.
	p := spawnHelper(t, "exit-fast", nil, "inherit")
	time.Sleep(200 * time.Millisecond)
	res := ProcWait(Pos{}, p, I64(0), nil)
	if res.Err != nil || res.Value.AsInt64() != 0 {
		t.Fatalf("wait = %v / %v", res.Value, res.Err)
	}
}

func TestProcKillIdempotentKillsTreeAndReleasesPipes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process-tree rows use Unix shell semantics")
	}
	pidfile := filepath.Join(t.TempDir(), "gc.pid")
	p := spawnHelper(t, "grandchild", map[string]string{"ZHEX_PROC_PIDFILE": pidfile}, "inherit")
	waitFor(t, func() bool {
		_, err := os.Stat(pidfile)
		return err == nil
	}, "grandchild pidfile")
	ProcKill(p)
	ProcKill(p) // idempotent
	raw, _ := os.ReadFile(pidfile)
	var gcPid int
	fmt.Sscanf(strings.TrimSpace(string(raw)), "%d", &gcPid)
	waitFor(t, func() bool {
		return !processAlive(gcPid)
	}, "grandchild death")
	// Reads answer None sticky; writes fail closed; wait reports the signal.
	for i := 0; i < 2; i++ {
		res := ProcReadLine(Pos{}, p, I64(200), I64(1<<20), nil)
		if res.Err != nil || res.Value.Some {
			t.Fatalf("read after kill %d = %v / %v", i, res.Value, res.Err)
		}
	}
	if res := ProcWriteLine(Pos{}, p, "x", nil); res.Err == nil || res.Err.Details["reason"] != "closed" {
		t.Fatalf("write after kill = %v", res.Err)
	}
	res := ProcWait(Pos{}, p, I64(0), nil)
	if res.Err != nil || res.Value.AsInt64() != -1 {
		t.Fatalf("wait after kill = %v / %v", res.Value, res.Err)
	}
}

func TestProcKillAfterExitPreservesExitCode(t *testing.T) {
	p := spawnHelper(t, "exit-fast", map[string]string{"ZHEX_PROC_EXIT": "7"}, "inherit")
	ProcWait(Pos{}, p, I64(2000), nil)
	ProcKill(p)
	res := ProcWait(Pos{}, p, I64(0), nil)
	if res.Err != nil || res.Value.AsInt64() != 7 {
		t.Fatalf("wait after kill = %v / %v, want 7", res.Value, res.Err)
	}
}

func TestProcCancellationReadLineDoesNotKillChild(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "marker")
	p := spawnHelper(t, "shutdown", map[string]string{"ZHEX_PROC_MARKER": marker}, "inherit")
	cancel := NewCancel()
	// Pending cancellation on entry consumes without reading.
	cancel.Signal()
	res := ProcReadLine(Pos{}, p, I64(2000), I64(1<<20), cancel)
	if res.Err == nil || res.Err.Code != CodeCancelled || res.Err.Operation != "proc.read-line" || res.Err.Message != "proc.read-line was cancelled" {
		t.Fatalf("pending cancel = %v", res.Err)
	}
	// Mid-read cancellation wakes promptly, leaves the stream open and the
	// child alive, and preserves queued/partial bytes.
	done := make(chan Result[Option[string]], 1)
	go func() { done <- ProcReadLine(Pos{}, p, I64(0), I64(1<<20), cancel) }()
	time.Sleep(100 * time.Millisecond)
	if force := cancel.Signal(); force {
		t.Fatal("unexpected force-exit signal")
	}
	select {
	case res := <-done:
		if res.Err == nil || res.Err.Code != CodeCancelled {
			t.Fatalf("mid-read cancel = %v", res.Err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("read-line did not wake on cancellation")
	}
	// The child is still alive: the shutdown handshake works after the
	// cancelled read.
	if res := ProcWriteLine(Pos{}, p, "shutdown", nil); res.Err != nil {
		t.Fatalf("write after cancel: %v", res.Err)
	}
	if got := mustReadLine(t, p, 2000, 1<<20); got != "ack" {
		t.Fatalf("got %q, want ack", got)
	}
	ProcWait(Pos{}, p, I64(2000), nil)
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("marker missing: the child died on a read-line cancellation: %v", err)
	}
	// Consuming reset the flag: a fresh cancel signal can fire again.
	if cancel.Pending() {
		t.Fatal("pending flag survived consumption")
	}
}

func TestProcCancellationWaitKillsGroupAndResets(t *testing.T) {
	p := spawnHelper(t, "sleep-long", nil, "inherit")
	cancel := NewCancel()
	cancel.Signal()
	res := ProcWait(Pos{}, p, I64(0), cancel)
	if res.Err == nil || res.Err.Code != CodeCancelled || res.Err.Operation != "proc.wait" {
		t.Fatalf("pending cancel = %v", res.Err)
	}
	// No wait began, so no kill: the child must still be alive (the wait
	// below succeeds normally once cancel is consumed by this pending row).
	cancel2 := NewCancel()
	done := make(chan Result[Int], 1)
	go func() { done <- ProcWait(Pos{}, p, I64(0), cancel2) }()
	time.Sleep(100 * time.Millisecond)
	cancel2.Signal()
	select {
	case res := <-done:
		if res.Err == nil || res.Err.Code != CodeCancelled || res.Err.Operation != "proc.wait" {
			t.Fatalf("mid-wait cancel = %v", res.Err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("wait did not wake on cancellation")
	}
	waitFor(t, func() bool {
		return ProcWait(Pos{}, p, I64(0), nil).Err == nil
	}, "child death after cancel kill")
	if res := ProcWait(Pos{}, p, I64(0), nil); res.Err != nil || res.Value.AsInt64() != -1 {
		t.Fatalf("wait after cancel-kill = %v / %v", res.Value, res.Err)
	}
}

func TestProcCancellationSpawnAndWriteConsumePending(t *testing.T) {
	cancel := NewCancel()
	cancel.Signal()
	env := NewMap[string, string]()
	res := ProcSpawn(Pos{}, helperList("exit-fast"), ".", true, env, "inherit", cancel)
	if res.Err == nil || res.Err.Code != CodeCancelled || res.Err.Operation != "proc.spawn" {
		t.Fatalf("spawn pending cancel = %v", res.Err)
	}
	// The next calls run normally once the pending flag was consumed.
	p := spawnHelper(t, "sleep-long", nil, "inherit")
	cancel2 := NewCancel()
	cancel2.Signal()
	if res := ProcWriteLine(Pos{}, p, "x", cancel2); res.Err == nil || res.Err.Code != CodeCancelled || res.Err.Operation != "proc.write-line" {
		t.Fatalf("write-line pending cancel = %v", res.Err)
	}
	cancel2.Signal() // the write-line cancel consumed the pending flag
	if res := ProcWriteBytes(Pos{}, p, Bytes{}, cancel2); res.Err == nil || res.Err.Code != CodeCancelled || res.Err.Operation != "proc.write-bytes" {
		t.Fatalf("write-bytes pending cancel = %v", res.Err)
	}
	ProcKill(p)
}

func TestProcSummaryAndPid(t *testing.T) {
	p := spawnHelper(t, "sleep-long", nil, "inherit")
	if !strings.HasPrefix(ProcSummary(p), "proc(") || !strings.HasSuffix(ProcSummary(p), ")") {
		t.Fatalf("summary = %q", ProcSummary(p))
	}
	if ProcPid(p) <= 0 {
		t.Fatalf("pid = %d", ProcPid(p))
	}
	ProcKill(p)
	if got := ProcSummary(nil); got != "proc(0)" {
		t.Fatalf("nil summary = %q", got)
	}
}

// TestProcConcurrentReadsNeverRace exercises -race coverage over the reader
// goroutine and terminate paths.
func TestProcConcurrentReadsNeverRace(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res := ProcSpawn(Pos{}, helperList("lines"), ".", true, helperEnv("lines", nil), "inherit", nil)
			if res.Err != nil {
				return
			}
			p := res.Value
			for {
				r := ProcReadLine(Pos{}, p, I64(500), I64(1<<20), nil)
				if r.Err != nil || !r.Value.Some {
					break
				}
			}
			ProcKill(p)
			ProcWait(Pos{}, p, I64(1000), nil)
		}()
	}
	wg.Wait()
}

// "inherit" lends the parent's stderr to the child; the parent keeps its own
// handle open after a launch and after a launch failure.
func TestProcSpawnInheritKeepsParentStderrOpen(t *testing.T) {
	log, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stderr
	os.Stderr = log
	defer func() { os.Stderr = saved; log.Close() }()

	p := spawnHelper(t, "echo-lines", nil, "inherit")
	defer ProcKill(p)
	if _, err := os.Stderr.WriteString("after launch\n"); err != nil {
		t.Fatalf("parent stderr after an inherit spawn: %v", err)
	}
	missing := &List[string]{Items: []string{"zhex-missing-executable-4271"}}
	if res := ProcSpawn(Pos{}, missing, ".", true, nil, "inherit", nil); res.Err == nil {
		t.Fatal("spawning a missing program succeeded")
	}
	if _, err := os.Stderr.WriteString("after failure\n"); err != nil {
		t.Fatalf("parent stderr after a failed inherit spawn: %v", err)
	}
}

func TestProcSpawnWorkdirRegularFileMessage(t *testing.T) {
	file := filepath.Join(t.TempDir(), "regular.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	res := ProcSpawn(Pos{}, helperList("lines"), file, true, helperEnv("lines", nil), "discard", nil)
	if res.Err == nil || res.Err.Details["reason"] != "workdir" {
		t.Fatalf("got %+v, want workdir error", res.Err)
	}
	if strings.Contains(res.Err.Message, "<nil>") {
		t.Fatalf("workdir error message contains <nil>: %q", res.Err.Message)
	}
}

func TestProcWaitRearmsAfterRacedConsume(t *testing.T) {
	p := spawnHelper(t, "cat", nil, "discard")
	defer ProcKill(p)
	cancel := NewCancel()
	done := make(chan Result[Int], 1)
	go func() {
		done <- ProcWait(Pos{}, p, I64(2000), cancel)
	}()
	time.Sleep(25 * time.Millisecond)
	// Signal and immediately consume before ProcWait can consume it;
	// ProcWait must re-arm its wait channel rather than busy-spinning.
	cancel.Signal()
	cancel.Consume()
	time.Sleep(25 * time.Millisecond)
	ProcCloseStdin(p)
	select {
	case res := <-done:
		if res.Err != nil || res.Value != I64(0) {
			t.Fatalf("ProcWait = %+v, want Ok(0)", res)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ProcWait did not finish after raced cancel consume")
	}
}

func TestProcTakeLineUnterminatedCRExceedsMaxBytes(t *testing.T) {
	p := &Proc{pending: []byte("abcd\r"), eof: true}
	res, done := p.takeLine(Pos{}, 4)
	if !done || res.Err == nil || res.Err.Code != CodeProcessIO || res.Err.Details["reason"] != "too-large" {
		t.Fatalf("takeLine(abcd\\r, max=4) = done:%v val:%+v err:%+v, want too-large", done, res.Value, res.Err)
	}
	// Draining a terminated line releases the pending buffer.
	p2 := &Proc{pending: []byte("ok\n")}
	res2, done2 := p2.takeLine(Pos{}, 10)
	if !done2 || res2.Err != nil || !res2.Value.Some || res2.Value.Value != "ok" {
		t.Fatalf("takeLine(ok\\n) = %+v", res2)
	}
	if p2.pending != nil {
		t.Fatalf("expected nil pending after full drain, cap=%d", cap(p2.pending))
	}
}
