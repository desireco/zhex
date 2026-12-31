package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"zhex/internal/lang"
)

// buildZhexOnce builds the CLI a single time for the test-command tests;
// every .test.zhex file runs as its own process, so the runner needs a real
// binary to re-execute.
var buildZhexOnce struct {
	sync.Once
	dir string // holds the built zhex binary; TestMain removes it
}

// TestMain removes the once-built binary's temp dir on every exit path: a
// per-test cleanup would delete it under the tests that follow the first.
func TestMain(m *testing.M) {
	code := m.Run()
	os.RemoveAll(buildZhexOnce.dir)
	os.Exit(code)
}

func zhexBinary(t *testing.T) string {
	t.Helper()
	buildZhexOnce.Do(func() {
		dir, err := os.MkdirTemp("", "zhex-test-command")
		if err != nil {
			t.Fatal(err)
		}
		buildZhexOnce.dir = dir // recorded before the build, so a failed one cleans up too
		if out, err := exec.Command("go", "build", "-o", filepath.Join(dir, "zhex"), ".").CombinedOutput(); err != nil {
			t.Fatalf("go build: %v: %s", err, out)
		}
	})
	return filepath.Join(buildZhexOnce.dir, "zhex")
}

// runZhexTest points the runner's re-executable at the built binary.
func runZhexTest(t *testing.T, args []string) (int, string, string) {
	t.Helper()
	useTestBinary(t, zhexBinary(t))
	var out, diagnostics bytes.Buffer
	code := run(args, strings.NewReader(""), &out, &diagnostics)
	return code, out.String(), diagnostics.String()
}

func useTestBinary(t *testing.T, bin string) {
	t.Helper()
	previous := testBinary
	testBinary = func() (string, error) { return bin, nil }
	t.Cleanup(func() { testBinary = previous })
}

