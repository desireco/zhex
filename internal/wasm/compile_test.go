package wasm

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"zhex/internal/lang"
)

// The missing-tool diagnostic is pinned verbatim in internal/wasm/DESIGN.md
// §8 (D6): a factual first line naming the tool and its code, then a
// one-line install hint covering the real install paths. Tested directly so
// it does not depend on PATH state.
func TestMissingToolMessage(t *testing.T) {
	t.Parallel()
	want := "wasm-tools is not installed; zhex compile needs it to assemble the WebAssembly module (code: missing-tool)\n" +
		"hint: install it — cargo install wasm-tools (rustup), pacman -S wasm-tools (Arch), or brew install wasm-tools (macOS)\n"
	var err error = &MissingToolError{}
	if got := err.Error() + "\n"; got != want {
		t.Fatalf("missing-tool message mismatch:\ngot:  %q\nwant: %q", got, want)
	}
}

func TestAssembleMissingToolLeavesNoArtifact(t *testing.T) {
	t.Setenv("PATH", "/nonexistent")
	outPath := filepath.Join(t.TempDir(), "out.wasm")
	err := assemble("(module)", outPath)
	var missing *MissingToolError
	if !errors.As(err, &missing) {
		t.Fatalf("assemble without wasm-tools on PATH: got %v, want MissingToolError", err)
	}
	if _, statErr := os.Stat(outPath); !os.IsNotExist(statErr) {
		t.Fatalf("output artifact created despite missing tool: %v", statErr)
	}
}

// requireTool skips the test when an external tool is absent, so tool-less
// environments stay green (DESIGN.md §9).
func requireTool(t *testing.T, name string) {
	t.Helper()
	if _, err := exec.LookPath(name); err != nil {
		t.Skipf("%s is not installed; skipping", name)
	}
}

// programTime is the processor time that the programs run so far have used.
// The tests that bound a run measure with it, not with the clock on the wall:
// other packages' tests take the same cores, and a waiting program is not a
// slow one.
var programTime atomic.Int64

func countProgramTime(cmd *exec.Cmd) {
	if state := cmd.ProcessState; state != nil {
		programTime.Add(int64(state.UserTime() + state.SystemTime()))
	}
}

// usedSince is the processor time used since programTime was start.
func usedSince(start int64) time.Duration {
	return time.Duration(programTime.Load() - start)
}

// runNode executes testdata/run.mjs against a compiled module and returns
// its stdout, stderr, and exit status. Extra runner args select the browser
// host's inputs (DESIGN-M3 §1c): --root seeds the virtual FS, --stdin
// supplies the stdin string, --env injects environment pairs.
func runNode(t *testing.T, wasmPath string, runnerArgs ...string) (string, string, int) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skipf("node is not installed; skipping")
	}
	args := append([]string{filepath.Join("testdata", "run.mjs"), wasmPath}, runnerArgs...)
	cmd := exec.Command(node, args...)
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	defer countProgramTime(cmd)
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return out.String(), stderr.String(), exit.ExitCode()
		}
		t.Fatalf("node runner: %v", err)
	}
	return out.String(), stderr.String(), 0
}

// smokeWat stages the three bytes "hi\n" in linear memory and prints them —
// the minimal module honoring the runner contract (exports memory,
// zhex_main, zhex_last_error; imports env.print). M3 moved the newline into
// the module (DESIGN-M3 Surprises 2: env.print sends raw bytes), so the
// module carries its own trailing newline.
const smokeWat = `(module
  (import "env" "print" (func $env.print (param i32 i32)))
  (memory (export "memory") 1)
  (global $err (mut i32) (i32.const 0))
  (func (export "zhex_main")
    (i32.store8 (i32.const 0) (i32.const 104))
    (i32.store8 (i32.const 1) (i32.const 105))
    (i32.store8 (i32.const 2) (i32.const 10))
    (call $env.print (i32.const 0) (i32.const 3)))
  (func (export "zhex_last_error") (result i32) (global.get $err)))`

// failWat mimics the prelude's deliberate trap: set the error code, then
// unreachable — the runner must map it to the pinned §6a stderr string.
const failWat = `(module
  (import "env" "print" (func $env.print (param i32 i32)))
  (memory (export "memory") 1)
  (global $err (mut i32) (i32.const 1))
  (func (export "zhex_main")
    (unreachable))
  (func (export "zhex_last_error") (result i32) (global.get $err)))`

// The runner contract stands alone from the emitter: assembling a
// hand-written module and executing it under node proves the wasm-tools
// invocation, the env.print import, and both trap paths before any Zhex
// source is involved.
func TestRunnerContract(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	dir := t.TempDir()

	smoke := filepath.Join(dir, "smoke.wasm")
	if err := assemble(smokeWat, smoke); err != nil {
		t.Fatalf("assemble smoke module: %v", err)
	}
	if out, _, code := runNode(t, smoke); code != 0 || out != "hi\n" {
		t.Fatalf("smoke run: code=%d out=%q", code, out)
	}

	fail := filepath.Join(dir, "fail.wasm")
	if err := assemble(failWat, fail); err != nil {
		t.Fatalf("assemble fail module: %v", err)
	}
	out, stderr, code := runNode(t, fail)
	if code != 1 || out != "" || stderr != "runtime error: integer overflow\n" {
		t.Fatalf("fail run: code=%d out=%q stderr=%q", code, out, stderr)
	}
}

