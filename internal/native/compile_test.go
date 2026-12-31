// Package native orchestrates Zhex → Go-native compilation: Go emission
// lives in internal/lang (CompileNativeSource) and this package writes the
// self-contained program directory (main.go, go.mod, the zhexrt runtime
// sources) and builds it with the Go toolchain (#185, the Option 1
// report's M1 seam).
package native

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"zhex/internal/lang"
	"zhex/internal/zhexrt"
)

// requireGo skips the test when the Go toolchain is absent, so
// tool-less environments stay green (the internal/wasm requireTool
// convention).
func requireGo(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not installed; skipping")
	}
}

// compileAndBuild emits and builds source into a fresh temp directory and
// returns the binary path.
func compileAndBuild(t *testing.T, name, source string) string {
	t.Helper()
	requireGo(t)
	dir := t.TempDir()
	outDir := filepath.Join(dir, name)
	if err := Compile(name+".zhex", source, outDir, nil); err != nil {
		t.Fatalf("compile %s: %v", name, err)
	}
	binary := filepath.Join(outDir, name)
	if _, err := os.Stat(binary); err != nil {
		t.Fatalf("built binary missing: %v", err)
	}
	return binary
}

// runBinary executes a built program with stdin and returns stdout,
// stderr, and the exit status.
func runBinary(t *testing.T, binary, stdin string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(binary)
	cmd.Stdin = strings.NewReader(stdin)
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return out.String(), stderr.String(), exit.ExitCode()
		}
		t.Fatalf("run %s: %v", binary, err)
	}
	return out.String(), stderr.String(), 0
}

// interpret runs the same source under the interpreter and returns its
// stdout plus rendered diagnostic (the corpus oracle).
func interpret(t *testing.T, name, source, stdin string) (string, string, int) {
	t.Helper()
	var out, diag bytes.Buffer
	err := lang.Run(name+".zhex", source, strings.NewReader(stdin), &out)
	code := 0
	if err != nil {
		var exit *lang.ExitError
		if errors.As(err, &exit) {
			code = exit.Status
		} else {
			code = 1
			fmt.Fprintln(&diag, err)
		}
	}
	return out.String(), diag.String(), code
}

// diffCase is one differential row: native and interpreted runs must agree
// byte-for-byte on stdout, stderr, and exit status.
func diffCase(t *testing.T, name, source, stdin string) {
	t.Helper()
	wantOut, wantDiag, wantCode := interpret(t, name, source, stdin)
	binary := compileAndBuild(t, name, source)
	out, stderr, code := runBinary(t, binary, stdin)
	if out != wantOut || code != wantCode || stderr != wantDiag {
		t.Fatalf("%s: native code=%d (want %d)\nnative stdout: %q\ninterp stdout: %q\nnative stderr: %q\ninterp stderr: %q",
			name, code, wantCode, out, wantOut, stderr, wantDiag)
	}
}

// TestNativeSmokeHello drives the M1 seam end to end: hello.zhex's shape —
// a word, a prompted read-line with try, a flow — compiles to Go, builds
// with go build, and matches the interpreter byte-for-byte.
func TestNativeSmokeHello(t *testing.T) {
	t.Parallel()
	diffCase(t, "hello",
		"word greet(name: String) -> String\n    \"Hello, \" + name + \"!\"\n\nlet name = read-line(\"Your name: \") try\n\nflow name\n    greet\n    print\n", "Ada\n")
}

// TestNativeArithmeticAndWords covers the M1 expression surface:
// arithmetic with overflow and division diagnostics, comparisons,
// recursion, word defaults of nothing, string building with the Int
// exception.
func TestNativeArithmeticAndWords(t *testing.T) {
	t.Parallel()
	diffCase(t, "arith",
		"word double(n: Int) -> Int\n    n * 2\n\nword fib(n: Int) -> Int\n    if n < 2\n        n\n    else\n        fib(n - 1) + fib(n - 2)\n\nprint(int.to-string(fib(20)))\nprint(int.to-string(double(21)))\nprint(\"sum: \" + (2 + 3))\n", "")
}

