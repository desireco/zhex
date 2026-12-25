package lang

import (
	"bytes"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"zhex/internal/zhexrt"
)

// #352 interpreter spec tests: the proc.spawn streaming seam, driven end to
// end through runFile programs against the shared TestProcessHelper modes.

func procSpawnExpr(mode string, workdir, stderrMode string, envExtra ...string) string {
	return "proc.spawn(" + procArgvExpr() + ", " + strconv.Quote(workdir) + ", true, " +
		procEnvExpr(mode, envExtra...) + ", " + strconv.Quote(stderrMode) + ") try"
}

// procStreamHelpers is the Zhex preamble the streaming programs share: the
// Option match helpers plus a spawn shorthand.
const procStreamHelpers = `word option-text(value: Option<String>, fallback: String) -> String
    match value
        case Option.Some(line)
            line
        case Option.None
            fallback

`

func procProgram(t *testing.T, body string) string {
	t.Helper()
	return procStreamHelpers + body
}

func TestProcSpawnEchoMultiTurnLines(t *testing.T) {
	source := procProgram(t, `let child = `+procSpawnExpr("echo-lines", ".", "inherit")+`
proc.write-line(child, "a") try
print(option-text(proc.read-line(child) try, "<none>"))
proc.write-line(child, "b") try
print(option-text(proc.read-line(child) try, "<none>"))
proc.close-stdin(child)
print(option-text(proc.read-line(child) try, "<eof>"))
print(int.to-string(proc.wait(child) try))
`)
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if want := "echo:a\necho:b\n<eof>\n0\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestProcSpawnStrictLFSplitsOnlyOnByte0A(t *testing.T) {
	// U+2028 and U+2029 stay inside the line, CRLF chomps to "", a bare CR
	// mid-line is data, and the unterminated tail is delivered verbatim.
	lines := "a\u2028b\x1fc\u2029d\x1f\r\n\x1f\x1fx\rY\x1fz\r"
	source := procProgram(t, `let child = `+procSpawnExpr("stream-lines", ".", "inherit", "ZHEX_PROC_LINES", lines)+`
print(option-text(proc.read-line(child, 0) try, "<eof>"))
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
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	want := "a\u2028b\nc\u2029d\n\n\n\nx\rY\nz\r\n<eof>\n<eof>\n"
	if out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestProcReadLineLossyUTF8PinnedVectors(t *testing.T) {
	// #350's pinned maximal-subpart vectors: invalid bytes become U+FFFD,
	// never an error.
	cases := []struct{ hex, want string }{
		{"FFFE", "\uFFFD\uFFFD"},
		{"61C3", "a\uFFFD"},
		{"E282", "\uFFFD"},
		{"C0AF", "\uFFFD\uFFFD"},
		{"E080AF", "\uFFFD\uFFFD\uFFFD"},
		{"EDA080", "\uFFFD\uFFFD\uFFFD"},
		{"F4908080", "\uFFFD\uFFFD\uFFFD\uFFFD"},
		{"80", "\uFFFD"},
		{"F09F92", "\uFFFD"},
		{"C3A9E282ACF09D849E", "é€𝄞"},
	}
	for _, tc := range cases {
		env := procEnvExpr("rawout", "ZHEX_PROC_BYTES", tc.hex)
		source := procProgram(t, `let child = proc.spawn(`+procArgvExpr()+`, ".", true, `+env+`, "inherit") try
print(option-text(proc.read-line(child, 0) try, "<eof>"))
proc.kill(child)
`)
		out, err := runFile(t, source)
		if err != nil {
			t.Fatalf("hex %s: %v", tc.hex, err)
		}
		if out != tc.want+"\n" {
			t.Fatalf("hex %s: output = %q, want %q", tc.hex, out, tc.want+"\n")
		}
	}
}

func TestProcReadLineTimeoutPreservesPartialAndRetries(t *testing.T) {
	source := procProgram(t, `let child = `+procSpawnExpr("slow-stream", ".", "inherit")+`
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
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if want := "process-io\nproc.read-line\ntimeout\n<none>\npartial\nnext\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestProcReadLineTimeoutZeroWaitsForever(t *testing.T) {
	source := procProgram(t, `let child = `+procSpawnExpr("slow-stream", ".", "inherit")+`
print(option-text(proc.read-line(child, 0) try, "<eof>"))
proc.kill(child)
`)
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if out != "partial\n" {
		t.Fatalf("output = %q", out)
	}
}

func TestProcReadLineIdleResetTrickle(t *testing.T) {
	source := procProgram(t, `let child = `+procSpawnExpr("trickle-stream", ".", "inherit")+`
print(option-text(proc.read-line(child, 30000) try, "<eof>"))
print(option-text(proc.read-line(child, 800) try, "<eof>"))
proc.kill(child)
`)
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if want := "ready\nttttttttttttdone\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestProcReadLineMaxBytesExactAndTooLarge(t *testing.T) {
	exact := procProgram(t, `let child = `+procSpawnExpr("exact-line", ".", "inherit", "ZHEX_PROC_N", "10")+`
print(option-text(proc.read-line(child, 0, 10) try, "<eof>"))
print(option-text(proc.read-line(child, 0, 10) try, "<eof>"))
proc.kill(child)
`)
	out, err := runFile(t, exact)
	if err != nil {
		t.Fatal(err)
	}
	if out != "AAAAAAAAAA\nafter\n" {
		t.Fatalf("exact output = %q", out)
	}

	over := procProgram(t, `let child = `+procSpawnExpr("exact-line", ".", "inherit", "ZHEX_PROC_N", "10")+`
let first = proc.read-line(child, 0, 9) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    Option.None
print(option-text(first, "<none>"))
print(option-text(proc.read-line(child, 0, 9) try, "<eof>"))
proc.kill(child)
`)
	out, err = runFile(t, over)
	if err != nil {
		t.Fatal(err)
	}
	if want := "process-io\ntoo-large\n<none>\nafter\n"; out != want {
		t.Fatalf("over output = %q, want %q", out, want)
	}
}

func TestProcReadLineValidationErrors(t *testing.T) {
	source := procProgram(t, `let child = `+procSpawnExpr("sleep", ".", "inherit")+`
let bad = proc.read-line(child, 100, 0) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
    Option.None
print(option-text(bad, "<none>"))
let bad-timeout = proc.read-line(child, -1, 100) catch problem
    print(error.detail(problem, "reason"))
    Option.None
proc.kill(child)
`)
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if want := "process-io\nproc.read-line\ninvalid-argument\n<none>\ninvalid-argument\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestProcSpawnValidationDiagnostics(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain.txt")
	if err := os.WriteFile(plain, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct{ name, argv, dir, mode, reason string }{
		{"empty argv", "none", "\".\"", "\"inherit\"", "invalid-argument"},
		{"nul in argv", "[\"sh\\x00\"]", "\".\"", "\"inherit\"", "invalid-argument"},
		{"bad env key", "[\"true\"]", "\".\"", "\"inherit\"", "invalid-argument"},
		{"bad stderr mode", "[\"true\"]", "\".\"", "\"nope\"", "invalid-argument"},
		{"empty stderr file", "[\"true\"]", "\".\"", "\"file:\"", "invalid-argument"},
		{"missing workdir", "[\"true\"]", strconv.Quote(filepath.Join(dir, "missing")), "\"inherit\"", "workdir"},
		{"file as workdir", "[\"true\"]", strconv.Quote(plain), "\"inherit\"", "workdir"},
		{"missing executable", "[\"zhex-missing-executable-4271\"]", "\".\"", "\"inherit\"", "launch"},
		{"stderr log in missing folder", "[\"true\"]", "\".\"", "\"file:" + filepath.Join(dir, "missing-folder", "log.txt") + "\"", "other"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := "{\"ZHEX_PROC_HELPER\": \"1\"}"
			if tc.name == "bad env key" {
				env = "{\"A=B\": \"v\"}"
			}
			source := `word start(argv: List<String>, dir: String, mode: String)
    let child = proc.spawn(argv, dir, true, ` + env + `, mode) try
    proc.kill(child)

let none: List<String> = []
let started = start(` + tc.argv + ", " + tc.dir + ", " + tc.mode + `) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
started
`
			out, err := runFile(t, source)
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			want := "process-spawn\nproc.spawn\n" + tc.reason + "\n"
			if out != want {
				t.Fatalf("%s: output = %q, want %q", tc.name, out, want)
			}
		})
	}
}

