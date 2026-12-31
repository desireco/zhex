package native

import (
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// #352 native parity tests: the proc.spawn streaming seam compiles to the
// shared zhexrt runtime, so every differential row must agree byte-for-byte
// between the compiled binary and the in-process interpreter.

const nativeStreamHelpers = `word option-text(value: Option<String>, fallback: String) -> String
    match value
        case Option.Some(line)
            line
        case Option.None
            fallback

`

func nativeProcSpawnExpr(mode, workdir, stderrMode string, envExtra ...string) string {
	return "proc.spawn(" + nativeProcArgvExpr() + ", " + strconv.Quote(workdir) + ", true, " +
		nativeProcEnvExpr(mode, envExtra...) + ", " + strconv.Quote(stderrMode) + ") try"
}

func nativeStreamSource(body string) string {
	return nativeStreamHelpers + body
}

func TestNativeProcSpawnEchoMultiTurn(t *testing.T) {
	t.Parallel()
	source := nativeStreamSource(`let child = ` + nativeProcSpawnExpr("echo-lines", ".", "inherit") + `
proc.write-line(child, "a") try
print(option-text(proc.read-line(child) try, "<none>"))
proc.write-line(child, "b") try
print(option-text(proc.read-line(child) try, "<none>"))
proc.close-stdin(child)
print(option-text(proc.read-line(child) try, "<eof>"))
print(int.to-string(proc.wait(child) try))
`)
	diffCase(t, "native-proc-echo", source, "")
}

func TestNativeProcEndedBeforeAndAfterExit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ready := filepath.Join(dir, "ready")
	release := filepath.Join(dir, "release")
	source := nativeStreamSource(`let child = ` + nativeProcSpawnExpr("wait-file", ".", "discard",
		"ZHEX_PROC_READY", ready, "ZHEX_PROC_WAITFILE", release, "ZHEX_PROC_EXIT", "7") + `
while not file.exists(` + strconv.Quote(ready) + `)
    pass
match proc.ended(child)
    case Option.Some(n)
        print("before-some " + int.to-string(n))
    case Option.None
        print("before-none")
file.write("", ` + strconv.Quote(release) + `) try
var code = -99
while code == -99
    match proc.ended(child)
        case Option.Some(n)
            code = n
        case Option.None
            pass
print("after " + int.to-string(code))
print("wait " + int.to-string(proc.wait(child) try))
`)
	diffCase(t, "native-proc-ended", source, "")
}

func TestNativeProcSpawnStrictLFSplitsOnlyOnByte0A(t *testing.T) {
	t.Parallel()
	lines := "a\u2028b\x1fc\u2029d\x1f\r\n\x1f\x1fx\rY\x1fz\r"
	source := nativeStreamSource(`let child = ` + nativeProcSpawnExpr("stream-lines", ".", "inherit", "ZHEX_PROC_LINES", lines) + `
print(option-text(proc.read-line(child, 0) try, "<eof>"))
print(option-text(proc.read-line(child, 0) try, "<eof>"))
print(option-text(proc.read-line(child, 0) try, "<eof>"))
print(option-text(proc.read-line(child, 0) try, "<eof>"))
print(option-text(proc.read-line(child, 0) try, "<eof>"))
print(option-text(proc.read-line(child, 0) try, "<eof>"))
print(option-text(proc.read-line(child, 0) try, "<eof>"))
print(option-text(proc.read-line(child, 0) try, "<eof>"))
proc.kill(child)
`)
	diffCase(t, "native-proc-strict-lf", source, "")
}

func TestNativeProcReadLineLossyUTF8Vectors(t *testing.T) {
	t.Parallel()
	cases := []struct{ hex, want string }{
		{"FFFE", "\uFFFD\uFFFD"},
		{"61C3", "a\uFFFD"},
		{"E282", "\uFFFD"},
		{"C3A9E282ACF09D849E", "é€𝄞"},
	}
	for _, tc := range cases {
		source := nativeStreamSource(`let child = proc.spawn(` + nativeProcArgvExpr() + `, ".", true, ` +
			nativeProcEnvExpr("rawout", "ZHEX_PROC_BYTES", tc.hex) + `, "inherit") try
print(option-text(proc.read-line(child, 0) try, "<eof>"))
proc.kill(child)
`)
		diffCase(t, "native-proc-lossy-"+tc.hex, source, "")
	}
}

