package zhexrt

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestProcHelper is the child half of the process tests: the test binary
// re-execs itself in a named mode, so the tests need no external shell,
// have exact control over raw bytes and exit statuses, and run the same way
// on every Unix host.
func TestProcHelper(t *testing.T) {
	if os.Getenv("ZHEX_PROC_HELPER") != "1" {
		return
	}
	mode := os.Getenv("ZHEX_PROC_MODE")
	switch mode {
	case "separate":
		_, _ = os.Stdout.WriteString("out\n")
		_, _ = os.Stderr.WriteString("err\n")
		os.Exit(0)
	case "merge":
		_, _ = os.Stdout.WriteString("out\n")
		_, _ = os.Stderr.WriteString("err\n")
		os.Exit(0)
	case "exit7":
		_, _ = os.Stdout.WriteString("out7")
		_, _ = os.Stderr.WriteString("err7")
		os.Exit(7)
	case "signal":
		helperSignalSelf()
		os.Exit(0)
	case "raw":
		raw, _ := hex.DecodeString(os.Getenv("ZHEX_PROC_BYTES"))
		_, _ = os.Stdout.Write(raw)
		_, _ = os.Stderr.Write(raw)
		os.Exit(0)
	case "rawout":
		raw, _ := hex.DecodeString(os.Getenv("ZHEX_PROC_BYTES"))
		_, _ = os.Stdout.Write(raw)
		os.Exit(0)
	case "rawerr":
		raw, _ := hex.DecodeString(os.Getenv("ZHEX_PROC_BYTES"))
		_, _ = os.Stderr.Write(raw)
		os.Exit(0)
	case "stdin":
		_, _ = io.Copy(os.Stdout, os.Stdin)
		os.Exit(0)
	case "ignore":
		os.Exit(0)
	case "env":
		for _, key := range strings.Split(os.Getenv("ZHEX_PROC_SHOW"), ",") {
			if key == "" {
				continue
			}
			if val, ok := os.LookupEnv(key); ok {
				fmt.Fprintf(os.Stdout, "%s=%s\n", key, val)
			} else {
				fmt.Fprintf(os.Stdout, "%s=<unset>\n", key)
			}
		}
		os.Exit(0)
	case "envlist":
		for _, entry := range os.Environ() {
			fmt.Fprintln(os.Stdout, entry)
		}
		os.Exit(0)
	case "workdir":
		wd, _ := os.Getwd()
		fmt.Fprintln(os.Stdout, wd)
		os.Exit(0)
	case "timeout":
		_, _ = os.Stdout.WriteString("partial")
		child := helperSpawn("sleep")
		writePIDFile(os.Getenv("ZHEX_PROC_PIDFILE"), child.Process.Pid)
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "sleep":
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "detached":
		child := helperSpawn("marker")
		writePIDFile(os.Getenv("ZHEX_PROC_PIDFILE"), child.Process.Pid)
		os.Exit(0)
	case "marker":
		_ = os.WriteFile(os.Getenv("ZHEX_PROC_MARKER"), []byte("alive"), 0o600)
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "ready-group":
		_, _ = os.Stdout.WriteString("partial")
		child := helperSpawn("sleep")
		writePIDFile(os.Getenv("ZHEX_PROC_PIDFILE"), child.Process.Pid)
		writePIDFile(os.Getenv("ZHEX_PROC_READY"), os.Getpid())
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "stdin-holder":
		// spawn a detached grandchild that inherits the stdin pipe's read
		// end and never reads, then exit without touching stdin
		child := exec.Command(os.Args[0], "-test.run=^TestProcHelper$")
		child.Env = append(os.Environ(), "ZHEX_PROC_HELPER=1", "ZHEX_PROC_MODE=sleep")
		child.Stdin = os.Stdin
		child.Stdout = os.Stdout
		child.Stderr = os.Stderr
		if err := child.Start(); err != nil {
			os.Exit(3)
		}
		writePIDFile(os.Getenv("ZHEX_PROC_PIDFILE"), child.Process.Pid)
		os.Exit(0)
	case "create-marker":
		_ = os.WriteFile(os.Getenv("ZHEX_PROC_MARKER"), []byte("launched"), 0o600)
		os.Exit(0)
	}
	os.Exit(2)
}

func helperSpawn(mode string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^TestProcHelper$")
	cmd.Env = append(os.Environ(), "ZHEX_PROC_HELPER=1", "ZHEX_PROC_MODE="+mode)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		os.Exit(3)
	}
	return cmd
}

func writePIDFile(path string, pid int) {
	if path == "" {
		return
	}
	_ = os.WriteFile(path, []byte(strconv.Itoa(pid)), 0o600)
}

func procHelperArgv() *List[string] {
	return &List[string]{Items: []string{os.Args[0], "-test.run=^TestProcHelper$"}}
}

func procEnv(mode string, extra ...string) *Map[string, string] {
	m := NewMap[string, string]()
	MapPut(m, "ZHEX_PROC_HELPER", "1")
	MapPut(m, "ZHEX_PROC_MODE", mode)
	for i := 0; i+1 < len(extra); i += 2 {
		MapPut(m, extra[i], extra[i+1])
	}
	return m
}