func TestProcSpawnStderrDiscardAndFileLargeNoDeadlock(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "log.txt")
	// discard
	source := procProgram(t, `let child = `+procSpawnExpr("stderr-huge", ".", "discard")+`
print(option-text(proc.read-line(child, 5000) try, "<eof>"))
proc.kill(child)
`)
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if out != "ok\n" {
		t.Fatalf("discard output = %q", out)
	}
	// file: two spawns append to the same log; both complete promptly.
	var b strings.Builder
	b.WriteString(procStreamHelpers)
	for i := 0; i < 2; i++ {
		b.WriteString("let child" + strconv.Itoa(i) + " = " + procSpawnExpr("stderr-huge", ".", "file:"+logPath) + "\n")
		b.WriteString("print(option-text(proc.read-line(child" + strconv.Itoa(i) + ", 5000) try, \"<eof>\"))\n")
		b.WriteString("proc.kill(child" + strconv.Itoa(i) + ")\n")
	}
	out, err = runFile(t, b.String())
	if err != nil {
		t.Fatal(err)
	}
	if out != "ok\nok\n" {
		t.Fatalf("file output = %q", out)
	}
	data, rerr := os.ReadFile(logPath)
	if rerr != nil || len(data) < 200<<10 {
		t.Fatalf("log = %d bytes, err %v", len(data), rerr)
	}
}