func writeZhex(t *testing.T, dir, name, source string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// copyTestModule places a minimal legacy assertion module beside a test file,
// exercising the sibling resolution rule use applies for script-style suites.
func copyTestModule(t *testing.T, dir string) {
	t.Helper()
	const legacyHelper = "word check(condition: Bool, label: String)\n    if not condition\n        console.fail(label)\n"
	writeZhex(t, dir, "test.zhex", legacyHelper)
}

const passingTestFile = `use test

test.check(1 + 1 == 2, "arithmetic holds")
print "ok"
`

const failingTestFile = `use test

test.check(1 == 2, "first fails")
print "unreachable"
`

const crashingTestFile = "print(1 / 0)\n"

func TestTestCommandRunsEachTestFileAsItsOwnProcess(t *testing.T) {
	dir := t.TempDir()
	copyTestModule(t, dir)
	crash := writeZhex(t, dir, "crash.test.zhex", crashingTestFile)
	fail := writeZhex(t, dir, "fail.test.zhex", failingTestFile)
	pass := writeZhex(t, dir, "pass.test.zhex", passingTestFile)

	code, out, diagnostics := runZhexTest(t, []string{"test", dir})
	if code != 1 {
		t.Fatalf("code %d, stdout %q stderr %q", code, out, diagnostics)
	}
	want := strings.Join([]string{
		"PASS " + filepath.Join(dir, "test.zhex"),
		"FAIL " + crash + ": " + crash + ":1:9: division or remainder by zero",
		"FAIL " + fail + ": first fails",
		"PASS " + pass,
		"4 files: 2 passed, 2 failed",
	}, "\n") + "\n"
	if out != want {
		t.Fatalf("stdout:\n%s\nwant:\n%s", out, want)
	}
	// The failing files' captured stderr replays in full, and a crash in one
	// process never stops the others; the passing file's own output stays
	// captured rather than printed.
	for _, want := range []string{"first fails\n", "division or remainder by zero\n", "    print(1 / 0)"} {
		if !strings.Contains(diagnostics, want) {
			t.Fatalf("stderr %q misses %q", diagnostics, want)
		}
	}
	if strings.Contains(out, "ok") {
		t.Fatalf("passing file's stdout must stay captured: %q", out)
	}
}

func TestTestCommandNarrowsToAFileOrFolder(t *testing.T) {
	root := t.TempDir()
	for _, folder := range []string{"a", "b", ".git"} {
		inner := filepath.Join(root, folder)
		if err := os.MkdirAll(inner, 0o755); err != nil {
			t.Fatal(err)
		}
		writeZhex(t, inner, "x.test.zhex", "print \"fine\"\n")
	}

	// A folder narrows to the .test.zhex files under it.
	code, out, diagnostics := runZhexTest(t, []string{"test", filepath.Join(root, "a")})
	if code != 0 || out != "PASS "+filepath.Join(root, "a", "x.test.zhex")+"\n1 files: 1 passed, 0 failed\n" || diagnostics != "" {
		t.Fatalf("folder scope: code %d stdout %q stderr %q", code, out, diagnostics)
	}

	// A single file narrows to that file alone.
	code, out, diagnostics = runZhexTest(t, []string{"test", filepath.Join(root, "b", "x.test.zhex")})
	if code != 0 || out != "PASS "+filepath.Join(root, "b", "x.test.zhex")+"\n1 files: 1 passed, 0 failed\n" || diagnostics != "" {
		t.Fatalf("file scope: code %d stdout %q stderr %q", code, out, diagnostics)
	}

	// The working-folder sweep skips .git, node_modules, _site, editors, and tools.
	for _, skipped := range []string{"node_modules", "_site", "editors", "tools"} {
		if err := os.MkdirAll(filepath.Join(root, skipped), 0o755); err != nil {
			t.Fatal(err)
		}
		writeZhex(t, filepath.Join(root, skipped), "x.test.zhex", "print(\"must not run\")\n")
	}
	code, out, diagnostics = runZhexTest(t, []string{"test", root})
	if code != 0 || !strings.Contains(out, "2 files: 2 passed, 0 failed") || strings.Contains(out, "must not run") || diagnostics != "" {
		t.Fatalf("skip dirs: code %d stdout %q stderr %q", code, out, diagnostics)
	}
}

func TestTestCommandRunsDoctests(t *testing.T) {
	dir := t.TempDir()
	bad := writeZhex(t, dir, "bad.zhex", "## > double(2)\n## 5\nword double(n: Int) -> Int\n    n + n\n")
	good := writeZhex(t, dir, "good.zhex", "## > double(2)\n## 4\nword double(n: Int) -> Int\n    n + n\n")
	noisy := writeZhex(t, dir, "noisy.zhex", "## > noisy()\n## 42\nword noisy() -> Int\n    print(\"should not leak\")\n    42\n")

	code, out, diagnostics := runZhexTest(t, []string{"test", dir})
	if code != 1 {
		t.Fatalf("code %d, stdout %q stderr %q", code, out, diagnostics)
	}
	want := strings.Join([]string{
		"FAIL " + bad + ": " + bad + ":1:1: doctest mismatch in double: expected 5, found 4",
		"PASS " + good,
		"PASS " + noisy,
		"3 files: 2 passed, 1 failed",
	}, "\n") + "\n"
	if out != want {
		t.Fatalf("stdout:\n%s\nwant:\n%s", out, want)
	}
	if strings.Contains(out, "should not leak") {
		t.Fatalf("doctest print output leaked to stdout: %q", out)
	}
	if !strings.Contains(diagnostics, "doctest mismatch in double") || !strings.Contains(diagnostics, "hint:") {
		t.Fatalf("stderr %q", diagnostics)
	}
}

func TestTestCommandReportsJSONFailures(t *testing.T) {
	dir := t.TempDir()
	copyTestModule(t, dir)
	writeZhex(t, dir, "bad.zhex", "## > double(2)\n## 5\nword double(n: Int) -> Int\n    n + n\n")
	fail := writeZhex(t, dir, "fail.test.zhex", failingTestFile)
	writeZhex(t, dir, "unknown.test.zhex", "print(missing(1))\n")

	code, out, diagnostics := runZhexTest(t, []string{"test", dir, "--report=json"})
	if code != 1 || out != "" {
		t.Fatalf("code %d stdout %q", code, out)
	}
	lines := strings.Split(strings.TrimSuffix(diagnostics, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("want three failure lines, got %q", diagnostics)
	}
	codes := map[string]bool{}
	for _, line := range lines {
		if !json.Valid([]byte(line)) {
			t.Fatalf("failure line is not JSON: %q", line)
		}
		var report map[string]any
		if err := json.Unmarshal([]byte(line), &report); err != nil {
			t.Fatalf("failure line %q: %v", line, err)
		}
		codes[report["code"].(string)] = true
		for _, key := range []string{"severity", "file", "line", "column", "message", "hint"} {
			if _, ok := report[key]; !ok {
				t.Fatalf("failure line %q misses %q", line, key)
			}
		}
	}
	// Doctest failures keep their diagnostic envelope, checker failures are
	// relayed from the child process, and a plain failed check becomes
	// test-failed with the captured line in the message.
	for _, code := range []string{"doctest-mismatch", "unknown-word", "test-failed"} {
		if !codes[code] {
			t.Fatalf("codes %v miss %s", codes, code)
		}
	}
	var testFailed string
	for _, line := range lines {
		if strings.Contains(line, "test-failed") {
			testFailed = line
		}
	}
	if !strings.Contains(testFailed, `"file":"`+fail+`"`) || !strings.Contains(testFailed, "first fails") || !strings.Contains(testFailed, `"line":0`) {
		t.Fatalf("test-failed envelope %q", testFailed)
	}
}

// A path zhex test names or discovers and cannot read reports the envelope
// under --report=json — one source-unreadable line per path — and the
// operating system's text otherwise.
func TestTestCommandReportsUnreadablePaths(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	code, out, diagnostics := runZhexTest(t, []string{"test", missing, "--report=json"})
	if code != 1 || out != "" {
		t.Fatalf("--report=json: code=%d stdout=%q stderr=%q", code, out, diagnostics)
	}
	var report map[string]any
	if err := json.Unmarshal([]byte(diagnostics), &report); err != nil {
		t.Fatalf("stderr is not one JSON line: %v: %q", err, diagnostics)
	}
	for key, want := range map[string]any{"code": "source-unreadable", "file": missing, "line": float64(0), "column": float64(0)} {
		if report[key] != want {
			t.Fatalf("%s is %v, want %v: %s", key, report[key], want, diagnostics)
		}
	}
	_, reason := os.Stat(missing)
	code, out, diagnostics = runZhexTest(t, []string{"test", missing})
	if code != 1 || out != "" || diagnostics != reason.Error()+"\n" {
		t.Fatalf("text: code=%d stdout=%q stderr=%q", code, out, diagnostics)
	}

	// Files the run discovers and then cannot read: links that lead nowhere.
	folder := t.TempDir()
	for _, name := range []string{"broken.test.zhex", "broken.zhex"} {
		if err := os.Symlink(filepath.Join(folder, "nowhere"), filepath.Join(folder, name)); err != nil {
			t.Skipf("this system does not create symbolic links: %v", err)
		}
	}
	code, out, diagnostics = runZhexTest(t, []string{"test", folder, "--report=json"})
	if code != 1 || out != "" {
		t.Fatalf("discovered: code=%d stdout=%q stderr=%q", code, out, diagnostics)
	}
	var files []string
	for _, line := range strings.Split(strings.TrimSuffix(diagnostics, "\n"), "\n") {
		if err := json.Unmarshal([]byte(line), &report); err != nil {
			t.Fatalf("failure line is not JSON: %v: %q", err, line)
		}
		if report["code"] != "source-unreadable" {
			t.Fatalf("failure line %q", line)
		}
		files = append(files, report["file"].(string))
	}
	if len(files) != 2 || files[0] != filepath.Join(folder, "broken.zhex") || files[1] != filepath.Join(folder, "broken.test.zhex") {
		t.Fatalf("want one envelope per unreadable file, got %q in %q", files, diagnostics)
	}
}

func TestTestCommandGapsListsUntestedPublicWords(t *testing.T) {
	dir := t.TempDir()
	copyTestModule(t, dir)
	calc := writeZhex(t, dir, "calc.zhex", strings.Join([]string{
		"## > twice(3)",
		"## 6",
		"word twice(n: Int) -> Int",
		"    n + n",
		"",
		"word thrice(n: Int) -> Int",
		"    n * 3",
		"",
		"word untouched(n: Int) -> Int",
		"    n",
		"",
		"word th(n: Int) -> Int",
		"    n",
		"",
		"word _hidden(n: Int) -> Int",
		"    n",
		"",
	}, "\n"))
	writeZhex(t, dir, "calc.test.zhex", "use calc\nuse test\n\ntest.check(calc.thrice(2) == 6, \"thrice(2) should be 6\")\n")

	// twice is doctested, thrice is referenced by the test file, _hidden is
	// private, and the test module's own check is referenced — only
	// untouched is a gap. The check module's word needs no doctest.
	code, out, diagnostics := runZhexTest(t, []string{"test", dir, "--gaps"})
	if code != 0 || diagnostics != "" {
		t.Fatalf("code %d stderr %q", code, diagnostics)
	}
	want := calc + ": word untouched has no doctest and no test file\n" + calc + ": word th has no doctest and no test file\n"
	if out != want {
		t.Fatalf("stdout %q want %q", out, want)
	}
}

func TestTestCommandGapsReportsBrokenFiles(t *testing.T) {
	dir := t.TempDir()
	writeZhex(t, dir, "broken.zhex", "print(missing(1))\n")

	code, out, diagnostics := runZhexTest(t, []string{"test", dir, "--gaps"})
	if code != 1 || out != "" || !strings.Contains(diagnostics, `unknown word "missing"`) {
		t.Fatalf("code %d stdout %q stderr %q", code, out, diagnostics)
	}
}

func TestTestCommandUsage(t *testing.T) {
	for _, args := range [][]string{
		{"test", "--report=xml", "a.zhex"},
		{"test", "a.zhex", "b.zhex"},
		{"test", "--gaps", "--report=json", "a.zhex"},
	} {
		var out, diagnostics bytes.Buffer
		if code := run(args, strings.NewReader(""), &out, &diagnostics); code != 2 || !strings.Contains(diagnostics.String(), "usage:") {
			t.Fatalf("args %v: code %d stderr %q", args, code, diagnostics.String())
		}
	}
	var out, diagnostics bytes.Buffer
	if code := run([]string{"test", filepath.Join(t.TempDir(), "missing")}, strings.NewReader(""), &out, &diagnostics); code != 1 || !strings.Contains(diagnostics.String(), "missing") {
		t.Fatalf("missing path: code %d stderr %q", code, diagnostics.String())
	}
	dir := t.TempDir()
	notes := writeZhex(t, dir, "notes.txt", "hello\n")
	out, diagnostics = bytes.Buffer{}, bytes.Buffer{}
	if code := run([]string{"test", notes}, strings.NewReader(""), &out, &diagnostics); code != 1 || !strings.Contains(diagnostics.String(), "not a .zhex file") {
		t.Fatalf("non-zhex path: code %d stderr %q", code, diagnostics.String())
	}
}

func TestTestCommandDiscoveredTestsIsolationFilterTraceAndJSON(t *testing.T) {
	dir := t.TempDir()
	file := writeZhex(t, dir, "suite.test.zhex", `word _base() -> Int
    10

word test-first-fails()
    print "debug line"
    check.equal(_base(), 99, "wrong total")

word test-second-passes()
    print "silent on pass"
    check.equal(_base() + 5, 15)

word test-third-unhandled-try()
    let n = text.to-int("bad") try
    check.equal(n, 0)
`)

	// Full run: all 3 tests execute independently despite the first failing.
	code, out, diagnostics := runZhexTest(t, []string{"test", file})
	if code != 1 {
		t.Fatalf("code = %d, want 1; stdout=%q stderr=%q", code, out, diagnostics)
	}
	for _, want := range []string{
		"FAIL " + file + " :: test-first-fails:",
		"PASS " + file + " :: test-second-passes",
		"FAIL " + file + " :: test-third-unhandled-try:",
		"3 tests: 1 passed, 2 failed",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "silent on pass") || strings.Contains(diagnostics, "silent on pass") {
		t.Errorf("passing test stdout leaked:\nout=%q\nerr=%q", out, diagnostics)
	}
	for _, want := range []string{
		"wrong total",
		"debug line",
		"-k test-first-fails --trace",
	} {
		if !strings.Contains(diagnostics, want) {
			t.Errorf("stderr missing %q:\n%s", want, diagnostics)
		}
	}

	// -k filters to matching test name and passes.
	code, out, diagnostics = runZhexTest(t, []string{"test", file, "-k", "second"})
	if code != 0 || !strings.Contains(out, "PASS "+file+" :: test-second-passes") || !strings.Contains(out, "1 tests: 1 passed, 0 failed") || diagnostics != "" {
		t.Fatalf("-k second: code=%d stdout=%q stderr=%q", code, out, diagnostics)
	}

	// -k zero matches exits 1.
	code, out, diagnostics = runZhexTest(t, []string{"test", file, "-k", "does-not-exist"})
	if code != 1 || !strings.Contains(diagnostics, "no tests matched") {
		t.Fatalf("-k missing: code=%d stdout=%q stderr=%q", code, out, diagnostics)
	}

	// --trace emits JSONL events for the filtered test.
	code, out, diagnostics = runZhexTest(t, []string{"test", file, "-k", "second", "--trace"})
	if code != 0 || !strings.Contains(diagnostics, `"word":"test-second-passes"`) {
		t.Fatalf("--trace: code=%d stdout=%q stderr=%q", code, out, diagnostics)
	}

	// --report=json keeps stdout empty and emits diagnostic envelopes.
	code, out, diagnostics = runZhexTest(t, []string{"test", file, "--report=json"})
	if code != 1 || out != "" {
		t.Fatalf("--report=json: code=%d stdout=%q stderr=%q", code, out, diagnostics)
	}
	var codes []string
	for _, line := range strings.Split(strings.TrimSpace(diagnostics), "\n") {
		var env struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal([]byte(line), &env); err != nil {
			t.Fatalf("invalid JSON line %q: %v", line, err)
		}
		codes = append(codes, env.Code)
	}
	if strings.Join(codes, ",") != "check-equal,text-to-int" {
		t.Errorf("JSON codes = %v, want [check-equal text-to-int]", codes)
	}
}

func TestTestCommandPrettyTTYAndNoColor(t *testing.T) {
	dir := t.TempDir()
	file := writeZhex(t, dir, "pretty.test.zhex", `word test-ok()
    check.equal(2, 2)

word test-bad()
    check.equal(2, 3, "mismatch")
`)

	prevTTY := testIsTTY
	testIsTTY = func(io.Writer) bool { return true }
	t.Cleanup(func() { testIsTTY = prevTTY })

	code, out, diagnostics := runZhexTest(t, []string{"test", file})
	if code != 1 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, diagnostics)
	}
	for _, want := range []string{"✓", "test-ok", "✗", "test-bad", "Summary:", "2 tests"} {
		if !strings.Contains(out, want) {
			t.Errorf("pretty stdout missing %q:\n%s", want, out)
		}
	}
	for _, want := range []string{"Failures (1):", "FAIL " + file + " :: test-bad", "mismatch"} {
		if !strings.Contains(diagnostics, want) {
			t.Errorf("pretty stderr recap missing %q:\n%s", want, diagnostics)
		}
	}

	// Non-TTY / NO_COLOR emits plain ASCII with zero ANSI escapes.
	testIsTTY = func(io.Writer) bool { return false }
	code, out, diagnostics = runZhexTest(t, []string{"test", file})
	if code != 1 || strings.Contains(out, "\x1b[") || strings.Contains(diagnostics, "\x1b[") {
		t.Fatalf("non-TTY emitted ANSI escapes: code=%d stdout=%q stderr=%q", code, out, diagnostics)
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func waitForSubstring(t *testing.T, buf *syncBuffer, want string) {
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

func TestTestCommandWatchCurrentDirVsRecursive(t *testing.T) {
	prevPoll := watchPollInterval
	prevSig := watchSignalContext
	watchPollInterval = 20 * time.Millisecond
	t.Cleanup(func() {
		watchPollInterval = prevPoll
		watchSignalContext = prevSig
	})

	// --gaps and --watch together are rejected with exit 2.
	if code, _, diagnostics := runZhexTest(t, []string{"test", "--gaps", "-w"}); code != 2 || !strings.Contains(diagnostics, "usage:") {
		t.Fatalf("--gaps -w: code=%d stderr=%q", code, diagnostics)
	}

	root := t.TempDir()
	modFile := writeZhex(t, root, "calc.zhex", "word double(n: Int) -> Int\n    n + 1\n")
	writeZhex(t, root, "calc.test.zhex", "use calc\n\nword test-double()\n    check.equal(calc.double(3), 6)\n")

	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	subTest := writeZhex(t, sub, "sub.test.zhex", "word test-sub()\n    check.equal(1, 2)\n")

	// 1. Default watch (-w): current folder only; ignores sub/ and re-runs on calc.zhex fix.
	ctx, cancel := context.WithCancel(context.Background())
	watchSignalContext = func() (context.Context, context.CancelFunc) { return ctx, cancel }

	var out, diag syncBuffer
	done := make(chan int, 1)
	go func() {
		done <- run([]string{"test", root, "-w"}, strings.NewReader(""), &out, &diag)
	}()

	waitForSubstring(t, &out, "FAIL "+filepath.Join(root, "calc.test.zhex")+" :: test-double")
	if strings.Contains(out.String(), "sub.test.zhex") {
		cancel()
		<-done
		t.Fatalf("non-recursive watch unexpectedly ran subfolder test:\n%s", out.String())
	}

	// Edit calc.zhex so test-double passes.
	if err := os.WriteFile(modFile, []byte("word double(n: Int) -> Int\n    n * 2\n"), 0o644); err != nil {
		cancel()
		t.Fatal(err)
	}
	waitForSubstring(t, &out, "PASS "+filepath.Join(root, "calc.test.zhex")+" :: test-double")
	cancel()
	if code := <-done; code != 0 {
		t.Fatalf("watch exit code = %d, want 0", code)
	}

	// 2. Recursive watch (-w -r): includes sub/ and re-runs when sub/sub.test.zhex changes.
	ctx2, cancel2 := context.WithCancel(context.Background())
	watchSignalContext = func() (context.Context, context.CancelFunc) { return ctx2, cancel2 }

	var out2, diag2 syncBuffer
	done2 := make(chan int, 1)
	go func() {
		done2 <- run([]string{"test", root, "-w", "-r"}, strings.NewReader(""), &out2, &diag2)
	}()

	waitForSubstring(t, &out2, "FAIL "+subTest+" :: test-sub")
	if err := os.WriteFile(subTest, []byte("word test-sub()\n    check.equal(2, 2)\n"), 0o644); err != nil {
		cancel2()
		t.Fatal(err)
	}
	waitForSubstring(t, &out2, "PASS "+subTest+" :: test-sub")
	cancel2()
	if code := <-done2; code != 0 {
		t.Fatalf("recursive watch exit code = %d, want 0", code)
	}
}

// TestTestCommandWatchSecondInterruptStopsHungTest drives a real
// `zhex test --watch` process whose only test hangs in a `while true` loop.
// The first SIGINT cancels the watch context but cannot interrupt the
// in-process test; the second must terminate the process the ordinary way.
// Cleanup SIGKILLs the process so a regression fails the test instead of
// hanging the suite.
func TestTestCommandWatchSecondInterruptStopsHungTest(t *testing.T) {
	dir := t.TempDir()
	started := filepath.Join(t.TempDir(), "started")
	writeZhex(t, dir, "hang.test.zhex", fmt.Sprintf("word test-hang()\n    file.write(\"x\", %q) try\n    while true\n        check.equal(1, 1)\n", started))

	cmd := exec.Command(zhexBinary(t), "test", dir, "--watch")
	var out syncBuffer
	cmd.Stdout = &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() {
		cmd.Wait()
		close(exited)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-exited
	})

	// "Watching" proves the signal handler is installed before we signal.
	waitForSubstring(t, &out, "Watching "+dir)
	// Before the hung test runs, one signal rightly ends the watch.
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the hung test never started:\n%s", out.String())
		}
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	// Give the cancelled context a moment to restore default signal
	// handling, then the hung batch must still be running: an in-process
	// `while true` cannot be interrupted any other way.
	time.Sleep(300 * time.Millisecond)
	select {
	case <-exited:
		t.Fatal("watch exited on the first SIGINT; the hung test should still be running")
	default:
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("watch still running 5s after the second SIGINT; only SIGKILL can stop it")
	}
}

// TestTestCommandSharesBufferedStdinAcrossTests pins the per-test stdin
// contract: tests run in source order and each read-line consumes the next
// line of the one shared stream, so bytes one test's reader buffered beyond
// what it consumed survive into the next test.
func TestTestCommandSharesBufferedStdinAcrossTests(t *testing.T) {
	dir := t.TempDir()
	file := writeZhex(t, dir, "stdin.test.zhex", `word test-reads-first()
    let line = read-line("") try
    check.equal(line, "one")

word test-reads-second()
    let line = read-line("") try
    check.equal(line, "two")
`)

	var out, diagnostics bytes.Buffer
	code := run([]string{"test", file}, strings.NewReader("one\ntwo\n"), &out, &diagnostics)
	if code != 0 || diagnostics.Len() != 0 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), diagnostics.String())
	}
	want := "PASS " + file + " :: test-reads-first\n" +
		"PASS " + file + " :: test-reads-second\n" +
		"2 tests: 2 passed, 0 failed\n"
	if out.String() != want {
		t.Fatalf("stdout:\n%s\nwant:\n%s", out.String(), want)
	}
}