func jsonField(t *testing.T, n *Json, key string) *Json {
	t.Helper()
	if n == nil || n.Kind != 5 || n.Object == nil {
		t.Fatalf("not a Json object: %+v", n)
	}
	for _, entry := range n.Object.Entries {
		if entry.Key == key {
			return entry.Value
		}
	}
	t.Fatalf("Json object lacks key %q", key)
	return nil
}

func jsonText(t *testing.T, n *Json, key string) string {
	t.Helper()
	v := jsonField(t, n, key)
	if v.Kind != 2 {
		t.Fatalf("field %q kind = %d, want Text", key, v.Kind)
	}
	return v.Text
}

func jsonBool(t *testing.T, n *Json, key string) bool {
	t.Helper()
	v := jsonField(t, n, key)
	if v.Kind != 1 {
		t.Fatalf("field %q kind = %d, want Bool", key, v.Kind)
	}
	return v.Bool
}

func jsonNumber(t *testing.T, n *Json, key string) int64 {
	t.Helper()
	v := jsonField(t, n, key)
	if v.Kind != 3 {
		t.Fatalf("field %q kind = %d, want Number", key, v.Kind)
	}
	got, err := strconv.ParseInt(v.Text, 10, 64)
	if err != nil {
		t.Fatalf("field %q number %q: %v", key, v.Text, err)
	}
	return got
}

func jsonKeys(n *Json) []string {
	keys := make([]string, 0, len(n.Object.Entries))
	for _, entry := range n.Object.Entries {
		keys = append(keys, entry.Key)
	}
	return keys
}

func assertProcError(t *testing.T, err *Error, code, operation, reason string, contains ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected a %s error", code)
	}
	if err.Code != code || err.Operation != operation {
		t.Fatalf("error code=%q operation=%q, want %q/%q: %s", err.Code, err.Operation, code, operation, err.Message)
	}
	if reason == "" {
		if err.Details != nil && err.Details["reason"] != "" {
			t.Fatalf("error details = %v, want no reason", err.Details)
		}
	} else if err.Details["reason"] != reason {
		t.Fatalf("error reason = %q, want %q (details %v)", err.Details["reason"], reason, err.Details)
	}
	for _, want := range contains {
		if !strings.Contains(err.Message, want) {
			t.Fatalf("error message %q lacks %q", err.Message, want)
		}
	}
}

func waitPIDFile(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil {
			if pid, perr := strconv.Atoi(strings.TrimSpace(string(data))); perr == nil && pid > 0 {
				return pid
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for pid file %s", path)
	return 0
}

func waitFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for file %s", path)
}

func waitProcessDead(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	killPID(pid)
	t.Fatalf("process %d is still alive", pid)
}

func TestProcRunSeparateStreamsAndJsonShape(t *testing.T) {
	dir := t.TempDir()
	res := ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), "", I64(1000), false, false, procEnv("separate"), nil)
	if res.Err != nil {
		t.Fatalf("proc.run failed: %v", res.Err)
	}
	keys := jsonKeys(res.Value)
	want := []string{"exit-code", "timed-out", "stdout", "stderr", "truncated", "duration-ms"}
	if strings.Join(keys, ",") != strings.Join(want, ",") {
		t.Fatalf("keys = %v, want %v", keys, want)
	}
	if got := jsonNumber(t, res.Value, "exit-code"); got != 0 {
		t.Fatalf("exit-code = %d, want 0", got)
	}
	if jsonBool(t, res.Value, "timed-out") {
		t.Fatal("timed-out = true")
	}
	if got := jsonText(t, res.Value, "stdout"); got != "out\n" {
		t.Fatalf("stdout = %q", got)
	}
	if got := jsonText(t, res.Value, "stderr"); got != "err\n" {
		t.Fatalf("stderr = %q", got)
	}
	if jsonBool(t, res.Value, "truncated") {
		t.Fatal("truncated = true")
	}
	if got := jsonNumber(t, res.Value, "duration-ms"); got < 0 {
		t.Fatalf("duration-ms = %d", got)
	}
}

func TestProcRunWorkdir(t *testing.T) {
	dir := t.TempDir()
	res := ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), "", I64(1000), false, false, procEnv("workdir"), nil)
	if res.Err != nil {
		t.Fatalf("proc.run failed: %v", res.Err)
	}
	got := strings.TrimSpace(jsonText(t, res.Value, "stdout"))
	want, err := filepath.EvalSymlinks(dir)
	if err != nil {
		want = dir
	}
	if resolved, err := filepath.EvalSymlinks(got); err == nil {
		got = resolved
	}
	if got != want {
		t.Fatalf("workdir = %q, want %q", got, want)
	}
}