// TestNativeRuntimeErrorDiagnostic pins the M4-critical seam early: a
// runtime failure renders exactly as zhex run's diagnostic — position,
// excerpt, caret — and exits 1.
func TestNativeRuntimeErrorDiagnostic(t *testing.T) {
	t.Parallel()
	diffCase(t, "divzero", "let a = 1\nlet b = 0\nprint(a / b)\n", "")
}

// TestNativeTryCatch: catch with a block fallback and an unhandled
// top-level try.
func TestNativeTryCatch(t *testing.T) {
	t.Parallel()
	diffCase(t, "recovery",
		"let raw-retries = \"abc\"\nlet retries = text.to-int raw-retries catch\n    print(\"That is not a whole number. I'll use 3 retries.\")\n    3\nprint(\"Retries: \" + int.to-string(retries))\n", "")
	diffCase(t, "unhandled", "let n = text.to-int(\"x\") try\nprint(\"unreachable\")\n", "")
}

// TestNativeMissingGoWritesSources: without go on PATH the sources and
// go.mod are still written and the instruction names the build command.
func TestNativeMissingGoWritesSources(t *testing.T) {
	t.Setenv("PATH", "/nonexistent")
	dir := t.TempDir()
	outDir := filepath.Join(dir, "program")
	var message bytes.Buffer
	err := Compile("program.zhex", "print(\"hi\")\n", outDir, nil)
	var missing *MissingToolError
	if !errors.As(err, &missing) {
		t.Fatalf("compile without go: got %v, want MissingToolError", err)
	}
	fmt.Fprintln(&message, err)
	if !strings.Contains(message.String(), "go build") || !strings.Contains(message.String(), outDir) {
		t.Fatalf("instruction does not name the build: %q", message.String())
	}
	for _, name := range []string{filepath.Join(outDir, "main.go"), filepath.Join(outDir, "go.mod"), filepath.Join(outDir, "zhexrt", "int.go"), filepath.Join(outDir, "zhexrt", "cancel.go"), filepath.Join(outDir, "zhexrt", "linepump.go"), filepath.Join(outDir, "zhexrt", "signal_unix.go")} {
		if _, statErr := os.Stat(name); statErr != nil {
			t.Fatalf("%s missing: %v", name, statErr)
		}
	}
}