// TestGuardedDoctestsReportsPanicAsFileFailure pins the doctest half of the
// crash isolation: an internal panic in the in-process doctest pass becomes
// one test-failed failure for that file, not the end of the whole run.
func TestGuardedDoctestsReportsPanicAsFileFailure(t *testing.T) {
	failures, program := guardedDoctestsChecked("demo.zhex", func() ([]error, *lang.Program) { panic("injected") })
	if program != nil {
		t.Fatalf("program = %v, want nil after panic", program)
	}
	if len(failures) != 1 {
		t.Fatalf("failures = %v, want one internal-panic failure", failures)
	}
	for _, want := range []string{"internal panic", "injected"} {
		if !strings.Contains(failures[0].Error(), want) {
			t.Fatalf("panic failure %q misses %q", failures[0].Error(), want)
		}
	}
}

func TestRelayEnvelopesRequiresDiagnosticObject(t *testing.T) {
	var diag bytes.Buffer
	if relayed := relayEnvelopes("123\ntrue\nnull\n[\"a\"]\n{\"other\":1}\n", &diag); relayed || diag.Len() != 0 {
		t.Fatalf("relayEnvelopes accepted non-envelope JSON: relayed=%v diag=%q", relayed, diag.String())
	}
	env := `{"code":"check-equal","severity":"error","message":"boom"}`
	if relayed := relayEnvelopes("note\n"+env+"\n", &diag); !relayed || strings.TrimSpace(diag.String()) != env {
		t.Fatalf("relayEnvelopes dropped diagnostic envelope: relayed=%v diag=%q", relayed, diag.String())
	}
}