func TestProcRunMergeStderr(t *testing.T) {
	dir := t.TempDir()
	res := ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), "", I64(1000), true, false, procEnv("merge"), nil)
	if res.Err != nil {
		t.Fatalf("proc.run failed: %v", res.Err)
	}
	stdout := jsonText(t, res.Value, "stdout")
	if !strings.Contains(stdout, "out\n") || !strings.Contains(stdout, "err\n") {
		t.Fatalf("merged stdout = %q, want both streams", stdout)
	}
	if got := jsonText(t, res.Value, "stderr"); got != "" {
		t.Fatalf("merged stderr = %q, want empty", got)
	}
	if jsonBool(t, res.Value, "truncated") {
		t.Fatal("merged run reported truncation under the limit")
	}
	// the merged raw stream obeys max-bytes
	res = ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), "", I64(4), true, false, procEnv("merge"), nil)
	if res.Err != nil {
		t.Fatalf("proc.run failed: %v", res.Err)
	}
	if got := jsonText(t, res.Value, "stdout"); len(got) != 4 || !jsonBool(t, res.Value, "truncated") {
		t.Fatalf("merged limit: stdout=%q truncated=%v", got, jsonBool(t, res.Value, "truncated"))
	}
}

func TestProcRunNonzeroExitIsData(t *testing.T) {
	dir := t.TempDir()
	res := ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), "", I64(1000), false, false, procEnv("exit7"), nil)
	if res.Err != nil {
		t.Fatalf("nonzero exit must be Ok data, got %v", res.Err)
	}
	if got := jsonNumber(t, res.Value, "exit-code"); got != 7 {
		t.Fatalf("exit-code = %d, want 7", got)
	}
	if got := jsonText(t, res.Value, "stdout"); got != "out7" {
		t.Fatalf("stdout = %q", got)
	}
	if got := jsonText(t, res.Value, "stderr"); got != "err7" {
		t.Fatalf("stderr = %q", got)
	}
	if jsonBool(t, res.Value, "timed-out") {
		t.Fatal("timed-out = true on a normal nonzero exit")
	}
	if runtime.GOOS == "windows" {
		return
	}
	res = ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), "", I64(1000), false, false, procEnv("signal"), nil)
	if res.Err != nil {
		t.Fatalf("signaled exit must be Ok data, got %v", res.Err)
	}
	if got := jsonNumber(t, res.Value, "exit-code"); got != -1 {
		t.Fatalf("signaled exit-code = %d, want -1", got)
	}
}

func TestProcRunValidationErrors(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing")
	wide := Int{Lo: 0, Hi: 1}
	cases := []struct {
		name    string
		argv    *List[string]
		workdir string
		timeout Int
		max     Int
		env     *Map[string, string]
		reason  string
		message string
	}{
		{"empty argv", &List[string]{}, dir, I64(1000), I64(100), procEnv("separate"), "invalid-argument", "non-empty argv"},
		{"empty argv0", &List[string]{Items: []string{"", "x"}}, dir, I64(1000), I64(100), procEnv("separate"), "invalid-argument", "argv[0]"},
		{"nul in argv", &List[string]{Items: []string{os.Args[0], "a\x00b"}}, dir, I64(1000), I64(100), procEnv("separate"), "invalid-argument", "NUL"},
		{"zero timeout", procHelperArgv(), dir, I64(0), I64(100), procEnv("separate"), "invalid-argument", "0"},
		{"negative timeout", procHelperArgv(), dir, I64(-1), I64(100), procEnv("separate"), "invalid-argument", "-1"},
		{"wide timeout", procHelperArgv(), dir, wide, I64(100), procEnv("separate"), "invalid-argument", "18446744073709551616"},
		{"huge timeout", procHelperArgv(), dir, I64(math.MaxInt64/int64(time.Millisecond) + 1), I64(100), procEnv("separate"), "invalid-argument", "9223372036855"},
		{"negative max-bytes", procHelperArgv(), dir, I64(1000), I64(-1), procEnv("separate"), "invalid-argument", "-1"},
		{"wide max-bytes", procHelperArgv(), dir, I64(1000), wide, procEnv("separate"), "invalid-argument", "18446744073709551616"},
		{"empty env key", procHelperArgv(), dir, I64(1000), I64(100), procEnv("separate", "", "v"), "invalid-argument", "env key"},
		{"env key equals", procHelperArgv(), dir, I64(1000), I64(100), procEnv("separate", "A=B", "v"), "invalid-argument", "env key"},
		{"env key nul", procHelperArgv(), dir, I64(1000), I64(100), procEnv("separate", "A\x00B", "v"), "invalid-argument", "env key"},
		{"env value nul", procHelperArgv(), dir, I64(1000), I64(100), procEnv("separate", "A", "v\x00"), "invalid-argument", "env value"},
		{"missing workdir", procHelperArgv(), missing, I64(1000), I64(100), procEnv("separate"), "workdir", missing},
		{"file workdir", procHelperArgv(), file, I64(1000), I64(100), procEnv("separate"), "workdir", "not a directory"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := ProcRun(At("p.zhex", 1, 1), tc.argv, tc.workdir, tc.timeout, "", tc.max, false, false, tc.env, nil)
			assertProcError(t, res.Err, "process-run", "proc.run", tc.reason, tc.message)
		})
	}
}