// hostContractWat is a hand-written MVP module calling every one of the 15
// env.* imports of the M3 browser host (DESIGN-M3 §1a) — including the errno
// paths — and reporting each result as one line: a tag byte, a signed
// two-digit number, a newline. Content returned through the scratch window
// (offset 0, [u32 len][bytes]) is printed raw after its step's line. Path
// strings live at 1024+, payloads to write at 2048+, print staging at 4096,
// and the stdin buffer at 8192.
const hostContractWat = `(module
  (import "env" "print" (func $print (param i32 i32)))
  (import "env" "stdin_read" (func $stdin_read (param i32 i32) (result i32)))
  (import "env" "fs_read_file" (func $fs_read_file (param i32 i32) (result i32)))
  (import "env" "fs_write_file" (func $fs_write_file (param i32 i32 i32 i32 i32) (result i32)))
  (import "env" "fs_open_read" (func $fs_open_read (param i32 i32) (result i32)))
  (import "env" "fs_read_line" (func $fs_read_line (param i32) (result i32)))
  (import "env" "fs_close" (func $fs_close (param i32) (result i32)))
  (import "env" "fs_stat" (func $fs_stat (param i32 i32) (result i32)))
  (import "env" "fs_list" (func $fs_list (param i32 i32) (result i32)))
  (import "env" "fs_make_folder" (func $fs_make_folder (param i32 i32 i32) (result i32)))
  (import "env" "fs_delete" (func $fs_delete (param i32 i32) (result i32)))
  (import "env" "fs_delete_tree" (func $fs_delete_tree (param i32 i32) (result i32)))
  (import "env" "fs_move" (func $fs_move (param i32 i32 i32 i32 i32) (result i32)))
  (import "env" "env_get" (func $env_get (param i32 i32) (result i32)))
  (import "env" "env_environ" (func $env_environ (result i32)))
  (memory (export "memory") 1)
  (data (i32.const 1024) "a.txt")
  (data (i32.const 1030) "b.txt")
  (data (i32.const 1036) "nope.txt")
  (data (i32.const 1048) "d")
  (data (i32.const 1052) "dir")
  (data (i32.const 1058) "dir/.dot")
  (data (i32.const 1070) "dir/aa")
  (data (i32.const 1080) "dir/zz")
  (data (i32.const 1090) "full")
  (data (i32.const 1096) "full/child")
  (data (i32.const 1110) "moved.txt")
  (data (i32.const 1124) "lines.txt")
  (data (i32.const 1136) "deep/tree/one")
  (data (i32.const 1156) "ZHEX_A")
  (data (i32.const 1166) "MISSING_KEY")
  (data (i32.const 1180) "no.txt")
  (data (i32.const 1200) "/")
  (data (i32.const 1204) "gone")
  (data (i32.const 1210) "dir/../a.txt")
  (data (i32.const 1230) "nope.txt/../x")
  (data (i32.const 1250) "nope.txt/x")
  (data (i32.const 1266) "a.txt/../x")
  (data (i32.const 1280) "dir/..")
  (data (i32.const 1290) "nope.txt/under")
  (data (i32.const 1310) "nope.txt/../gone")
  (data (i32.const 1330) "a.txt/../b")
  (data (i32.const 1344) "nope.txt/../b")
  (data (i32.const 1360) "a.txt/x")
  (data (i32.const 1368) "a.txt/under")
  (data (i32.const 1400) "dir/sub")
  (data (i32.const 1420) "dir/sub/x")
  (data (i32.const 1430) "dir/sub/../x")
  (data (i32.const 1450) "dir/.")
  (data (i32.const 1470) "a.txt/")
  (data (i32.const 1480) "a.txt/.")
  (data (i32.const 1500) "new/")
  (data (i32.const 1510) "dir/sub/..")
  (data (i32.const 2048) "one\ntwo\npartial")
  (data (i32.const 2080) "app")
  (data (i32.const 2096) "x\n")
  (data (i32.const 2104) "l1\nl2\npartial")

  ;; $print_num renders a signed value below 100 as three chars — '+' or '-'
  ;; and two digits — at 4097..4099 (scratch area of the print staging).
  (func $print_num (param $v i32)
    (local $n i32)
    (if (i32.lt_s (local.get $v) (i32.const 0))
      (then
        (i32.store8 (i32.const 4097) (i32.const 45))
        (local.set $n (i32.sub (i32.const 0) (local.get $v))))
      (else
        (i32.store8 (i32.const 4097) (i32.const 43))
        (local.set $n (local.get $v))))
    (i32.store8 (i32.const 4098) (i32.add (i32.const 48) (i32.div_u (local.get $n) (i32.const 10))))
    (i32.store8 (i32.const 4099) (i32.add (i32.const 48) (i32.rem_u (local.get $n) (i32.const 10))))
    (call $print (i32.const 4097) (i32.const 3)))

  ;; $report prints one step line: tag byte, number, newline.
  (func $report (param $tag i32) (param $v i32)
    (i32.store8 (i32.const 4096) (local.get $tag))
    (call $print (i32.const 4096) (i32.const 1))
    (call $print_num (local.get $v))
    (i32.store8 (i32.const 4100) (i32.const 10))
    (call $print (i32.const 4100) (i32.const 1)))

  ;; $print_scratch prints the current scratch payload ([u32 len][bytes]).
  (func $print_scratch
    (call $print (i32.const 4) (i32.load (i32.const 0))))

  ;; $print_blobs prints the first $count [u32 len][bytes] blobs of the
  ;; scratch payload after its leading count word, each followed by ';'. The
  ;; same walker covers fs_list entries (count) and env_environ pairs
  ;; (two blobs per pair).
  (func $print_blobs (param $count i32)
    (local $at i32)
    (local $i i32)
    (local $len i32)
    (local.set $at (i32.const 8))
    (loop $again
      (local.set $len (i32.load (local.get $at)))
      (call $print (i32.add (local.get $at) (i32.const 4)) (local.get $len))
      (i32.store8 (i32.const 4101) (i32.const 59))
      (call $print (i32.const 4101) (i32.const 1))
      (local.set $at (i32.add (local.get $at) (i32.add (i32.const 4) (local.get $len))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br_if $again (i32.lt_u (local.get $i) (local.get $count)))))

  (func (export "zhex_main")
    (local $h i32)
    (local $n i32)
    (call $report (i32.const 87) (call $fs_write_file (i32.const 1024) (i32.const 5) (i32.const 2048) (i32.const 15) (i32.const 0)))
    (call $report (i32.const 80) (call $fs_write_file (i32.const 1030) (i32.const 5) (i32.const 2080) (i32.const 3) (i32.const 1)))
    (call $report (i32.const 82) (call $fs_read_file (i32.const 1024) (i32.const 5)))
    (call $print_scratch)
    (call $report (i32.const 68) (call $fs_read_file (i32.const 1036) (i32.const 8)))
    (call $report (i32.const 77) (call $fs_make_folder (i32.const 1048) (i32.const 1) (i32.const 0)))
    (call $report (i32.const 73) (call $fs_read_file (i32.const 1048) (i32.const 1)))
    (call $report (i32.const 83) (call $fs_stat (i32.const 1024) (i32.const 5)))
    (call $print_num (i32.load (i32.const 4)))
    (call $print_num (i32.wrap_i64 (i64.load (i32.const 8))))
    (i32.store8 (i32.const 4100) (i32.const 10))
    (call $print (i32.const 4100) (i32.const 1))
    (call $report (i32.const 84) (call $fs_stat (i32.const 1048) (i32.const 1)))
    (call $print_num (i32.load (i32.const 4)))
    (call $print_num (i32.wrap_i64 (i64.load (i32.const 8))))
    (i32.store8 (i32.const 4100) (i32.const 10))
    (call $print (i32.const 4100) (i32.const 1))
    (call $report (i32.const 85) (call $fs_stat (i32.const 1036) (i32.const 8)))
    (call $report (i32.const 71) (call $fs_make_folder (i32.const 1052) (i32.const 3) (i32.const 0)))
    (call $report (i32.const 72) (call $fs_write_file (i32.const 1058) (i32.const 8) (i32.const 2096) (i32.const 2) (i32.const 0)))
    (call $report (i32.const 74) (call $fs_write_file (i32.const 1070) (i32.const 6) (i32.const 2080) (i32.const 3) (i32.const 0)))
    (call $report (i32.const 75) (call $fs_write_file (i32.const 1080) (i32.const 6) (i32.const 2080) (i32.const 3) (i32.const 0)))
    (call $report (i32.const 76) (call $fs_list (i32.const 1052) (i32.const 3)))
    (call $print_blobs (i32.load (i32.const 4)))
    (call $report (i32.const 88) (call $fs_delete (i32.const 1080) (i32.const 6)))
    (call $report (i32.const 89) (call $fs_delete (i32.const 1052) (i32.const 3)))
    (call $report (i32.const 90) (call $fs_delete (i32.const 1036) (i32.const 8)))
    (call $report (i32.const 102) (call $fs_make_folder (i32.const 1090) (i32.const 4) (i32.const 0)))
    (call $report (i32.const 103) (call $fs_write_file (i32.const 1096) (i32.const 10) (i32.const 2080) (i32.const 3) (i32.const 0)))
    (call $report (i32.const 104) (call $fs_delete (i32.const 1090) (i32.const 4)))
    (call $report (i32.const 105) (call $fs_delete_tree (i32.const 1090) (i32.const 4)))
    ;; the top of the filesystem is never a deletion target, an empty path
    ;; names nothing, and a recursive removal of a missing path is a no-op
    (call $report (i32.const 65) (call $fs_delete (i32.const 1200) (i32.const 0)))
    (call $report (i32.const 66) (call $fs_delete (i32.const 1200) (i32.const 1)))
    (call $report (i32.const 67) (call $fs_delete (i32.const 1200) (i32.const 1)))
    (call $report (i32.const 33) (call $fs_delete_tree (i32.const 1200) (i32.const 1)))
    (call $report (i32.const 106) (call $fs_read_file (i32.const 1058) (i32.const 8)))
    (call $report (i32.const 107) (call $fs_delete_tree (i32.const 1204) (i32.const 4)))
    (call $report (i32.const 108) (call $fs_delete (i32.const 1204) (i32.const 4)))
    (call $report (i32.const 109) (call $fs_delete_tree (i32.const 1200) (i32.const 0)))
    (call $report (i32.const 35) (call $fs_delete (i32.const 1200) (i32.const 0)))
    ;; ".." resolves one level up and stops at the top; through a missing
    ;; folder it misses (ENOENT) and through a plain file it is not a
    ;; directory (ENOTDIR), as stat reports for the same path
    (call $report (i32.const 49) (call $fs_stat (i32.const 1280) (i32.const 6)))
    (call $print_num (i32.load (i32.const 4)))
    (call $print_num (i32.wrap_i64 (i64.load (i32.const 8))))
    (i32.store8 (i32.const 4100) (i32.const 10))
    (call $print (i32.const 4100) (i32.const 1))
    (call $report (i32.const 50) (call $fs_stat (i32.const 1210) (i32.const 12)))
    (call $print_num (i32.load (i32.const 4)))
    (call $print_num (i32.wrap_i64 (i64.load (i32.const 8))))
    (i32.store8 (i32.const 4100) (i32.const 10))
    (call $print (i32.const 4100) (i32.const 1))
    (call $report (i32.const 51) (call $fs_stat (i32.const 1230) (i32.const 13)))
    (call $report (i32.const 52) (call $fs_stat (i32.const 1360) (i32.const 7)))
    (call $report (i32.const 53) (call $fs_read_file (i32.const 1360) (i32.const 7)))
    (call $report (i32.const 54) (call $fs_write_file (i32.const 1230) (i32.const 13) (i32.const 2080) (i32.const 3) (i32.const 0)))
    (call $report (i32.const 55) (call $fs_write_file (i32.const 1266) (i32.const 10) (i32.const 2080) (i32.const 3) (i32.const 0)))
    (call $report (i32.const 56) (call $fs_delete (i32.const 1280) (i32.const 6)))
    (call $report (i32.const 57) (call $fs_delete_tree (i32.const 1280) (i32.const 6)))
    (call $report (i32.const 48) (call $fs_delete_tree (i32.const 1368) (i32.const 11)))
    (call $report (i32.const 97) (call $fs_delete_tree (i32.const 1310) (i32.const 16)))
    (call $report (i32.const 98) (call $fs_move (i32.const 1024) (i32.const 5) (i32.const 1330) (i32.const 10) (i32.const 0)))
    (call $report (i32.const 100) (call $fs_move (i32.const 1024) (i32.const 5) (i32.const 1344) (i32.const 13) (i32.const 0)))
    ;; a folder cannot move into itself; a move source ending in "." or
    ;; ".." is busy; a plain file named with a trailing slash or "/." is
    ;; not a directory (write reports a folder); deleting through a
    ;; trailing "." or ".." is refused without removing anything
    (call $report (i32.const 78) (call $fs_make_folder (i32.const 1400) (i32.const 7) (i32.const 0)))
    (call $report (i32.const 81) (call $fs_move (i32.const 1052) (i32.const 3) (i32.const 1420) (i32.const 9) (i32.const 0)))
    (call $report (i32.const 115) (call $fs_move (i32.const 1052) (i32.const 3) (i32.const 1430) (i32.const 12) (i32.const 0)))
    (call $report (i32.const 116) (call $fs_move (i32.const 1450) (i32.const 5) (i32.const 1110) (i32.const 9) (i32.const 0)))
    (call $report (i32.const 117) (call $fs_move (i32.const 1280) (i32.const 6) (i32.const 1110) (i32.const 9) (i32.const 0)))
    (call $report (i32.const 121) (call $fs_move (i32.const 1510) (i32.const 10) (i32.const 1110) (i32.const 9) (i32.const 0)))
    (call $report (i32.const 122) (call $fs_delete_tree (i32.const 1450) (i32.const 5)))
    (call $report (i32.const 63) (call $fs_delete (i32.const 1450) (i32.const 5)))
    (call $report (i32.const 94) (call $fs_stat (i32.const 1052) (i32.const 3)))
    (call $report (i32.const 38) (call $fs_read_file (i32.const 1470) (i32.const 6)))
    (call $report (i32.const 42) (call $fs_read_file (i32.const 1480) (i32.const 7)))
    (call $report (i32.const 43) (call $fs_write_file (i32.const 1470) (i32.const 6) (i32.const 2080) (i32.const 3) (i32.const 0)))
    (call $report (i32.const 61) (call $fs_write_file (i32.const 1480) (i32.const 7) (i32.const 2080) (i32.const 3) (i32.const 0)))
    (call $report (i32.const 44) (call $fs_write_file (i32.const 1500) (i32.const 4) (i32.const 2080) (i32.const 3) (i32.const 0)))
    (call $report (i32.const 58) (call $fs_delete (i32.const 1470) (i32.const 6)))
    (call $report (i32.const 59) (call $fs_delete_tree (i32.const 1470) (i32.const 6)))
    (call $report (i32.const 95) (call $fs_delete_tree (i32.const 1480) (i32.const 7)))
    (call $report (i32.const 126) (call $fs_move (i32.const 1024) (i32.const 5) (i32.const 1470) (i32.const 6) (i32.const 0)))
    (call $report (i32.const 123) (call $fs_move (i32.const 1024) (i32.const 5) (i32.const 1480) (i32.const 7) (i32.const 0)))
    (call $report (i32.const 62) (call $fs_stat (i32.const 1024) (i32.const 5)))
    (call $report (i32.const 86) (call $fs_move (i32.const 1024) (i32.const 5) (i32.const 1110) (i32.const 9) (i32.const 0)))
    (call $report (i32.const 118) (call $fs_move (i32.const 1030) (i32.const 5) (i32.const 1110) (i32.const 9) (i32.const 0)))
    (call $report (i32.const 119) (call $fs_move (i32.const 1030) (i32.const 5) (i32.const 1110) (i32.const 9) (i32.const 1)))
    (call $report (i32.const 120) (call $fs_move (i32.const 1180) (i32.const 6) (i32.const 1110) (i32.const 9) (i32.const 0)))
    (call $report (i32.const 112) (call $fs_make_folder (i32.const 1136) (i32.const 13) (i32.const 1)))
    (call $report (i32.const 111) (call $fs_write_file (i32.const 1124) (i32.const 9) (i32.const 2104) (i32.const 13) (i32.const 0)))
    (local.set $h (call $fs_open_read (i32.const 1124) (i32.const 9)))
    (call $report (i32.const 79) (local.get $h))
    (call $report (i32.const 113) (call $fs_read_line (local.get $h)))
    (call $print_scratch)
    (call $report (i32.const 113) (call $fs_read_line (local.get $h)))
    (call $print_scratch)
    (call $report (i32.const 113) (call $fs_read_line (local.get $h)))
    (call $print_scratch)
    (call $report (i32.const 113) (call $fs_read_line (local.get $h)))
    (call $report (i32.const 99) (call $fs_close (local.get $h)))
    (call $report (i32.const 99) (call $fs_close (local.get $h)))
    (local.set $h (call $fs_open_read (i32.const 1048) (i32.const 1)))
    (call $report (i32.const 79) (local.get $h))
    (call $report (i32.const 114) (call $fs_read_line (local.get $h)))
    (local.set $n (call $stdin_read (i32.const 8192) (i32.const 4096)))
    (call $report (i32.const 110) (local.get $n))
    (call $print (i32.const 8192) (local.get $n))
    (call $report (i32.const 110) (call $stdin_read (i32.const 8192) (i32.const 4096)))
    (call $report (i32.const 69) (call $env_get (i32.const 1156) (i32.const 6)))
    (call $print_scratch)
    (call $report (i32.const 70) (call $env_get (i32.const 1166) (i32.const 11)))
    (call $report (i32.const 101) (call $env_environ))
    (call $print_blobs (i32.mul (i32.load (i32.const 4)) (i32.const 2))))
  (func (export "zhex_last_error") (result i32) (i32.const 0)))`

