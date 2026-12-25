package lang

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

// TestProcessHelper is the child half of the interpreter's process tests:
// the test binary re-execs itself in a named mode, so no external shell is
// needed and raw bytes, exit statuses, environments, and grandchildren are
// exact.
func TestProcessHelper(t *testing.T) {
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
		child := processHelperSpawn("sleep")
		processWritePIDFile(os.Getenv("ZHEX_PROC_PIDFILE"), child.Process.Pid)
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "sleep":
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "detached":
		child := processHelperSpawn("marker")
		processWritePIDFile(os.Getenv("ZHEX_PROC_PIDFILE"), child.Process.Pid)
		os.Exit(0)
	case "marker":
		_ = os.WriteFile(os.Getenv("ZHEX_PROC_MARKER"), []byte("alive"), 0o600)
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "ready-group":
		_, _ = os.Stdout.WriteString("partial")
		child := processHelperSpawn("sleep")
		processWritePIDFile(os.Getenv("ZHEX_PROC_PIDFILE"), child.Process.Pid)
		processWritePIDFile(os.Getenv("ZHEX_PROC_READY"), os.Getpid())
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "create-marker":
		_ = os.WriteFile(os.Getenv("ZHEX_PROC_MARKER"), []byte("launched"), 0o600)
		os.Exit(0)
	case "wait-file":
		// Signal readiness, then wait for the release file and exit with the
		// requested status; used to observe proc.ended before and after exit.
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
	// #352 streaming modes: interactive stdio exchanges for proc.spawn.
	case "argv":
		fmt.Fprintf(os.Stdout, "%s", strings.Join(os.Args[2:], "|"))
		os.Exit(0)
	case "echo-lines":
		// Echo each stdin line back with a prefix until stdin ends.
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
		// Emit the \x1f-joined payloads as strict LF lines; the last payload
		// stays unterminated until the exit that follows.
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
		// A first line proves the child is up; then partial bytes keep
		// arriving for longer than the test's idle timeout.
		_, _ = os.Stdout.WriteString("ready\n")
		for i := 0; i < 12; i++ {
			_, _ = os.Stdout.WriteString("t")
			time.Sleep(100 * time.Millisecond)
		}
		_, _ = os.Stdout.WriteString("done\n")
		time.Sleep(10 * time.Second)
		os.Exit(0)
	case "stderr-huge":
		_, _ = os.Stderr.WriteString(strings.Repeat("e", 200<<10))
		_, _ = os.Stdout.WriteString("ok\n")
		time.Sleep(10 * time.Second)
		os.Exit(0)
	case "line-huge":
		_, _ = os.Stdout.WriteString(strings.Repeat("A", 1<<20) + "tail\nafter\n")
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
		// Drain stdin to EOF, then report the byte count and byte sum.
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
		// Interactive shutdown handshake: echo lines, and on "shutdown"
		// prove liveness with a marker file, ack, and exit 0.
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
		// Stay alive with a sleeping grandchild in the group; the pid file
		// lets tests verify the whole tree died.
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

// procJSONHelpers reads the six-key Json object in Zhex: one word per field
// kind, so tests compare values inside the program and print only stable
// lines.
const procJSONHelpers = `word number-field(fields: Map<String, Json>, key: String) -> String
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

func procArgvExpr() string {
	return "[" + strconv.Quote(os.Args[0]) + ", \"-test.run=^TestProcessHelper$\"]"
}

func procEnvExpr(mode string, extra ...string) string {
	pairs := []string{"ZHEX_PROC_HELPER", "1", "ZHEX_PROC_MODE", mode}
	pairs = append(pairs, extra...)
	parts := make([]string, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, strconv.Quote(pairs[i])+": "+strconv.Quote(pairs[i+1]))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

func procRunExpr(workdir string, timeoutMS int, stdin string, maxBytes int, merge, inherit bool, envExpr string) string {
	return fmt.Sprintf("proc.run(%s, %s, %d, %s, %d, %t, %t, %s)",
		procArgvExpr(), strconv.Quote(workdir), timeoutMS, strconv.Quote(stdin), maxBytes, merge, inherit, envExpr)
}

func procWaitPIDFile(t *testing.T, path string) int {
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

func procWaitFile(t *testing.T, path string) {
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

func procWaitDead(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	processKillPID(pid)
	t.Fatalf("process %d is still alive", pid)
}

func TestProcRunSeparateStdoutStderr(t *testing.T) {
	dir := t.TempDir()
	source := procJSONHelpers + "let result = " + procRunExpr(dir, 5000, "", 1000, false, false, procEnvExpr("separate")) + ` try
match result
    case Json.Object(fields)
        print(text.join(map.keys(fields), ","))
        print(number-field(fields, "exit-code"))
        print(bool-field(fields, "timed-out"))
        print(text-field(fields, "stdout") == "out\n")
        print(text-field(fields, "stderr") == "err\n")
        print(bool-field(fields, "truncated"))
        print(number-field(fields, "duration-ms"))
    case _
        print("not-object")
`
	out, err := runFile(t, source)
	if err != nil {
		t.Fatalf("proc.run failed: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	want := []string{
		"exit-code,timed-out,stdout,stderr,truncated,duration-ms",
		"0", "false", "true", "true", "false",
	}
	if len(lines) != len(want)+1 || strings.Join(lines[:len(want)], "|") != strings.Join(want, "|") {
		t.Fatalf("output = %q, want the pinned shape then a duration", out)
	}
	duration, derr := strconv.ParseInt(lines[len(want)], 10, 64)
	if derr != nil || duration < 0 || duration > 10000 {
		t.Fatalf("duration-ms = %q, want a bounded non-negative integer", lines[len(want)])
	}
}

func TestProcRunMergeStderr(t *testing.T) {
	dir := t.TempDir()
	source := procJSONHelpers + "let result = " + procRunExpr(dir, 5000, "", 1000, true, false, procEnvExpr("merge")) + ` try
match result
    case Json.Object(fields)
        let merged = text-field(fields, "stdout")
        print(text.contains(merged, "out"))
        print(text.contains(merged, "err"))
        print(text-field(fields, "stderr") == "")
        print(bool-field(fields, "truncated"))
    case _
        print("not-object")
`
	out, err := runFile(t, source)
	if err != nil {
		t.Fatalf("proc.run failed: %v", err)
	}
	if want := "true\ntrue\ntrue\nfalse\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestProcRunNonzeroExitIsData(t *testing.T) {
	dir := t.TempDir()
	source := procJSONHelpers + "let result = " + procRunExpr(dir, 5000, "", 1000, false, false, procEnvExpr("exit7")) + ` try
match result
    case Json.Object(fields)
        print(number-field(fields, "exit-code"))
        print(text-field(fields, "stdout") == "out7")
        print(text-field(fields, "stderr") == "err7")
        print(bool-field(fields, "timed-out"))
    case _
        print("not-object")
`
	out, err := runFile(t, source)
	if err != nil {
		t.Fatalf("nonzero exit must be Ok data: %v", err)
	}
	if want := "7\ntrue\ntrue\nfalse\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestProcRunValidationDiagnostics(t *testing.T) {
	dir := t.TempDir()
	fileAsDir := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(fileAsDir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing")
	for _, tc := range []struct {
		name   string
		prefix string
		call   string
		reason string
	}{
		{"empty argv", "let empty: List<String> = []\n", fmt.Sprintf("proc.run(empty, %q, 1000, \"\", 100, false, false, %s)", dir, procEnvExpr("separate")), "invalid-argument"},
		{"empty argv0", "", fmt.Sprintf("proc.run([\"\", \"x\"], %q, 1000, \"\", 100, false, false, %s)", dir, procEnvExpr("separate")), "invalid-argument"},
		{"zero timeout", "", fmt.Sprintf("proc.run(%s, %q, 0, \"\", 100, false, false, %s)", procArgvExpr(), dir, procEnvExpr("separate")), "invalid-argument"},
		{"negative max-bytes", "", fmt.Sprintf("proc.run(%s, %q, 1000, \"\", -1, false, false, %s)", procArgvExpr(), dir, procEnvExpr("separate")), "invalid-argument"},
		{"env key with equals", "", fmt.Sprintf("proc.run(%s, %q, 1000, \"\", 100, false, false, {\"A=B\": \"v\", \"ZHEX_PROC_HELPER\": \"1\", \"ZHEX_PROC_MODE\": \"separate\"})", procArgvExpr(), dir), "invalid-argument"},
		{"env key empty", "", fmt.Sprintf("proc.run(%s, %q, 1000, \"\", 100, false, false, {\"\": \"v\", \"ZHEX_PROC_HELPER\": \"1\", \"ZHEX_PROC_MODE\": \"separate\"})", procArgvExpr(), dir), "invalid-argument"},
		{"missing workdir", "", fmt.Sprintf("proc.run(%s, %q, 1000, \"\", 100, false, false, %s)", procArgvExpr(), missing, procEnvExpr("separate")), "workdir"},
		{"file as workdir", "", fmt.Sprintf("proc.run(%s, %q, 1000, \"\", 100, false, false, %s)", procArgvExpr(), fileAsDir, procEnvExpr("separate")), "workdir"},
		{"missing executable", "", fmt.Sprintf("proc.run([%q], %q, 1000, \"\", 100, false, false, %s)", filepath.Join(dir, "no-such-executable"), dir, procEnvExpr("separate")), "launch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := tc.prefix + tc.call + ` catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
    Json.Null
`
			out, err := runFile(t, source)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			want := "process-run\nproc.run\n" + tc.reason + "\n"
			if out != want {
				t.Fatalf("output = %q, want %q", out, want)
			}
		})
	}
}

func TestProcRunCaptureLimitAndZeroMaxBytes(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name      string
		max       int
		stdout    string
		truncated string
	}{
		{"zero with output", 0, "", "true"},
		{"zero without output", 0, "", "false"},
		{"exact limit", 4, "abcd", "false"},
		{"over the limit", 3, "abc", "true"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mode := "rawout"
			if tc.name == "zero without output" {
				mode = "ignore"
			}
			env := procEnvExpr(mode, "ZHEX_PROC_BYTES", "61626364")
			source := procJSONHelpers + "let result = " + procRunExpr(dir, 5000, "", tc.max, false, false, env) + ` try
match result
    case Json.Object(fields)
        print(text-field(fields, "stdout") == "` + tc.stdout + `")
        print(text-field(fields, "stderr") == "")
        print(bool-field(fields, "truncated"))
    case _
        print("not-object")
`
			out, err := runFile(t, source)
			if err != nil {
				t.Fatalf("proc.run failed: %v", err)
			}
			if want := "true\ntrue\n" + tc.truncated + "\n"; out != want {
				t.Fatalf("output = %q, want %q", out, want)
			}
		})
	}
}

func TestProcRunLossyUTF8PinnedVectors(t *testing.T) {
	dir := t.TempDir()
	raw := []byte{0xFF, 0xFE, 'a', 0xC3, 0xE2, 0x82, 0xC0, 0xAF, 0xE0, 0x80, 0xAF, 0xED, 0xA0, 0x80, 0xF4, 0x90, 0x80, 0x80, 0x80, 0xF0, 0x9F, 0x92}
	raw = append(raw, []byte("café€𝄞")...)
	want := zhexrt.UTF8DecodeLossy(raw)
	env := procEnvExpr("rawout", "ZHEX_PROC_BYTES", hex.EncodeToString(raw))
	source := procJSONHelpers + "let result = " + procRunExpr(dir, 5000, "", len(raw), false, false, env) + ` try
match result
    case Json.Object(fields)
        print(text-field(fields, "stdout") == ` + strconv.Quote(want) + `)
        print(text-field(fields, "stderr") == "")
        print(bool-field(fields, "truncated"))
    case _
        print("not-object")
`
	out, err := runFile(t, source)
	if err != nil {
		t.Fatalf("proc.run failed: %v", err)
	}
	if wantOut := "true\ntrue\nfalse\n"; out != wantOut {
		t.Fatalf("output = %q, want %q", out, wantOut)
	}
}

func TestProcRunStdinTextClosedAndLarge(t *testing.T) {
	dir := t.TempDir()
	// empty stdin closes: the echo child sees EOF and exits promptly
	start := time.Now()
	source := procJSONHelpers + "let result = " + procRunExpr(dir, 5000, "", 1000, false, false, procEnvExpr("stdin")) + ` try
match result
    case Json.Object(fields)
        print(text-field(fields, "stdout") == "")
        print(number-field(fields, "exit-code"))
    case _
        print("not-object")
`
	out, err := runFile(t, source)
	if err != nil {
		t.Fatalf("closed stdin failed: %v", err)
	}
	if want := "true\n0\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("closed stdin took %v", elapsed)
	}
	// non-empty text is piped and echoed
	source = procJSONHelpers + "let result = " + procRunExpr(dir, 5000, "hello\n", 1000, false, false, procEnvExpr("stdin")) + ` try
match result
    case Json.Object(fields)
        print(text-field(fields, "stdout") == "hello\n")
    case _
        print("not-object")
`
	out, err = runFile(t, source)
	if err != nil {
		t.Fatalf("stdin echo failed: %v", err)
	}
	if want := "true\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	// large stdin beyond the pipe buffer echoes without deadlock
	large := strings.Repeat("0123456789abcdef", 12500)
	source = procJSONHelpers + "let result = " + procRunExpr(dir, 10000, large, 300000, false, false, procEnvExpr("stdin")) + ` try
match result
    case Json.Object(fields)
        print(text.length(text-field(fields, "stdout")))
    case _
        print("not-object")
`
	out, err = runFile(t, source)
	if err != nil {
		t.Fatalf("large stdin failed: %v", err)
	}
	if want := "200000\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	// a child that exits without reading large stdin still returns promptly
	start = time.Now()
	source = procJSONHelpers + "let result = " + procRunExpr(dir, 5000, large, 1000, false, false, procEnvExpr("ignore")) + ` try
match result
    case Json.Object(fields)
        print(number-field(fields, "exit-code"))
    case _
        print("not-object")
`
	out, err = runFile(t, source)
	if err != nil {
		t.Fatalf("ignored stdin failed: %v", err)
	}
	if want := "0\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("child ignoring stdin took %v", elapsed)
	}
}

func TestProcRunEnvInheritSetFalseAndEnvAllFilter(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZHEX_PROC_PARENT", "parent")
	t.Setenv("ZHEX_PROC_EMPTY", "")
	t.Setenv("ZHEX_PROC_OVERRIDE", "from-parent")
	t.Setenv("ZHEX_PROC_SECRET", "shh")
	t.Setenv("ZHEX_PROC_HELPER", "1")
	t.Setenv("ZHEX_PROC_MODE", "env")
	t.Setenv("ZHEX_PROC_SHOW", "ZHEX_PROC_PARENT,ZHEX_PROC_EMPTY,ZHEX_PROC_EXTRA,ZHEX_PROC_OVERRIDE,ZHEX_PROC_SECRET")
	show := []struct {
		name  string
		extra []string
		merge bool
		want  string
	}{
		{"inherit true", []string{"ZHEX_PROC_EXTRA", "extra", "ZHEX_PROC_OVERRIDE", "from-child"}, true,
			"ZHEX_PROC_PARENT=parent\nZHEX_PROC_EMPTY=\nZHEX_PROC_EXTRA=extra\nZHEX_PROC_OVERRIDE=from-child\nZHEX_PROC_SECRET=shh\n\n"},
		{"inherit false", []string{"ZHEX_PROC_EXTRA", "extra", "ZHEX_PROC_OVERRIDE", "from-child"}, false,
			"ZHEX_PROC_PARENT=<unset>\nZHEX_PROC_EMPTY=<unset>\nZHEX_PROC_EXTRA=extra\nZHEX_PROC_OVERRIDE=from-child\nZHEX_PROC_SECRET=<unset>\n\n"},
	}
	for _, tc := range show {
		t.Run(tc.name, func(t *testing.T) {
			env := procEnvExpr("env", append(tc.extra, "ZHEX_PROC_SHOW", "ZHEX_PROC_PARENT,ZHEX_PROC_EMPTY,ZHEX_PROC_EXTRA,ZHEX_PROC_OVERRIDE,ZHEX_PROC_SECRET")...)
			source := procJSONHelpers + "let result = " + procRunExpr(dir, 5000, "", 1000, false, tc.merge, env) + ` try
match result
    case Json.Object(fields)
        print(text-field(fields, "stdout"))
    case _
        print("not-object")
`
			out, err := runFile(t, source)
			if err != nil {
				t.Fatalf("proc.run failed: %v", err)
			}
			if out != tc.want {
				t.Fatalf("output = %q, want %q", out, tc.want)
			}
		})
	}
	// a pure-Zhex filter over env.all() builds the child environment
	t.Run("env.all filter", func(t *testing.T) {
		source := procJSONHelpers + `let all = env.all()
let filtered: Map<String, String> = {}
for key, value in all
    if key != "ZHEX_PROC_SECRET"
        map.put(filtered, key, value)
let result = proc.run(` + procArgvExpr() + `, "` + dir + `", 5000, "", 1000, false, false, filtered) try
match result
    case Json.Object(fields)
        print(text-field(fields, "stdout"))
    case _
        print("not-object")
`
		out, err := runFile(t, source)
		if err != nil {
			t.Fatalf("proc.run failed: %v", err)
		}
		want := "ZHEX_PROC_PARENT=parent\nZHEX_PROC_EMPTY=\nZHEX_PROC_EXTRA=<unset>\nZHEX_PROC_OVERRIDE=from-parent\nZHEX_PROC_SECRET=<unset>\n\n"
		if out != want {
			t.Fatalf("output = %q, want %q", out, want)
		}
	})
}

func TestProcRunTimeoutTimedOutPartialOutputAndGrandchildKilled(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("process-group kill is not exercised on Windows")
	}
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "pid")
	start := time.Now()
	source := procJSONHelpers + "let result = " + procRunExpr(dir, 1000, "", 1000, false, false, procEnvExpr("timeout", "ZHEX_PROC_PIDFILE", pidfile)) + ` try
match result
    case Json.Object(fields)
        print(bool-field(fields, "timed-out"))
        print(number-field(fields, "exit-code"))
        print(text-field(fields, "stdout") == "partial")
    case _
        print("not-object")
`
	out, err := runFile(t, source)
	if err != nil {
		t.Fatalf("proc.run failed: %v", err)
	}
	if want := "true\n-1\ntrue\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("timeout run took %v", elapsed)
	}
	pid := procWaitPIDFile(t, pidfile)
	t.Cleanup(func() { processKillPID(pid) })
	procWaitDead(t, pid)
}

func TestProcRunDetachedGrandchildSurvivesCall(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("detached grandchild check is Unix-only")
	}
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "pid")
	marker := filepath.Join(dir, "marker")
	start := time.Now()
	source := procJSONHelpers + "let result = " + procRunExpr(dir, 5000, "", 1000, false, false, procEnvExpr("detached", "ZHEX_PROC_PIDFILE", pidfile, "ZHEX_PROC_MARKER", marker)) + ` try
match result
    case Json.Object(fields)
        print(number-field(fields, "exit-code"))
        print(bool-field(fields, "timed-out"))
    case _
        print("not-object")
`
	out, err := runFile(t, source)
	if err != nil {
		t.Fatalf("proc.run failed: %v", err)
	}
	if want := "0\nfalse\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("detached run waited %v for its grandchild", elapsed)
	}
	pid := procWaitPIDFile(t, pidfile)
	t.Cleanup(func() { processKillPID(pid) })
	procWaitFile(t, marker)
	if !processAlive(pid) {
		t.Fatalf("detached grandchild %d did not survive the call", pid)
	}
}

func TestProcRunCancelledErrorShape(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("process-group kill is not exercised on Windows")
	}
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "pid")
	ready := filepath.Join(dir, "ready")
	cancel := zhexrt.NewCancel()
	source := procJSONHelpers + "let result = " + procRunExpr(dir, 10000, "", 1000, false, false, procEnvExpr("ready-group", "ZHEX_PROC_PIDFILE", pidfile, "ZHEX_PROC_READY", ready)) + ` catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.message(problem))
    Json.Null