func TestProcRunMissingExecutableIsLaunchError(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "no-such-executable")
	argv := &List[string]{Items: []string{missing}}
	res := ProcRun(At("p.zhex", 1, 1), argv, dir, I64(1000), "", I64(100), false, false, procEnv("separate"), nil)
	assertProcError(t, res.Err, "process-run", "proc.run", "launch", missing)
}

func TestProcRunCaptureLimitAndZeroMaxBytes(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name      string
		mode      string
		max       int64
		merge     bool
		stdout    string
		stderr    string
		truncated bool
	}{
		{"exact limit", "separate", 4, false, "out\n", "err\n", false},
		{"both over", "separate", 3, false, "out", "err", true},
		{"stdout only over", "rawout", 3, false, "abc", "", true},
		{"stderr only over", "rawerr", 3, false, "", "abc", true},
		{"zero with output", "rawout", 0, false, "", "", true},
		{"zero with no output", "ignore", 0, false, "", "", false},
		{"merged zero with output", "merge", 0, true, "", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := procEnv(tc.mode)
			if tc.mode == "rawout" || tc.mode == "rawerr" {
				MapPut(env, "ZHEX_PROC_BYTES", "61626364")
			}
			res := ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), "", I64(tc.max), tc.merge, false, env, nil)
			if res.Err != nil {
				t.Fatalf("proc.run failed: %v", res.Err)
			}
			if got := jsonText(t, res.Value, "stdout"); got != tc.stdout {
				t.Fatalf("stdout = %q, want %q", got, tc.stdout)
			}
			if got := jsonText(t, res.Value, "stderr"); got != tc.stderr {
				t.Fatalf("stderr = %q, want %q", got, tc.stderr)
			}
			if got := jsonBool(t, res.Value, "truncated"); got != tc.truncated {
				t.Fatalf("truncated = %v, want %v", got, tc.truncated)
			}
		})
	}
}

func TestProcRunLossyUTF8PinnedVectors(t *testing.T) {
	raw := []byte{0xFF, 0xFE, 'a', 0xC3, 0xE2, 0x82, 0xC0, 0xAF, 0xE0, 0x80, 0xAF, 0xED, 0xA0, 0x80, 0xF4, 0x90, 0x80, 0x80, 0x80, 0xF0, 0x9F, 0x92}
	raw = append(raw, []byte("café€𝄞")...)
	want := UTF8DecodeLossy(raw)
	if want == string(raw) {
		t.Fatal("test vectors must include invalid UTF-8")
	}
	dir := t.TempDir()
	hexText := hex.EncodeToString(raw)
	for _, tc := range []struct {
		name  string
		mode  string
		merge bool
	}{
		{"separate", "raw", false},
		{"merged", "raw", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := procEnv(tc.mode, "ZHEX_PROC_BYTES", hexText)
			limit := int64(len(raw))
			wantOut := want
			if tc.merge {
				// mode raw writes the same bytes to both streams, so the
				// merged capture holds them twice
				limit = int64(2 * len(raw))
				wantOut = want + want
			}
			res := ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), "", I64(limit), tc.merge, false, env, nil)
			if res.Err != nil {
				t.Fatalf("proc.run failed: %v", res.Err)
			}
			if got := jsonText(t, res.Value, "stdout"); got != wantOut {
				t.Fatalf("stdout lossy = %q, want %q", got, wantOut)
			}
			if tc.merge {
				if got := jsonText(t, res.Value, "stderr"); got != "" {
					t.Fatalf("merged stderr = %q", got)
				}
			} else if got := jsonText(t, res.Value, "stderr"); got != want {
				t.Fatalf("stderr lossy = %q, want %q", got, want)
			}
			// raw bytes equal max-bytes: decoding may expand the string, but
			// truncation is decided before decoding.
			if jsonBool(t, res.Value, "truncated") {
				t.Fatal("decode expansion must not mark truncated")
			}
		})
	}
}

func TestProcRunStdinHeldByDetachedGrandchildReturnsPromptly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("detached grandchild check is Unix-only")
	}
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "pid")
	// 200,000 bytes of stdin against a child that exits immediately after
	// handing the pipe to a detached grandchild which never reads: the
	// writer parks on the full pipe, and proc.run must still return once
	// the child is reaped.
	large := strings.Repeat("0123456789abcdef", 12500)
	start := time.Now()
	res := ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), large, I64(1000), false, false, procEnv("stdin-holder", "ZHEX_PROC_PIDFILE", pidfile), nil)
	elapsed := time.Since(start)
	if res.Err != nil {
		t.Fatalf("proc.run failed: %v", res.Err)
	}
	if got := jsonNumber(t, res.Value, "exit-code"); got != 0 {
		t.Fatalf("exit-code = %d, want 0", got)
	}
	if got := jsonText(t, res.Value, "stdout"); got != "" {
		t.Fatalf("stdout = %q, want empty", got)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("a grandchild holding a full stdin pipe blocked the call for %v", elapsed)
	}
	pid := waitPIDFile(t, pidfile)
	t.Cleanup(func() { killPID(pid) })
	if !processAlive(pid) {
		t.Fatal("the grandchild must survive while it holds the pipe")
	}
	killPID(pid)
}