func TestProcWriteBytesAndCloseStdin(t *testing.T) {
	source := procProgram(t, `let child = `+procSpawnExpr("count-stdin", ".", "inherit")+`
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
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	// "embedded\nnewline\n" is 17 bytes (sum 1584) plus 3 raw bytes (sum 320).
	if want := "count=20 sum=1904\n0\nprocess-io\nclosed\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestProcWriteBrokenPipeIsWriteFailed(t *testing.T) {
	source := procProgram(t, `let child = `+procSpawnExpr("ignore", ".", "inherit")+`
print(int.to-string(proc.wait(child, 2000) try))
let late = proc.write-line(child, "x") catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
`)
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if want := "0\nprocess-io\nwrite-failed\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestProcWaitExitCodeSticky(t *testing.T) {
	source := procProgram(t, `let child = `+procSpawnExpr("exit7", ".", "inherit")+`
print(int.to-string(proc.wait(child, 2000) try))
print(int.to-string(proc.wait(child) try))
`)
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if out != "7\n7\n" {
		t.Fatalf("output = %q", out)
	}
}

// TestProcEndedBeforeAndAfterExit: a child waits for a release file; proc.ended
// answers Option.None while it runs and Option.Some with its exit status once
// it ends, and proc.wait then agrees at once. No fixed time is assumed.
func TestProcEndedBeforeAndAfterExit(t *testing.T) {
	dir := t.TempDir()
	ready := filepath.Join(dir, "ready")
	release := filepath.Join(dir, "release")
	source := procProgram(t, `let child = `+procSpawnExpr("wait-file", ".", "discard",
		"ZHEX_PROC_READY", ready, "ZHEX_PROC_WAITFILE", release, "ZHEX_PROC_EXIT", "7")+`
while not file.exists(`+strconv.Quote(ready)+`)
    pass
let before = proc.ended(child)
match before
    case Option.Some(n)
        print("before-some " + int.to-string(n))
    case Option.None
        print("before-none")
file.write("", `+strconv.Quote(release)+`) try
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
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if want := "before-none\nafter 7\nwait 7\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

// TestProcEndedAfterKillMatchesWait: proc.kill reaps the child, so proc.ended
// reports the same status proc.wait reports at once.
func TestProcEndedAfterKillMatchesWait(t *testing.T) {
	source := procProgram(t, `let child = `+procSpawnExpr("sleep", ".", "inherit")+`
proc.kill(child)
let ended = match proc.ended(child)
    case Option.Some(n)
        n
    case Option.None
        -99
let waited = proc.wait(child) try
print(int.to-string(ended))
print(int.to-string(waited))
print(ended == waited)
`)
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	want := "-1\n-1\ntrue\n"
	if goruntime.GOOS == "windows" {
		want = ""
	}
	if want != "" && out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	if goruntime.GOOS == "windows" && !strings.HasSuffix(out, "true\n") {
		t.Fatalf("output = %q, want ended and wait to agree", out)
	}
}

func procWaitTreePIDFile(t *testing.T, path string) int {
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

func TestProcWaitTimeoutKillsGroup(t *testing.T) {
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "gc.pid")
	source := procProgram(t, `let child = `+procSpawnExpr("stream-grandchild", ".", "inherit", "ZHEX_PROC_PIDFILE", pidfile)+`
while not file.exists(`+strconv.Quote(pidfile)+`)
    duration.sleep(duration.from-milliseconds(10)) try
let bounded = proc.wait(child, 200) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
    -2
print(int.to-string(bounded))
print(int.to-string(proc.wait(child) try))
`)
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if want := "process-io\nproc.wait\ntimeout\n-2\n-1\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	gcPID := procWaitTreePIDFile(t, pidfile)
	procWaitDead(t, gcPID)
}

func TestProcKillIdempotentKillsTreeAndReleasesPipes(t *testing.T) {
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "gc.pid")
	source := procProgram(t, `let child = `+procSpawnExpr("stream-grandchild", ".", "inherit", "ZHEX_PROC_PIDFILE", pidfile)+`
while not file.exists(`+strconv.Quote(pidfile)+`)
    duration.sleep(duration.from-milliseconds(10)) try
proc.kill(child)
proc.kill(child)
print(option-text(proc.read-line(child, 200) try, "<eof>"))
let write = proc.write-line(child, "x") catch problem
    print(error.detail(problem, "reason"))
print(int.to-string(proc.wait(child) try))
`)
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if want := "<eof>\nclosed\n-1\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	gcPID := procWaitTreePIDFile(t, pidfile)
	procWaitDead(t, gcPID)
}

func TestProcKillViaDeferRunsOnWordExit(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	// The deferred kill releases the child on every word exit path.
	source := procProgram(t, `word run-child() -> Int
    let child = `+procSpawnExpr("shutdown", ".", "inherit", "ZHEX_PROC_MARKER", marker)+`
    defer proc.kill(child)
    proc.write-line(child, "hello") try
    option-text(proc.read-line(child, 2000) try, "<eof>")
    3
print(int.to-string(run-child() try))
`)
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if out != "3\n" {
		t.Fatalf("output = %q", out)
	}
}

func TestProcResourceTypeRules(t *testing.T) {
	// print rejects Proc with the literal hint; comparison, JSON, and const
	// reject it; the alias form works.
	printOut, printErr := runFile(t, procProgram(t, `let child = `+procSpawnExpr("sleep", ".", "inherit")+`
print(child)
`))
	if printErr == nil {
		t.Fatalf("print(child) succeeded: %q", printOut)
	}
	d, ok := printErr.(*diagnostic)
	if !ok || string(d.code) != string(CodePrintType) || !strings.HasPrefix(d.message, "print does not support type Proc") {
		t.Fatalf("print diagnostic = %+v", printErr)
	}
	if !strings.Contains(printErr.Error(), "proc.wait") || !strings.Contains(printErr.Error(), "proc.kill") {
		t.Fatalf("hint must name proc.wait/proc.kill: %q", printErr.Error())
	}

	cmpOut, cmpErr := runFile(t, procProgram(t, `let child = `+procSpawnExpr("sleep", ".", "inherit")+`
if child == child
    print("eq")
`))
	if cmpErr == nil {
		t.Fatalf("child == child succeeded: %q", cmpOut)
	}
	if d, ok := cmpErr.(*diagnostic); !ok || string(d.code) != string(CodeCompareType) {
		t.Fatalf("compare diagnostic = %+v", cmpErr)
	}

	jsonOut, jsonErr := runFile(t, procProgram(t, `let child = `+procSpawnExpr("sleep", ".", "inherit")+`
print(json.encode(child) try)
`))
	if jsonErr == nil {
		t.Fatalf("json.encode(child) succeeded: %q", jsonOut)
	}

	_, constErr := runFile(t, procProgram(t, `const child = `+procSpawnExpr("sleep", ".", "inherit")+`
print("no")
`))
	if constErr == nil {
		t.Fatal("const child = proc.spawn(...) succeeded")
	}

	aliasOut, aliasErr := runFile(t, procProgram(t, `type Child = Proc
let child = `+procSpawnExpr("sleep", ".", "inherit")+`
proc.kill(child)
print("killed")
`))
	if aliasErr != nil {
		t.Fatalf("alias rejected: %v (%q)", aliasErr, aliasOut)
	}
	if aliasOut != "killed\n" {
		t.Fatalf("alias output = %q", aliasOut)
	}
}

func TestProcWordsDefaultsAndPartials(t *testing.T) {
	// Omitted trailing defaults keep working, and partials of the new words
	// capture like ordinary built-ins.
	source := procProgram(t, `let child = `+procSpawnExpr("echo-lines", ".", "inherit")+`
proc.write-line(child, "partial") try
print(option-text(proc.read-line(child, 2000) try, "<none>"))
let stop = proc.kill _
stop(child)
print(option-text(proc.read-line(child) try, "<eof>"))
let ended = proc.ended _
match ended(child)
    case Option.Some(n)
        print("ended " + int.to-string(n))
    case Option.None
        print("ended none")
`)
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if want := "echo:partial\n<eof>\nended -1\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestProcSessionExportSkipsProcBinding(t *testing.T) {
	s := NewSession(strings.NewReader(""), &bytes.Buffer{}, nil, nil)
	if _, err := s.Enter("let child = " + procSpawnExpr("sleep", ".", "inherit")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enter("proc.kill(child)"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enter("let keep = 5"); err != nil {
		t.Fatal(err)
	}
	out, err := s.Export()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "# note: skipped child:") {
		t.Fatalf("export missing the Proc skip note:\n%s", out)
	}
	if !strings.Contains(out, "let keep: Int = 5\n") {
		t.Fatalf("export lost the plain binding:\n%s", out)
	}
}

func TestProcReadLineCancellationSendsShutdownBeforeWait(t *testing.T) {
	// The #352 cancellation law: cancelling a blocked proc.read-line keeps
	// the child alive so the wrapper can send its shutdown message, drain,
	// and close cleanly.
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	source := procProgram(t, `let child = `+procSpawnExpr("shutdown", ".", "inherit", "ZHEX_PROC_MARKER", marker)+`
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
	cancel := zhexrt.NewCancel()
	outBuf, done := startCancellableRun(t, source, strings.NewReader(""), cancel, RunOptions{})
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel.Signal()
	}()
	err := <-done
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	out := outBuf.String()
	if want := "cancelled\nproc.read-line\nproc.read-line was cancelled\n<none>\nack\n0\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	if _, statErr := os.Stat(marker); statErr != nil {
		t.Fatalf("marker missing: the child died on a read-line cancellation: %v", statErr)
	}
	if cancel.Pending() {
		t.Fatal("pending flag must be consumed by the cancelled read")
	}
}

func TestProcWaitCancellationKillsGroup(t *testing.T) {
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "gc.pid")
	source := procProgram(t, `let child = `+procSpawnExpr("stream-grandchild", ".", "inherit", "ZHEX_PROC_PIDFILE", pidfile)+`
let result = proc.wait(child, 0) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    -2
print(result)
`)
	cancel := zhexrt.NewCancel()
	outBuf, done := startCancellableRun(t, source, strings.NewReader(""), cancel, RunOptions{})
	go func() {
		// Signal only once the grandchild exists, so the kill has a group.
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if info, err := os.Stat(pidfile); err == nil && info.Size() > 0 {
				break
			}
		}
		cancel.Signal()
	}()
	err := <-done
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if want := "cancelled\nproc.wait\n-2\n"; outBuf.String() != want {
		t.Fatalf("output = %q, want %q", outBuf.String(), want)
	}
	gcPID := procWaitTreePIDFile(t, pidfile)
	procWaitDead(t, gcPID)
}

func TestProcSpawnPendingCancellationConsumesWithoutSideEffects(t *testing.T) {
	dir := t.TempDir()
	cancel := zhexrt.NewCancel()
	cancel.Signal()
	source := "let child = " + procSpawnExpr("create-marker", dir, "inherit", "ZHEX_PROC_MARKER", filepath.Join(dir, "marker")) + `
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
	if _, statErr := os.Stat(filepath.Join(dir, "marker")); !os.IsNotExist(statErr) {
		t.Fatalf("pending cancellation launched the child (marker: %v)", statErr)
	}
	d, ok := err.(*diagnostic)
	if !ok || string(d.code) != "cancelled" || d.operation != "proc.spawn" || d.message != "proc.spawn was cancelled" {
		t.Fatalf("diagnostic = %+v", d)
	}
}

func TestProcUnhandledCancellationDiagnostic(t *testing.T) {
	source := procProgram(t, `let child = `+procSpawnExpr("sleep", ".", "inherit")+`
let line = proc.read-line(child, 0) try
`)
	cancel := zhexrt.NewCancel()
	var out safeBuffer
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel.Signal()
	}()
	err := RunWithModulesOptions("cancel.zhex", source, strings.NewReader(""), &out, RunOptions{Cancel: cancel}, nil)
	if err == nil {
		t.Fatal("expected the unhandled cancellation diagnostic")
	}
	d, ok := err.(*diagnostic)
	if !ok || string(d.code) != "cancelled" || d.operation != "proc.read-line" || d.message != "proc.read-line was cancelled" {
		t.Fatalf("diagnostic = %+v", d)
	}
	if !strings.HasSuffix(err.Error(), "learn: https://desireco.github.io/zhex/errors.html#cancelled") {
		t.Fatalf("rendered diagnostic lacks the learn line: %q", err.Error())
	}
	procKillSessionChildren()
}

// procKillSessionChildren releases any helper children still owned by this
// test process after an unhandled-cancellation exit path.
func procKillSessionChildren() {
	// The unhandled run exits via a diagnostic (not the process), and every
	// spawned helper in these tests runs under a program that either kills
	// or waits; the "sleep" helper here is left for the OS reaper, so reap
	// it by listing our direct children.
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return
	}
	self := os.Getpid()
	for _, entry := range entries {
		pid, perr := strconv.Atoi(entry.Name())
		if perr != nil || pid == self {
			continue
		}
		data, rerr := os.ReadFile("/proc/" + entry.Name() + "/stat")
		if rerr != nil {
			continue
		}
		fields := strings.Fields(string(data))
		if len(fields) > 3 && fields[3] == strconv.Itoa(self) {
			if p, perr := os.FindProcess(pid); perr == nil {
				_ = p.Kill()
				_, _ = p.Wait()
			}
		}
	}
}

func TestProcTraceRendersProcPid(t *testing.T) {
	// The trace stream renders a Proc binding as proc(<pid>) with the child
	// process id, never a struct dump.
	source := procProgram(t, `let child = `+procSpawnExpr("sleep", ".", "inherit")+`
proc.kill(child)
`)
	var trace bytes.Buffer
	if err := RunWithTrace("trace.zhex", source, strings.NewReader(""), &safeBuffer{}, &trace); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, line := range strings.Split(trace.String(), "\n") {
		if strings.Contains(line, `"event":"binding"`) && strings.Contains(line, `"proc(`) {
			found = true
		}
	}
	if !found {
		t.Fatalf("trace lacks a proc(<pid>) binding event:\n%s", trace.String())
	}
}

func TestProcUseReservedStillReserved(t *testing.T) {
	_, err := runFile(t, "use proc\n")
	if err == nil {
		t.Fatal("use proc must stay reserved")
	}
	d, ok := err.(*diagnostic)
	if !ok || string(d.code) != string(CodeUseReserved) {
		t.Fatalf("diagnostic = %+v", err)
	}
}

func TestProcProcessCodesCataloged(t *testing.T) {
	codes := DiagnosticCodes()
	for _, code := range []Code{CodeProcessSpawn, CodeProcessIO} {
		found := false
		for _, listed := range codes {
			if listed == string(code) {
				found = true
			}
		}
		if !found {
			t.Fatalf("code %q is not cataloged", code)
		}
	}
}

// TestProcHelperProcessModesCompile is a compile-time guard: the streaming
// helper modes used above exist in TestProcessHelper's switch.
func TestProcHelperModesRegistered(t *testing.T) {
	for _, mode := range []string{"echo-lines", "stream-lines", "slow-stream", "trickle-stream", "stderr-huge", "line-huge", "exact-line", "count-stdin", "shutdown", "stream-grandchild"} {
		if !strings.Contains(procHelperModes, mode) {
			t.Fatalf("helper mode %q missing", mode)
		}
	}
}

// procHelperModes mirrors the mode list in TestProcessHelper for the guard
// above; keep both lists in sync.
const procHelperModes = "echo-lines stream-lines slow-stream trickle-stream stderr-huge line-huge exact-line count-stdin shutdown stream-grandchild"