// TestRunnerM3HostContract proves the browser host surface of run.mjs
// (DESIGN-M3 §1a, §2) against a hand-written module: all 15 imports, the
// scratch protocol, errno numbers (WASI preview 1), handle semantics
// (idempotent close, EOF, EISDIR on directory reads), virtual-FS mutation
// and listing order, stdin delivery, and the env table — independent of the
// emitter, which lands separately.
func TestRunnerM3HostContract(t *testing.T) {
	requireTool(t, "wasm-tools")
	dir := t.TempDir()
	wasmPath := filepath.Join(dir, "host.wasm")
	if err := assemble(hostContractWat, wasmPath); err != nil {
		t.Fatalf("assemble host contract module: %v", err)
	}
	stdinPath := filepath.Join(dir, "stdin.txt")
	if err := os.WriteFile(stdinPath, []byte("Ada\nGrace\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "root")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := runNode(t, wasmPath, "--root", root, "--stdin", stdinPath, "--env", "ZHEX_A=runner")
	want := "W+00\n" + // fs_write_file create-or-truncate
		"P+00\n" + // append creates a missing file
		"R+00\n" + "one\ntwo\npartial" + // whole-file read through the scratch window
		"D+44\n" + // read a missing file: ENOENT
		"M+00\n" + // make one folder level
		"I+31\n" + // read a directory: EISDIR at the read stage
		"S+00\n" + "+00+15\n" + // stat a file: kind 0, size 15
		"T+00\n" + "+01+00\n" + // stat a folder: kind 1, size 0
		"U+44\n" + // stat a missing path: ENOENT
		"G+00\n" + // make the listing folder
		"H+00\n" + "J+00\n" + "K+00\n" + // seed a dotfile and two plain files
		"L+00\n" + ".dot;aa;zz;" + // list: bare names, byte-sorted, dotfiles kept
		"X+00\n" + // delete a file
		"Y+55\n" + // delete a non-empty folder: ENOTEMPTY
		"Z+44\n" + // delete a missing path: ENOENT
		"f+00\n" + "g+00\n" + "h+55\n" + "i+00\n" + // delete refusal, then delete-tree
		"A+44\n" + // delete an empty path: it names nothing, ENOENT
		"B+63\n" + // delete the root: never a deletion target, EPERM
		"C+63\n" + // remove the root folder: EPERM
		"!+63\n" + // remove the root tree: EPERM
		"j+00\n" + // the tree is still there to read
		"k+00\n" + // remove a missing tree: nothing to remove
		"l+44\n" + // remove a missing folder without recursive: ENOENT
		"m+00\n" + // remove an empty path recursively: a no-op
		"#+44\n" + // remove an empty folder path without recursive: ENOENT
		"1+00\n" + "+01+00\n" + // stat "dir/..": resolves to the top of the tree
		"2+00\n" + "+00+15\n" + // stat "dir/../a.txt": through ".." to the file
		"3+44\n" + // stat through a missing folder: ENOENT, as stat reports
		"4+54\n" + // stat below a plain file: ENOTDIR
		"5+54\n" + // read below a plain file: ENOTDIR
		"6+44\n" + // write through a missing folder: ENOENT
		"7+54\n" + // write below a plain file: ENOTDIR
		"8+55\n" + // delete "dir/..": a trailing ".." is not removable, ENOTEMPTY
		"9+55\n" + // remove "dir/..": ENOTEMPTY, nothing removed
		"0+54\n" + // remove below a plain file: ENOTDIR
		"a+00\n" + // remove through a missing folder: nothing to remove
		"b+54\n" + // move from below a plain file: ENOTDIR
		"d+44\n" + // move through a missing folder: ENOENT
		"N+00\n" + // make "dir/sub"
		"Q+28\n" + // move "dir" into "dir/sub/x": EINVAL
		"s+28\n" + // move "dir" into "dir/sub/../x": EINVAL
		"t+10\n" + // move source "dir/.": EBUSY
		"u+10\n" + // move source "dir/..": EBUSY
		"y+10\n" + // move source "dir/sub/..": EBUSY
		"z+28\n" + // delete-tree "dir/.": EINVAL
		"?+28\n" + // delete "dir/.": EINVAL
		"^+00\n" + // stat "dir": still there after the refused deletions
		"&+54\n" + // read "a.txt/": ENOTDIR
		"*+54\n" + // read "a.txt/.": ENOTDIR
		"++31\n" + // write "a.txt/": EISDIR
		"=+54\n" + // write "a.txt/.": ENOTDIR
		",+31\n" + // write "new/": EISDIR
		":+54\n" + // delete "a.txt/": ENOTDIR
		";+54\n" + // delete-tree "a.txt/": ENOTDIR
		"_+54\n" + // delete-tree "a.txt/.": ENOTDIR
		"~+54\n" + // move target "a.txt/": ENOTDIR
		"{+54\n" + // move target "a.txt/.": ENOTDIR
		">+00\n" + // stat "a.txt": still there after the refused deletes
		"V+00\n" + // move a file
		"v+20\n" + // move onto an existing file without overwrite: EEXIST
		"w+00\n" + // move with overwrite replaces
		"x+44\n" + // move a missing source: ENOENT
		"p+00\n" + // make-folder with parents creates ancestors
		"o+00\n" + // write the line-streaming fixture
		"O+00\n" + // open for reading: first handle
		"q+01\n" + "l1\n" + // read a full line, raw bytes through "\n"
		"q+01\n" + "l2\n" +
		"q+01\n" + "partial" + // partial final line without a newline
		"q+00\n" + // clean EOF
		"c+00\n" + "c+00\n" + // close is idempotent
		"O+01\n" + // opening a directory yields a handle
		"r-31\n" + // reading it fails EISDIR
		"n+10\n" + "Ada\nGrace\n" + // stdin delivered in one read
		"n+00\n" + // second read is EOF
		"E+01\n" + "runner" + // env_get of a set key
		"F+00\n" + // env_get of an unset key
		"e+00\n" + "ZHEX_A;runner;" // env_environ lists key and value
	if code != 0 || stderr != "" || out != want {
		t.Fatalf("host contract: code=%d stderr=%q\n got: %q\nwant: %q", code, stderr, out, want)
	}
}

// stagedFailWat mimics the DESIGN-M2 §2c staged-message trap: message bytes
// live at memory offset 0, zhex_msg_len exports their length, and the module
// fails with the given code. withLen=false models a milestone-1 module that
// exports no accessor — fixed-table codes must still work there.
func stagedFailWat(code int, message string, withLen bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "(module\n  (import \"env\" \"print\" (func $env.print (param i32 i32)))\n  (memory (export \"memory\") 1)\n  (global $err (mut i32) (i32.const %d))\n  (func (export \"zhex_main\")\n", code)
	for i, c := range []byte(message) {
		fmt.Fprintf(&b, "    (i32.store8 (i32.const %d) (i32.const %d))\n", i, c)
	}
	b.WriteString("    (unreachable))\n  (func (export \"zhex_last_error\") (result i32) (global.get $err))\n")
	if withLen {
		fmt.Fprintf(&b, "  (func (export \"zhex_msg_len\") (result i32) (i32.const %d)))\n", len(message))
	} else {
		b.WriteString(")\n")
	}
	return b.String()
}

// The staged-message contract (DESIGN-M2 §2c; M3 adds codes 16-18,
// DESIGN-M3 §8): dynamic fail codes stage their message as UTF-8 at memory
// offset 0 and the runner decodes it; fixed codes 13 and 14 stay in the
// table and work without the accessor.
func TestRunnerStagedFailMessage(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	for _, tc := range []struct {
		name    string
		code    int
		message string
		withLen bool
		stderr  string
	}{
		{
			name:    "text-to-int",
			code:    12,
			message: `"x" is not a signed 64-bit decimal integer`,
			withLen: true,
			stderr:  "runtime error: \"x\" is not a signed 64-bit decimal integer\n",
		},
		{
			name:    "text-to-int multibyte decodes as UTF-8",
			code:    12,
			message: `"é" is not a signed 64-bit decimal integer`,
			withLen: true,
			stderr:  "runtime error: \"é\" is not a signed 64-bit decimal integer\n",
		},
		{
			name:    "array-select rank",
			code:    15,
			message: "array.select requires a rank-2 array, found rank 3",
			withLen: true,
			stderr:  "runtime error: array.select requires a rank-2 array, found rank 3\n",
		},
		{
			name:    "unhandled-result",
			code:    16,
			message: `cannot open "nope.txt": open nope.txt: no such file or directory`,
			withLen: true,
			stderr:  "runtime error: cannot open \"nope.txt\": open nope.txt: no such file or directory\n",
		},
		{
			name:    "file-stream-open",
			code:    17,
			message: `reading "x" failed: read x: is a directory`,
			withLen: true,
			stderr:  "runtime error: reading \"x\" failed: read x: is a directory\n",
		},
		{
			name:    "file-exists stat failure",
			code:    18,
			message: `cannot check "p": stat p: no such file or directory`,
			withLen: true,
			stderr:  "runtime error: cannot check \"p\": stat p: no such file or directory\n",
		},
		{
			name:    "replace-empty without the accessor",
			code:    13,
			message: "",
			withLen: false,
			stderr:  "runtime error: text.replace old text is empty\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wasmPath := filepath.Join(t.TempDir(), "staged.wasm")
			if err := assemble(stagedFailWat(tc.code, tc.message, tc.withLen), wasmPath); err != nil {
				t.Fatalf("assemble staged module: %v", err)
			}
			out, stderr, code := runNode(t, wasmPath)
			if code != 1 || out != "" || stderr != tc.stderr {
				t.Fatalf("code=%d out=%q stderr=%q, want code 1 and %q", code, out, stderr, tc.stderr)
			}
		})
	}
}

func TestAssembleRejectsInvalidWat(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	err := assemble("(module\n  (bogus", filepath.Join(t.TempDir(), "bad.wasm"))
	if err == nil || !strings.HasPrefix(err.Error(), "wasm-tools failed:") {
		t.Fatalf("invalid WAT: got %v, want a wasm-tools failed error", err)
	}
}

// TestAssembleFailureLeavesNoTempWat pins the cleanup side of the staging
// contract: the temporary .wat assemble writes in TMPDIR is removed on the
// failure paths (here a parse failure with the assembler present; the
// missing-tool path creates no temp file at all).
func TestAssembleFailureLeavesNoTempWat(t *testing.T) {
	requireTool(t, "wasm-tools")
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	if err := assemble("(module\n  (bogus", filepath.Join(t.TempDir(), "bad.wasm")); err == nil {
		t.Fatal("expected the invalid WAT to fail assembly")
	}
	entries, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("temporary .wat files left behind: %v", entries)
	}
}

// runWasmtime executes a WASI module under the wasmtime CLI the way the
// WASI skin is validated (DESIGN-M3 §1c): the fixture root is preopened at
// /, env pairs are passed with --env, and stdin comes from a file. Returns
// stdout, stderr, and the exit status.
func runWasmtime(t *testing.T, wasmPath, rootDir, stdinPath string, env []string) (string, string, int) {
	t.Helper()
	wasmtime, err := exec.LookPath("wasmtime")
	if err != nil {
		t.Skipf("wasmtime is not installed; skipping")
	}
	args := []string{"run", "--dir", rootDir + "::/"}
	for _, pair := range env {
		args = append(args, "--env", pair)
	}
	args = append(args, wasmPath)
	cmd := exec.Command(wasmtime, args...)
	if stdinPath != "" {
		in, err := os.Open(stdinPath)
		if err != nil {
			t.Fatal(err)
		}
		defer in.Close()
		cmd.Stdin = in
	}
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	defer countProgramTime(cmd)
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return out.String(), stderr.String(), exit.ExitCode()
		}
		t.Fatalf("wasmtime runner: %v", err)
	}
	return out.String(), stderr.String(), 0
}

// wasiSmokeWat is a minimal WASI preview 1 module writing "wasi ok\n" to
// stdout via fd_write — it proves the wasmtime invocation (preopen, stdin
// redirection, exit status) without needing the WASI skin's emitter.
const wasiSmokeWat = `(module
  (import "wasi_snapshot_preview1" "fd_write" (func $fd_write (param i32 i32 i32 i32) (result i32)))
  (memory (export "memory") 1)
  (data (i32.const 1024) "wasi ok\n")
  (func (export "_start")
    (i32.store (i32.const 8) (i32.const 1024))
    (i32.store (i32.const 12) (i32.const 8))
    (drop (call $fd_write (i32.const 1) (i32.const 8) (i32.const 1) (i32.const 16)))))`

// wasiExitWat writes one line, then exits with status 3 through proc_exit —
// the deliberate-exit path the WASI skin uses for staged failures
// (DESIGN-M3 Surprises 8).
const wasiExitWat = `(module
  (import "wasi_snapshot_preview1" "fd_write" (func $fd_write (param i32 i32 i32 i32) (result i32)))
  (import "wasi_snapshot_preview1" "proc_exit" (func $proc_exit (param i32)))
  (memory (export "memory") 1)
  (data (i32.const 1024) "stopping\n")
  (func (export "_start")
    (i32.store (i32.const 8) (i32.const 1024))
    (i32.store (i32.const 12) (i32.const 9))
    (drop (call $fd_write (i32.const 1) (i32.const 8) (i32.const 1) (i32.const 16)))
    (call $proc_exit (i32.const 3))))`