let second = ` + procRunExpr(dir, 5000, "", 1000, false, false, procEnvExpr("separate")) + ` try
match second
    case Json.Object(fields)
        print(text-field(fields, "stdout") == "out\n")
    case _
        print("not-object")
`
	out, done := startCancellableRun(t, source, strings.NewReader(""), cancel, RunOptions{})
	procWaitFile(t, ready)
	pid := procWaitPIDFile(t, pidfile)
	t.Cleanup(func() { processKillPID(pid) })
	cancel.Signal()
	if err := waitRun(t, done); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	want := "cancelled\nproc.run\nproc.run was cancelled\ntrue\n"
	if got := out.String(); got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
	procWaitDead(t, pid)
	if cancel.Pending() {
		t.Fatal("cancelled proc.run must consume the pending flag")
	}
}

func TestProcRunPendingCancellationConsumesWithoutLaunching(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	cancel := zhexrt.NewCancel()
	cancel.Signal()
	source := "let result = " + procRunExpr(dir, 5000, "", 1000, false, false, procEnvExpr("create-marker", "ZHEX_PROC_MARKER", marker)) + ` try
print("unreachable")
`
	var out safeBuffer
	start := time.Now()
	err := RunWithModulesOptions("cancel.zhex", source, strings.NewReader(""), &out, RunOptions{Cancel: cancel}, nil)
	if err == nil {
		t.Fatal("expected the unhandled cancellation diagnostic")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("pending cancellation blocked for %v", elapsed)
	}
	if _, statErr := os.Stat(marker); !os.IsNotExist(statErr) {
		t.Fatalf("pending cancellation launched the child (marker: %v)", statErr)
	}
	d, ok := err.(*diagnostic)
	if !ok || string(d.code) != "cancelled" || d.operation != "proc.run" || d.message != "proc.run was cancelled" {
		t.Fatalf("diagnostic = %+v", d)
	}
	report, ok := Report(err)
	if !ok {
		t.Fatal("Report failed")
	}
	if !strings.Contains(report, `"code":"cancelled"`) || !strings.Contains(report, `https://desireco.github.io/zhex/errors.html#cancelled`) {
		t.Fatalf("report = %s", report)
	}
	if !strings.HasSuffix(err.Error(), "learn: https://desireco.github.io/zhex/errors.html#cancelled") {
		t.Fatalf("rendered diagnostic lacks the learn line: %q", err.Error())
	}
	if cancel.Pending() {
		t.Fatal("pending flag must be consumed")
	}
}