func TestCollectWordReferencesMatchesBoundaries(t *testing.T) {
	refs := collectWordReferences("math.add(1, 2) x-math.sub(3, 4) foo.bar.baz other.call()")
	for _, want := range []string{"math.add", "x-math.sub", "foo.bar", "other.call"} {
		if !refs[want] {
			t.Errorf("missing expected reference %q in %v", want, refs)
		}
	}
	for _, reject := range []string{"math.sub", "bar.baz"} {
		if refs[reject] {
			t.Errorf("unexpected reference %q in %v", reject, refs)
		}
	}
}

func TestTestCommandEmptyFilterJSONReport(t *testing.T) {
	dir := t.TempDir()
	writeZhex(t, dir, "sample.test.zhex", "word test-ok()\n    check.equal(1, 1)\n")
	code, _, diagnostics := runZhexTest(t, []string{"test", dir, "-k", "does-not-exist", "--report=json"})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	var env struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(diagnostics)), &env); err != nil {
		t.Fatalf("expected JSON envelope on stderr, got %q: %v", diagnostics, err)
	}
	if env.Code != "test-failed" || !strings.Contains(env.Message, "no tests matched") {
		t.Fatalf("unexpected envelope: %+v", env)
	}
}

func TestTestCommandInfersTestZhexExtension(t *testing.T) {
	dir := t.TempDir()
	writeZhex(t, dir, "day03.zhex", "word double(n: Int) -> Int\n    n * 2\n")
	testFile := writeZhex(t, dir, "day03.test.zhex", "use day03\n\nword test-double()\n    check.equal(day03.double(3), 6)\n")

	// Bare stem prefers .test.zhex even when .zhex also exists.
	code, out, diag := runZhexTest(t, []string{"test", filepath.Join(dir, "day03")})
	if code != 0 || diag != "" || !strings.Contains(out, "PASS "+testFile+" :: test-double") {
		t.Fatalf("bare stem: code=%d out=%q diag=%q", code, out, diag)
	}

	// .test stem also resolves .test.zhex.
	code, out, diag = runZhexTest(t, []string{"test", filepath.Join(dir, "day03.test")})
	if code != 0 || diag != "" || !strings.Contains(out, "PASS "+testFile+" :: test-double") {
		t.Fatalf(".test stem: code=%d out=%q diag=%q", code, out, diag)
	}

	// Bare stem with only a .zhex file falls back to doctests on .zhex.
	docFile := writeZhex(t, dir, "onlydoc.zhex", "## > inc(2)\n## 3\nword inc(n: Int) -> Int\n    n + 1\n")
	code, out, diag = runZhexTest(t, []string{"test", filepath.Join(dir, "onlydoc")})
	if code != 0 || diag != "" || !strings.Contains(out, "PASS "+docFile) {
		t.Fatalf("doctest fallback: code=%d out=%q diag=%q", code, out, diag)
	}
}