func TestWasmtimeRunnerContract(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	dir := t.TempDir()
	root := filepath.Join(dir, "root")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}

	smoke := filepath.Join(dir, "smoke.wasi.wasm")
	if err := assemble(wasiSmokeWat, smoke); err != nil {
		t.Fatalf("assemble wasi smoke module: %v", err)
	}
	out, stderr, code := runWasmtime(t, smoke, root, "", nil)
	if code != 0 || stderr != "" || out != "wasi ok\n" {
		t.Fatalf("wasi smoke: code=%d stderr=%q out=%q", code, stderr, out)
	}

	exit := filepath.Join(dir, "exit.wasi.wasm")
	if err := assemble(wasiExitWat, exit); err != nil {
		t.Fatalf("assemble wasi exit module: %v", err)
	}
	out, stderr, code = runWasmtime(t, exit, root, "", nil)
	if code != 3 || stderr != "" || out != "stopping\n" {
		t.Fatalf("wasi exit: code=%d stderr=%q out=%q", code, stderr, out)
	}
}

// wasm-tools parse assembles type-invalid modules with exit 0 (DESIGN.md,
// Surprises 1); the pipeline's separate validate step must catch them and
// surface the tool's stderr.
func TestAssembleRejectsTypeInvalidModule(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	outPath := filepath.Join(t.TempDir(), "bad.wasm")
	err := assemble("(module (func (result i32) (i64.const 0)))", outPath)
	if err == nil || !strings.HasPrefix(err.Error(), "wasm-tools failed:") ||
		!strings.Contains(err.Error(), "type mismatch") {
		t.Fatalf("type-invalid module: got %v, want a wasm-tools failed error naming the mismatch", err)
	}
	if _, statErr := os.Stat(outPath); !os.IsNotExist(statErr) {
		t.Fatalf("artifact left behind despite validation failure: %v", statErr)
	}
}

// exitCode maps an interpreter error to the status the CLI would exit with.
func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var exit *lang.ExitError
	if errors.As(err, &exit) {
		return exit.Status
	}
	return 1
}

// compileFixture compiles one testdata fixture to a temp artifact with the
// given skin (browser by default, DESIGN-M3 §1c).
func compileFixture(t *testing.T, name string, skin lang.WatSkin) string {
	t.Helper()
	path := filepath.Join("testdata", name+".zhex")
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(t.TempDir(), name+".wasm")
	if err := Compile(path, string(source), outPath, nil, skin); err != nil {
		t.Fatalf("compile %s: %v", name, err)
	}
	return outPath
}

// The differential gate (DESIGN.md §9, DESIGN-M2 §7): every fixture runs
// through the interpreter and the compiled module; stdout must match byte
// for byte and the exit status must agree.
func TestDifferential(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	for _, name := range []string{
		"fib", "core", "lists", "choices", "arrays",
		"text", "text-to-int", "maps", "callbacks", "sort", "while", "string-int", "array-select",
		"set",
		"fold-ref",
		"flow-try-discard", "flow-try-feed", "flow-try-tail", "flow-try-word",
		"paths-empty", "sort-by-shapes",
		"branch-statement", "unit-tail", "return-result",
		"list-ends",
		"int-shifts",
		"int-mod-floor",
		"result-wrap-generics", "result-fn-success",
		"try-traversal",
		"list-phase-a",
		"collect", "collect-limit",
		"comprehension", "comprehension-limit", "comprehension-guard",
		"loop-control",
		"defer", "defer-top-try", "defer-fn", "defer-lazy",
		"std-module",
		"acp-helpers",
		"mcp-helpers",
		"console-write",
	} {
		t.Run(name, func(t *testing.T) {
			wasmPath := compileFixture(t, name, lang.WatSkinBrowser)
			source, err := os.ReadFile(filepath.Join("testdata", name+".zhex"))
			if err != nil {
				t.Fatal(err)
			}
			var interpreted bytes.Buffer
			runErr := lang.Run(filepath.Join("testdata", name+".zhex"), string(source), strings.NewReader(""), &interpreted)
			out, _, code := runNode(t, wasmPath)
			if out != interpreted.String() {
				t.Fatalf("stdout mismatch:\ninterpreted: %q\ncompiled:    %q", interpreted.String(), out)
			}
			if code != exitCode(runErr) {
				t.Fatalf("exit status mismatch: interpreted %d, compiled %d", exitCode(runErr), code)
			}
		})
	}
}

// growthBound is the canary for the growth fixtures (#187):
// amortized appends finish in well under a second under both skins, while
// the grow-by-one appends this gate caught were O(n^2) — 100k appends copy
// ~5e9 elements and blow far past the bound. Generous enough that loaded
// CI machines stay green on the amortized path.
const growthBound = 10 * time.Second