func TestProcRunStdinTextClosedAndLarge(t *testing.T) {
	dir := t.TempDir()
	// empty stdin closes promptly
	start := time.Now()
	res := ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), "", I64(1000), false, false, procEnv("stdin"), nil)
	if res.Err != nil {
		t.Fatalf("closed stdin failed: %v", res.Err)
	}
	if got := jsonText(t, res.Value, "stdout"); got != "" {
		t.Fatalf("closed stdin echoed %q", got)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("closed stdin took %v", elapsed)
	}
	// non-empty text echoed
	res = ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), "hello\n", I64(1000), false, false, procEnv("stdin"), nil)
	if res.Err != nil || jsonText(t, res.Value, "stdout") != "hello\n" {
		t.Fatalf("stdin echo: %q %v", jsonText(t, res.Value, "stdout"), res.Err)
	}
	// large stdin beyond the pipe buffer echoes without deadlock
	large := strings.Repeat("0123456789abcdef", 12500) // 200,000 bytes
	res = ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(10000), large, I64(300000), false, false, procEnv("stdin"), nil)
	if res.Err != nil {
		t.Fatalf("large stdin failed: %v", res.Err)
	}
	if got := jsonText(t, res.Value, "stdout"); got != large {
		t.Fatalf("large stdin echoed %d bytes, want %d", len(got), len(large))
	}
	// a child that exits without reading large stdin still returns promptly
	start = time.Now()
	res = ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), large, I64(1000), false, false, procEnv("ignore"), nil)
	if res.Err != nil {
		t.Fatalf("ignored stdin failed: %v", res.Err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("child ignoring stdin took %v", elapsed)
	}
}

func TestProcRunEnvInheritSetAndFalse(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZHEX_PROC_PARENT", "parent")
	t.Setenv("ZHEX_PROC_EMPTY", "")
	t.Setenv("ZHEX_PROC_OVERRIDE", "from-parent")
	show := "ZHEX_PROC_PARENT,ZHEX_PROC_EMPTY,ZHEX_PROC_EXTRA,ZHEX_PROC_OVERRIDE"
	// inherit-env true copies parent then applies explicit entries.
	env := procEnv("env", "ZHEX_PROC_SHOW", show, "ZHEX_PROC_EXTRA", "extra", "ZHEX_PROC_OVERRIDE", "from-child")
	res := ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), "", I64(1000), false, true, env, nil)
	if res.Err != nil {
		t.Fatalf("inherit true failed: %v", res.Err)
	}
	want := "ZHEX_PROC_PARENT=parent\nZHEX_PROC_EMPTY=\nZHEX_PROC_EXTRA=extra\nZHEX_PROC_OVERRIDE=from-child\n"
	if got := jsonText(t, res.Value, "stdout"); got != want {
		t.Fatalf("inherit true stdout = %q, want %q", got, want)
	}
	// inherit-env false uses only the explicit env map.
	res = ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), "", I64(1000), false, false, env, nil)
	if res.Err != nil {
		t.Fatalf("inherit false failed: %v", res.Err)
	}
	want = "ZHEX_PROC_PARENT=<unset>\nZHEX_PROC_EMPTY=<unset>\nZHEX_PROC_EXTRA=extra\nZHEX_PROC_OVERRIDE=from-child\n"
	if got := jsonText(t, res.Value, "stdout"); got != want {
		t.Fatalf("inherit false stdout = %q, want %q", got, want)
	}
	if runtime.GOOS == "windows" {
		return
	}
	// explicit env order is insertion order when nothing is inherited.
	ordered := NewMap[string, string]()
	MapPut(ordered, "ZHEX_PROC_HELPER", "1")
	MapPut(ordered, "ZHEX_PROC_MODE", "envlist")
	MapPut(ordered, "ZHEX_PROC_B", "2")
	MapPut(ordered, "ZHEX_PROC_A", "1")
	res = ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), "", I64(1000), false, false, ordered, nil)
	if res.Err != nil {
		t.Fatalf("envlist failed: %v", res.Err)
	}
	lines := strings.Split(strings.TrimSpace(jsonText(t, res.Value, "stdout")), "\n")
	wantLines := []string{"ZHEX_PROC_HELPER=1", "ZHEX_PROC_MODE=envlist", "ZHEX_PROC_B=2", "ZHEX_PROC_A=1"}
	if strings.Join(lines, "|") != strings.Join(wantLines, "|") {
		t.Fatalf("child env order = %v, want %v", lines, wantLines)
	}
}

