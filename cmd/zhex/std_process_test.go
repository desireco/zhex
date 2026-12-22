package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #345: the std/process embedded module through the CLI surface.

func TestRunStdProcess(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "main.zhex")
	if err := os.WriteFile(main, []byte(`use std/process
let r = process.run(["true"], process.ProcessOptions(timeout-ms: 5000)) try
print(r.exit-code)
print(r.duration-ms >= 0)
let e = process.run(["/nonexistent-zhex-345-binary"]) catch problem
    print(error.code(problem))
    process.ProcessResult(0, false, "", "", false, 0)
`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	code := run([]string{"run", main}, strings.NewReader(""), &out, &diagnostics)
	if code != 0 || diagnostics.Len() != 0 {
		t.Fatalf("code %d, stderr %q", code, diagnostics.String())
	}
	if want := "0\ntrue\nprocess-run\n"; out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
}

func TestReplStdProcess(t *testing.T) {
	script := "use std/process\nprocess.ProcessOptions().timeout-ms\nwords\n"
	var out, diagnostics bytes.Buffer
	code := run([]string{"repl"}, strings.NewReader(script), &out, &diagnostics)
	if code != 0 || diagnostics.Len() != 0 {
		t.Fatalf("code %d, stderr %q", code, diagnostics.String())
	}
	if !strings.Contains(out.String(), "120000\n") {
		t.Fatalf("stdout %q misses the ProcessOptions echo", out.String())
	}
	if !strings.Contains(out.String(), "process.run(argv: List<String>, options: std/process.ProcessOptions = ...) -> Result<std/process.ProcessResult, Error>") {
		t.Fatalf("stdout %q misses the process.run signature", out.String())
	}
	if strings.Contains(out.String(), "_decode") {
		t.Fatalf("stdout %q lists private _decode", out.String())
	}
}

func TestTestCommandStdProcess(t *testing.T) {
	dir := t.TempDir()
	copyTestModule(t, dir)
	file := filepath.Join(dir, "process.test.zhex")
	if err := os.WriteFile(file, []byte(`use test
use std/process

word test-options()
    let base = process.ProcessOptions()
    test.check(base.workdir == ".", "workdir default")
    test.check(base.timeout-ms == 120000, "timeout default")
    test.check(map.length(base.env) == 0, "fresh empty env")
    let r = process.run(["true"], process.ProcessOptions(timeout-ms: 5000)) try
    test.check(r.exit-code == 0, "true exits zero")
    test.check(r.duration-ms >= 0, "duration non-negative")
`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, diagnostics := runZhexTest(t, []string{"test", file})
	if code != 0 {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out, diagnostics)
	}
	if !strings.Contains(out, "1 passed") {
		t.Fatalf("stdout %q misses the pass line", out)
	}
}

func TestDocCommandEntryUsingStdProcess(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "tool.zhex")
	if err := os.WriteFile(file, []byte(`use std/process

## Run the no-op helper and report its exit code.
## > dry-run()
## 0
word dry-run() -> Int
    let r = process.run(["true"], process.ProcessOptions(timeout-ms: 5000)) try
    r.exit-code
`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	if code := run([]string{"doc", file}, strings.NewReader(""), &out, &diagnostics); code != 0 || diagnostics.Len() != 0 {
		t.Fatalf("code %d, stderr %q", code, diagnostics.String())
	}
	if !strings.Contains(out.String(), "## `tool.dry-run() -> Result<Int, Error>`") {
		t.Fatalf("doc %q misses the word section", out.String())
	}
}