// TestDifferentialGrowth (#187): the list-heavy fixture builds 100k-element
// lists and a 100k-line buffer by append, then digests them. Both skins
// must match the interpreter byte for byte and finish inside growthBound.
func TestDifferentialGrowth(t *testing.T) {
	requireTool(t, "wasm-tools")
	path := filepath.Join("testdata", "grow-lists.zhex")
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var interpreted bytes.Buffer
	runErr := lang.Run(path, string(source), strings.NewReader(""), &interpreted)
	wantOut, wantCode := interpreted.String(), exitCode(runErr)

	browser := compileFixture(t, "grow-lists", lang.WatSkinBrowser)
	start := programTime.Load()
	out, _, code := runNode(t, browser)
	if elapsed := usedSince(start); elapsed > growthBound {
		t.Fatalf("browser skin took %s (bound %s): list growth is quadratic again", elapsed, growthBound)
	}
	if out != wantOut || code != wantCode {
		t.Fatalf("browser skin: code=%d (want %d)\ninterpreted: %q\ncompiled:    %q", code, wantCode, wantOut, out)
	}

	wasi := compileFixture(t, "grow-lists", lang.WatSkinWASI)
	dir := t.TempDir()
	stdinPath := filepath.Join(dir, "stdin.txt")
	if err := os.WriteFile(stdinPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	start = programTime.Load()
	out, _, code = runWasmtime(t, wasi, t.TempDir(), stdinPath, nil)
	if elapsed := usedSince(start); elapsed > growthBound {
		t.Fatalf("wasi skin took %s (bound %s): list growth is quadratic again", elapsed, growthBound)
	}
	if out != wantOut || code != wantCode {
		t.Fatalf("wasi skin: code=%d (want %d)\ninterpreted: %q\ncompiled:    %q", code, wantCode, wantOut, out)
	}
}

// TestDifferentialStreamIO (#187): 100k stdin lines read through the
// read-to-EOF loop, each echoed with a prefix — the streaming shape whose
// per-line host crossings this change buffers. Correctness gate only (the
// win is a small constant factor; the #6 benchmark carries the numbers).
func TestDifferentialStreamIO(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	var stdin bytes.Buffer
	for i := 0; i < 100000; i++ {
		fmt.Fprintf(&stdin, "row-%d\n", i%9973)
	}
	path := filepath.Join("testdata", "grow-stream.zhex")
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var interpreted bytes.Buffer
	runErr := lang.Run(path, string(source), bytes.NewReader(stdin.Bytes()), &interpreted)
	wantOut, wantCode := interpreted.String(), exitCode(runErr)

	dir := t.TempDir()
	stdinPath := filepath.Join(dir, "stdin.txt")
	if err := os.WriteFile(stdinPath, stdin.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	browser := compileFixture(t, "grow-stream", lang.WatSkinBrowser)
	out, _, code := runNode(t, browser, "--stdin", stdinPath)
	if out != wantOut || code != wantCode {
		t.Fatalf("browser skin: code=%d (want %d)\ninterpreted: %q\ncompiled:    %q", code, wantCode, wantOut, out)
	}

	wasi := compileFixture(t, "grow-stream", lang.WatSkinWASI)
	out, _, code = runWasmtime(t, wasi, t.TempDir(), stdinPath, nil)
	if out != wantOut || code != wantCode {
		t.Fatalf("wasi skin: code=%d (want %d)\ninterpreted: %q\ncompiled:    %q", code, wantCode, wantOut, out)
	}
}

// sortBound is the canary for the sort fixture (#188): a merge
// sort over the fixture's lists finishes in well under a second under both
// skins, while the insertion sort this gate caught was O(n^2) — the four
// heavy sorts compare and shift ~2e9 times and blow far past the bound.
const sortBound = 10 * time.Second

// TestDifferentialSort (#188): the fixture sorts 60k Int and 30k String
// lists with heavily duplicated keys — list.sort plus stable list.sort-by
// runs whose equal-key order must match the interpreter byte for byte —
// and must finish inside sortBound under both skins.
func TestDifferentialSort(t *testing.T) {
	requireTool(t, "wasm-tools")
	path := filepath.Join("testdata", "sort-lists.zhex")
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var interpreted bytes.Buffer
	runErr := lang.Run(path, string(source), strings.NewReader(""), &interpreted)
	wantOut, wantCode := interpreted.String(), exitCode(runErr)

	browser := compileFixture(t, "sort-lists", lang.WatSkinBrowser)
	start := programTime.Load()
	out, _, code := runNode(t, browser)
	if elapsed := usedSince(start); elapsed > sortBound {
		t.Fatalf("browser skin took %s (bound %s): list sorting is quadratic again", elapsed, sortBound)
	}
	if out != wantOut || code != wantCode {
		t.Fatalf("browser skin: code=%d (want %d)\ninterpreted: %q\ncompiled:    %q", code, wantCode, wantOut, out)
	}

	wasi := compileFixture(t, "sort-lists", lang.WatSkinWASI)
	dir := t.TempDir()
	stdinPath := filepath.Join(dir, "stdin.txt")
	if err := os.WriteFile(stdinPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	start = programTime.Load()
	out, _, code = runWasmtime(t, wasi, t.TempDir(), stdinPath, nil)
	if elapsed := usedSince(start); elapsed > sortBound {
		t.Fatalf("wasi skin took %s (bound %s): list sorting is quadratic again", elapsed, sortBound)
	}
	if out != wantOut || code != wantCode {
		t.Fatalf("wasi skin: code=%d (want %d)\ninterpreted: %q\ncompiled:    %q", code, wantCode, wantOut, out)
	}
}

// mapBound is the canary for map growth (#188): building two
// 100k-entry maps with amortized storage finishes in about a second under
// both skins, while the grow-by-one-entry puts this gate caught copied ~1e10
// words and blew far past the bound.
const mapBound = 10 * time.Second

// mapGrowth only puts, so that the bound measures growth and nothing else:
// removing from a large map costs far more and hid what is left of the bound.
const mapGrowth = `var words: Map<String, Int> = {}
var numbers: Map<Int, Int> = {}
for i in range(0, 100000)
    map.put(words, int.to-string(i), i)
    map.put(numbers, i, i)
print(map.length(words) + map.length(numbers))
`

// TestMapGrowthIsNotQuadratic (#188): both skins build the maps inside
// mapBound.
func TestMapGrowthIsNotQuadratic(t *testing.T) {
	requireTool(t, "wasm-tools")
	for _, skin := range []struct {
		name string
		skin lang.WatSkin
		run  func(string) (string, string, int)
	}{
		{"browser", lang.WatSkinBrowser, func(path string) (string, string, int) { return runNode(t, path) }},
		{"wasi", lang.WatSkinWASI, func(path string) (string, string, int) { return runWasmtime(t, path, t.TempDir(), "", nil) }},
	} {
		path := filepath.Join(t.TempDir(), "growth.wasm")
		if err := Compile("growth.zhex", mapGrowth, path, nil, skin.skin); err != nil {
			t.Fatal(err)
		}
		start := programTime.Load()
		out, stderr, code := skin.run(path)
		if elapsed := usedSince(start); elapsed > mapBound {
			t.Errorf("%s skin took %s (bound %s): map growth is quadratic again", skin.name, elapsed, mapBound)
		}
		if out != "200000\n" || code != 0 {
			t.Errorf("%s skin: code=%d, %q, %s", skin.name, code, out, stderr)
		}
	}
}

// TestDifferentialMaps (#188): the fixture builds 100k-entry String- and
// Int-keyed maps by put, then exercises remove, re-put, into, and
// insertion-order iteration. Both skins must match the interpreter byte
// for byte.
func TestDifferentialMaps(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	path := filepath.Join("testdata", "grow-maps.zhex")
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var interpreted bytes.Buffer
	runErr := lang.Run(path, string(source), strings.NewReader(""), &interpreted)
	wantOut, wantCode := interpreted.String(), exitCode(runErr)

	browser := compileFixture(t, "grow-maps", lang.WatSkinBrowser)
	out, _, code := runNode(t, browser)
	if out != wantOut || code != wantCode {
		t.Fatalf("browser skin: code=%d (want %d)\ninterpreted: %q\ncompiled:    %q", code, wantCode, wantOut, out)
	}

	wasi := compileFixture(t, "grow-maps", lang.WatSkinWASI)
	dir := t.TempDir()
	stdinPath := filepath.Join(dir, "stdin.txt")
	if err := os.WriteFile(stdinPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	out, _, code = runWasmtime(t, wasi, t.TempDir(), stdinPath, nil)
	if out != wantOut || code != wantCode {
		t.Fatalf("wasi skin: code=%d (want %d)\ninterpreted: %q\ncompiled:    %q", code, wantCode, wantOut, out)
	}
}

func TestWASIOutputScratchIsolation(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	for _, tc := range []struct {
		name   string
		source string
		want   string
	}{
		{"long-print", fmt.Sprintf("print(%q)\n", strings.Repeat("a", 9000)), strings.Repeat("a", 9000) + "\n"},
		{"multiple-flushes", fmt.Sprintf("print(\"before\")\nprint(%q)\nprint(\"after\")\n", strings.Repeat("abé", 30000)), "before\n" + strings.Repeat("abé", 30000) + "\nafter\n"},
		{"file-scratch", "print(\"before\")\nlet contents = file.read(\"large.txt\") try\nprint(text.length(contents))\nprint(\"after\")\n", "before\n9000\nafter\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "large.txt"), []byte(strings.Repeat("x", 9000)), 0o600); err != nil {
				t.Fatal(err)
			}
			outPath := filepath.Join(t.TempDir(), "out.wasm")
			if err := Compile("output.zhex", tc.source, outPath, nil, lang.WatSkinWASI); err != nil {
				t.Fatal(err)
			}
			out, stderr, code := runWasmtime(t, outPath, dir, "", nil)
			if code != 0 || out != tc.want {
				t.Fatalf("code=%d, output bytes=%d (want %d), stderr=%s", code, len(out), len(tc.want), stderr)
			}
		})
	}
}

func TestBufferedStdinScratchIsolation(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	source := `let first = read-line("") try
var padding = "x"
for i in range(0, 24)
    padding = padding + padding
print(padding)
let second = read-line("") try
print(second)
`
	dir := t.TempDir()
	stdinPath := filepath.Join(dir, "stdin.txt")
	if err := os.WriteFile(stdinPath, []byte("a\nb\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := strings.Repeat("x", 1<<24) + "\nb\n"
	for _, skin := range []lang.WatSkin{lang.WatSkinBrowser, lang.WatSkinWASI} {
		t.Run(fmt.Sprint(skin), func(t *testing.T) {
			outPath := filepath.Join(t.TempDir(), "out.wasm")
			if err := Compile("input.zhex", source, outPath, nil, skin); err != nil {
				t.Fatal(err)
			}
			var out, stderr string
			var code int
			if skin == lang.WatSkinBrowser {
				out, stderr, code = runNode(t, outPath, "--stdin", stdinPath)
			} else {
				out, stderr, code = runWasmtime(t, outPath, dir, stdinPath, nil)
			}
			if code != 0 || out != want {
				t.Fatalf("code=%d, output bytes=%d (want %d), stderr=%s", code, len(out), len(want), stderr)
			}
		})
	}
}

func TestWASIFileBufferScratchIsolation(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	for _, tc := range []struct {
		name    string
		padding int
		first   string
	}{
		{"handle-state", 14, "one"},
		{"pending-bytes", 21, "one"},
		{"long-line", 0, strings.Repeat("a", 1100000)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "lines.txt"), []byte(tc.first+"\ntwo\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			source := fmt.Sprintf(`let input = file.open("lines.txt") try
match file.read-line(input) try
    case Option.None
        print("end")
    case Option.Some(line)
        print(text.length(line))
var padding = "x"
for i in range(0, %d)
    padding = padding + padding
print(padding)
match file.read-line(input) try
    case Option.None
        print("end")
    case Option.Some(line)
        print(line)
file.close(input)
`, tc.padding)
			outPath := filepath.Join(t.TempDir(), "out.wasm")
			if err := Compile("input.zhex", source, outPath, nil, lang.WatSkinWASI); err != nil {
				t.Fatal(err)
			}
			out, stderr, code := runWasmtime(t, outPath, dir, "", nil)
			want := fmt.Sprintf("%d\n", len(tc.first)) + strings.Repeat("x", 1<<tc.padding) + "\ntwo\n"
			if code != 0 || out != want {
				t.Fatalf("code=%d, output bytes=%d (want %d), stderr=%s", code, len(out), len(want), stderr)
			}
		})
	}
}

func TestCompiledZeroDivisorPreservesOutput(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	for _, op := range []string{"/", "%"} {
		t.Run(op, func(t *testing.T) {
			source := "print(\"before\")\nprint(1 " + op + " 0)\n"
			for _, skin := range []lang.WatSkin{lang.WatSkinBrowser, lang.WatSkinWASI} {
				outPath := filepath.Join(t.TempDir(), "zero.wasm")
				if err := Compile("zero.zhex", source, outPath, nil, skin); err != nil {
					t.Fatal(err)
				}
				var out, stderr string
				var code int
				if skin == lang.WatSkinBrowser {
					out, stderr, code = runNode(t, outPath)
				} else {
					out, stderr, code = runWasmtime(t, outPath, t.TempDir(), "", nil)
				}
				if code != 1 || out != "before\n" || stderr != "runtime error: division or remainder by zero\n" {
					t.Fatalf("skin %v: code=%d, stdout=%q, stderr=%s", skin, code, out, stderr)
				}
			}
		})
	}
}

// TestCompiledDeferTrapSkipsDefers pins the documented WebAssembly
// limitation (#348): a runtime trap anywhere in a word with active defers —
// in the word body after a defer registered, or inside a deferred call —
// aborts without unwinding, so no active defers run. The interpreter and
// native target run them before the diagnostic (see the defer differential
// rows).
func TestCompiledDeferTrapSkipsDefers(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	for _, tc := range []struct {
		name    string
		source  string
		wantOut string
	}{
		{"body-trap", `word cleanup() -> Unit
    print("cleanup")

word work() -> Unit
    defer cleanup()
    print("body")
    let n = 1 / 0
    print(int.to-string(n))

work()
`, "body\n"},
		{"deferred-call-trap", `word cleanup() -> Unit
    print("cleanup")

word boom() -> Unit
    print("boom")
    let n = 1 / 0
    print(int.to-string(n))

word work() -> Unit
    defer cleanup()
    defer boom()
    print("body")

work()
`, "body\nboom\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			outPath := filepath.Join(t.TempDir(), "trap.wasm")
			if err := Compile("trap.zhex", tc.source, outPath, nil, lang.WatSkinBrowser); err != nil {
				t.Fatalf("compile: %v", err)
			}
			out, stderr, code := runNode(t, outPath)
			if code != 1 || out != tc.wantOut || stderr != "runtime error: division or remainder by zero\n" {
				t.Fatalf("code=%d stdout=%q stderr=%q; want code 1 stdout %q and the division diagnostic", code, out, stderr, tc.wantOut)
			}
		})
	}
}

// m3Case is one milestone-3 differential fixture (DESIGN-M3 §9): a program
// plus the working tree it observes — seed files, a stdin string, and
// injected environment pairs. The same tree backs all three runs: the
// interpreter (cwd), the browser skin (the runner's virtual FS root), and
// the WASI skin (the wasmtime preopen). Portable-path discipline keeps the
// programs on relative "/"-separated paths only (§2).
type m3Case struct {
	name  string
	seeds map[string]string // relative path -> content (directories implied)
	stdin string
	env   [][2]string
}

// m3DifferentialCases is the §9 fixture list that must exit 0 with matching
// stdout: path words, file operations, streaming, read-line, buffers (the
// byte-backed accumulator's line views, binary snapshots, and 100k-chunk
// linear growth), durations, json trees, env, and the style-adapted
// acceptance pair.
func m3DifferentialCases() []m3Case {
	sample, err := os.ReadFile(filepath.Join("testdata", "sample.txt"))
	if err != nil {
		panic(err)
	}
	openSeeds := map[string]string{}
	for i := 0; i < 10; i++ {
		openSeeds[fmt.Sprintf("f%d.txt", i)] = fmt.Sprintf("line-%d\n", i)
	}
	return []m3Case{
		{name: "field-words"},
		{name: "passed-words"},
		{name: "word-values"},
		{name: "update-assign"},
		{name: "const-words"},
		{name: "const-collections"},
		{name: "is-pattern"},
		{name: "own-name"},
		{name: "constructor-words"},
		{name: "called-values"},
		{name: "named-args"},
		{name: "named-args-order"},
		{name: "named-args-defaults"},
		{name: "named-args-flows"},
		{name: "several-patterns"},
		{name: "number-bool-match"},
		{name: "nested-patterns"},
		{name: "option-catch"},
		{name: "paths"},
		{name: "files"},
		{name: "write-bytes-append"},
		{name: "make-folder", seeds: map[string]string{"plain.txt": "x\n"}},
		{name: "stream"},
		{name: "readline", stdin: "Ada\nGrace\n"},
		{name: "readline-blank", stdin: "Ada\n\nGrace\n"},
		{name: "readline-detail", stdin: "Ada\n\nGrace\n"},
		{name: "readline-long", stdin: strings.Repeat("a", 5000) + "\nshort\n"},
		{name: "console-lines", stdin: "head\r\n" + strings.Repeat("é", 100000) + "\none\n\nrl\nskip\na\nb\nup\nc\r\ntail\r"},
		{name: "console-read-all", stdin: "first\na\nb\n"},
		{name: "grow-stream", stdin: "\r\n" + strings.Repeat("é", 5000) + "\r\npartial\r"},
		{name: "buffers"},
		{name: "buffer-bytes"},
		{name: "buffer-lines"},
		{name: "buffer-grow"},
		{name: "text-slice"},
		{name: "buffer-plain"},
		{name: "duration"},
		{name: "json"},
		{name: "env", env: [][2]string{{"ZHEX_TEST_INJECTED", "from-runner"}}},
		{name: "text-stats-wasm", seeds: map[string]string{"sample.txt": string(sample)}},
		{name: "file-work-wasm"},
		{name: "stream-try", seeds: map[string]string{"lines.txt": "a\nb\nc\n"}},
		{name: "stream-break", seeds: map[string]string{"lines.txt": "a\nb\nc\n"}},
		{name: "files-many-open", seeds: openSeeds},
		{name: "file-read-line-eof"},
		{name: "delete-edge"},
		{name: "delete-tree-edge"},
		{name: "dotdot"},
		{name: "dotdot-edge"},
		{name: "defer-files", seeds: map[string]string{"data.txt": "line\n"}},
		{name: "record-with"},
		{name: "value-show-file"},
		{name: "text-blocks"},
		{name: "text-values"},
		{name: "joined-blocks"},
		{name: "place-writes"},
		{name: "lines"},
		{name: "range-step"},
		{name: "list-contains"},
		{name: "one-line-if"},
	}
}

func TestSiteArrayRankDiagnostic(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	requireTool(t, "node")
	outPath := filepath.Join(t.TempDir(), "rank.wasm")
	source := "let shape: List<Int> = []\nlet values = array.new(shape, 0)\n"
	if err := Compile("rank.zhex", source, outPath, nil, lang.WatSkinBrowser); err != nil {
		t.Fatal(err)
	}
	script := `import { readFileSync } from "node:fs";
import { runZhex } from "../../site/src/scripts/zhex-run.mjs";
console.log(runZhex(readFileSync(process.argv[1])).error);`
	out, err := exec.Command("node", "--input-type=module", "-e", script, outPath).CombinedOutput()
	if err != nil {
		t.Fatalf("site runner: %v: %s", err, out)
	}
	if want := "runtime error: array rank must be between 1 and 32\n"; string(out) != want {
		t.Fatalf("site runner error = %q, want %q", out, want)
	}
}

// TestSiteRunnerDotDot runs the dotdot fixtures through the site's
// zhex-run.mjs — the second copy of the in-memory file system, used by the
// browser engine — and compares them with the interpreter, so ".." and the
// path edges are pinned in both JavaScript hosts.
func TestSiteRunnerDotDot(t *testing.T) {
	requireTool(t, "wasm-tools")
	requireTool(t, "node")
	for _, name := range []string{"dotdot", "dotdot-edge", "delete-tree-edge"} {
		t.Run(name, func(t *testing.T) {
			c := m3Case{name: name}
			root, _ := prepareM3Root(t, c)
			wantOut, wantCode := interpretFixture(t, c, root)
			if wantCode != 0 {
				t.Fatalf("interpreter run of %s exited %d", name, wantCode)
			}
			outPath := compileFixture(t, name, lang.WatSkinBrowser)
			gotOut, gotErr := runSiteZhex(t, outPath)
			if gotErr != "" {
				t.Fatalf("site runner failed: %s", gotErr)
			}
			if gotOut != wantOut {
				t.Fatalf("stdout mismatch:\ninterpreted: %q\nsite runner: %q", wantOut, gotOut)
			}
		})
	}
}

// runSiteZhex runs a compiled browser module through the site's
// zhex-run.mjs, returning its stdout and runtime error line (empty when
// the run succeeded).
func runSiteZhex(t *testing.T, wasmPath string) (string, string) {
	t.Helper()
	script := `import { readFileSync } from "node:fs";
import { runZhex } from "../../site/src/scripts/zhex-run.mjs";
const r = runZhex(readFileSync(process.argv[1]));
console.log(JSON.stringify({ error: r.error, stdout: Buffer.from(r.stdout).toString("base64") }));`
	out, err := exec.Command("node", "--input-type=module", "-e", script, wasmPath).CombinedOutput()
	if err != nil {
		t.Fatalf("site runner: %v: %s", err, out)
	}
	var got struct {
		Error  *string `json:"error"`
		Stdout string  `json:"stdout"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("site runner output: %v: %s", err, out)
	}
	decoded, err := base64.StdEncoding.DecodeString(got.Stdout)
	if err != nil {
		t.Fatal(err)
	}
	errText := ""
	if got.Error != nil {
		errText = *got.Error
	}
	return string(decoded), errText
}

// dotdotRefuseWant pins the browser target's refusals for deleting through
// a trailing "." or ".." and for moving onto a plain file named with a
// trailing slash or "/.".
const dotdotRefuseWant = `delete dot: cannot delete "a/.": remove a/.: invalid argument
true
delete dotdot: cannot delete "a/..": remove a/..: directory not empty
true
move target slash: cannot move "ok.txt" to "ok.txt/": stat ok.txt/: not a directory
true
move target dot: cannot move "ok.txt" to "ok.txt/.": stat ok.txt/.: not a directory
true
`

// TestBrowserDotDotRefusals runs dotdot-refuse.zhex on the browser target
// alone — the interpreter and WASI delete real files, so the trailing "."
// and ".." refusals are pinned only in memory — through both run.mjs and
// the site's zhex-run.mjs.
func TestBrowserDotDotRefusals(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	requireTool(t, "node")
	outPath := compileFixture(t, "dotdot-refuse", lang.WatSkinBrowser)
	out, stderr, code := runNode(t, outPath)
	if code != 0 || stderr != "" || out != dotdotRefuseWant {
		t.Fatalf("browser runner: code=%d stderr=%q\n got: %q\nwant: %q", code, stderr, out, dotdotRefuseWant)
	}
	siteOut, siteErr := runSiteZhex(t, outPath)
	if siteErr != "" || siteOut != dotdotRefuseWant {
		t.Fatalf("site runner: error=%q\n got: %q\nwant: %q", siteErr, siteOut, dotdotRefuseWant)
	}
}

// m3DiagnosticsCases are the §9 failure fixtures: unhandled Results whose
// staged message (codes 16-17) the runner decodes after the M1 convention —
// `runtime error: ` plus the interpreter's first line minus its position.
func m3DiagnosticsCases() []m3Case {
	return []m3Case{
		{name: "files-fail-read"},
		{name: "files-fail-write"},
		{name: "files-fail-append-bytes"},
		{name: "files-fail-delete", seeds: map[string]string{"folder/keep.txt": "x\n"}},
		{name: "files-fail-list", seeds: map[string]string{"notes.txt": "hi\n"}},
		{name: "files-fail-dir", seeds: map[string]string{"folder/keep.txt": ""}},
		{name: "stream-fail"},
		{name: "readline-eof", stdin: ""},
		{name: "console-lines-utf8", stdin: "ok\n\xff\nnever\n"},
		{name: "console-read-all-utf8", stdin: "\xff"},
		{name: "buffer-fail"},
		{name: "buffer-utf8-fail"},
		{name: "buffer-limit-fail"},
		{name: "buffer-line-plain-fail"},
		{name: "buffer-set-line-plain-fail"},
		{name: "buffer-line-plain-utf8-fail"},
		{name: "json-fail"},
		{name: "small-words-empty-from"},
		{name: "small-words-empty-to"},
		{name: "small-words-empty-old"},
		{name: "dotdot-fail"},
		{name: "env-fail-parse"},
		{name: "env-fail-missing"},
		{name: "range-step-zero"},
	}
}

// m3ExpectedStderr pins each diagnostics case's exact stderr line,
// derived from the interpreter's message on this machine.
func m3ExpectedStderr(name string) string {
	switch name {
	case "files-fail-read":
		return "runtime error: cannot open \"nope.txt\": open nope.txt: no such file or directory\n"
	case "files-fail-write", "files-fail-append-bytes":
		return "runtime error: cannot open \"missing/file.txt\" for writing: open missing/file.txt: no such file or directory\n"
	case "files-fail-delete":
		return "runtime error: cannot delete \"folder\": remove folder: directory not empty\n"
	case "files-fail-list":
		return "runtime error: cannot list \"notes.txt\": open notes.txt: not a directory\n"
	case "files-fail-dir":
		return "runtime error: cannot open \"folder\": read folder: is a directory\n"
	case "stream-fail":
		return "runtime error: cannot open \"missing.txt\": open missing.txt: no such file or directory\n"
	case "console-lines-utf8", "console-read-all-utf8":
		return "runtime error: console input is not valid UTF-8\n"
	case "readline-eof":
		return "runtime error: end of input\n"
	case "buffer-fail":
		return "runtime error: buffer index 5 is outside 0..2\n"
	case "buffer-line-plain-fail":
		// staged fail code 28
		return "runtime error: buffer index 5 is outside 0..1\n"
	case "buffer-set-line-plain-fail":
		return "runtime error: buffer index -1 is outside 0..1\n"
	case "buffer-line-plain-utf8-fail":
		return "runtime error: buffer content is not valid UTF-8\n"
	case "buffer-utf8-fail":
		// fixed fail code 26
		return "runtime error: buffer content is not valid UTF-8\n"
	case "buffer-limit-fail":
		// staged fail code 27
		return "runtime error: buffer exceeds 64 MiB limit\n"
	case "json-fail":
		return "runtime error: invalid JSON: invalid character 'x' looking for beginning of value at \"\"\n"
	case "small-words-empty-from":
		return "runtime error: text.between from text is empty\n"
	case "small-words-empty-to":
		return "runtime error: text.between to text is empty\n"
	case "small-words-empty-old":
		return "runtime error: text.replace-once old text is empty\n"
	case "dotdot-fail":
		return "runtime error: cannot check \"ok.txt/../b\": stat ok.txt/../b: not a directory\n"
	case "env-fail-parse":
		return "runtime error: line 3 of \"bad.env\" is not a KEY=VALUE assignment: \"BAD LINE\"\n"
	case "env-fail-missing":
		return "runtime error: cannot read \".env\": open .env: no such file or directory\n"
	case "range-step-zero":
		return "runtime error: range step must not be 0\n"
	}
	panic("unknown diagnostics fixture " + name)
}

// prepareM3Root builds the case's working tree: seed files under a fresh
// temp root, a stdin file, and env pairs applied to this process for the
// interpreter run. Returns the root and the stdin file path.
func prepareM3Root(t *testing.T, c m3Case) (string, string) {
	t.Helper()
	root := t.TempDir()
	for path, content := range c.seeds {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	stdinPath := filepath.Join(root, "..", "stdin.txt")
	if err := os.WriteFile(stdinPath, []byte(c.stdin), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, pair := range c.env {
		t.Setenv(pair[0], pair[1])
	}
	return root, stdinPath
}

// interpretFixture runs one fixture through the interpreter with the
// process cwd inside the case's working tree, returning stdout and the exit
// status the CLI would produce.
func interpretFixture(t *testing.T, c m3Case, root string) (string, int) {
	t.Helper()
	path := filepath.Join("testdata", c.name+".zhex")
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	defer func() { os.Chdir(previous) }()
	var interpreted bytes.Buffer
	runErr := lang.Run(path, string(source), strings.NewReader(c.stdin), &interpreted)
	return interpreted.String(), exitCode(runErr)
}

// TestDifferentialM3 runs every milestone-3 fixture under both skins
// (DESIGN-M3 §9): the browser module executes under node run.mjs with the
// virtual FS seeded from the working tree; the WASI module executes under
// wasmtime with the tree preopened at /. Both must match the interpreter's
// stdout byte for byte and its exit status.
func TestDifferentialM3(t *testing.T) {
	requireTool(t, "wasm-tools")
	for _, c := range m3DifferentialCases() {
		t.Run(c.name, func(t *testing.T) {
			// each execution gets a fresh root: the interpreter's own file
			// effects would otherwise leak into the compiled runs
			root, _ := prepareM3Root(t, c)
			wantOut, wantCode := interpretFixture(t, c, root)

			browserRoot, browserStdin := prepareM3Root(t, c)
			browser := compileFixture(t, c.name, lang.WatSkinBrowser)
			args := []string{"--root", browserRoot, "--stdin", browserStdin}
			for _, pair := range c.env {
				args = append(args, "--env", pair[0]+"="+pair[1])
			}
			out, stderr, code := runNode(t, browser, args...)
			if code != wantCode || stderr != "" || out != wantOut {
				t.Fatalf("browser skin: code=%d (want %d) stderr=%q\nstdout mismatch:\ninterpreted: %q\ncompiled:    %q", code, wantCode, stderr, wantOut, out)
			}

			wasiRoot, wasiStdin := prepareM3Root(t, c)
			wasi := compileFixture(t, c.name, lang.WatSkinWASI)
			var env []string
			for _, pair := range c.env {
				env = append(env, pair[0]+"="+pair[1])
			}
			out, stderr, code = runWasmtime(t, wasi, wasiRoot, wasiStdin, env)
			if code != wantCode || stderr != "" || out != wantOut {
				t.Fatalf("wasi skin: code=%d (want %d) stderr=%q\nstdout mismatch:\ninterpreted: %q\ncompiled:    %q", code, wantCode, stderr, wantOut, out)
			}
		})
	}
}

// TestCompiledDiagnosticsM3 pins the exact stderr of each milestone-3
// failure fixture under both skins: the staged message renders after the M1
// convention (runtime error: plus the interpreter's first line minus its
// position), stdout produced before the failure still matches, and the exit
// status is 1.
func TestCompiledDiagnosticsM3(t *testing.T) {
	requireTool(t, "wasm-tools")
	for _, c := range m3DiagnosticsCases() {
		t.Run(c.name, func(t *testing.T) {
			root, stdinPath := prepareM3Root(t, c)
			wantOut, _ := interpretFixture(t, c, root)
			wantStderr := m3ExpectedStderr(c.name)

			browser := compileFixture(t, c.name, lang.WatSkinBrowser)
			args := []string{"--root", root, "--stdin", stdinPath}
			for _, pair := range c.env {
				args = append(args, "--env", pair[0]+"="+pair[1])
			}
			out, stderr, code := runNode(t, browser, args...)
			if code != 1 || stderr != wantStderr || out != wantOut {
				t.Fatalf("browser skin: code=%d stderr=%q\nwant stderr %q\nstdout mismatch:\ninterpreted: %q\ncompiled:    %q", code, stderr, wantStderr, wantOut, out)
			}

			wasi := compileFixture(t, c.name, lang.WatSkinWASI)
			var env []string
			for _, pair := range c.env {
				env = append(env, pair[0]+"="+pair[1])
			}
			out, stderr, code = runWasmtime(t, wasi, root, stdinPath, env)
			if code != 1 || stderr != wantStderr || out != wantOut {
				t.Fatalf("wasi skin: code=%d stderr=%q\nwant stderr %q\nstdout mismatch:\ninterpreted: %q\ncompiled:    %q", code, stderr, wantStderr, wantOut, out)
			}
		})
	}
}

// The milestone-3 fence inventory (DESIGN-M3 §8/§9.11): these constructs
// fail emission with the not-available-in-build diagnostic before any tool
// runs — the fence message and milestone-neutral hint are asserted verbatim.
func TestM3Fences(t *testing.T) {
	for _, tc := range []struct{ name, source, construct string }{
		{"free-space", "let free = file.free-space(\".\") try\nprint(int.to-string(free))\n", "file.free-space"},
		{"file-modified", "let when = file.modified(\".\") try\nprint(instant.to-string(when))\n", "file.modified"},
		{"err-write", "console.err-write(\"x\")\n", "console.err-write"},
		{"file-sync", "file.sync(\"state.json\") try\nprint(\"ok\")\n", "file.sync"},
		{"file-set-mode", "file.set-mode(\"x\", 0o600) try\nprint(\"ok\")\n", "file.set-mode"},
		{"file-write-private", "file.write-private(\"c\", \"x\") try\nprint(\"ok\")\n", "file.write-private"},
		{"file-make-folder-private", "file.make-folder-private(\"x\") try\nprint(\"ok\")\n", "file.make-folder-private"},
		{"file-make-temp-folder", "let folder = file.make-temp-folder(\"p-\") try\nprint(\"ok\")\n", "file.make-temp-folder"},
		{"file-lock", "let l = file.lock(\"x\") try\nprint(\"ok\")\n", "file.lock"},
		{"file-lock-partial", "let grab = file.lock _\nlet l = grab(\"x\") try\nprint(\"ok\")\n", "file.lock"},
		{"file-set-mode-partial", "let chmod = file.set-mode(_, 0o600)\nchmod(\"x\") try\nprint(\"ok\")\n", "file.set-mode"},
		{"file-unlock", "word release(l: Lock) -> Unit\n    file.unlock(l)\nprint(\"ok\")\n", "file.unlock"},
		{"terminal-stdin-is-tty", "print(terminal.stdin-is-tty())\n", "terminal.stdin-is-tty"},
		{"terminal-enter-raw", "let a = terminal.enter-raw() try\nprint(\"x\")\n", "terminal.enter-raw"},
		{"terminal-leave-raw", "terminal.leave-raw()\n", "terminal.leave-raw"},
		{"terminal-read-key", "let k = terminal.read-key() try\nprint(\"x\")\n", "terminal.read-key"},
		{"terminal-size", "let s = terminal.size() try\nprint(s.cols)\n", "terminal.size"},
		// xml-decode unfenced in M4 (DESIGN-M4 2) — B1's sanctioned touch
		{"date-new", "let d = date.new(2026, 1, 15)\nprint(date.to-string(d))\n", "date.new"},
		{"console-arg", "let first = console.arg(0) try\nprint(first)\n", "console.arg"},
		// duration.sleep needs a timer and cancellation (#334): fenced in
		// both skins, while the millisecond words compile
		{"duration-sleep", "duration.sleep(duration.new(0)) try\n", "duration.sleep"},
		{"duration-sleep-partial", "let nap = duration.sleep _\nnap(duration.new(0)) try\n", "duration.sleep"},
		// #335 byte reads stay fenced on browser/WASI (no wasm host subset yet);
		// each source typechecks and reaches its own fence. read-chunk sits in
		// a word over a File parameter, so no opener fences before it.
		{"file-read-bytes", "let b = file.read-bytes(\"x\") try\nprint(b)\n", "file.read-bytes"},
		{"file-read-bytes-explicit", "let b = file.read-bytes(\"x\", 4) try\nprint(b)\n", "file.read-bytes"},
		{"file-read-lossy", "let t = file.read-lossy(\"x\") try\nprint(t)\n", "file.read-lossy"},
		{"file-open-bytes", "let f = file.open-bytes(\"x\") try\nfile.close(f)\n", "file.open-bytes"},
		{"file-read-chunk", "word take(f: File)\n    let c = file.read-chunk(f) try\n    print(\"done\")\n\ntake(file.open(\"x\") try) try\n", "file.read-chunk"},
		{"file-read-chunk-explicit", "word take(f: File)\n    let c = file.read-chunk(f, 4) try\n    print(\"done\")\n\ntake(file.open(\"x\") try) try\n", "file.read-chunk"},
		// the net HTTP client seam (#331): no networking path in compiled wasm
		{"net-fetch", "let empty: Map<String, List<String>> = {}\nlet r = net.fetch(\"GET\", \"http://127.0.0.1:1/x\", empty, bytes.empty()) try\nprint(\"x\")\n", "net.fetch"},
		{"net-status", "word f(r: NetResponse) -> Int\n    net.status(r)\nprint(\"x\")\n", "NetResponse"},
		{"net-stream-type", "word f(s: NetStream) -> Bool\n    true\nprint(\"x\")\n", "NetStream"},

		// the #332 streaming readers fence by name through their partials;
		// a word over a NetStream parameter fences at the parameter type
		{"net-read-line", "let take = net.read-line _\nprint(\"x\")\n", "net.read-line"},
		{"net-read-chunk", "let take = net.read-chunk _\nprint(\"x\")\n", "net.read-chunk"},
		{"net-used", "let flag = net.used _\nprint(\"x\")\n", "net.used"},
		{"net-close", "let closer = net.close _\nprint(\"x\")\n", "net.close"},
		// #341: the net server seam fences by name; no wasm sockets
		{"net-listen", "let l = net.listen(\"127.0.0.1\", 0) try\nprint(\"ok\")\n", "net.listen"},
		{"net-accept-partial", "let wait = net.accept _\n", "net.accept"},
		{"net-close-listener", "word stop(l: NetListener) -> Unit\n    net.close-listener(l)\nprint(\"ok\")\n", "net.close-listener"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := Compile(tc.name+".zhex", tc.source, filepath.Join(t.TempDir(), "out.wasm"), nil, lang.WatSkinBrowser)
			if err == nil || !strings.Contains(err.Error(), tc.construct+" is not available in this build") {
				t.Fatalf("fence %s: got %v", tc.construct, err)
			}
			if !strings.Contains(err.Error(), "this construct is not compiled by zhex compile yet; run it with zhex run instead") {
				t.Fatalf("fence %s: hint missing in %v", tc.construct, err)
			}
		})
	}
}

// TestJSONRPCWasmCompiles pins #534: std/jsonrpc parsing compiles now that
// list.contains is available alongside map.keys. A mistyped variant still
// fails during type checking before compilation.
func TestJSONRPCWasmCompiles(t *testing.T) {
	t.Parallel()
	source := "use std/jsonrpc\n" + `let m = jsonrpc.parse("[]") catch problem
    print(error.code(problem))
    jsonrpc.Message.Notification(jsonrpc.Notification("#err", Option.None))
print("done")
`
	mistyped := "use std/jsonrpc\nlet m = jsonrpc.parse(2) catch problem\n    print(\"x\")\nprint(\"done\")\n"
	for _, skin := range []lang.WatSkin{lang.WatSkinBrowser, lang.WatSkinWASI} {
		err := Compile("jsonrpc-fence.zhex", mistyped, filepath.Join(t.TempDir(), "out.wasm"), nil, skin)
		if err == nil || !strings.Contains(err.Error(), "requires type String, found Int") {
			t.Fatalf("mistyped program must fail type checking, not the fence; got %v", err)
		}
		requireTool(t, "wasm-tools") // the rest assembles a module
		if err = Compile("jsonrpc.zhex", source, filepath.Join(t.TempDir(), "out.wasm"), nil, skin); err != nil {
			t.Fatalf("std/jsonrpc parser should compile: %v", err)
		}
	}
}

// TestHTTPWasmFence pins std/http's compiled-wasm ruling (#343): programs
// reaching Body.Stream fence at NetStream, while pure Headers programs now
// compile. The program typechecks first: a deliberately mistyped variant
// fails with a type error, not a fence.
func TestHTTPWasmFence(t *testing.T) {
	t.Parallel()
	source := "use std/http\n" + `let m = http.body-read-line(http.body-from-text("x")) catch problem
    print(error.code(problem))
    Option.None
print("done")
`
	mistyped := "use std/http\nlet m = http.body-read-line(2) catch problem\n    print(\"x\")\n    Option.None\nprint(\"done\")\n"
	pure := "use std/http\n" + `let h = http.header-append(http.header-set(http.headers-new(), "Set-Cookie", "a=1"), "set-cookie", "b=2")
print(text.join(http.header-names(h), ","))
`
	for _, skin := range []lang.WatSkin{lang.WatSkinBrowser, lang.WatSkinWASI} {
		err := Compile("http-fence.zhex", mistyped, filepath.Join(t.TempDir(), "out.wasm"), nil, skin)
		if err == nil || !strings.Contains(err.Error(), "requires type std/http.Body, found Int") {
			t.Fatalf("mistyped program must fail type checking, not the fence; got %v", err)
		}
		err = Compile("http-fenced.zhex", source, filepath.Join(t.TempDir(), "out.wasm"), nil, skin)
		if err == nil || !strings.Contains(err.Error(), "NetStream is not available in this build") {
			t.Fatalf("fenced program must name NetStream: %v", err)
		}
		if !strings.Contains(err.Error(), "this construct is not compiled by zhex compile yet; run it with zhex run instead") {
			t.Fatalf("fence hint missing: %v", err)
		}
		requireTool(t, "wasm-tools") // the rest assembles a module
		err = Compile("http-pure.zhex", pure, filepath.Join(t.TempDir(), "out.wasm"), nil, skin)
		if err != nil {
			t.Fatalf("headers-only program should compile after map.keys support: %v", err)
		}
	}
}

// TestSSEWasm pins std/sse's compiled-wasm ruling (#344): the pure codec,
// sse.format and sse.parse, compiles and matches the interpreter in both
// skins (byte order mark, NUL id, and repairs included), while sse.next
// reaches the Body stream and fences on NetStream.
func TestSSEWasm(t *testing.T) {
	t.Parallel()
	wasmInlineParity(t, "sse-codec", `use std/sse
let nul = bytes.to-utf8-lossy(bytes.from-list([0]) catch bytes.empty())
let mark = bytes.to-utf8-lossy(bytes.from-list([239, 187, 191]) catch bytes.empty())
let frame = sse.format(sse.Event("add", "a\r\nb\rc", "7"))
console.write(frame)
console.write(sse.format(sse.Event("mess\nage", "", nul)))
let lines = [mark + ": hi", "data: x\r", "id: 1" + nul, "", "event: e", "data", "data:  é"]
for ev in sse.parse(list.concat([lines, text.split(frame, "\n")]))
    print(ev.event + "|" + ev.data + "|" + ev.id)
`)
	source := "use std/http\nuse std/sse\n" + `let m = sse.next(http.body-from-text("x")) catch problem
    print(error.code(problem))
    Option.None
print("done")
`
	for _, skin := range []lang.WatSkin{lang.WatSkinBrowser, lang.WatSkinWASI} {
		err := Compile("sse-fence.zhex", source, filepath.Join(t.TempDir(), "out.wasm"), nil, skin)
		if err == nil || !strings.Contains(err.Error(), "NetStream is not available in this build") {
			t.Fatalf("sse.next must fence at NetStream: %v", err)
		}
	}
}

// TestOAuthWasmFence pins std/oauth's remaining compiled-wasm blockers:
// pure helpers reach encoding.base64url-encode, while refresh reaches the
// std/http NetStream type. Both programs typecheck first.
func TestOAuthWasmFence(t *testing.T) {
	t.Parallel()
	source := "use std/oauth\nprint(oauth.code-challenge(\"v\"))\nlet p = oauth.jwt-payload(\"a.b.c\") catch problem\n    Json.Null\n"
	login := "use std/oauth\nlet t = oauth.refresh(oauth.Provider(\"https://a.example\", \"https://a.example\", \"c\"), \"r\") catch problem\n    oauth.OAuthTokens(\"\")\nprint(t.access-token)\n"
	for _, skin := range []lang.WatSkin{lang.WatSkinBrowser, lang.WatSkinWASI} {
		for _, tc := range []struct {
			program string
			blocked string
		}{{source, "encoding.base64url-encode"}, {login, "NetStream"}} {
			err := Compile("oauth-fenced.zhex", tc.program, filepath.Join(t.TempDir(), "out.wasm"), nil, skin)
			if err == nil || !strings.Contains(err.Error(), tc.blocked+" is not available in this build") {
				t.Fatalf("std/oauth must fence at %s: %v", tc.blocked, err)
			}
		}
	}
}

// Runtime diagnostics in the artifact print the pinned §6a strings without
// positions; stdout produced before the failure still matches the
// interpreter byte for byte. The milestone-2 rows add the staged-message
// codes 12 and 15 (DESIGN-M2 §2c, §7).
// TestCompiledIntWidthFence pins the #167 fence: compiled wasm carries
// Ints at the signed 64-bit width while the interpreter computes 128-bit,
// so a product the interpreter prints traps as integer overflow in the
// compiled build. Wide literals refuse at emission (TestWatFences in
// internal/lang); this is the runtime half of the same fence.
func TestCompiledIntWidthFence(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	source := "print(3037000500 * 3037000500)\n"
	var interpreted bytes.Buffer
	if err := lang.Run("fence.zhex", source, strings.NewReader(""), &interpreted); err != nil || interpreted.String() != "9223372037000250000\n" {
		t.Fatalf("interpreter run: %q %v; want the 128-bit product", interpreted.String(), err)
	}
	outPath := filepath.Join(t.TempDir(), "fence.wasm")
	if err := Compile("fence.zhex", source, outPath, nil, lang.WatSkinBrowser); err != nil {
		t.Fatalf("compile: %v", err)
	}
	out, stderr, code := runNode(t, outPath)
	if code != 1 || out != "" || stderr != "runtime error: integer overflow\n" {
		t.Fatalf("compiled run: code=%d stdout=%q stderr=%q; want the build's 64-bit overflow fence", code, out, stderr)
	}
}

// TestCompiledIntShiftBoundaries pins the #231 width rulings on the 64-bit
// build: a count of 64 or more fails int-shift-width even for a zero value
// (the interpreter, at full width, succeeds — these are compiled-only
// assertions like the width fence above), and a shift-left whose
// mathematical result leaves the signed 64-bit range fails the shared
// integer-overflow code.
func TestCompiledIntShiftBoundaries(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	for _, tc := range []struct {
		name   string
		source string
		stderr string
	}{
		{"width fence holds for zero", "print(int.shift-left(0, 64))\n", "runtime error: shift count of 64 or more exceeds this build's 64-bit Int width\n"},
		{"width fence on the right shift", "print(int.shift-right(-1, 100))\n", "runtime error: shift count of 64 or more exceeds this build's 64-bit Int width\n"},
		{"a literal count of one hundred compiles", "let n = 100\nprint(int.shift-right(8, n))\n", "runtime error: shift count of 64 or more exceeds this build's 64-bit Int width\n"},
		{"shift-left overflow at the 64-bit edge", "print(int.shift-left(1, 63))\n", "runtime error: integer overflow\n"},
		{"shift-left overflow inside the width", "print(int.shift-left(4611686018427387904, 2))\n", "runtime error: integer overflow\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			outPath := filepath.Join(t.TempDir(), "shift.wasm")
			if err := Compile("shift.zhex", tc.source, outPath, nil, lang.WatSkinBrowser); err != nil {
				t.Fatalf("compile: %v", err)
			}
			out, stderr, code := runNode(t, outPath)
			if code != 1 || out != "" || stderr != tc.stderr {
				t.Fatalf("code=%d stdout=%q stderr=%q; want code 1 and %q", code, out, stderr, tc.stderr)
			}
		})
	}
}

// TestDifferentialIntModFloorSkins runs the int.mod-floor success and
// zero-modulus failure fixtures under both WebAssembly skins, agreeing with
// the interpreter byte for byte on stdout and exit status and pinning the
// compiled runtime error line.
func TestDifferentialIntModFloorSkins(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	for _, tc := range []struct {
		name   string
		stderr string
	}{
		{name: "int-mod-floor"},
		{name: "int-mod-floor-fail", stderr: "runtime error: int.mod-floor modulus is zero\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join("testdata", tc.name+".zhex")
			source, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var interpreted bytes.Buffer
			runErr := lang.Run(path, string(source), strings.NewReader(""), &interpreted)
			wantOut, wantCode := interpreted.String(), exitCode(runErr)
			if wantCode != 0 && tc.stderr == "" {
				t.Fatalf("interpreter failed unexpectedly: %v", runErr)
			}

			dir := t.TempDir()
			stdinPath := filepath.Join(dir, "stdin.txt")
			if err := os.WriteFile(stdinPath, nil, 0o600); err != nil {
				t.Fatal(err)
			}

			browser := filepath.Join(dir, "browser.wasm")
			if err := Compile(path, string(source), browser, nil, lang.WatSkinBrowser); err != nil {
				t.Fatalf("compile browser skin: %v", err)
			}
			out, stderr, code := runNode(t, browser, "--stdin", stdinPath)
			if out != wantOut || code != wantCode || stderr != tc.stderr {
				t.Fatalf("browser skin: code=%d (want %d) stderr=%q (want %q)\ninterpreted: %q\ncompiled:    %q", code, wantCode, stderr, tc.stderr, wantOut, out)
			}

			wasi := filepath.Join(dir, "wasi.wasm")
			if err := Compile(path, string(source), wasi, nil, lang.WatSkinWASI); err != nil {
				t.Fatalf("compile wasi skin: %v", err)
			}
			out, stderr, code = runWasmtime(t, wasi, t.TempDir(), stdinPath, nil)
			if out != wantOut || code != wantCode || stderr != tc.stderr {
				t.Fatalf("wasi skin: code=%d (want %d) stderr=%q (want %q)\ninterpreted: %q\ncompiled:    %q", code, wantCode, stderr, tc.stderr, wantOut, out)
			}
		})
	}
}

// TestWasmDurationMilliseconds pins #334 on the compiled targets: the
// millisecond words are in the subset under both skins (the extended
// duration fixture runs differentially in TestDifferentialM3), the sleep
// fence is emitter-side so it holds for WASI too, and the fixed
// temporal-range text of fail code 25 renders identically under the browser
// runner and the WASI skin.
func TestWasmDurationMilliseconds(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	for _, skin := range []lang.WatSkin{lang.WatSkinBrowser, lang.WatSkinWASI} {
		if err := Compile("sleep.zhex", "duration.sleep(duration.from-milliseconds(1)) try\n", filepath.Join(t.TempDir(), "sleep.wasm"), nil, skin); err == nil || !strings.Contains(err.Error(), "duration.sleep is not available in this build") {
			t.Fatalf("skin %v: duration.sleep fence = %v", skin, err)
		}
		if err := Compile("sleep.zhex", "let nap = duration.sleep _\n", filepath.Join(t.TempDir(), "sleep.wasm"), nil, skin); err == nil || !strings.Contains(err.Error(), "duration.sleep is not available in this build") {
			t.Fatalf("skin %v: duration.sleep partial fence = %v", skin, err)
		}
	}
	sourceBytes, err := os.ReadFile(filepath.Join("testdata", "duration-ms-fail.zhex"))
	if err != nil {
		t.Fatal(err)
	}
	var interpreted bytes.Buffer
	_ = lang.Run(filepath.Join("testdata", "duration-ms-fail.zhex"), string(sourceBytes), strings.NewReader(""), &interpreted)
	if interpreted.String() != "before\n" {
		t.Fatalf("interpreter output before the failure = %q", interpreted.String())
	}
	wasmPath := compileFixture(t, "duration-ms-fail", lang.WatSkinBrowser)
	out, stderr, code := runNode(t, wasmPath)
	if code != 1 || stderr != "runtime error: duration is outside the supported range\n" || out != "before\n" {
		t.Fatalf("browser skin: code=%d stdout=%q stderr=%q", code, out, stderr)
	}
	if requireToolOK("wasmtime") {
		root := t.TempDir()
		wasiPath := compileFixture(t, "duration-ms-fail", lang.WatSkinWASI)
		out, stderr, code = runWasmtime(t, wasiPath, root, "", nil)
		if code != 1 || stderr != "runtime error: duration is outside the supported range\n" || out != "before\n" {
			t.Fatalf("wasi skin: code=%d stdout=%q stderr=%q", code, out, stderr)
		}
	}
}

// requireToolOK reports whether tool is on PATH, without skipping.
func requireToolOK(tool string) bool {
	_, err := exec.LookPath(tool)
	return err == nil
}

func TestCompiledDiagnostics(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	for _, tc := range []struct{ name, stderr string }{
		{"overflow", "runtime error: integer overflow\n"},
		{"depth", "runtime error: word call depth limit of 256 exceeded\n"},
		{"text-to-int-fail", "runtime error: \"x\" is not a signed 64-bit decimal integer\n"},
		{"maps-iterate-fail", "runtime error: collection is being iterated\n"},
		{"array-select-rank", "runtime error: array.select requires a rank-2 array, found rank 3\n"},
		{"list-ends-fail", "runtime error: list index is out of range\n"},
		{"int-shifts-fail", "runtime error: shift count is negative\n"},
		{"int-mod-floor-fail", "runtime error: int.mod-floor modulus is zero\n"},
		{"duration-ms-fail", "runtime error: duration is outside the supported range\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wasmPath := compileFixture(t, tc.name, lang.WatSkinBrowser)
			source, err := os.ReadFile(filepath.Join("testdata", tc.name+".zhex"))
			if err != nil {
				t.Fatal(err)
			}
			var interpreted bytes.Buffer
			_ = lang.Run(filepath.Join("testdata", tc.name+".zhex"), string(source), strings.NewReader(""), &interpreted) // failure is expected
			out, stderr, code := runNode(t, wasmPath)
			if code != 1 || stderr != tc.stderr {
				t.Fatalf("code=%d stderr=%q, want code 1 and %q", code, stderr, tc.stderr)
			}
			if out != interpreted.String() {
				t.Fatalf("stdout before failure mismatch:\ninterpreted: %q\ncompiled:    %q", interpreted.String(), out)
			}
		})
	}
}

// Failing parse or validation must not clobber or delete a pre-existing
// output artifact at outPath.
func TestAssemblePreservesExistingOutputOnFailure(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	outPath := filepath.Join(t.TempDir(), "existing.wasm")
	const sentinel = "keep-me"
	if err := os.WriteFile(outPath, []byte(sentinel), 0o644); err != nil {
		t.Fatal(err)
	}
	// Valid WAT syntax that fails Wasm type validation (returns i64 from i32 func).
	invalidWat := `(module (func (result i32) (i64.const 1)))`
	if err := assemble(invalidWat, outPath); err == nil {
		t.Fatal("assemble of invalid WAT succeeded")
	}
	got, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("existing output disappeared after failed assemble: %v", err)
	}
	if string(got) != sentinel {
		t.Fatalf("existing output overwritten: got %q, want %q", got, sentinel)
	}
}
