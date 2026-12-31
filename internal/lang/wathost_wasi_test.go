package lang

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestWasiFailTextsMatchRunner pins the two fail-text renderers together:
// the WASI skin's fixed map (watWasiFailTextsMap) and the browser runner's
// failMessages table in internal/wasm/testdata/run.mjs must carry the same
// code → text rows, so one skin cannot drift into printing "unhandled
// failure" for a fixed code the other skin names. Codes 12, 15, 16, 17,
// and 18 stage dynamic messages through $zhex_fail_msg and appear in
// neither table (27 is M8's staged buffer cap message, #342).
func TestWasiFailTextsMatchRunner(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "wasm", "testdata", "run.mjs"))
	if err != nil {
		t.Fatalf("read run.mjs: %v", err)
	}
	js := string(raw)
	start := strings.Index(js, "const failMessages = {")
	if start < 0 {
		t.Fatal("run.mjs no longer declares failMessages")
	}
	end := strings.Index(js[start:], "};")
	if end < 0 {
		t.Fatal("run.mjs failMessages table is not closed")
	}
	fixed := map[int]string{}
	for _, m := range regexp.MustCompile(`(?m)^\s*(\d+):\s*"([^"]*)",?$`).FindAllStringSubmatch(js[start:start+end], -1) {
		code, err := strconv.Atoi(m[1])
		if err != nil {
			t.Fatalf("parse failMessages code %q: %v", m[1], err)
		}
		fixed[code] = m[2]
	}
	if len(fixed) == 0 {
		t.Fatal("no failMessages rows parsed from run.mjs")
	}
	if !reflect.DeepEqual(fixed, watWasiFailTextsMap) {
		t.Errorf("fixed fail texts drifted between the skins:\nwasi (Go):   %v\nrunner (JS): %v", watWasiFailTextsMap, fixed)
	}

	// The staged-message codes must agree too: the runner's set names the
	// codes that bypass the fixed table, and the Go constants are what emit
	// them — a new staged code missing from either side loses its message.
	stagedAt := strings.Index(js, "stagedFailCodes = new Set([")
	if stagedAt < 0 {
		t.Fatal("run.mjs no longer declares stagedFailCodes")
	}
	stagedEnd := strings.Index(js[stagedAt:], "])")
	if stagedEnd < 0 {
		t.Fatal("run.mjs stagedFailCodes set is not closed")
	}
	wantStaged := map[int]bool{
		watFailTextToInt:       true,
		watFailArraySelect:     true,
		watFailUnhandledResult: true,
		watFailStreamFile:      true,
		watFailFileExists:      true,
		watFailBufferLimit:     true,
		watFailBufferLine:      true,
	}
	staged := map[int]bool{}
	for _, m := range regexp.MustCompile(`(\d+)`).FindAllStringSubmatch(js[stagedAt:stagedAt+stagedEnd], -1) {
		code, err := strconv.Atoi(m[1])
		if err != nil {
			t.Fatalf("parse stagedFailCodes %q: %v", m[1], err)
		}
		staged[code] = true
	}
	if !reflect.DeepEqual(staged, wantStaged) {
		t.Errorf("staged fail codes drifted between the skins:\nwasi (Go):   %v\nrunner (JS): %v", wantStaged, staged)
	}
}

func requireWasiTools(t *testing.T) (wasmTools, wasmtime string) {
	t.Helper()
	var err error
	wasmTools, err = exec.LookPath("wasm-tools")
	if err != nil {
		t.Skip("wasm-tools not on PATH")
	}
	wasmtime, err = exec.LookPath("wasmtime")
	if err != nil {
		t.Skip("wasmtime not on PATH")
	}
	return wasmTools, wasmtime
}

func compileAndRunWasi(t *testing.T, source, rootDir string, env []string) (string, string, int) {
	t.Helper()
	wasmTools, wasmtime := requireWasiTools(t)
	wat, err := CompileWat("wasi-test.zhex", source, nil, WatSkinWASI)
	if err != nil {
		t.Fatalf("CompileWat: %v", err)
	}
	dir := t.TempDir()
	watPath := filepath.Join(dir, "prog.wat")
	wasmPath := filepath.Join(dir, "prog.wasm")
	if err := os.WriteFile(watPath, []byte(wat), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(wasmTools, "parse", watPath, "-o", wasmPath).CombinedOutput(); err != nil {
		t.Fatalf("wasm-tools parse: %v\n%s", err, out)
	}
	if out, err := exec.Command(wasmTools, "validate", wasmPath).CombinedOutput(); err != nil {
		t.Fatalf("wasm-tools validate: %v\n%s", err, out)
	}
	args := []string{"run", "--dir", rootDir + "::/"}
	for _, kv := range env {
		args = append(args, "--env", kv)
	}
	args = append(args, wasmPath)
	cmd := exec.Command(wasmtime, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			code = exit.ExitCode()
		} else {
			t.Fatalf("wasmtime run: %v", err)
		}
	}
	return stdout.String(), stderr.String(), code
}