func TestProcRunTimeoutKillsProcessGroup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process-group kill is not exercised on Windows")
	}
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "pid")
	start := time.Now()
	res := ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(1000), "", I64(1000), false, false, procEnv("timeout", "ZHEX_PROC_PIDFILE", pidfile), nil)
	elapsed := time.Since(start)
	if res.Err != nil {
		t.Fatalf("timeout run failed: %v", res.Err)
	}
	if !jsonBool(t, res.Value, "timed-out") {
		t.Fatal("timed-out = false")
	}
	if got := jsonNumber(t, res.Value, "exit-code"); got != -1 {
		t.Fatalf("timeout exit-code = %d, want -1", got)
	}
	if got := jsonText(t, res.Value, "stdout"); got != "partial" {
		t.Fatalf("timeout partial stdout = %q", got)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("timeout took %v", elapsed)
	}
	pid := waitPIDFile(t, pidfile)
	t.Cleanup(func() { killPID(pid) })
	waitProcessDead(t, pid)
}

func TestProcRunDetachedGrandchildSurvives(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("detached grandchild check is Unix-only")
	}
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "pid")
	marker := filepath.Join(dir, "marker")
	start := time.Now()
	res := ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), "", I64(1000), false, false, procEnv("detached", "ZHEX_PROC_PIDFILE", pidfile, "ZHEX_PROC_MARKER", marker), nil)
	if res.Err != nil {
		t.Fatalf("detached run failed: %v", res.Err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("detached run waited %v for its grandchild", elapsed)
	}
	if got := jsonNumber(t, res.Value, "exit-code"); got != 0 {
		t.Fatalf("exit-code = %d, want 0", got)
	}
	pid := waitPIDFile(t, pidfile)
	t.Cleanup(func() { killPID(pid) })
	waitFile(t, marker)
	if !processAlive(pid) {
		t.Fatalf("detached grandchild %d did not survive the call", pid)
	}
}

func TestProcRunDurationNonNegative(t *testing.T) {
	dir := t.TempDir()
	res := ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), "", I64(1000), false, false, procEnv("ignore"), nil)
	if res.Err != nil {
		t.Fatalf("proc.run failed: %v", res.Err)
	}
	duration := jsonNumber(t, res.Value, "duration-ms")
	if duration < 0 || duration > 10000 {
		t.Fatalf("duration-ms = %d, want a bounded non-negative integer", duration)
	}
}

func TestProcRunCaptureFailureReason(t *testing.T) {
	old := procTempFile
	procTempFile = func(dir, pattern string) (*os.File, error) {
		return nil, errors.New("no temp space")
	}
	t.Cleanup(func() { procTempFile = old })
	dir := t.TempDir()
	res := ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(1000), "", I64(100), false, false, procEnv("separate"), nil)
	assertProcError(t, res.Err, "process-run", "proc.run", "capture", "no temp space")
}

func TestProcRunTempFilesRemoved(t *testing.T) {
	old := procTempFile
	var mu sync.Mutex
	var created []string
	procTempFile = func(dir, pattern string) (*os.File, error) {
		f, err := os.CreateTemp(dir, pattern)
		if err == nil {
			mu.Lock()
			created = append(created, f.Name())
			mu.Unlock()
		}
		return f, err
	}
	t.Cleanup(func() { procTempFile = old })
	paths := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), created...)
	}
	reset := func() {
		mu.Lock()
		created = nil
		mu.Unlock()
	}
	checkRemoved := func(t *testing.T, label string, want int) {
		t.Helper()
		list := paths()
		if len(list) != want {
			t.Fatalf("%s created %d capture files, want %d", label, len(list), want)
		}
		for _, path := range list {
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Errorf("%s left capture file %s behind (stat err %v)", label, path, err)
			}
		}
		reset()
	}
	dir := t.TempDir()
	t.Run("success", func(t *testing.T) {
		res := ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), "", I64(1000), false, false, procEnv("separate"), nil)
		if res.Err != nil {
			t.Fatalf("proc.run failed: %v", res.Err)
		}
		checkRemoved(t, "success", 2)
	})
	t.Run("merged", func(t *testing.T) {
		res := ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), "", I64(1000), true, false, procEnv("merge"), nil)
		if res.Err != nil {
			t.Fatalf("proc.run failed: %v", res.Err)
		}
		checkRemoved(t, "merged", 1)
	})
	t.Run("timeout", func(t *testing.T) {
		res := ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(50), "", I64(1000), false, false, procEnv("sleep"), nil)
		if res.Err != nil {
			t.Fatalf("proc.run failed: %v", res.Err)
		}
		if !jsonBool(t, res.Value, "timed-out") {
			t.Fatal("short timeout did not time out")
		}
		checkRemoved(t, "timeout", 2)
	})
	t.Run("cancel", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("process-group kill is not exercised on Windows")
		}
		pidfile := filepath.Join(dir, "pid")
		ready := filepath.Join(dir, "ready")
		cancel := NewCancel()
		done := make(chan Result[*Json], 1)
		go func() {
			done <- ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(10000), "", I64(1000), false, false, procEnv("ready-group", "ZHEX_PROC_PIDFILE", pidfile, "ZHEX_PROC_READY", ready), cancel)
		}()
		waitFile(t, ready)
		pid := waitPIDFile(t, pidfile)
		t.Cleanup(func() { killPID(pid) })
		cancel.Signal()
		select {
		case res := <-done:
			if res.Err == nil {
				t.Fatal("cancelled run succeeded")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("cancelled run did not return")
		}
		checkRemoved(t, "cancel", 2)
	})
}

