package native

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const nativeEcho = `word echo() -> Unit
    defer print("cleanup")
    for line in console.lines()
        print("got " + line)

echo()
print("end")
`

func TestNativeConsoleLines(t *testing.T) {
	t.Parallel()
	diffCase(t, "consolelines", `word header() -> String
    for line in console.lines()
        return line
    "none"

print(header())
for line in console.lines()
    if line == ""
        break
    print("first [" + line + "]")
let next = read-line("") try
print("read-line " + next)
for outer in console.lines()
    if outer == "skip"
        continue
    print("outer " + outer)
    for inner in console.lines()
        if inner == "up"
            break
        print("inner " + inner)
for unused in console.lines()
    print("never")
print(header())
`, "head\r\none\n\nrl\nskip\na\nb\nup\nc\r\ntail\r")
}

func TestNativeConsoleReadAll(t *testing.T) {
	t.Parallel()
	diffCase(t, "consolereadall", `let first = read-line("") try
print(first)
let all = console.read-all() try
print(all == "a\nb\n")
print(text.length(all))
let next = read-line("") catch problem
    error.code(problem) + ":" + error.detail(problem, "reason")
print(next)
for line in console.lines()
    print("unexpected " + line)
let empty = console.read-all() try
print(empty == "")
`, "first\na\nb\n")
}

func TestNativeConsoleLinesFailures(t *testing.T) {
	t.Parallel()
	diffCase(t, "consolelinesutf8", nativeEcho, "a\n\xff\nb\n")

	// A directory as standard input fails the read.
	binary := compileAndBuild(t, "consolelinesread", nativeEcho)
	dir, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	cmd := exec.Command(binary)
	var out, stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = dir, &out, &stderr
	var exit *exec.ExitError
	if err := cmd.Run(); !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("run: %v", err)
	}
	if out.String() != "cleanup\n" || !strings.Contains(stderr.String(), "console input failed: ") {
		t.Fatalf("stdout %q stderr %q", out.String(), stderr.String())
	}
}

func TestNativeConsoleLinesCancelled(t *testing.T) {
	t.Parallel()
	binary := compileAndBuild(t, "consolelinescancel", nativeEcho)
	p := startNativeCancelProc(t, binary)
	if _, err := p.stdin.Write([]byte("a\n")); err != nil {
		t.Fatal(err)
	}
	waitForNativeOutput(t, p.out, "got a\n")
	p.signal(os.Interrupt)
	if code := nativeExitCode(p.waitExit(10 * time.Second)); code != 1 {
		t.Fatalf("exit = %d\n%s", code, p.diag.String())
	}
	if got := p.out.String(); got != "got a\ncleanup\n" {
		t.Fatalf("stdout = %q", got)
	}
	if got := p.diag.String(); !strings.Contains(got, "consolelinescancel.zhex:3:5: console.lines was cancelled") {
		t.Fatalf("stderr = %q", got)
	}
}
