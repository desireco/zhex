package native

import (
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"testing"
)

// #345: std/process on the native target. One differential case — the
// compiled binary must match the interpreter byte-for-byte — over the same
// helper-child rig as process_test.go, kept to a single compile+build cycle
// so the native package stays inside its CI test budget.

func nativeStdProcessOptions(mode string, extra ...string) string {
	pairs := []string{"\"ZHEX_PROC_HELPER\": \"1\"", "\"ZHEX_PROC_MODE\": " + strconv.Quote(mode)}
	for i := 0; i+1 < len(extra); i += 2 {
		pairs = append(pairs, strconv.Quote(extra[i])+": "+strconv.Quote(extra[i+1]))
	}
	return "process.ProcessOptions(env: {" + strings.Join(pairs, ", ") + "})"
}

func TestNativeStdProcess(t *testing.T) {
	t.Parallel()
	requireGo(t)
	if goruntime.GOOS == "windows" {
		t.Skip("echo is a shell builtin on Windows and process-group kill is not exercised there")
	}
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "pid")
	argv := nativeProcArgvExpr()
	source := `use std/process
let r = process.run(["echo", "hi"]) try
print(r.exit-code)
print(r.timed-out)
print(r.stdout == "hi\n")
print(r.stderr == "")
print(r.truncated)
print(r.duration-ms >= 0)
let r2 = process.run(` + argv + `, ` + nativeStdProcessOptions("separate") + `) try
print(r2.stdout == "out\n")
print(r2.stderr == "err\n")
print(r2.exit-code == 0)
print(r2.duration-ms >= 0)
let base = process.ProcessOptions()
print(base.workdir)
print(base.timeout-ms)
print(base.max-bytes)
print(base.merge-stderr)
print(base.inherit-env)
print(map.length(base.env))
let custom = process.ProcessOptions(workdir: "/tmp", timeout-ms: 240_000, merge-stderr: true)
print(custom.workdir)
print(custom.timeout-ms)
print(custom.merge-stderr)
let first = process.ProcessOptions()
let second = process.ProcessOptions()
map.put(first.env, "A", "1")
print(map.length(first.env))
print(map.length(second.env))
let merged = process.run(` + argv + `, process.ProcessOptions(merge-stderr: true, env: {"ZHEX_PROC_HELPER": "1", "ZHEX_PROC_MODE": "merge"})) try
print(merged.stdout == "out\nerr\n")
print(merged.stderr == "")
let exit7 = process.run(` + argv + `, ` + nativeStdProcessOptions("exit7") + `) try
print(exit7.exit-code)
print(exit7.stdout == "out7")
print(exit7.stderr == "err7")
let exact = process.run(` + argv + `, process.ProcessOptions(max-bytes: 4, env: {"ZHEX_PROC_HELPER": "1", "ZHEX_PROC_MODE": "separate"})) try
print(exact.stdout == "out\n")
print(exact.truncated)
let over = process.run(` + argv + `, process.ProcessOptions(max-bytes: 3, env: {"ZHEX_PROC_HELPER": "1", "ZHEX_PROC_MODE": "separate"})) try
print(over.stdout == "out\n")
print(over.truncated)
let zero = process.run(` + argv + `, process.ProcessOptions(max-bytes: 0, env: {"ZHEX_PROC_HELPER": "1", "ZHEX_PROC_MODE": "separate"})) try
print(zero.stdout == "out\n")
print(zero.truncated)
let stdin = process.run(` + argv + `, process.ProcessOptions(stdin: "hello\n", env: {"ZHEX_PROC_HELPER": "1", "ZHEX_PROC_MODE": "stdin"})) try
print(stdin.stdout == "hello\n")
let env = process.run(` + argv + `, process.ProcessOptions(inherit-env: false, env: {"ZHEX_PROC_HELPER": "1", "ZHEX_PROC_MODE": "env", "ZHEX_PROC_SHOW": "ZHEX_PROC_STD_A,ZHEX_PROC_STD_B", "ZHEX_PROC_STD_A": "set"})) try
print(env.stdout == "ZHEX_PROC_STD_A=set\nZHEX_PROC_STD_B=<unset>\n")
let timed = process.run(` + argv + `, process.ProcessOptions(timeout-ms: 1000, env: {"ZHEX_PROC_HELPER": "1", "ZHEX_PROC_MODE": "timeout", "ZHEX_PROC_PIDFILE": ` + strconv.Quote(pidfile) + `})) try
print(timed.timed-out)
print(timed.exit-code)
print(timed.stdout == "partial")
print(timed.duration-ms >= 0)
let caught = process.run(["true"], process.ProcessOptions(workdir: "/nonexistent-zhex-345")) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
    process.ProcessResult(0, false, "", "", false, 0)
let u = process.open-url("file:///etc/passwd") catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
let v = process.open-url("ftp://example.com") catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
let w = process.open-url("--flag") catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
let x = process.open-url("https://example.com\n") catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
`
	diffCase(t, "std-process", source, "")
	pid := nativeProcWaitPIDFile(t, pidfile)
	t.Cleanup(func() { nativeProcessKillPID(pid) })
	nativeProcWaitDead(t, pid)
}