func TestProcOpenURLValidationRejectsSchemesFlagsControls(t *testing.T) {
	for _, input := range []string{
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
	} {
		t.Run(strconv.Quote(input), func(t *testing.T) {
			source := "let opened = proc.open-url(" + strconv.Quote(input) + `) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
`
			out, err := runFile(t, source)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if want := "process-open-url\nproc.open-url\ninvalid-argument\n"; out != want {
				t.Fatalf("output = %q, want %q", out, want)
			}
		})
	}
}

func TestProcOpenURLOpensThroughInjectableSeam(t *testing.T) {
	old := procOpenURL
	t.Cleanup(func() { procOpenURL = old })
	var opened []string
	procOpenURL = func(pos zhexrt.Pos, raw string) zhexrt.Result[zhexrt.Unit] {
		opened = append(opened, raw)
		return zhexrt.Ok(zhexrt.Unit{})
	}
	source := `let a = proc.open-url("https://example.com/a?b=c") try
let b = proc.open-url("HTTP://Example.com/Path") try
print("opened")
`
	out, err := runFile(t, source)
	if err != nil {
		t.Fatalf("proc.open-url failed: %v", err)
	}
	if out != "opened\n" {
		t.Fatalf("output = %q", out)
	}
	if len(opened) != 2 || opened[0] != "https://example.com/a?b=c" || opened[1] != "HTTP://Example.com/Path" {
		t.Fatalf("seam recorded %q", opened)
	}
	// an injected launch failure keeps its code, operation, and reason
	for _, tc := range []struct {
		name   string
		reason string
	}{
		{"launch", "launch"},
		{"other", "other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			procOpenURL = func(pos zhexrt.Pos, raw string) zhexrt.Result[zhexrt.Unit] {
				return zhexrt.Result[zhexrt.Unit]{Err: &zhexrt.Error{
					Pos: pos, Code: "process-open-url", Operation: "proc.open-url",
					Message: "boom", Details: map[string]string{"reason": tc.reason},
				}}
			}
			source := `let opened = proc.open-url("https://example.com") catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
`
			out, err := runFile(t, source)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if want := "process-open-url\nproc.open-url\n" + tc.reason + "\n"; out != want {
				t.Fatalf("output = %q, want %q", out, want)
			}
		})
	}
}

