package native

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"zhex/internal/zhexrt"
)

// TestNativeProcHelper is the child half of the native process tests: the
// test binary re-execs itself in a named mode, so the compiled programs
// spawn deterministic children with exact bytes, statuses, and envs.
func TestNativeProcHelper(t *testing.T) {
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
	case "rawout":
		raw, _ := hex.DecodeString(os.Getenv("ZHEX_PROC_BYTES"))
		_, _ = os.Stdout.Write(raw)
		os.Exit(0)
	case "stdin":
		buf := make([]byte, 32*1024)
		for {
			n, err := os.Stdin.Read(buf)
			if n > 0 {
				_, _ = os.Stdout.Write(buf[:n])
			}
			if err != nil {
				break
			}
		}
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
	case "timeout":
		_, _ = os.Stdout.WriteString("partial")
		child := nativeProcHelperSpawn("sleep")
		nativeProcWritePIDFile(os.Getenv("ZHEX_PROC_PIDFILE"), child.Process.Pid)
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "sleep":
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "detached":
		child := nativeProcHelperSpawn("marker")
		nativeProcWritePIDFile(os.Getenv("ZHEX_PROC_PIDFILE"), child.Process.Pid)
		os.Exit(0)
	case "marker":
		_ = os.WriteFile(os.Getenv("ZHEX_PROC_MARKER"), []byte("alive"), 0o600)
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "ready-group":
		_, _ = os.Stdout.WriteString("partial")
		child := nativeProcHelperSpawn("sleep")
		nativeProcWritePIDFile(os.Getenv("ZHEX_PROC_PIDFILE"), child.Process.Pid)
		nativeProcWritePIDFile(os.Getenv("ZHEX_PROC_READY"), os.Getpid())
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "create-marker":
		_ = os.WriteFile(os.Getenv("ZHEX_PROC_MARKER"), []byte("launched"), 0o600)
		os.Exit(0)
	case "wait-file":
		_ = os.WriteFile(os.Getenv("ZHEX_PROC_READY"), []byte("ready"), 0o600)
		for {
			if _, err := os.Stat(os.Getenv("ZHEX_PROC_WAITFILE")); err == nil {
				break
			}
			time.Sleep(2 * time.Millisecond)
		}
		code := 0
		if raw := os.Getenv("ZHEX_PROC_EXIT"); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil {
				code = n
			}
		}
		os.Exit(code)
	// #352 streaming modes: the same interactive stdio exchanges the
	// interpreter tests drive through proc.spawn.
	case "argv":
		fmt.Fprintf(os.Stdout, "%s", strings.Join(os.Args[2:], "|"))
		os.Exit(0)
	case "echo-lines":
		buf := make([]byte, 8192)
		var pending []byte
		for {
			n, err := os.Stdin.Read(buf)
			pending = append(pending, buf[:n]...)
			for {
				i := bytes.IndexByte(pending, '\n')
				if i < 0 {
					break
				}
				_, _ = os.Stdout.Write([]byte("echo:"))
				_, _ = os.Stdout.Write(pending[:i])
				_, _ = os.Stdout.Write([]byte("\n"))
				pending = pending[i+1:]
			}
			if err != nil {
				os.Exit(0)
			}
		}
	case "stream-lines":
		for i, payload := range strings.Split(os.Getenv("ZHEX_PROC_LINES"), "\x1f") {
			if i == strings.Count(os.Getenv("ZHEX_PROC_LINES"), "\x1f") {
				_, _ = os.Stdout.WriteString(payload)
			} else {
				_, _ = os.Stdout.WriteString(payload + "\n")
			}
		}
		os.Exit(0)
	case "slow-stream":
		_, _ = os.Stdout.WriteString("part")
		time.Sleep(400 * time.Millisecond)
		_, _ = os.Stdout.WriteString("ial\nnext\n")
		time.Sleep(10 * time.Second)
		os.Exit(0)
	case "trickle-stream":
		for i := 0; i < 6; i++ {
			_, _ = os.Stdout.Write([]byte("t"))
			time.Sleep(50 * time.Millisecond)
		}
		_, _ = os.Stdout.WriteString("done\n")
		time.Sleep(10 * time.Second)
		os.Exit(0)
	case "stderr-huge":
		_, _ = os.Stderr.WriteString(strings.Repeat("e", 200<<10))
		_, _ = os.Stdout.WriteString("ok\n")
		time.Sleep(10 * time.Second)
		os.Exit(0)
	case "exact-line":
		n := 0
		for _, r := range os.Getenv("ZHEX_PROC_N") {
			n = n*10 + int(r-'0')
		}
		_, _ = os.Stdout.WriteString(strings.Repeat("A", n) + "\nafter\n")
		time.Sleep(10 * time.Second)
		os.Exit(0)
	case "count-stdin":
		buf := make([]byte, 8192)
		total, sum := 0, int64(0)
		for {
			n, err := os.Stdin.Read(buf)
			total += n
			for _, b := range buf[:n] {
				sum += int64(b)
			}
			if err != nil {
				fmt.Fprintf(os.Stdout, "count=%d sum=%d\n", total, sum)
				os.Exit(0)
			}
		}
	case "shutdown":
		buf := make([]byte, 8192)
		var pending []byte
		for {
			n, err := os.Stdin.Read(buf)
			pending = append(pending, buf[:n]...)
			for {
				i := bytes.IndexByte(pending, '\n')
				if i < 0 {
					break
				}
				line := string(pending[:i])
				pending = pending[i+1:]
				if line == "shutdown" {
					_ = os.WriteFile(os.Getenv("ZHEX_PROC_MARKER"), []byte("alive"), 0o600)
					_, _ = os.Stdout.WriteString("ack\n")
					os.Exit(0)
				}
				_, _ = os.Stdout.WriteString("echo:" + line + "\n")
			}
			if err != nil {
				os.Exit(0)
			}
		}
	case "stream-grandchild":
		cmd := exec.Command("sh", "-c", "sleep 30 & echo $! > "+os.Getenv("ZHEX_PROC_PIDFILE")+"; cat > /dev/null")
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			os.Exit(4)
		}
		_ = cmd.Wait()
		os.Exit(0)
	}
	os.Exit(2)
}