func TestNativeProcReadLineTimeoutRetriesAndTooLarge(t *testing.T) {
	t.Parallel()
	source := nativeStreamSource(`let child = ` + nativeProcSpawnExpr("slow-stream", ".", "inherit") + `
let first = proc.read-line(child, 100) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
    Option.None
print(option-text(first, "<none>"))
print(option-text(proc.read-line(child, 5000) try, "<eof>"))
print(option-text(proc.read-line(child, 5000) try, "<eof>"))
proc.kill(child)
`)
	diffCase(t, "native-proc-timeout", source, "")

	over := nativeStreamSource(`let child = ` + nativeProcSpawnExpr("exact-line", ".", "inherit", "ZHEX_PROC_N", "10") + `
let first = proc.read-line(child, 0, 9) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    Option.None
print(option-text(first, "<none>"))
print(option-text(proc.read-line(child, 0, 9) try, "<eof>"))
proc.kill(child)
`)
	diffCase(t, "native-proc-too-large", over, "")
}

func TestNativeProcSpawnValidationAndStderrModes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing-folder")
	logPath := filepath.Join(dir, "log.txt")
	rows := []struct{ name, source string }{
		{"empty argv", nativeProcValidationSource("none", "\".\"", "\"inherit\"")},
		{"missing workdir", nativeProcValidationSource("[\"true\"]", strconv.Quote(missing), "\"inherit\"")},
		{"missing executable", nativeProcValidationSource("[\"zhex-missing-executable-4271\"]", "\".\"", "\"inherit\"")},
		{"bad stderr mode", nativeProcValidationSource("[\"true\"]", "\".\"", "\"nope\"")},
		{"discard", nativeStreamSource("let child = " + nativeProcSpawnExpr("stderr-huge", ".", "discard") + "\nprint(option-text(proc.read-line(child, 5000) try, \"<eof>\"))\nproc.kill(child)\n")},
		{"file", nativeStreamSource("let child = " + nativeProcSpawnExpr("stderr-huge", ".", "file:"+logPath) + "\nprint(option-text(proc.read-line(child, 5000) try, \"<eof>\"))\nproc.kill(child)\n")},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			diffCase(t, "native-proc-"+row.name, row.source, "")
		})
	}
	data, err := os.ReadFile(logPath)
	if err != nil || len(data) < 200<<10 {
		t.Fatalf("stderr log = %d bytes, err %v", len(data), err)
	}
}

func TestNativeProcWriteBytesCloseStdin(t *testing.T) {
	t.Parallel()
	source := nativeStreamSource(`let child = ` + nativeProcSpawnExpr("count-stdin", ".", "inherit") + `
proc.write-line(child, "embedded\nnewline") try
proc.write-bytes(child, bytes.from-list([0, 255, 65]) try) try
proc.close-stdin(child)
proc.close-stdin(child)
print(option-text(proc.read-line(child, 2000) try, "<eof>"))
print(int.to-string(proc.wait(child) try))
let late = proc.write-line(child, "x") catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
`)
	diffCase(t, "native-proc-write-close", source, "")
}

func TestNativeProcWaitTimeoutKillsGrandchild(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "gc.pid")
	source := nativeStreamSource(`let child = ` + nativeProcSpawnExpr("stream-grandchild", ".", "inherit", "ZHEX_PROC_PIDFILE", pidfile) + `
while not file.exists(` + strconv.Quote(pidfile) + `)
    duration.sleep(duration.from-milliseconds(10)) try
let bounded = proc.wait(child, 200) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
    -2
print(int.to-string(bounded))
print(int.to-string(proc.wait(child) try))
`)
	diffCase(t, "native-proc-wait-timeout", source, "")
	gcPID := nativeWaitPIDFile(t, pidfile)
	nativeWaitDead(t, gcPID)
}

func TestNativeProcKillTree(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "gc.pid")
	source := nativeStreamSource(`let child = ` + nativeProcSpawnExpr("stream-grandchild", ".", "inherit", "ZHEX_PROC_PIDFILE", pidfile) + `
while not file.exists(` + strconv.Quote(pidfile) + `)
    duration.sleep(duration.from-milliseconds(10)) try
proc.kill(child)
proc.kill(child)
print(option-text(proc.read-line(child, 200) try, "<eof>"))
let write = proc.write-line(child, "x") catch problem
    print(error.detail(problem, "reason"))
print(int.to-string(proc.wait(child) try))
`)
	diffCase(t, "native-proc-kill-tree", source, "")
	gcPID := nativeWaitPIDFile(t, pidfile)
	nativeWaitDead(t, gcPID)
}