func TestProcRunCancellationKillsProcessGroup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process-group kill is not exercised on Windows")
	}
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "pid")
	ready := filepath.Join(dir, "ready")
	cancel := NewCancel()
	type outcome struct {
		res Result[*Json]
	}
	done := make(chan outcome, 1)
	go func() {
		done <- outcome{ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(10000), "", I64(1000), false, false, procEnv("ready-group", "ZHEX_PROC_PIDFILE", pidfile, "ZHEX_PROC_READY", ready), cancel)}
	}()
	waitFile(t, ready)
	pid := waitPIDFile(t, pidfile)
	t.Cleanup(func() { killPID(pid) })
	cancel.Signal()
	var res Result[*Json]
	select {
	case got := <-done:
		res = got.res
	case <-time.After(5 * time.Second):
		killPID(pid)
		t.Fatal("cancelled proc.run did not return")
	}
	assertProcError(t, res.Err, "cancelled", "proc.run", "", "proc.run was cancelled")
	if cancel.Pending() {
		t.Fatal("cancelled proc.run must consume the pending flag")
	}
	waitProcessDead(t, pid)
	// the re-armed cancel lets the next run succeed
	res = ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), "", I64(1000), false, false, procEnv("separate"), cancel)
	if res.Err != nil {
		t.Fatalf("run after cancellation failed: %v", res.Err)
	}
	if got := jsonText(t, res.Value, "stdout"); got != "out\n" {
		t.Fatalf("run after cancellation stdout = %q", got)
	}
}

func TestProcRunPendingCancellationConsumesBeforeLaunch(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	cancel := NewCancel()
	cancel.Signal()
	start := time.Now()
	res := ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), "", I64(1000), false, false, procEnv("create-marker", "ZHEX_PROC_MARKER", marker), cancel)
	if res.Err == nil {
		t.Fatal("pending cancellation must fail")
	}
	assertProcError(t, res.Err, "cancelled", "proc.run", "", "proc.run was cancelled")
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("pending cancellation blocked for %v", elapsed)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("pending cancellation launched the child (marker exists: %v)", err)
	}
	if cancel.Pending() {
		t.Fatal("pending flag must be consumed")
	}
	res = ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), "", I64(1000), false, false, procEnv("separate"), cancel)
	if res.Err != nil {
		t.Fatalf("run after consumed cancellation failed: %v", res.Err)
	}
}

func TestProcOpenURLValidation(t *testing.T) {
	oldRunner := openURLRunner
	calls := 0
	openURLRunner = func(name string, args []string) error {
		calls++
		return nil
	}
	t.Cleanup(func() { openURLRunner = oldRunner })
	rejected := []string{
		"file:///etc/passwd",
		"ftp://example.com",
		"javascript:alert(1)",
		"data:text/plain,hi",
		"-flag",
		"--flag",
		"/tmp/path",
		"",
		"http:foo",
		"http://",
		"http:///path",
		" https://example.com",
		"https://example.com\n",
		"https://example.com\r",
		"https://example.com\t",
		"https://example.com\x00",
		"https://example.com\x1f",
		"https://example.com\x7f",
	}
	for _, input := range rejected {
		t.Run(strconv.Quote(input), func(t *testing.T) {
			res := ProcOpenURL(At("p.zhex", 1, 1), input)
			assertProcError(t, res.Err, "process-open-url", "proc.open-url", "invalid-argument")
			if strings.Contains(res.Err.Message, "\x00") || strings.Contains(res.Err.Message, "\n") || strings.Contains(res.Err.Message, "\x7f") {
				t.Fatalf("diagnostic echoed a control character: %q", res.Err.Message)
			}
		})
	}
	if calls != 0 {
		t.Fatalf("rejected URLs called the opener %d times", calls)
	}
	accepted := []string{"http://example.com/a?b=c", "https://example.com", "HTTP://Example.com/Path", "HtTpS://example.com/x"}
	for _, input := range accepted {
		calls = 0
		var gotName string
		var gotArgs []string
		openURLRunner = func(name string, args []string) error {
			calls++
			gotName, gotArgs = name, append([]string(nil), args...)
			return nil
		}
		res := ProcOpenURL(At("p.zhex", 1, 1), input)
		if res.Err != nil {
			t.Fatalf("accepted URL %q failed: %v", input, res.Err)
		}
		if calls != 1 || len(gotArgs) == 0 || gotArgs[len(gotArgs)-1] != input {
			t.Fatalf("opener got name=%q args=%v for %q", gotName, gotArgs, input)
		}
	}
}