// TestWasiLargeDirList verifies $zhex_host_fs_list handles directories whose
// serialized listing exceeds 64 KiB without OOB traps or self-overwriting
// the sorted name table in linear memory.
func TestWasiLargeDirList(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	const count = 2400
	for i := 0; i < count; i++ {
		name := fmt.Sprintf("entry-%04d-padding-to-cross-64kib.txt", i)
		if err := os.WriteFile(filepath.Join(root, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	source := `let entries = file.list(".") try
print(list.length(entries))
print(entries[0])
print(entries[-1])
`
	stdout, stderr, code := compileAndRunWasi(t, source, root, nil)
	want := fmt.Sprintf("%d\nentry-0000-padding-to-cross-64kib.txt\nentry-%04d-padding-to-cross-64kib.txt\n", count, count-1)
	if code != 0 || stderr != "" || stdout != want {
		t.Fatalf("code=%d stderr=%q stdout=%q, want %q", code, stderr, stdout, want)
	}
}

// TestWasiLargeEnviron verifies $zhex_host_env_environ handles environments
// larger than 64 KiB without overwriting the loaded environ table while
// serializing pairs into the scratch slot.
func TestWasiLargeEnviron(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	bigVal := strings.Repeat("A", 70_000)
	env := []string{
		"FIRST=alpha",
		"HUGE=" + bigVal,
		"LAST=omega",
	}
	source := `let first = env.get("FIRST") catch "missing"
let huge = env.get("HUGE") catch "missing"
let last = env.get("LAST") catch "missing"
print(first)
print(text.length(huge))
print(last)
`
	stdout, stderr, code := compileAndRunWasi(t, source, root, env)
	want := "alpha\n70000\nomega\n"
	if code != 0 || stderr != "" || stdout != want {
		t.Fatalf("code=%d stderr=%q stdout=%q, want %q", code, stderr, stdout, want)
	}
}

// TestWasiLongPathAndRmrf verifies paths longer than 2 KiB do not overflow
// adapter scratch or metadata slots, including recursive $wasi_rmrf.
func TestWasiLongPathAndRmrf(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	// Build a nested path > 2,200 bytes (each segment 100 bytes x 23 levels).
	seg := strings.Repeat("d", 100)
	parts := make([]string, 23)
	for i := range parts {
		parts[i] = seg
	}
	relDir := strings.Join(parts, "/")
	relFile := relDir + "/leaf.txt"
	source := fmt.Sprintf(`file.make-folder(%q, true) try
file.write("deep-ok", %q) try
print(file.read(%q) try)
file.delete-tree(%q) try
print(file.exists(%q))
`, relDir, relFile, relFile, seg, seg)
	stdout, stderr, code := compileAndRunWasi(t, source, root, nil)
	want := "deep-ok\nfalse\n"
	if code != 0 || stderr != "" || stdout != want {
		t.Fatalf("code=%d stderr=%q stdout=%q, want %q", code, stderr, stdout, want)
	}
}

// TestWasiClosedHandleErrno pins that $zhex_host_fs_read_line returns -8
// (WASI preview 1 EBADF) rather than -9 (EBADMSG) for invalid/closed handles.
func TestWasiClosedHandleErrno(t *testing.T) {
	t.Parallel()
	wasmTools, wasmtime := requireWasiTools(t)
	// Assemble a tiny WASI module using the real prelude + WASI layer and
	// invoke $zhex_host_fs_read_line(0) directly before any handle is opened.
	wat := "(module\n" + watWasiImports + "(memory (export \"memory\") 2)\n" +
		watStripSeamDefs(watPrelude+watPreludeM2()+watPreludeM3()) + watWasiFuncs() + `
(func $zhex_main
  (local $r i32)
  (local.set $r (call $zhex_host_fs_read_line (i32.const 0)))
  (call $zhex_print_line (call $zhex_int_to_string (i64.extend_i32_s (local.get $r)))))
` + "\n)\n"
	dir := t.TempDir()
	watPath := filepath.Join(dir, "ebadf.wat")
	wasmPath := filepath.Join(dir, "ebadf.wasm")
	if err := os.WriteFile(watPath, []byte(wat), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(wasmTools, "parse", watPath, "-o", wasmPath).CombinedOutput(); err != nil {
		t.Fatalf("wasm-tools parse: %v\n%s", err, out)
	}
	if out, err := exec.Command(wasmTools, "validate", wasmPath).CombinedOutput(); err != nil {
		t.Fatalf("wasm-tools validate: %v\n%s", err, out)
	}
	cmd := exec.Command(wasmtime, "run", "--dir", dir+"::/", wasmPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("wasmtime run: %v\n%s", err, out)
	}
	if string(out) != "-8\n" {
		t.Fatalf("closed-handle fs_read_line returned %q, want \"-8\\n\"", string(out))
	}
}