func TestNativeProcKillViaDeferRunsOnExitAndError(t *testing.T) {
	t.Parallel()
	source := nativeStreamHelpers + `word run-child()
    let child = ` + nativeProcSpawnExpr("sleep", ".", "inherit") + `
    defer proc.kill(child)
    3
print(int.to-string(run-child() try))
word run-error()
    let child = ` + nativeProcSpawnExpr("sleep", ".", "inherit") + `
    defer proc.kill(child)
    text.to-int("nope") try
let failed = run-error() catch problem
    1
print(failed)
`
	diffCase(t, "native-proc-defer", source, "")
}

// nativeProcValidationSource wraps one invalid spawn in a word whose try
// propagates, so the top-level catch sees the process-spawn diagnostic.
func nativeProcValidationSource(argv, dir, mode string) string {
	return `word start(argv: List<String>, dir: String, mode: String)
    let child = proc.spawn(argv, dir, true, {"A": "1"}, mode) try
    proc.kill(child)
let none: List<String> = []
start(` + argv + ", " + dir + ", " + mode + `) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
`
}

func nativeWaitPIDFile(t *testing.T, path string) int {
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

func nativeWaitDead(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if syscall.Kill(pid, 0) != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	if p, perr := os.FindProcess(pid); perr == nil {
		_ = p.Kill()
		_, _ = p.Wait()
	}
	t.Fatalf("grandchild %d is still alive", pid)
}

// #352 cancellation parity: cancelling a blocked proc.read-line keeps the
// child alive so the wrapper can send its shutdown message, drain, and
// close cleanly, and cancelling a blocked proc.wait kills the whole process
// group. These rows run the interpreter cancellation programs as native
// binaries against the process's own SIGINT, mirroring the interpreter
// rows in internal/lang/procspawn_test.go.
func TestNativeProcReadLineCancellationSendsShutdownBeforeWait(t *testing.T) {
	t.Parallel()
	if goruntime.GOOS == "windows" {
		t.Skip("signal cancellation is Unix-only here")
	}
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	source := nativeStreamSource(`let child = ` + nativeProcSpawnExpr("shutdown", ".", "inherit", "ZHEX_PROC_MARKER", marker) + `
let line = proc.read-line(child, 0) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.message(problem))
    Option.None
print(option-text(line, "<none>"))
proc.write-line(child, "shutdown") try
print(option-text(proc.read-line(child, 2000) try, "<eof>"))
print(int.to-string(proc.wait(child) try))
`)
	binary := compileAndBuild(t, "proc-readline-cancel", source)
	p := startNativeCancelProc(t, binary)
	time.Sleep(300 * time.Millisecond)
	p.signal(os.Interrupt)
	if err := p.waitExit(10 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	want := "cancelled\nproc.read-line\nproc.read-line was cancelled\n<none>\nack\n0\n"
	if got := p.out.String(); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	if p.diag.String() != "" {
		t.Fatalf("stderr = %q", p.diag.String())
	}
	if _, statErr := os.Stat(marker); statErr != nil {
		t.Fatalf("marker missing: the child died on a read-line cancellation: %v", statErr)
	}
}

func TestNativeProcWaitCancellationKillsGroup(t *testing.T) {
	t.Parallel()
	if goruntime.GOOS == "windows" {
		t.Skip("signal cancellation is Unix-only here")
	}
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "gc.pid")
	source := nativeStreamSource(`let child = ` + nativeProcSpawnExpr("stream-grandchild", ".", "inherit", "ZHEX_PROC_PIDFILE", pidfile) + `
while not file.exists(` + strconv.Quote(pidfile) + `)
    duration.sleep(duration.from-milliseconds(10)) try
let result = proc.wait(child, 0) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    -2
print(int.to-string(result))
`)
	binary := compileAndBuild(t, "proc-wait-cancel", source)
	p := startNativeCancelProc(t, binary)
	nativeProcWaitFile(t, pidfile)
	time.Sleep(300 * time.Millisecond)
	p.signal(os.Interrupt)
	if err := p.waitExit(10 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	want := "cancelled\nproc.wait\n-2\n"
	if got := p.out.String(); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	if p.diag.String() != "" {
		t.Fatalf("stderr = %q", p.diag.String())
	}
	gcPID := nativeWaitPIDFile(t, pidfile)
	nativeWaitDead(t, gcPID)
}