func TestTestCommandStdModule(t *testing.T) {
	dir := t.TempDir()
	copyTestModule(t, dir)
	file := writeZhex(t, dir, "std.test.zhex", "use std/math\nuse test\n\ntest.check(math.max(2, 7) == 7, \"std math max works\")\n")
	code, out, diagnostics := runZhexTest(t, []string{"test", file})
	if code != 0 || diagnostics != "" {
		t.Fatalf("code %d stdout %q stderr %q", code, out, diagnostics)
	}
	if out != "PASS "+file+"\n1 files: 1 passed, 0 failed\n" {
		t.Fatalf("stdout %q", out)
	}

	code, out, diagnostics = runZhexTest(t, []string{"test", file, "--gaps"})
	if code != 0 || diagnostics != "" || strings.Contains(out, "panic") {
		t.Fatalf("gaps: code %d stdout %q stderr %q", code, out, diagnostics)
	}
}

func TestWatchAdaptiveBackoffAndDiffSnapshots(t *testing.T) {
	base := 150 * time.Millisecond
	max := watchMaxInterval(base)
	if max != 750*time.Millisecond {
		t.Fatalf("watchMaxInterval(150ms) = %v, want 750ms", max)
	}
	if got := watchMaxInterval(500 * time.Millisecond); got != time.Second {
		t.Fatalf("watchMaxInterval(500ms) = %v, want 1s cap", got)
	}
	// Before threshold, interval stays at base.
	if got := nextWatchInterval(base, base, max, watchIdleBackoffThreshold-1); got != base {
		t.Fatalf("before threshold = %v, want %v", got, base)
	}
	// At threshold, doubles up to max.
	d1 := nextWatchInterval(base, base, max, watchIdleBackoffThreshold)
	if d1 != 300*time.Millisecond {
		t.Fatalf("d1 = %v, want 300ms", d1)
	}
	d2 := nextWatchInterval(d1, base, max, watchIdleBackoffThreshold+1)
	if d2 != 600*time.Millisecond {
		t.Fatalf("d2 = %v, want 600ms", d2)
	}
	d3 := nextWatchInterval(d2, base, max, watchIdleBackoffThreshold+2)
	if d3 != max {
		t.Fatalf("d3 = %v, want %v", d3, max)
	}

	t0 := time.Unix(100, 0)
	prev := map[string]fileStamp{"a.zhex": {modTime: t0, size: 10}}
	currSame := map[string]fileStamp{"a.zhex": {modTime: t0, size: 10}}
	if changed := diffSnapshots(prev, currSame); len(changed) != 0 {
		t.Fatalf("expected no changes, got %v", changed)
	}
	currMod := map[string]fileStamp{"a.zhex": {modTime: t0.Add(time.Second), size: 10}, "b.zhex": {modTime: t0, size: 5}}
	if changed := diffSnapshots(prev, currMod); strings.Join(changed, ",") != "a.zhex,b.zhex" {
		t.Fatalf("changed = %v, want [a.zhex b.zhex]", changed)
	}
	currDel := map[string]fileStamp{}
	if changed := diffSnapshots(prev, currDel); strings.Join(changed, ",") != "a.zhex" {
		t.Fatalf("deleted = %v, want [a.zhex]", changed)
	}
}