func TestProcOpenURLInjectableRunner(t *testing.T) {
	oldRunner, oldCommand := openURLRunner, openURLCommand
	t.Cleanup(func() { openURLRunner, openURLCommand = oldRunner, oldCommand })
	var gotName string
	var gotArgs []string
	openURLRunner = func(name string, args []string) error {
		gotName, gotArgs = name, append([]string(nil), args...)
		return nil
	}
	res := ProcOpenURL(At("p.zhex", 1, 1), "https://example.com/a")
	if res.Err != nil {
		t.Fatalf("valid URL failed: %v", res.Err)
	}
	switch runtime.GOOS {
	case "darwin":
		if gotName != "open" || len(gotArgs) != 1 || gotArgs[0] != "https://example.com/a" {
			t.Fatalf("darwin opener = %q %v", gotName, gotArgs)
		}
	case "windows":
		if gotName != "rundll32" || len(gotArgs) != 2 || gotArgs[0] != "url.dll,FileProtocolHandler" || gotArgs[1] != "https://example.com/a" {
			t.Fatalf("windows opener = %q %v", gotName, gotArgs)
		}
	default:
		if gotName != "xdg-open" || len(gotArgs) != 1 || gotArgs[0] != "https://example.com/a" {
			t.Fatalf("unix opener = %q %v", gotName, gotArgs)
		}
	}
	// runner error (start failure or nonzero exit) is reason launch
	openURLRunner = func(name string, args []string) error {
		return errors.New("opener failed")
	}
	res = ProcOpenURL(At("p.zhex", 1, 1), "https://example.com/a")
	assertProcError(t, res.Err, "process-open-url", "proc.open-url", "launch", "opener failed")
	// an unsupported platform is reason other
	openURLCommand = func(string) (string, []string, bool) { return "", nil, false }
	res = ProcOpenURL(At("p.zhex", 1, 1), "https://example.com/a")
	assertProcError(t, res.Err, "process-open-url", "proc.open-url", "other")
}

func TestEnvAllSnapshotSortedFresh(t *testing.T) {
	t.Setenv("ZHEX_ALL_Z", "z")
	t.Setenv("ZHEX_ALL_A", "")
	trackUnset := "ZHEX_ALL_MISSING"
	os.Unsetenv(trackUnset)
	t.Cleanup(func() { os.Unsetenv(trackUnset) })
	m := EnvAll()
	if m == nil {
		t.Fatal("EnvAll returned nil")
	}
	if got := len(m.Entries); got == 0 {
		t.Fatal("EnvAll returned no entries")
	}
	for i := 1; i < len(m.Entries); i++ {
		if m.Entries[i-1].Key >= m.Entries[i].Key {
			t.Fatalf("EnvAll keys not sorted: %q before %q", m.Entries[i-1].Key, m.Entries[i].Key)
		}
	}
	found := map[string]string{}
	for _, entry := range m.Entries {
		found[entry.Key] = entry.Value
	}
	if value, ok := found["ZHEX_ALL_Z"]; !ok || value != "z" {
		t.Fatalf("ZHEX_ALL_Z = %q, %v", value, ok)
	}
	if value, ok := found["ZHEX_ALL_A"]; !ok || value != "" {
		t.Fatalf("ZHEX_ALL_A = %q, %v; want present and empty", value, ok)
	}
	if _, ok := found["ZHEX_ALL_MISSING"]; ok {
		t.Fatal("unset key appeared in EnvAll")
	}
	// mutation of a snapshot leaves the process environment and later
	// snapshots unchanged
	MapPut(m, "ZHEX_ALL_A", "changed")
	MapPut(m, "ZHEX_ALL_NEW", "new")
	m2 := EnvAll()
	if m2 == m {
		t.Fatal("EnvAll must return a fresh map each call")
	}
	again := map[string]string{}
	for _, entry := range m2.Entries {
		again[entry.Key] = entry.Value
	}
	if again["ZHEX_ALL_A"] != "" {
		t.Fatalf("snapshot mutation leaked into the environment: %q", again["ZHEX_ALL_A"])
	}
	if _, ok := again["ZHEX_ALL_NEW"]; ok {
		t.Fatal("snapshot mutation leaked into a later snapshot")
	}
	// a key set after the first call appears in the next snapshot
	t.Setenv("ZHEX_ALL_LATER", "later")
	m3 := EnvAll()
	later := false
	for _, entry := range m3.Entries {
		if entry.Key == "ZHEX_ALL_LATER" && entry.Value == "later" {
			later = true
		}
	}
	if !later {
		t.Fatal("EnvAll did not see a key set after the previous snapshot")
	}
}

func TestProcRunRearmsAfterRacedConsume(t *testing.T) {
	dir := t.TempDir()
	cancel := NewCancel()
	done := make(chan Result[*Json], 1)
	go func() {
		done <- ProcRun(At("p.zhex", 1, 1), procHelperArgv(), dir, I64(5000), "", I64(1000), false, false, procEnv("sleep", "ZHEX_HELPER_SLEEP_MS=150"), cancel)
	}()
	time.Sleep(30 * time.Millisecond)
	// Signal and immediately consume before ProcRun can consume it;
	// ProcRun must re-arm and let the child finish cleanly.
	cancel.Signal()
	cancel.Consume()
	select {
	case res := <-done:
		if res.Err != nil {
			t.Fatalf("ProcRun failed after raced cancel consume: %v", res.Err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ProcRun did not finish after raced cancel consume")
	}
}