func TestProcWordsPartialsAndSignatures(t *testing.T) {
	// partials: every hole of proc.run, one hole of proc.open-url
	dir := t.TempDir()
	source := `let runner = proc.run _, _, _, _, _, _, _, _
let empty: List<String> = []
let result = runner(empty, "` + dir + `", 1000, "", 100, false, false, {"ZHEX_PROC_HELPER": "1"}) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    Json.Null
let opener = proc.open-url _
let bad = opener("file:///x") catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
print("done")
`
	out, err := runFile(t, source)
	if err != nil {
		t.Fatalf("partials failed: %v", err)
	}
	if want := "process-run\ninvalid-argument\nprocess-open-url\ninvalid-argument\ndone\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	for _, tc := range []struct {
		name, source, want string
	}{
		{"proc.run short", "proc.run([\"x\"], \".\", 1000, \"\", 100, false, true)\n", "proc.run requires 8 arguments, found 7"},
		{"env.all takes no args", "let m = env.all(1)\n", "env.all requires 0 arguments, found 1"},
		{"proc.open-url wrong type", "let u = proc.open-url(1) try\n", "argument 1 of proc.open-url requires type String, found Int"},
		{"proc.run wrong list type", "let r = proc.run([1], \".\", 1000, \"\", 100, false, true, {\"a\": \"b\"}) try\n", "argument 1 of proc.run requires type List<String>, found List<Int>"},
		{"env.all has no Result", "print(env.all() try)\n", "try requires a Result, found Map<String, String>"},
		{"proc.run bare Result", "let empty: List<String> = []\nproc.run(empty, \".\", 1000, \"\", 100, false, true, {\"a\": \"b\"})\n", "Result must be handled or propagated"},
		{"proc.open-url bare Result", "proc.open-url(\"https://example.com\")\n", "Result must be handled or propagated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := runFile(t, tc.source)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
	// the three words are host words and complete/hover like the others
	host := map[string]bool{}
	for _, word := range HostWords() {
		host[word] = true
	}
	for _, want := range []string{"env.all", "proc.run", "proc.open-url"} {
		if !host[want] {
			t.Errorf("HostWords lacks %q", want)
		}
	}
	info, err := Inspect("/proj/main.zhex", "let m = env.all()\nlet u = proc.open-url(\"https://example.com\") try\n", func(string) (ModuleSource, bool) { return ModuleSource{}, false })
	if err != nil {
		t.Fatalf("Inspect failed: %v", err)
	}
	labels := func(items []CompletionItemInfo) map[string]bool {
		set := map[string]bool{}
		for _, item := range items {
			set[item.Label] = true
		}
		return set
	}
	if env := labels(info.CompletionsAt(1, 1, "env.")); !env["all"] || !env["get"] {
		t.Errorf("env completions lack all: %v", env)
	}
	if proc := labels(info.CompletionsAt(1, 1, "proc.")); !proc["run"] || !proc["open-url"] {
		t.Errorf("proc completions: %v", proc)
	}
	if h, ok := info.HoverAt(2, 12); !ok || !strings.Contains(h.Contents, "proc.open-url") || !strings.Contains(h.Contents, "Result<Unit, Error>") {
		t.Errorf("hover on proc.open-url: ok=%v contents=%q", ok, h.Contents)
	}
	if h, ok := info.HoverAt(1, 11); !ok || !strings.Contains(h.Contents, "env.all") || !strings.Contains(h.Contents, "Map<String, String>") {
		t.Errorf("hover on env.all: ok=%v contents=%q", ok, h.Contents)
	}
}