// TestEmittedGoModFollowsTheRepositoryFloor pins emittedGo to go.mod: the
// runtime sources are copied from a module that builds under that Go, so a
// generated program must not promise a toolchain no gate runs.
func TestEmittedGoModFollowsTheRepositoryFloor(t *testing.T) {
	mod, err := os.ReadFile(filepath.Join("..", "..", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	floor := ""
	for _, line := range strings.Split(string(mod), "\n") {
		if rest, ok := strings.CutPrefix(line, "go "); ok {
			floor = strings.TrimSpace(rest)
		}
	}
	if floor != emittedGo {
		t.Fatalf("generated programs declare go %s, but go.mod's floor is go %s: set emittedGo in compile.go to match", emittedGo, floor)
	}
	t.Setenv("PATH", "/nonexistent")
	outDir := filepath.Join(t.TempDir(), "program")
	if err := Compile("program.zhex", "print(\"hi\")\n", outDir, nil); err == nil {
		t.Fatal("compile without go: want MissingToolError")
	}
	written, err := os.ReadFile(filepath.Join(outDir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("module %s\n\ngo %s\n", generatedModule, floor); string(written) != want {
		t.Fatalf("written go.mod is %q, want %q", written, want)
	}
}

// TestNativeRebuildReplacesStaleRuntime: compiling again into the same
// directory is the normal rebuild — the runtime directory is rewritten from
// scratch, so files from an earlier run never join the build.
func TestNativeRebuildReplacesStaleRuntime(t *testing.T) {
	t.Parallel()
	requireGo(t)
	outDir := filepath.Join(t.TempDir(), "program")
	if err := Compile("program.zhex", "print(\"one\")\n", outDir, nil); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(outDir, "zhexrt", "stale.go")
	if err := os.WriteFile(stale, []byte("this is not Go source\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "zhexrt", "int.go"), []byte("package zhexrt\n\n// an obsolete copy\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Compile("program.zhex", "print(\"two\")\n", outDir, nil); err != nil {
		t.Fatalf("rebuild over a stale runtime: %v", err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale runtime file survived the rebuild: %v", err)
	}
	out, diag, code := runBinary(t, filepath.Join(outDir, binaryName(outDir)), "")
	if out != "two\n" || diag != "" || code != 0 {
		t.Fatalf("stdout=%q stderr=%q status=%d", out, diag, code)
	}
}

// TestNativeRebuildPreservesUnchangedRuntimeFiles verifies that syncing
// zhexrt/ skips rewriting unchanged embedded files, restores modified files,
// replaces non-regular entries, and removes stale files and subdirectories.
func TestNativeRebuildPreservesUnchangedRuntimeFiles(t *testing.T) {
	t.Setenv("PATH", "/nonexistent")
	outDir := filepath.Join(t.TempDir(), "program")
	if err := Compile("program.zhex", "print(\"one\")\n", outDir, nil); err == nil {
		t.Fatal("expected MissingToolError without go")
	}
	files := zhexrt.Files()
	keptPath := filepath.Join(outDir, "zhexrt", "int.go")
	oldTime := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(keptPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	modifiedPath := filepath.Join(outDir, "zhexrt", "cancel.go")
	if err := os.WriteFile(modifiedPath, []byte("package zhexrt\n// stale\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	staleFile := filepath.Join(outDir, "zhexrt", "stale.go")
	if err := os.WriteFile(staleFile, []byte("not go\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	staleDir := filepath.Join(outDir, "zhexrt", "stale_dir")
	if err := os.MkdirAll(staleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staleDir, "extra.go"), []byte("not go\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Replace a known runtime file with a directory to verify replacement.
	dirClash := filepath.Join(outDir, "zhexrt", "linepump.go")
	if err := os.Remove(dirClash); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dirClash, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Compile("program.zhex", "print(\"two\")\n", outDir, nil); err == nil {
		t.Fatal("expected MissingToolError without go")
	}
	keptInfo, err := os.Stat(keptPath)
	if err != nil {
		t.Fatal(err)
	}
	if !keptInfo.ModTime().Equal(oldTime) {
		t.Fatalf("unchanged zhexrt/int.go was rewritten: modtime=%v, want %v", keptInfo.ModTime(), oldTime)
	}
	if got, err := os.ReadFile(modifiedPath); err != nil || string(got) != files["cancel.go"] {
		t.Fatalf("modified zhexrt/cancel.go was not restored: err=%v", err)
	}
	if got, err := os.ReadFile(dirClash); err != nil || string(got) != files["linepump.go"] {
		t.Fatalf("directory at zhexrt/linepump.go was not replaced: err=%v", err)
	}
	for _, gone := range []string{staleFile, staleDir} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Fatalf("stale runtime entry %s survived rebuild: %v", gone, err)
		}
	}
}

// TestBinaryNameSuffixesWindowsTargets: the built file needs .exe to run on
// Windows; the target GOOS is the environment's when cross-compiling, else
// the host's.
func TestBinaryNameSuffixesWindowsTargets(t *testing.T) {
	t.Setenv("GOOS", "windows")
	if got := binaryName(filepath.Join("out", "program")); got != "program.exe" {
		t.Fatalf("windows target binary name = %q, want program.exe", got)
	}
	t.Setenv("GOOS", "linux")
	if got := binaryName(filepath.Join("out", "program")); got != "program" {
		t.Fatalf("linux target binary name = %q, want program", got)
	}
}

// TestNativeRuntimeDiagnostics pins the M4 contract on explicit failure
// fixtures: runtime errors render exactly as zhex run's diagnostics —
// first line, source excerpt, caret — never raw Go panics, and the exit
// status matches. Each row diffs against the interpreter oracle.
func TestNativeRuntimeDiagnostics(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, source string }{
		{"divzero", "let a = 1\nlet b = 0\nprint(a / b)\n"},
		{"overflow", "print(170141183460469231731687303715884105727 + 1)\n"},
		{"list-range", "let xs: List<Int> = [1]\nprint(xs[5])\n"},
		{"array-range", "let g: Array<Int> = array.new([2, 2], 0)\nprint(g[9, 0])\n"},
		{"collection-iterating", "word addup(values: List<Int>) -> Int\n    0\nlet xs: List<Int> = []\nlet _ = list.append(xs, 1)\nfor x in xs\n    let _ = list.append(xs, 2)\nprint(\"done\")\n"},
		{"unhandled-to-int", "let n = text.to-int(\"x\") try\nprint(\"unreachable\")\n"},
		{"text-slice-range", "print(text.slice(\"abc\", 9, 2))\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			diffCase(t, tc.name, tc.source, "")
		})
	}
}

// TestNativeFileWriteBytes pins the migrated native byte write end to end:
// the happy path lands on disk (verified through file.size, since 0xFF alone
// is not valid UTF-8 and file.read would refuse it), and out-of-range values
// now fail in bytes.from-list before the write.
func TestNativeFileWriteBytes(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "b.bin")
	diffCase(t, "bytes",
		"let b = bytes.from-list([0, 255, 65, 128]) try\n"+
			"file.write-bytes(b, \""+path+"\") try\n"+
			"print(\"size: \" + file.size(\""+path+"\") try)\n", "")
	diffCase(t, "bytes-range",
		"let b = bytes.from-list([65, 256]) try\nprint(\"unreachable\")\n", "")
	diffCase(t, "bytes-missing-dir",
		"file.write-bytes(bytes.empty(), \""+filepath.Join(t.TempDir(), "no-such-dir", "x.bin")+"\") try\nprint(\"unreachable\")\n", "")
}

// TestNativeFileSync pins #290 on the native target: the 4-line atomic
// durable commit runs through zhexrt.FileSync with the same output as the
// interpreter, and a missing path fails file-sync with reason not-found —
// every row differential against the interpreter.
func TestNativeFileSync(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tmp := filepath.Join(dir, "state.json.tmp")
	path := filepath.Join(dir, "state.json")
	diffCase(t, "file-sync-commit",
		"file.write(\"v1\", \""+tmp+"\") try\n"+
			"file.sync(\""+tmp+"\") try\n"+
			"file.move(\""+tmp+"\", \""+path+"\", true) try\n"+
			"file.sync(\""+dir+"\") try\n"+
			"print(file.read(\""+path+"\") try)\n", "")
	diffCase(t, "file-sync-missing",
		"file.sync(\""+filepath.Join(dir, "absent.bin")+"\") try\nprint(\"unreachable\")\n", "")
}

// TestNativeTextSentences pins the #218 sentence layer on the native
// target: the boundary law's output and the collection-limit diagnostic
// render exactly as the interpreter's, the zhexrt body being the shared one.
func TestNativeTextSentences(t *testing.T) {
	t.Parallel()
	diffCase(t, "sentences",
		"print(text.join(text.sentences(\"One. Two! Three?\"), \"|\"))\n"+
			"print(text.join(text.sentences(\"He said \\\"Stop.\\\" Then left. Wait... Really?\"), \"|\"))\n", "")
	diffCase(t, "sentences-limit",
		"print(list.length(text.sentences(text.repeat(\"a. \", 1000001))))\n", "")
}

// TestNativeListEnds pins #159's surviving end words on the native
// target: list.first/list.last read the ends without changing the list,
// and an empty end fails list-range with the family diagnostic — every
// row differential against the interpreter.
func TestNativeListEnds(t *testing.T) {
	t.Parallel()
	diffCase(t, "list-ends",
		"let xs = [1, 2, 3]\nprint(list.first(xs))\nprint(list.last(xs))\nprint(list.length(xs))\n"+
			"let words = [\"a\", \"b\", \"c\"]\nprint(list.last(words))\nprint(list.length(words))\n"+
			"let stack: List<Int> = list.new()\nfor n in [1, 2, 3]\n    list.append(stack, n)\nprint(list.last(stack))\nprint(list.first(stack))\n", "")
	diffCase(t, "list-ends-first-empty", "let xs: List<String> = []\nprint(list.first(xs))\nprint(\"unreachable\")\n", "")
	diffCase(t, "list-ends-last-empty", "let xs: List<Int> = []\nprint(list.last(xs))\nprint(\"unreachable\")\n", "")
	diffCase(t, "list-ends-iterating", "let xs = [1, 2]\nfor v in xs\n    list.insert(xs, 0, 9)\nprint(\"unreachable\")\n", "")
}

// TestNativeIntShifts pins #231 on the native target: the five bitwise
// words at the full 128-bit width, including counts past 64 that wasm
// fences, the clamped mathematical result past 128, and every failure —
// negative count, shift-left overflow — rendered byte-identically to the
// interpreter's diagnostics.
func TestNativeIntShifts(t *testing.T) {
	t.Parallel()
	diffCase(t, "int-bits",
		"print(int.and(12, 10))\nprint(int.or(12, 10))\nprint(int.xor(12, 10))\nprint(int.and(-1, 255))\nprint(int.xor(-1, 5))\n"+
			"print(int.and(-170141183460469231731687303715884105728, -1))\nprint(int.xor(-1267650600228229401496703205376, -1))\n"+
			"print(int.shift-left(1, 63))\nprint(int.shift-left(1, 64))\nprint(int.shift-left(1, 126))\nprint(int.shift-right(1180591620717411303424, 63))\n"+
			"print(int.shift-right(1180591620717411303424, 64))\nprint(int.shift-right(-1329227995784915872903807060280344576, 64))\n"+
			"print(int.shift-right(-1, 127))\nprint(int.shift-left(-1, 127))\nprint(int.shift-right(5, 128))\nprint(int.shift-right(-1, 200))\nprint(int.shift-left(0, 200))\n"+
			"let code = int.or(int.shift-left(5, 3), int.shift-left(2, 6))\nlet masked = flow code\n    int.shift-right 6\n    int.and 7\nprint(masked)\n"+
			"word decode(code: Int, s: Int) -> Int\n    int.and(int.shift-right(code, 3 * s), 7)\nprint(decode(168, 1))\nprint(decode(168, 2))\n", "")
	diffCase(t, "int-bits-negative-count", "print(int.shift-left(1, -1))\n", "")
	diffCase(t, "int-bits-negative-count-right", "print(int.shift-right(8, -3))\n", "")
	diffCase(t, "int-bits-overflow-edge", "print(int.shift-left(1, 127))\n", "")
	diffCase(t, "int-bits-overflow-past-width", "print(int.shift-left(-1, 200))\n", "")
}

// TestNativeIntModFloor pins int.mod-floor on the native target: the floored
// modulo word at the full 128-bit width, matching the interpreter on every
// sign combination, exact multiples, zero, flow and partial forms, the
// signed 128-bit edges, and the zero-modulus diagnostic.
func TestNativeIntModFloor(t *testing.T) {
	t.Parallel()
	diffCase(t, "int-mod-floor",
		"print(int.mod-floor(7, 3))\nprint(int.mod-floor(-7, 3))\n"+
			"print(int.mod-floor(7, -3))\nprint(int.mod-floor(-7, -3))\n"+
			"print(int.mod-floor(6, 3))\nprint(int.mod-floor(-6, 3))\n"+
			"print(int.mod-floor(6, -3))\nprint(int.mod-floor(-6, -3))\n"+
			"print(int.mod-floor(0, 5))\nprint(int.mod-floor(0, -5))\n"+
			"print(int.mod-floor(-170141183460469231731687303715884105728, 1))\n"+
			"print(int.mod-floor(-170141183460469231731687303715884105728, -1))\n"+
			"print(int.mod-floor(-170141183460469231731687303715884105728, 3))\n"+
			"print(int.mod-floor(-170141183460469231731687303715884105728, -3))\n"+
			"print(int.mod-floor(-170141183460469231731687303715884105728, 170141183460469231731687303715884105727))\n"+
			"print(int.mod-floor(170141183460469231731687303715884105727, 1))\n"+
			"print(int.mod-floor(170141183460469231731687303715884105727, -1))\n"+
			"print(int.mod-floor(170141183460469231731687303715884105727, 3))\n"+
			"print(int.mod-floor(170141183460469231731687303715884105727, -3))\n"+
			"print(int.mod-floor(170141183460469231731687303715884105727, -170141183460469231731687303715884105728))\n"+
			"flow -7\n    int.mod-floor 3\n    print\n"+
			"let wrap = int.mod-floor(_, 3)\nprint(wrap(-7))\n", "")
	diffCase(t, "int-mod-floor-zero-modulus", "print(int.mod-floor(7, 0))\n", "")
}

// TestNativeBranchStatementOrdinaryLines pins #226 on the native target: a
// branch on an ordinary line drops what its arms produce, so the arms may
// end with any type - in a loop body, at the top level, nested in an arm,
// and as every line of a Unit word - and a statement match follows the
// same rule. The mutation words keep their host-word receiver paths.
func TestNativeBranchStatementOrdinaryLines(t *testing.T) {
	t.Parallel()
	diffCase(t, "branch-loop",
		"let xs = [1]\nfor n in range(0, 4)\n    if n > 1\n        list.append xs, n\nprint(int.to-string(list.length(xs)))\n", "")
	diffCase(t, "branch-arms",
		"let xs = [1]\nif xs[0] == 1\n    list.append(xs, 9)\n    print(1)\nelse\n    print(\"one\")\nif xs[0] == 99\n    print(\"never\")\nelif xs[0] == 1\n    print(42)\nelse\n    print(\"other\")\nprint(int.to-string(list.length(xs)))\n", "")
	diffCase(t, "branch-nested",
		"let total = 0\nfor n in [1, 2, 3]\n    if n > 1\n        if n > 2\n            print(int.to-string(n))\n        else\n            print(\"small\")\n    else\n        print(\"first\")\n", "")
	diffCase(t, "branch-unit-words",
		"word store(xs: List<Int>, keep: Bool) -> Unit\n    if keep\n        list.append(xs, 7)\n    else\n        print(\"dropped\")\n\nlet xs = [1]\nstore(xs, true)\nstore(xs, false)\nword fill(xs: List<Int>) -> Unit\n    list.append(xs, 5)\nfill(xs)\nword unit() -> Unit\n    int.to-string(1)\nunit()\nprint(int.to-string(list.length(xs)))\n", "")
	diffCase(t, "branch-match-statement",
		"type Shape = choice\n    Dot\n    Ring(radius: Int)\n\nlet shapes = [Shape.Dot, Shape.Ring(3)]\nlet seen: List<Shape> = []\nfor s in shapes\n    match s\n        case Shape.Dot\n            print(\"dot\")\n        case Shape.Ring(radius)\n            list.append(seen, Shape.Dot)\n            print(int.to-string(radius))\nprint(int.to-string(list.length(seen)))\n", "")
	diffCase(t, "branch-map-statement",
		"let m = {\"a\": 1}\nif map.contains(m, \"a\")\n    map.put(m, \"b\", 2)\nelse\n    print(\"kept\")\nprint(int.to-string(map.length(m)))\n", "")
}

// TestNativeNegativeIndexing pins #244 on the native target: negative list
// indexes and per-axis array coordinates count from the end, out-of-range
// negative indexes fail list-range / array-range preserving the original
// negative index, and Map<Int, V> key -1 is unchanged.
func TestNativeNegativeIndexing(t *testing.T) {
	t.Parallel()
	diffCase(t, "neg-list-and-array",
		"let xs = [10, 20, 30]\nprint(xs[-1])\nprint(xs[-3])\nxs[-2] = 25\nprint(xs[1])\nprint(xs[-1] try)\n"+
			"let oob = xs[-4] catch problem\n    print(error.code(problem))\n    print(error.detail(problem, \"index\"))\n    print(error.detail(problem, \"length\"))\n    0\nprint(oob)\n"+
			"let empty: List<Int> = []\nlet e1 = empty[-1] catch problem\n    print(error.code(problem))\n    print(error.detail(problem, \"index\"))\n    -9\nprint(e1)\n"+
			"let grid = array.new([2, 3], 0) try\ngrid[-1, -1] = 9\ngrid[-2, -3] = 4\nprint(grid[1, 2])\nprint(grid[0, 0])\nprint(grid[-1, -1] try)\n"+
			"let aoob = grid[-3, 0] catch problem\n    print(error.code(problem))\n    print(error.detail(problem, \"axis\"))\n    print(error.detail(problem, \"index\"))\n    print(error.detail(problem, \"extent\"))\n    -1\nprint(aoob)\n"+
			"let m = {-1: \"neg\"}\nmatch m[-1]\n    case Option.Some(v)\n        print(v)\n    case Option.None\n        print(\"none\")\n", "")
	diffCase(t, "neg-list-oob-plain", "let xs = [1, 2]\nprint(xs[-3])\n", "")
	diffCase(t, "neg-list-empty-plain", "let xs: List<Int> = []\nprint(xs[-1])\n", "")
	diffCase(t, "neg-array-oob-plain", "let a = array.new([2, 3], 0) try\nprint(a[0, -4])\n", "")
}

// The output folder may be there already, with files of somebody else in it:
// app.zhex beside a folder app is common. Compile replaces only what an
// earlier compile wrote (#517).
func TestCompileKeepsFilesItDidNotWrite(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"main.go", "go.mod", "zhexrt", "app"} {
		dir := filepath.Join(t.TempDir(), "app")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		mine := filepath.Join(dir, name)
		if err := os.WriteFile(mine, []byte("mine\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		err := Compile("app.zhex", "print(1)\n", dir, nil)
		if err == nil || !strings.Contains(err.Error(), mine+" was not written by zhex compile") || !strings.Contains(err.Error(), "hint: name another folder with -o") {
			t.Fatalf("%s: %v", name, err)
		}
		entries, _ := os.ReadDir(dir)
		if text, _ := os.ReadFile(mine); string(text) != "mine\n" || len(entries) != 1 {
			t.Fatalf("%s: changed to %q, %d entries", name, text, len(entries))
		}
	}
}

// Other files in the folder are no reason to refuse, and a second compile
// into the same folder goes through.
func TestCompileIntoAFolderInUse(t *testing.T) {
	t.Parallel()
	requireGo(t)
	dir := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	notes := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(notes, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := Compile("app.zhex", "print(1)\n", dir, nil); err != nil {
			t.Fatal(err)
		}
	}
	if text, _ := os.ReadFile(notes); string(text) != "mine\n" {
		t.Fatalf("notes changed to %q", text)
	}
}

// A source without .zhex has the same path as its output folder.
func TestCompileOutputIsAFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "plain")
	if err := os.WriteFile(path, []byte("print(1)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := Compile(path, "print(1)\n", path, nil)
	if err == nil || !strings.Contains(err.Error(), path+" is a file, and a native program needs a folder") {
		t.Fatalf("got %v", err)
	}
	if text, _ := os.ReadFile(path); string(text) != "print(1)\n" {
		t.Fatalf("source changed to %q", text)
	}
}

// Compiling into "." uses the current directory's real name for the binary
// instead of treating "." itself as an existing file.
func TestCompileIntoCurrentDir(t *testing.T) {
	requireGo(t)
	dir := filepath.Join(t.TempDir(), "here")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	prev, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(prev) })

	if err := Compile("here.zhex", "print(42)\n", ".", nil); err != nil {
		t.Fatalf("compile into .: %v", err)
	}
	out, stderr, code := runBinary(t, filepath.Join(dir, binaryName(".")), "")
	if code != 0 || stderr != "" || out != "42\n" {
		t.Fatalf("built binary: out=%q stderr=%q code=%d", out, stderr, code)
	}
}