const nativeProcJSONHelpers = `word number-field(fields: Map<String, Json>, key: String) -> String
    match fields[key]
        case Option.Some(value)
            match value
                case Json.Number(literal)
                    literal
                case _
                    "<not-number>"
        case Option.None
            "<missing>"

word text-field(fields: Map<String, Json>, key: String) -> String
    match fields[key]
        case Option.Some(value)
            match value
                case Json.Text(body)
                    body
                case _
                    "<not-text>"
        case Option.None
            "<missing>"

word bool-field(fields: Map<String, Json>, key: String) -> String
    match fields[key]
        case Option.Some(value)
            match value
                case Json.Bool(flag)
                    if flag
                        "true"
                    else
                        "false"
                case _
                    "<not-bool>"
        case Option.None
            "<missing>"

`

func nativeProcArgvExpr() string {
	return "[" + strconv.Quote(os.Args[0]) + ", \"-test.run=^TestNativeProcHelper$\"]"
}

func nativeProcEnvExpr(mode string, extra ...string) string {
	pairs := []string{"ZHEX_PROC_HELPER", "1", "ZHEX_PROC_MODE", mode}
	pairs = append(pairs, extra...)
	parts := make([]string, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, strconv.Quote(pairs[i])+": "+strconv.Quote(pairs[i+1]))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

func nativeProcRunExpr(workdir string, timeoutMS int, stdin string, maxBytes int, merge, inherit bool, envExpr string) string {
	return fmt.Sprintf("proc.run(%s, %s, %d, %s, %d, %t, %t, %s)",
		nativeProcArgvExpr(), strconv.Quote(workdir), timeoutMS, strconv.Quote(stdin), maxBytes, merge, inherit, envExpr)
}

func nativeProcWaitPIDFile(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil {
			if pid, perr := strconv.Atoi(strings.TrimSpace(string(data))); perr == nil && pid > 0 {
				return pid
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for pid file %s", path)
	return 0
}

func nativeProcWaitFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for file %s", path)
}

func nativeProcWaitDead(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if !nativeProcessAlive(pid) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	nativeProcessKillPID(pid)
	t.Fatalf("process %d is still alive", pid)
}

func TestNativeProcRunSeparateStreamsAndJsonShape(t *testing.T) {
	dir := t.TempDir()
	source := nativeProcJSONHelpers + "let result = " + nativeProcRunExpr(dir, 5000, "", 1000, false, false, nativeProcEnvExpr("separate")) + ` try
match result
    case Json.Object(fields)
        print(text.join(map.keys(fields), ","))
        print(number-field(fields, "exit-code"))
        print(bool-field(fields, "timed-out"))
        print(text-field(fields, "stdout") == "out\n")
        print(text-field(fields, "stderr") == "err\n")
        print(bool-field(fields, "truncated"))
        print(number-field(fields, "duration-ms") != "<missing>")
    case _
        print("not-object")
`
	diffCase(t, "proc-separate", source, "")
}

func TestNativeProcRunMergeStderrAndNonzeroExit(t *testing.T) {
	dir := t.TempDir()
	merged := nativeProcJSONHelpers + "let result = " + nativeProcRunExpr(dir, 5000, "", 1000, true, false, nativeProcEnvExpr("merge")) + ` try
match result
    case Json.Object(fields)
        let out = text-field(fields, "stdout")
        print(text.contains(out, "out"))
        print(text.contains(out, "err"))
        print(text-field(fields, "stderr") == "")
        print(bool-field(fields, "truncated"))
    case _
        print("not-object")
`
	diffCase(t, "proc-merge", merged, "")
	nonzero := nativeProcJSONHelpers + "let result = " + nativeProcRunExpr(dir, 5000, "", 1000, false, false, nativeProcEnvExpr("exit7")) + ` try
match result
    case Json.Object(fields)
        print(number-field(fields, "exit-code"))
        print(text-field(fields, "stdout") == "out7")
        print(text-field(fields, "stderr") == "err7")
        print(bool-field(fields, "timed-out"))
    case _
        print("not-object")
`
	diffCase(t, "proc-nonzero", nonzero, "")
}

func TestNativeProcRunValidationAndWorkdirErrors(t *testing.T) {
	dir := t.TempDir()
	fileAsDir := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(fileAsDir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing")
	for _, tc := range []struct {
		name, prefix, call, reason string
	}{
		{"empty argv", "let empty: List<String> = []\n", fmt.Sprintf("proc.run(empty, %q, 1000, \"\", 100, false, false, %s)", dir, nativeProcEnvExpr("separate")), "invalid-argument"},
		{"zero timeout", "", fmt.Sprintf("proc.run(%s, %q, 0, \"\", 100, false, false, %s)", nativeProcArgvExpr(), dir, nativeProcEnvExpr("separate")), "invalid-argument"},
		{"negative max-bytes", "", fmt.Sprintf("proc.run(%s, %q, 1000, \"\", -1, false, false, %s)", nativeProcArgvExpr(), dir, nativeProcEnvExpr("separate")), "invalid-argument"},
		{"env key with equals", "", fmt.Sprintf("proc.run(%s, %q, 1000, \"\", 100, false, false, {\"A=B\": \"v\", \"ZHEX_PROC_HELPER\": \"1\", \"ZHEX_PROC_MODE\": \"separate\"})", nativeProcArgvExpr(), dir), "invalid-argument"},
		{"missing workdir", "", fmt.Sprintf("proc.run(%s, %q, 1000, \"\", 100, false, false, %s)", nativeProcArgvExpr(), missing, nativeProcEnvExpr("separate")), "workdir"},
		{"file as workdir", "", fmt.Sprintf("proc.run(%s, %q, 1000, \"\", 100, false, false, %s)", nativeProcArgvExpr(), fileAsDir, nativeProcEnvExpr("separate")), "workdir"},
		{"missing executable", "", fmt.Sprintf("proc.run([%q], %q, 1000, \"\", 100, false, false, %s)", filepath.Join(dir, "no-such-executable"), dir, nativeProcEnvExpr("separate")), "launch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := tc.prefix + tc.call + ` catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
    Json.Null
`
			diffCase(t, "proc-"+strings.ReplaceAll(tc.name, " ", "-"), source, "")
		})
	}
	// unhandled failure renders the cataloged diagnostic with its learn URL
	t.Run("unhandled diagnostic", func(t *testing.T) {
		source := fmt.Sprintf("let r = proc.run(%s, %q, 1000, \"\", 100, false, false, %s) try\nprint(\"unreachable\")\n",
			nativeProcArgvExpr(), missing, nativeProcEnvExpr("separate"))
		binary := compileAndBuild(t, "proc-unhandled", source)
		out, stderr, code := runBinary(t, binary, "")
		if out != "" || code != 1 {
			t.Fatalf("unhandled run: code=%d stdout=%q stderr=%q", code, out, stderr)
		}
		for _, want := range []string{"process-run", "proc.run", "learn: https://desireco.github.io/zhex/errors.html#process-run"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("stderr lacks %q:\n%s", want, stderr)
			}
		}
	})
}

func TestNativeProcRunTruncationAndLossyUTF8(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name string
		mode string
		max  int
		want string
		hex  string
	}{
		{"zero with output", "rawout", 0, "", "61626364"},
		{"zero without output", "ignore", 0, "", "61626364"},
		{"exact limit", "rawout", 4, "abcd", "61626364"},
		{"over limit", "rawout", 3, "abc", "61626364"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := nativeProcEnvExpr(tc.mode, "ZHEX_PROC_BYTES", tc.hex)
			source := nativeProcJSONHelpers + "let result = " + nativeProcRunExpr(dir, 5000, "", tc.max, false, false, env) + ` try
match result
    case Json.Object(fields)
        print(text-field(fields, "stdout") == ` + strconv.Quote(tc.want) + `)
        print(text-field(fields, "stderr") == "")
        print(bool-field(fields, "truncated"))
    case _
        print("not-object")
`
			diffCase(t, "proc-trunc-"+strings.ReplaceAll(tc.name, " ", "-"), source, "")
		})
	}
	t.Run("lossy vectors", func(t *testing.T) {
		raw := []byte{0xFF, 0xFE, 'a', 0xC3, 0xE2, 0x82, 0xC0, 0xAF, 0xE0, 0x80, 0xAF, 0xED, 0xA0, 0x80, 0xF4, 0x90, 0x80, 0x80, 0x80, 0xF0, 0x9F, 0x92}
		raw = append(raw, []byte("café€𝄞")...)
		want := zhexrt.UTF8DecodeLossy(raw)
		env := nativeProcEnvExpr("rawout", "ZHEX_PROC_BYTES", hex.EncodeToString(raw))
		source := nativeProcJSONHelpers + "let result = " + nativeProcRunExpr(dir, 5000, "", len(raw), false, false, env) + ` try
match result
    case Json.Object(fields)
        print(text-field(fields, "stdout") == ` + strconv.Quote(want) + `)
        print(text-field(fields, "stderr") == "")
        print(bool-field(fields, "truncated"))
    case _
        print("not-object")
`
		diffCase(t, "proc-lossy", source, "")
	})
}

func TestNativeProcRunStdinEnvAndEnvAll(t *testing.T) {
	dir := t.TempDir()
	t.Run("stdin closed and text", func(t *testing.T) {
		closed := nativeProcJSONHelpers + "let result = " + nativeProcRunExpr(dir, 5000, "", 1000, false, false, nativeProcEnvExpr("stdin")) + ` try
match result
    case Json.Object(fields)
        print(text-field(fields, "stdout") == "")
        print(number-field(fields, "exit-code"))
    case _
        print("not-object")
`
		diffCase(t, "proc-stdin-closed", closed, "")
		echo := nativeProcJSONHelpers + "let result = " + nativeProcRunExpr(dir, 5000, "hello\n", 1000, false, false, nativeProcEnvExpr("stdin")) + ` try
match result
    case Json.Object(fields)
        print(text-field(fields, "stdout") == "hello\n")
    case _
        print("not-object")
`
		diffCase(t, "proc-stdin-echo", echo, "")
	})
	t.Run("env inherit and false", func(t *testing.T) {
		t.Setenv("ZHEX_PROC_PARENT", "parent")
		t.Setenv("ZHEX_PROC_EMPTY", "")
		t.Setenv("ZHEX_PROC_OVERRIDE", "from-parent")
		show := "ZHEX_PROC_PARENT,ZHEX_PROC_EMPTY,ZHEX_PROC_EXTRA,ZHEX_PROC_OVERRIDE"
		env := nativeProcEnvExpr("env", "ZHEX_PROC_SHOW", show, "ZHEX_PROC_EXTRA", "extra", "ZHEX_PROC_OVERRIDE", "from-child")
		for _, tc := range []struct {
			name    string
			inherit bool
		}{{"inherit true", true}, {"inherit false", false}} {
			t.Run(tc.name, func(t *testing.T) {
				source := nativeProcJSONHelpers + "let result = " + nativeProcRunExpr(dir, 5000, "", 1000, false, tc.inherit, env) + ` try
match result
    case Json.Object(fields)
        print(text-field(fields, "stdout"))
    case _
        print("not-object")
`
				diffCase(t, "proc-env-"+strings.ReplaceAll(tc.name, " ", "-"), source, "")
			})
		}
	})
	t.Run("env.all filter and env.load", func(t *testing.T) {
		t.Setenv("ZHEX_PROC_PARENT", "parent")
		t.Setenv("ZHEX_PROC_SECRET", "shh")
		t.Setenv("ZHEX_PROC_HELPER", "1")
		t.Setenv("ZHEX_PROC_MODE", "env")
		t.Setenv("ZHEX_PROC_SHOW", "ZHEX_PROC_PARENT,ZHEX_PROC_SECRET")
		source := nativeProcJSONHelpers + `let all = env.all()
let filtered: Map<String, String> = {}
for key, value in all
    if key != "ZHEX_PROC_SECRET"
        map.put(filtered, key, value)
let result = ` + nativeProcRunExpr(dir, 5000, "", 1000, false, false, "filtered") + ` try
match result
    case Json.Object(fields)
        print(text-field(fields, "stdout"))
    case _
        print("not-object")
let keys = map.keys(env.all())
print(text.join(keys, ",") == text.join(list.sort(keys), ","))
`
		diffCase(t, "proc-env-all-filter", source, "")
		// env.load then env.all sees the loaded key
		trackEnvKey := "ZHEX_PROC_LOADED_333"
		os.Unsetenv(trackEnvKey)
		t.Cleanup(func() { os.Unsetenv(trackEnvKey) })
		fixture := filepath.Join(dir, ".env-333")
		if err := os.WriteFile(fixture, []byte(trackEnvKey+"=from-file\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		loaded := `env.load(` + strconv.Quote(fixture) + `) try
match env.all()[` + strconv.Quote(trackEnvKey) + `]
    case Option.Some(value)
        print(value)
    case Option.None
        print("none")
`
		diffCase(t, "proc-env-load-all", loaded, "")
	})
}

func TestNativeProcRunTimeoutKillsGrandchild(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("process-group kill is not exercised on Windows")
	}
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "pid")
	source := nativeProcJSONHelpers + "let result = " + nativeProcRunExpr(dir, 2000, "", 1000, false, false, nativeProcEnvExpr("timeout", "ZHEX_PROC_PIDFILE", pidfile)) + ` try
match result
    case Json.Object(fields)
        print(bool-field(fields, "timed-out"))
        print(number-field(fields, "exit-code"))
        print(text-field(fields, "stdout") == "partial")
    case _
        print("not-object")
`
	binary := compileAndBuild(t, "proc-timeout", source)
	// 2000 ms: a -race-instrumented helper child can take over a second to
	// boot, and the group kill must not land before it writes "partial".
	start := time.Now()
	out, stderr, code := runBinary(t, binary, "")
	if code != 0 || stderr != "" || out != "true\n-1\ntrue\n" {
		t.Fatalf("timeout run: code=%d stdout=%q stderr=%q", code, out, stderr)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("timeout run took %v", elapsed)
	}
	pid := nativeProcWaitPIDFile(t, pidfile)
	t.Cleanup(func() { nativeProcessKillPID(pid) })
	nativeProcWaitDead(t, pid)
}

func TestNativeProcRunDetachedGrandchildSurvives(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("detached grandchild check is Unix-only")
	}
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "pid")
	marker := filepath.Join(dir, "marker")
	source := nativeProcJSONHelpers + "let result = " + nativeProcRunExpr(dir, 5000, "", 1000, false, false, nativeProcEnvExpr("detached", "ZHEX_PROC_PIDFILE", pidfile, "ZHEX_PROC_MARKER", marker)) + ` try
match result
    case Json.Object(fields)
        print(number-field(fields, "exit-code"))
        print(bool-field(fields, "timed-out"))
    case _
        print("not-object")
`
	binary := compileAndBuild(t, "proc-detached", source)
	start := time.Now()
	out, stderr, code := runBinary(t, binary, "")
	if code != 0 || stderr != "" || out != "0\nfalse\n" {
		t.Fatalf("detached run: code=%d stdout=%q stderr=%q", code, out, stderr)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("detached run waited %v for its grandchild", elapsed)
	}
	pid := nativeProcWaitPIDFile(t, pidfile)
	t.Cleanup(func() { nativeProcessKillPID(pid) })
	nativeProcWaitFile(t, marker)
	if !nativeProcessAlive(pid) {
		t.Fatalf("detached grandchild %d did not survive the call", pid)
	}
}

func TestNativeProcRunCancellation(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("signal cancellation is Unix-only here")
	}
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "pid")
	ready := filepath.Join(dir, "ready")
	caughtSource := nativeProcJSONHelpers + "let result = " + nativeProcRunExpr(dir, 10000, "", 1000, false, false, nativeProcEnvExpr("ready-group", "ZHEX_PROC_PIDFILE", pidfile, "ZHEX_PROC_READY", ready)) + ` catch problem
    print("caught:" + error.code(problem))
    print("op:" + error.operation(problem))
    print("msg:" + error.message(problem))
    Json.Null
let second = ` + nativeProcRunExpr(dir, 5000, "", 1000, false, false, nativeProcEnvExpr("separate")) + ` try
match second
    case Json.Object(fields)
        if text-field(fields, "stdout") == "out\n"
            print("second:true")
        else
            print("second:false")
    case _
        print("second:not-object")
`
	binary := compileAndBuild(t, "proc-cancel", caughtSource)
	p := startNativeCancelProc(t, binary)
	nativeProcWaitFile(t, ready)
	pid := nativeProcWaitPIDFile(t, pidfile)
	t.Cleanup(func() { nativeProcessKillPID(pid) })
	p.signal(os.Interrupt)
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	want := "caught:cancelled\nop:proc.run\nmsg:proc.run was cancelled\nsecond:true\n"
	if got := p.out.String(); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	if p.diag.String() != "" {
		t.Fatalf("stderr = %q", p.diag.String())
	}
	nativeProcWaitDead(t, pid)

	t.Run("unhandled", func(t *testing.T) {
		ready2 := filepath.Join(dir, "ready2")
		pidfile2 := filepath.Join(dir, "pid2")
		source := "let result = " + nativeProcRunExpr(dir, 10000, "", 1000, false, false, nativeProcEnvExpr("ready-group", "ZHEX_PROC_PIDFILE", pidfile2, "ZHEX_PROC_READY", ready2)) + " try\nprint(\"unreachable\")\n"
		binary := compileAndBuild(t, "proc-cancel-unhandled", source)
		p := startNativeCancelProc(t, binary)
		nativeProcWaitFile(t, ready2)
		pid2 := nativeProcWaitPIDFile(t, pidfile2)
		t.Cleanup(func() { nativeProcessKillPID(pid2) })
		p.signal(os.Interrupt)
		if err := p.waitExit(5 * time.Second); err == nil {
			t.Fatal("unhandled cancellation exited 0")
		}
		for _, want := range []string{"cancelled", "proc.run was cancelled", "learn: https://desireco.github.io/zhex/errors.html#cancelled"} {
			if !strings.Contains(p.diag.String(), want) {
				t.Fatalf("stderr lacks %q:\n%s", want, p.diag.String())
			}
		}
		nativeProcWaitDead(t, pid2)
	})
}

func TestNativeProcOpenURLValidationAndFakeOpener(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct{ name, input string }{
		{"file scheme", "file:///etc/passwd"},
		{"ftp scheme", "ftp://example.com"},
		{"flag", "--flag"},
		{"control", "https://example.com\n"},
		{"http colon", "http:foo"},
	} {
		t.Run("validation-"+tc.name, func(t *testing.T) {
			source := "let u = proc.open-url(" + strconv.Quote(tc.input) + `) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
`
			diffCase(t, "proc-open-url-"+strings.ReplaceAll(tc.name, " ", "-"), source, "")
		})
	}
	if goruntime.GOOS == "windows" {
		return
	}
	opener := "xdg-open"
	if goruntime.GOOS == "darwin" {
		opener = "open"
	}
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	outFile := filepath.Join(dir, "opened.txt")
	t.Setenv("ZHEX_OPEN_URL_OUT", outFile)
	script := filepath.Join(binDir, opener)
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf '%s' \"$1\" > \"$ZHEX_OPEN_URL_OUT\"\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	source := `let u = proc.open-url("https://example.com/a?b=c") try
print("opened")
`
	binary := compileAndBuild(t, "proc-open-url-ok", source)
	oldPath := os.Getenv("PATH")
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+oldPath)
	out, stderr, code := runBinary(t, binary, "")
	if code != 0 || stderr != "" || out != "opened\n" {
		t.Fatalf("fake opener run: code=%d stdout=%q stderr=%q", code, out, stderr)
	}
	recorded, err := os.ReadFile(outFile)
	if err != nil || string(recorded) != "https://example.com/a?b=c" {
		t.Fatalf("opener recorded %q (%v), want the URL verbatim", recorded, err)
	}
	// nonzero opener exit is reason launch
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 2\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	failSource := `let u = proc.open-url("https://example.com") catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
`
	failBinary := compileAndBuild(t, "proc-open-url-fail", failSource)
	out, stderr, code = runBinary(t, failBinary, "")
	if code != 0 || stderr != "" || out != "process-open-url\nlaunch\n" {
		t.Fatalf("nonzero opener: code=%d stdout=%q stderr=%q", code, out, stderr)
	}
	// missing opener on PATH is reason launch
	emptyDir := filepath.Join(dir, "empty")
	if err := os.MkdirAll(emptyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", emptyDir)
	out, stderr, code = runBinary(t, failBinary, "")
	if code != 0 || stderr != "" || out != "process-open-url\nlaunch\n" {
		t.Fatalf("missing opener: code=%d stdout=%q stderr=%q", code, out, stderr)
	}
}

func TestNativeEnvAllSnapshot(t *testing.T) {
	t.Setenv("ZHEX_ALL_Z", "z")
	t.Setenv("ZHEX_ALL_A", "")
	source := `word show(name: String) -> String
    match env.all()[name]
        case Option.Some(value)
            name + "=" + value
        case Option.None
            name + "=<none>"
print(show("ZHEX_ALL_Z"))
print(show("ZHEX_ALL_A"))
print(show("ZHEX_ALL_MISSING_7C31"))
let keys = map.keys(env.all())
print(text.join(keys, ",") == text.join(list.sort(keys), ","))
let snapshot = env.all()
let mutated = map.put(snapshot, "ZHEX_ALL_A", "changed")
print(show("ZHEX_ALL_A"))
`
	diffCase(t, "env-all-native", source, "")
}
