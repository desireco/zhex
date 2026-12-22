package lang

import (
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"zhex/internal/zhexrt"
)

// #345: the std/process embedded pure-Zhex module over the proc.* host seam.
// The module surface is two records and two words; the helper children,
// seams, and cancellation rig are shared with process_test.go.

func TestStdProcessModuleInventory(t *testing.T) {
	ms, ok := StdModule("process")
	if !ok {
		t.Fatal("StdModule(\"process\") not found")
	}
	if ms.Path != "std/process.zhex" {
		t.Fatalf("path = %q", ms.Path)
	}
	parsed, err := parse(ms.Path, ms.Source)
	if err != nil {
		t.Fatalf("std/process does not parse: %v", err)
	}
	if len(parsed.body) != 0 {
		t.Fatalf("std/process has top-level statements")
	}
	if !strings.Contains(ms.Source, "type ProcessOptions = record") || !strings.Contains(ms.Source, "type ProcessResult = record") {
		t.Fatal("module source misses the two record declarations")
	}
	for _, field := range []string{"workdir", "timeout-ms", "stdin", "max-bytes", "merge-stderr", "inherit-env", "env"} {
		if !strings.Contains(ms.Source, field+": ") {
			t.Fatalf("ProcessOptions misses field %s", field)
		}
	}
	for _, field := range []string{"exit-code", "timed-out", "stdout", "stderr", "truncated", "duration-ms"} {
		if !strings.Contains(ms.Source, field+": ") {
			t.Fatalf("ProcessResult misses field %s", field)
		}
	}
	source, ok := StdSourceByPath("std/process.zhex")
	if !ok || !strings.Contains(source, "word run(argv") {
		t.Fatalf("StdSourceByPath(std/process.zhex) = %q, %v", source, ok)
	}
}

func TestStdProcessModuleFormatted(t *testing.T) {
	ms, _ := StdModule("process")
	got, err := Format("std/process.zhex", ms.Source)
	if err != nil {
		t.Fatal(err)
	}
	if got != ms.Source {
		t.Fatalf("std/process.zhex is not canonically formatted:\n%s", got)
	}
}

func TestStdProcessDoctests(t *testing.T) {
	if failures := RunDoctests("main.zhex", "use std/process\n", strings.NewReader(""), &strings.Builder{}, nil); len(failures) != 0 {
		t.Fatalf("std/process doctests failed: %q", doctestTexts(failures))
	}
}

func TestStdProcessDocMarkdown(t *testing.T) {
	ms, _ := StdModule("process")
	doc, gaps, err := DocMarkdown("std/process.zhex", ms.Source, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(gaps) != 0 {
		t.Fatalf("doc gaps: %q", gaps)
	}
	for _, want := range []string{
		"# process",
		"## `process.run(argv: List<String>, options: ProcessOptions = ...) -> Result<ProcessResult, Error>`",
		"## `process.open-url(url: String) -> Result<Unit, Error>`",
		"```text\n> ProcessOptions().timeout-ms\n120000\n```",
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("doc missing %q:\n%s", want, doc)
		}
	}
	for _, private := range []string{"_decode", "_int-field", "_bool-field", "_text-field", "_field("} {
		if strings.Contains(doc, private) {
			t.Fatalf("doc leaks private helper %s:\n%s", private, doc)
		}
	}
}

func TestProcessOptionsDefaultsAndOverrides(t *testing.T) {
	out, err := runFile(t, `use std/process
let base = process.ProcessOptions()
print(base.workdir)
print(base.timeout-ms)
print(base.stdin)
print(base.max-bytes)
print(base.merge-stderr)
print(base.inherit-env)
print(map.length(base.env))
let custom = process.ProcessOptions(workdir: "/tmp", timeout-ms: 240_000, merge-stderr: true)
print(custom.workdir)
print(custom.timeout-ms)
print(custom.merge-stderr)
print(custom.inherit-env)
print(custom.max-bytes)
let first = process.ProcessOptions()
let second = process.ProcessOptions()
map.put(first.env, "A", "1")
print(map.length(first.env))
print(map.length(second.env))
`)
	if err != nil {
		t.Fatal(err)
	}
	want := ".\n120000\n\n4000000\nfalse\ntrue\n0\n/tmp\n240000\ntrue\ntrue\n4000000\n1\n0\n"
	if out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestProcessWordsSignaturesAndPartials(t *testing.T) {
	p, err := Compile("partial.zhex", "use std/process\nlet f = process.run _\nlet g = process.open-url _\nprint(\"ok\")\n")
	if err != nil {
		t.Fatalf("partials failed: %v", err)
	}
	_ = p
	_, err = Compile("arity.zhex", "use std/process\nlet f = process.run _ _\n")
	if err == nil {
		t.Fatal("wrong-arity partial must fail")
	}
	s := NewSession(strings.NewReader(""), &strings.Builder{}, nil, nil)
	if _, err := s.Enter("use std/process\n"); err != nil {
		t.Fatal(err)
	}
	words := s.Words()
	if !slicesContains(words, "process.run(argv: List<String>, options: std/process.ProcessOptions = ...) -> Result<std/process.ProcessResult, Error>") {
		t.Fatalf("words missing process.run signature: %q", words)
	}
	if !slicesContains(words, "process.open-url(url: String) -> Result<Unit, Error>") {
		t.Fatalf("words missing process.open-url signature: %q", words)
	}
	for _, private := range []string{"_decode", "_int-field", "_bool-field", "_text-field"} {
		for _, w := range words {
			if strings.HasPrefix(w, private) {
				t.Fatalf("words leaked private helper %s", private)
			}
		}
	}
	echo, err := s.Enter("process.ProcessOptions().timeout-ms\n")
	if err != nil || echo != "120000" {
		t.Fatalf("ProcessOptions().timeout-ms echo %q, error %v", echo, err)
	}
	if _, err := s.Enter("use std/process\n"); err != nil {
		t.Fatalf("repeat use failed: %v", err)
	}
}

func slicesContains(words []string, want string) bool {
	for _, w := range words {
		if strings.HasPrefix(w, want) {
			return true
		}
	}
	return false
}

func stdProcessHelperOptions(mode string, extra ...string) string {
	pairs := []string{"\"ZHEX_PROC_HELPER\": \"1\"", "\"ZHEX_PROC_MODE\": " + strconv.Quote(mode)}
	for i := 0; i+1 < len(extra); i += 2 {
		pairs = append(pairs, strconv.Quote(extra[i])+": "+strconv.Quote(extra[i+1]))
	}
	return "process.ProcessOptions(env: {" + strings.Join(pairs, ", ") + "})"
}

func stdProcessHelperArgv() string {
	return "[" + strconv.Quote(os.Args[0]) + ", \"-test.run=^TestProcessHelper$\"]"
}

func TestProcessRunDefaultsEchoHi(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("echo is a shell builtin on Windows")
	}
	out, err := runFile(t, `use std/process
let r = process.run(["echo", "hi"]) try
print(r.exit-code)
print(r.timed-out)
print(r.stdout == "hi\n")
print(r.stderr == "")
print(r.truncated)
print(r.duration-ms >= 0)
`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "0\nfalse\ntrue\ntrue\nfalse\ntrue\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestProcessRunDefaultsPortableHelper(t *testing.T) {
	out, err := runFile(t, `use std/process
let r = process.run(`+stdProcessHelperArgv()+`, `+stdProcessHelperOptions("separate")+`) try
print(r.exit-code)
print(r.stdout == "out\n")
print(r.stderr == "err\n")
print(r.duration-ms >= 0)
`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "0\ntrue\ntrue\ntrue\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestProcessRunSeparateStdoutStderr(t *testing.T) {
	out, err := runFile(t, `use std/process
let r = process.run(`+stdProcessHelperArgv()+`, `+stdProcessHelperOptions("separate")+`) try
print(r.stdout == "out\n")
print(r.stderr == "err\n")
print(r.exit-code == 0)
`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "true\ntrue\ntrue\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestProcessRunMergeStderr(t *testing.T) {
	out, err := runFile(t, `use std/process
let r = process.run(`+stdProcessHelperArgv()+`, process.ProcessOptions(merge-stderr: true, env: {"ZHEX_PROC_HELPER": "1", "ZHEX_PROC_MODE": "merge"})) try
print(r.stdout == "out\nerr\n")
print(r.stderr == "")
print(r.truncated == false)
`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "true\ntrue\ntrue\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestProcessRunNonzeroExitIsData(t *testing.T) {
	out, err := runFile(t, `use std/process
let r = process.run(`+stdProcessHelperArgv()+`, `+stdProcessHelperOptions("exit7")+`) try
print(r.exit-code)
print(r.stdout == "out7")
print(r.stderr == "err7")
print(r.duration-ms >= 0)
`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "7\ntrue\ntrue\ntrue\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestProcessRunTimeoutPartialOutput(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("process-group kill is not exercised on Windows")
	}
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "pid")
	source := `use std/process
let r = process.run(` + stdProcessHelperArgv() + `, process.ProcessOptions(timeout-ms: 1000, env: {"ZHEX_PROC_HELPER": "1", "ZHEX_PROC_MODE": "timeout", "ZHEX_PROC_PIDFILE": ` + strconv.Quote(pidfile) + `})) try
print(r.timed-out)
print(r.exit-code)
print(r.stdout == "partial")
print(r.duration-ms >= 0)
`
	var out strings.Builder
	start := time.Now()
	if err := Run("timeout.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("timeout run took %v", elapsed)
	}
	if want := "true\n-1\ntrue\ntrue\n"; out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
	pid := procWaitPIDFile(t, pidfile)
	t.Cleanup(func() { processKillPID(pid) })
	procWaitDead(t, pid)
}

func TestProcessRunTruncationFlag(t *testing.T) {
	for _, tc := range []struct{ name, max, stdout, truncated string }{
		{"exact limit is not truncated", "4", "true", "false"},
		{"over limit truncates", "3", "false", "true"},
		{"zero limit truncates empty", "0", "false", "true"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := `use std/process
let r = process.run(` + stdProcessHelperArgv() + `, process.ProcessOptions(max-bytes: ` + tc.max + `, env: {"ZHEX_PROC_HELPER": "1", "ZHEX_PROC_MODE": "separate"})) try
print(r.stdout == "out\n")
print(r.truncated)
`
			out, err := runFile(t, source)
			if err != nil {
				t.Fatal(err)
			}
			if want := tc.stdout + "\n" + tc.truncated + "\n"; out != want {
				t.Fatalf("output = %q, want %q", out, want)
			}
		})
	}
	t.Run("stderr only", func(t *testing.T) {
		source := `use std/process
let r = process.run(` + stdProcessHelperArgv() + `, process.ProcessOptions(max-bytes: 2, env: {"ZHEX_PROC_HELPER": "1", "ZHEX_PROC_MODE": "separate"})) try
print(r.stdout == "out\n")
print(r.stderr == "err\n")
print(r.truncated)
`
		out, err := runFile(t, source)
		if err != nil {
			t.Fatal(err)
		}
		if want := "false\nfalse\ntrue\n"; out != want {
			t.Fatalf("output = %q, want %q", out, want)
		}
	})
}

func TestProcessRunStdinText(t *testing.T) {
	out, err := runFile(t, `use std/process
let r = process.run(`+stdProcessHelperArgv()+`, process.ProcessOptions(stdin: "hello\n", env: {"ZHEX_PROC_HELPER": "1", "ZHEX_PROC_MODE": "stdin"})) try
print(r.stdout == "hello\n")
print(r.exit-code == 0)
print(r.duration-ms >= 0)
`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "true\ntrue\ntrue\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestProcessRunEnvInheritSetAndFalse(t *testing.T) {
	t.Setenv("ZHEX_PROC_STD_INHERITED", "parent")
	out, err := runFile(t, `use std/process
let inherited = process.run(`+stdProcessHelperArgv()+`, process.ProcessOptions(env: {"ZHEX_PROC_HELPER": "1", "ZHEX_PROC_MODE": "env", "ZHEX_PROC_SHOW": "ZHEX_PROC_STD_INHERITED,ZHEX_PROC_STD_SET"})) try
print(inherited.stdout == "ZHEX_PROC_STD_INHERITED=parent\nZHEX_PROC_STD_SET=<unset>\n")
let set = process.run(`+stdProcessHelperArgv()+`, process.ProcessOptions(env: {"ZHEX_PROC_HELPER": "1", "ZHEX_PROC_MODE": "env", "ZHEX_PROC_SHOW": "ZHEX_PROC_STD_INHERITED,ZHEX_PROC_STD_SET", "ZHEX_PROC_STD_SET": "child"})) try
print(set.stdout == "ZHEX_PROC_STD_INHERITED=parent\nZHEX_PROC_STD_SET=child\n")
let only = process.run(`+stdProcessHelperArgv()+`, process.ProcessOptions(inherit-env: false, env: {"ZHEX_PROC_HELPER": "1", "ZHEX_PROC_MODE": "env", "ZHEX_PROC_SHOW": "ZHEX_PROC_STD_INHERITED,ZHEX_PROC_STD_SET", "ZHEX_PROC_STD_SET": "only"})) try
print(only.stdout == "ZHEX_PROC_STD_INHERITED=<unset>\nZHEX_PROC_STD_SET=only\n")
`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "true\ntrue\ntrue\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestProcessRunEnvFilteredFromEnvAll(t *testing.T) {
	t.Setenv("ZHEX_PROC_HELPER", "1")
	t.Setenv("ZHEX_PROC_MODE", "env")
	t.Setenv("ZHEX_PROC_STD_FILTERED", "picked")
	source := `use std/process
let picks: Map<String, String> = {}
let all = env.all()
for key in map.keys(all)
    if text.starts-with(key, "ZHEX_PROC_")
        match all[key]
            case Option.Some(value)
                map.put(picks, key, value)
            case Option.None
                print("missing " + key)
map.put(picks, "ZHEX_PROC_SHOW", "ZHEX_PROC_STD_FILTERED,ZHEX_PROC_STD_UNPICKED")
let r = process.run(` + stdProcessHelperArgv() + `, process.ProcessOptions(inherit-env: false, env: picks)) try
print(r.stdout == "ZHEX_PROC_STD_FILTERED=picked\nZHEX_PROC_STD_UNPICKED=<unset>\n")
print(r.stderr == "")
`
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if want := "true\ntrue\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestProcessRunArgvExplicitOnly(t *testing.T) {
	argv := stdProcessHelperArgv()[:len(stdProcessHelperArgv())-1] + ", \"a b\", \"c;d\", \"$PATH\", \"$(whoami)\"]"
	source := `use std/process
let r = process.run(` + argv + `, process.ProcessOptions(env: {"ZHEX_PROC_HELPER": "1", "ZHEX_PROC_MODE": "argv"})) try
print(r.stdout == "a b|c;d|$PATH|$(whoami)")
print(r.exit-code == 0)
`
	out, err := runFile(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if want := "true\ntrue\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	_, err = runFile(t, `use std/process
let r = process.run([], process.ProcessOptions(timeout-ms: 1000)) try
print("unreachable")
`)
	if err == nil {
		t.Fatal("empty argv must fail")
	}
	if code, _ := codeOf(t, err); code != "process-run" {
		t.Fatalf("code = %q, want process-run", code)
	}
}

func TestProcessRunMissingWorkdirErrorPassthrough(t *testing.T) {
	out, err := runFile(t, `use std/process
let r = process.run(["true"], process.ProcessOptions(workdir: "/nonexistent-zhex-345")) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
    process.ProcessResult(0, false, "", "", false, 0)
`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "process-run\nproc.run\nworkdir\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	out, err = runFile(t, `use std/process
let r = process.run(["/nonexistent-zhex-345-binary"]) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
    process.ProcessResult(0, false, "", "", false, 0)
`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "process-run\nproc.run\nlaunch\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestProcessRunCancelledPassthrough(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("process-group kill is not exercised on Windows")
	}
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "pid")
	ready := filepath.Join(dir, "ready")
	cancel := zhexrt.NewCancel()
	source := `use std/process
let r = process.run(` + stdProcessHelperArgv() + `, process.ProcessOptions(timeout-ms: 10000, env: {"ZHEX_PROC_HELPER": "1", "ZHEX_PROC_MODE": "ready-group", "ZHEX_PROC_PIDFILE": ` + strconv.Quote(pidfile) + `, "ZHEX_PROC_READY": ` + strconv.Quote(ready) + `})) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.message(problem))
    process.ProcessResult(0, false, "", "", false, 0)
`
	out, done := startCancellableRun(t, source, strings.NewReader(""), cancel, RunOptions{})
	procWaitFile(t, ready)
	pid := procWaitPIDFile(t, pidfile)
	t.Cleanup(func() { processKillPID(pid) })
	cancel.Signal()
	if err := waitRun(t, done); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if want := "cancelled\nproc.run\nproc.run was cancelled\n"; out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
	procWaitDead(t, pid)
	if cancel.Pending() {
		t.Fatal("cancelled process.run must consume the pending flag")
	}
}

func TestProcessRunMalformedSeamResult(t *testing.T) {
	type node = zhexrt.Json
	text := func(s string) *node { return &node{Kind: 2, Text: s} }
	num := func(s string) *node { return &node{Kind: 3, Text: s} }
	boolNode := func(b bool) *node { return &node{Kind: 1, Bool: b} }
	object := func(pairs ...*node) *node {
		m := zhexrt.NewMap[string, *node]()
		for i := 0; i+1 < len(pairs); i += 2 {
			zhexrt.MapPut(m, pairs[i].Text, pairs[i+1])
		}
		return &node{Kind: 5, Object: m}
	}
	valid := func() *node {
		return object(
			text("exit-code"), num("0"),
			text("timed-out"), boolNode(false),
			text("stdout"), text("out\n"),
			text("stderr"), text(""),
			text("truncated"), boolNode(false),
			text("duration-ms"), num("12"),
		)
	}
	for _, tc := range []struct {
		name, message string
		result        *node
	}{
		{"not an object", "proc.run result is not an object", num("1")},
		{"missing exit-code", `proc.run result is missing field "exit-code"`, object(text("timed-out"), boolNode(false))},
		{"wrong variant for exit-code", `proc.run result field "exit-code" is not a number`, object(text("exit-code"), boolNode(false))},
		{"non-integer number", `proc.run result field "exit-code" is not an integer`, object(text("exit-code"), num("1.5"))},
		{"non-canonical integer", `proc.run result field "exit-code" is not a canonical integer`, object(text("exit-code"), num(" 1"))},
		{"wrong variant for stderr", `proc.run result field "stderr" is not text`, object(
			text("exit-code"), num("0"),
			text("timed-out"), boolNode(false),
			text("stdout"), text("out\n"),
			text("stderr"), boolNode(true),
			text("truncated"), boolNode(false),
			text("duration-ms"), num("12"),
		)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old := procRun
			procRun = func(pos zhexrt.Pos, argv *zhexrt.List[string], workdir string, timeoutMS zhexrt.Int, stdin string, maxBytes zhexrt.Int, merge, inherit bool, env *zhexrt.Map[string, string], cancel *zhexrt.Cancel) zhexrt.Result[*node] {
				return zhexrt.Result[*node]{Value: tc.result}
			}
			t.Cleanup(func() { procRun = old })
			out, err := runFile(t, `use std/process
let r = process.run(["true"]) catch problem
    print(error.code(problem))
    print(error.message(problem))
    process.ProcessResult(0, false, "", "", false, 0)
`)
			if err != nil {
				t.Fatal(err)
			}
			if want := "process-result\n" + tc.message + "\n"; out != want {
				t.Fatalf("output = %q, want %q", out, want)
			}
		})
	}
	t.Run("valid seam object decodes", func(t *testing.T) {
		old := procRun
		procRun = func(pos zhexrt.Pos, argv *zhexrt.List[string], workdir string, timeoutMS zhexrt.Int, stdin string, maxBytes zhexrt.Int, merge, inherit bool, env *zhexrt.Map[string, string], cancel *zhexrt.Cancel) zhexrt.Result[*node] {
			return zhexrt.Result[*node]{Value: valid()}
		}
		t.Cleanup(func() { procRun = old })
		out, err := runFile(t, `use std/process
let r = process.run(["true"]) try
print(r.exit-code)
print(r.timed-out)
print(r.stdout == "out\n")
print(r.stderr == "")
print(r.truncated)
print(r.duration-ms)
`)
		if err != nil {
			t.Fatal(err)
		}
		if want := "0\nfalse\ntrue\ntrue\nfalse\n12\n"; out != want {
			t.Fatalf("output = %q, want %q", out, want)
		}
	})
}

func TestProcessOpenUrlValidationPassthrough(t *testing.T) {
	for _, input := range []string{"file:///etc/passwd", "ftp://example.com", "javascript:alert(1)", "-flag", "--flag", "/tmp/path", ""} {
		t.Run(strconv.Quote(input), func(t *testing.T) {
			source := `use std/process
let r = process.open-url(` + strconv.Quote(input) + `) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
`
			out, err := runFile(t, source)
			if err != nil {
				t.Fatal(err)
			}
			if want := "process-open-url\nproc.open-url\ninvalid-argument\n"; out != want {
				t.Fatalf("output = %q, want %q", out, want)
			}
		})
	}
}

func TestProcessOpenUrlSeamSuccessAndFailure(t *testing.T) {
	var opened []string
	old := procOpenURL
	procOpenURL = func(pos zhexrt.Pos, url string) zhexrt.Result[zhexrt.Unit] {
		opened = append(opened, url)
		return zhexrt.Result[zhexrt.Unit]{}
	}
	t.Cleanup(func() { procOpenURL = old })
	out, err := runFile(t, `use std/process
let r = process.open-url("https://example.com/page?a=1") try
print("opened")
let s = process.open-url("http://example.com") try
print("second")
`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "opened\nsecond\n" {
		t.Fatalf("output = %q", out)
	}
	if len(opened) != 2 || opened[0] != "https://example.com/page?a=1" || opened[1] != "http://example.com" {
		t.Fatalf("seam calls = %q", opened)
	}

	procOpenURL = func(pos zhexrt.Pos, url string) zhexrt.Result[zhexrt.Unit] {
		return zhexrt.Result[zhexrt.Unit]{Err: &zhexrt.Error{
			Pos: pos, Code: "process-open-url", Operation: "proc.open-url",
			Message: "boom", Details: map[string]string{"reason": "launch"},
		}}
	}
	out, err = runFile(t, `use std/process
let r = process.open-url("https://example.com") catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "process-open-url\nproc.open-url\nlaunch\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}

	procOpenURL = func(pos zhexrt.Pos, url string) zhexrt.Result[zhexrt.Unit] {
		return zhexrt.Result[zhexrt.Unit]{Err: &zhexrt.Error{
			Pos: pos, Code: "cancelled", Operation: "proc.open-url",
			Message: "proc.open-url was cancelled",
		}}
	}
	out, err = runFile(t, `use std/process
let r = process.open-url("https://example.com") catch problem
    print(error.code(problem))
    print(error.message(problem))
`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "cancelled\nproc.open-url was cancelled\n"; out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestProcessRunDurationNonNegative(t *testing.T) {
	out, err := runFile(t, `use std/process
let r = process.run(`+stdProcessHelperArgv()+`, `+stdProcessHelperOptions("separate")+`) try
print(r.duration-ms >= 0)
`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "true\n" {
		t.Fatalf("output = %q", out)
	}
}
