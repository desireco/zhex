package lang

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestWatNamesM8PinnedNames pins the M8 shared surface on tool-less CI:
// the byte-backed Buffer struct, every helper name, the JSON vector's
// rename, and the two new fail codes across the prelude, the WASI table,
// and both browser runners.
func TestWatNamesM8PinnedNames(t *testing.T) {
	for _, want := range []string{
		"(type " + watTypeBuffer + " (struct (field $data (mut (ref " + watTypeBytes + ")))",
		"(func " + watBufferNew + " (result (ref " + watTypeBuffer + "))",
		"(func " + watBufferAddLine + " ",
		"(func " + watBufferLineCount + " ",
		"(func " + watBufferLine + " ",
		"(func " + watBufferSetLine + " ",
		"(func " + watBufferToText + " ",
		"(func " + watBufferAppend + " ",
		"(func " + watBufferAppendBytes + " ",
		"(func " + watBufferClear + " ",
		"(func " + watBufferByteLength + " ",
		"(func " + watBufferToBytes + " ",
		"(func " + watBufferToTextLossy + " ",
		"(func " + watBufferReserve + " ",
		"(call $zhex_fail (i32.const " + strconv.Itoa(watFailBufferUTF8) + "))",
		"call $zhex_fail_msg (i32.const " + strconv.Itoa(watFailBufferLimit) + ")",
	} {
		if !strings.Contains(watPreludeM8(), want) {
			t.Errorf("M8 prelude is missing pinned text: %q", want)
		}
	}
	if watFailBufferUTF8 != 26 || watFailBufferLimit != 27 {
		t.Fatalf("M8 fail codes renumbered: %d %d", watFailBufferUTF8, watFailBufferLimit)
	}
	if strings.Count(watPreludeM8(), "call $zhex_fail_msg (i32.const 27)") != 3 {
		t.Errorf("append, append-bytes, and add-line each stage the cap once; found %d", strings.Count(watPreludeM8(), "call $zhex_fail_msg (i32.const 27)"))
	}
	// the JSON vector no longer borrows the user Buffer's name
	if strings.Contains(watPreludeM3(), "$zhex_buffer") || strings.Contains(watPreludeM3(), "$zhex_buffer_push") {
		t.Error("M3 still spells the user Buffer's type or push helper")
	}
	for _, want := range []string{"(type $zhex_refvec ", "(func $zhex_refvec_new ", "(func $zhex_refvec_push ", "call $zhex_refvec_push"} {
		if !strings.Contains(watPreludeM3(), want) {
			t.Errorf("M3 prelude missing the renamed JSON vector text %q", want)
		}
	}
	// the fixed code 26 reads the same text in the WASI table and both runners
	if watWasiFailTextsMap[watFailBufferUTF8] != "buffer content is not valid UTF-8" {
		t.Errorf("WASI fail text %d = %q", watFailBufferUTF8, watWasiFailTextsMap[watFailBufferUTF8])
	}
	if _, staged := watWasiFailTextsMap[watFailBufferLimit]; staged {
		t.Errorf("staged code %d must stay out of the WASI fixed table", watFailBufferLimit)
	}
	for _, path := range []string{filepath.Join("..", "wasm", "testdata", "run.mjs"), filepath.Join("..", "..", "site", "src", "scripts", "zhex-run.mjs")} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		js := string(raw)
		if !strings.Contains(js, `26: "buffer content is not valid UTF-8"`) {
			t.Errorf("%s missing fixed fail code 26 text", path)
		}
		at := strings.Index(js, "stagedFailCodes = new Set([")
		if at < 0 {
			t.Fatalf("%s no longer declares stagedFailCodes", path)
		}
		set := js[at : at+strings.Index(js[at:], "])")]
		if !regexp.MustCompile(`\b27\b`).MatchString(set) {
			t.Errorf("%s stagedFailCodes missing 27: %s", path, set)
		}
		if regexp.MustCompile(`\b26\b`).MatchString(set) {
			t.Errorf("%s stagedFailCodes must not hold the fixed code 26: %s", path, set)
		}
	}
	// the emitter threads every word and every word is thunkable but new
	for _, name := range []string{"buffer.add-line", "buffer.append", "buffer.append-bytes", "buffer.clear", "buffer.line-count", "buffer.line", "buffer.set-line", "buffer.to-text", "buffer.to-bytes", "buffer.to-text-lossy", "buffer.byte-length"} {
		if !watThunkableBuiltin(name) || !watDeferableBuiltin(name) {
			t.Errorf("%s must be thunkable and deferable", name)
		}
	}
	if watThunkableBuiltin("buffer.new") {
		t.Error("buffer.new takes no arguments and is not a partial")
	}
	// emit order: M8 follows M7, whose $zhex_bytes type it references
	order := strings.Index(watPreludeM8(), "(type "+watTypeBuffer+" (struct (field $data (mut (ref "+watTypeBytes+"))")
	if order < 0 {
		t.Fatal("M8 type missing")
	}
}

// TestWatPreludeM8 assembles the production shape (browser and WASI) and
// Node-drives the M8 helpers: the add-line join contract, the empty-line
// marker, add-line after append("a\n"), the \n-delimited count, binary
// appends and the to-bytes snapshot, byte-length, clear, strict and lossy
// pinned vectors, line/set-line range and UTF-8 failures with details,
// the cap trap and the set-line cap Result, and 100k-chunk linear growth.
func TestWatPreludeM8(t *testing.T) {
	wasmTools, err := exec.LookPath("wasm-tools")
	if err != nil {
		t.Skipf("wasm-tools not installed: %v", err)
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skipf("node not installed: %v", err)
	}
	dir := t.TempDir()
	prelude := watPrelude + watPreludeM2() + watPreludeM3() + watPreludeM4() + watPreludeDefer + watPreludeM7() + watPreludeM8()
	wat := "(module\n" + watHostImports(WatSkinBrowser) +
		watStripSeamDefs(prelude) +
		watHostFuncs(WatSkinBrowser) + watPreludeM8TestExports + "\n)\n"
	wasiWat := "(module\n" + watHostImports(WatSkinWASI) +
		watStripSeamDefs(prelude) +
		watHostFuncs(WatSkinWASI) + "(func $zhex_main)\n)\n"
	for name, text := range map[string]string{"m8-browser.wat": wat, "m8-wasi.wat": wasiWat} {
		watPath := filepath.Join(dir, name)
		if err := os.WriteFile(watPath, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		wasmPath := strings.TrimSuffix(watPath, ".wat") + ".wasm"
		if out, err := exec.Command(wasmTools, "parse", watPath, "-o", wasmPath).CombinedOutput(); err != nil {
			t.Fatalf("wasm-tools parse %s: %v\n%s", name, err, out)
		}
		if out, err := exec.Command(wasmTools, "validate", wasmPath).CombinedOutput(); err != nil {
			t.Fatalf("wasm-tools validate %s: %v\n%s", name, err, out)
		}
	}
	wasmPath := filepath.Join(dir, "m8-browser.wasm")
	mjsPath := filepath.Join(dir, "run.mjs")
	if err := os.WriteFile(mjsPath, []byte(watPreludeM8Runner), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, mjsPath, wasmPath).CombinedOutput()
	if err != nil {
		t.Fatalf("node runner failed: %v\n%s", err, out)
	}
	var report struct {
		Total  int              `json:"total"`
		Failed []map[string]any `json:"failed"`
	}
	if err := json.Unmarshal(out, &report); err != nil {
		t.Fatalf("runner output is not the JSON report: %v\n%s", err, out)
	}
	if report.Total < 11 {
		t.Errorf("runner executed only %d cases; the suite shrank", report.Total)
	}
	for _, f := range report.Failed {
		t.Errorf("case %v failed: %v", f["name"], f["error"])
	}
}

// watPreludeM8TestExports wraps the M8 helpers in exported functions with
// plain numeric signatures; strings and bytes enter from linear memory
// (offset 0), outputs stage at 4096, and Buffers round-trip as opaque
// references.
const watPreludeM8TestExports = `
(export "memory" (memory $zhex_mem))
(export "zhex_last_error" (func $zhex_last_error))

(func $t_in (param $off i32) (param $len i32) (result (ref $zhex_string))
  (call $zhex_bytes_to_string (local.get $off) (local.get $len)))

(func $t_raw (param $off i32) (param $len i32) (result (ref $zhex_bytes))
  (local $i i32) (local $r (ref null $zhex_bytes))
  (local.set $r (array.new_default $zhex_bytes (local.get $len)))
  (block $done
    (loop $copy
      (br_if $done (i32.ge_u (local.get $i) (local.get $len)))
      (array.set $zhex_bytes (ref.as_non_null (local.get $r)) (local.get $i)
        (i32.load8_u (i32.add (local.get $off) (local.get $i))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $copy)))
  (ref.as_non_null (local.get $r)))

(func (export "t_new") (result (ref $zhex_buffer)) (call $zhex_buffer_new))
(func (export "t_add") (param $b (ref $zhex_buffer)) (param $off i32) (param $len i32) (result (ref $zhex_buffer))
  (call $zhex_buffer_add_line (local.get $b) (call $t_in (local.get $off) (local.get $len))))
(func (export "t_append") (param $b (ref $zhex_buffer)) (param $off i32) (param $len i32) (result (ref $zhex_buffer))
  (call $zhex_buffer_append (local.get $b) (call $t_in (local.get $off) (local.get $len))))
(func (export "t_append_bytes") (param $b (ref $zhex_buffer)) (param $off i32) (param $len i32) (result (ref $zhex_buffer))
  (call $zhex_buffer_append_bytes (local.get $b) (call $t_raw (local.get $off) (local.get $len))))
(func (export "t_clear") (param $b (ref $zhex_buffer)) (result (ref $zhex_buffer))
  (call $zhex_buffer_clear (local.get $b)))
(func (export "t_byte_length") (param $b (ref $zhex_buffer)) (result i32)
  (struct.get $zhex_buffer $len (local.get $b)))
(func (export "t_capacity") (param $b (ref $zhex_buffer)) (result i32)
  (array.len (struct.get $zhex_buffer $data (local.get $b))))
(func (export "t_line_count") (param $b (ref $zhex_buffer)) (result i32)
  (call $zhex_buffer_line_count_raw (local.get $b)))
(func (export "t_checked_line_count") (param $b (ref $zhex_buffer)) (result i32)
  (i32.wrap_i64 (call $zhex_buffer_line_count (local.get $b))))
(func (export "t_to_text") (param $b (ref $zhex_buffer)) (result i32)
  (local $r (ref $zhex_result)) (local $n i32)
  (local.set $r (call $zhex_buffer_to_text (local.get $b)))
  (if (struct.get $zhex_result $tag (local.get $r))
    (then
      (local.set $n (call $zhex_stage_utf8_at
        (ref.as_non_null
          (struct.get $zhex_err $message
            (ref.cast (ref $zhex_err) (struct.get $zhex_result $payload (local.get $r)))))
        (i32.const 4096)))
      (return (i32.sub (i32.const 0) (local.get $n)))))
  (call $zhex_stage_utf8_at
    (ref.cast (ref $zhex_string) (struct.get $zhex_result $payload (local.get $r)))
    (i32.const 4096)))
(func (export "t_to_text_lossy") (param $b (ref $zhex_buffer)) (result i32)
  (call $zhex_stage_utf8_at (call $zhex_buffer_to_text_lossy (local.get $b)) (i32.const 4096)))
(func (export "t_to_bytes") (param $b (ref $zhex_buffer)) (result i32)
  (call $zhex_stage_bytes_at (call $zhex_buffer_to_bytes (local.get $b)) (i32.const 4096)))
(func (export "t_line_tag") (param $b (ref $zhex_buffer)) (param $i i64) (result i32)
  (struct.get $zhex_result $tag (call $zhex_buffer_line (local.get $b) (local.get $i))))
(func (export "t_line_val") (param $b (ref $zhex_buffer)) (param $i i64) (result i32)
  (call $zhex_stage_utf8_at
    (ref.cast (ref $zhex_string)
      (struct.get $zhex_result $payload (call $zhex_buffer_line (local.get $b) (local.get $i))))
    (i32.const 4096)))
(func (export "t_line_msg") (param $b (ref $zhex_buffer)) (param $i i64) (result i32)
  (call $zhex_stage_utf8_at
    (ref.as_non_null
      (struct.get $zhex_err $message
        (ref.cast (ref $zhex_err)
          (struct.get $zhex_result $payload (call $zhex_buffer_line (local.get $b) (local.get $i))))))
    (i32.const 4096)))
(func (export "t_line_detail") (param $b (ref $zhex_buffer)) (param $i i64) (param $off i32) (param $len i32) (result i32)
  (call $zhex_stage_utf8_at
    (call $zhex_error_detail
      (struct.get $zhex_result $payload (call $zhex_buffer_line (local.get $b) (local.get $i)))
      (call $t_in (local.get $off) (local.get $len)))
    (i32.const 4096)))
(func (export "t_set_tag") (param $b (ref $zhex_buffer)) (param $i i64) (param $off i32) (param $len i32) (result i32)
  (struct.get $zhex_result $tag
    (call $zhex_buffer_set_line (local.get $b) (local.get $i) (call $t_in (local.get $off) (local.get $len)))))
(func (export "t_set_msg") (param $b (ref $zhex_buffer)) (param $i i64) (param $off i32) (param $len i32) (result i32)
  (call $zhex_stage_utf8_at
    (ref.as_non_null
      (struct.get $zhex_err $message
        (ref.cast (ref $zhex_err)
          (struct.get $zhex_result $payload
            (call $zhex_buffer_set_line (local.get $b) (local.get $i) (call $t_in (local.get $off) (local.get $len)))))))
    (i32.const 4096)))
(func (export "t_reserve") (param $b (ref $zhex_buffer)) (param $need i32) (result i32)
  (call $zhex_buffer_reserve (local.get $b) (local.get $need)))
(func (export "t_grow") (param $n i32) (param $len i32) (result i32)
  (local $b (ref $zhex_buffer)) (local $i i32) (local $chunk (ref $zhex_bytes))
  (local.set $b (call $zhex_buffer_new))
  (local.set $chunk (call $t_raw (i32.const 0) (local.get $len)))
  (block $done
    (loop $append
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (drop (call $zhex_buffer_append_bytes (local.get $b) (local.get $chunk)))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $append)))
  (struct.get $zhex_buffer $len (local.get $b)))
`

// watPreludeM8Runner drives the M8 exports under Node and prints a JSON
// report ({total, failed}); a nonzero exit means at least one case failed.
const watPreludeM8Runner = `
import { readFileSync } from 'node:fs';
const bytes = readFileSync(process.argv[2]);
const mod = new WebAssembly.Module(bytes);
let exports = null;
const enc = new TextEncoder();
const dec = new TextDecoder();
const fffd = '\ufffd';
function fresh() {
  exports = new WebAssembly.Instance(mod, { env: {
    print() {}, stdin_read: () => 0, fs_read_file: () => 44, fs_write_file: () => 0,
    fs_open_read: () => -44, fs_read_line: () => 0, fs_close: () => 0, fs_stat: () => 44,
    fs_list: () => -44, fs_make_folder: () => 28, fs_delete: () => -44,
    fs_delete_tree: () => -44, fs_move: () => -44, env_get: () => 0, env_environ: () => 0,
  } }).exports;
}
const cases = [];
const t = (name, fn) => cases.push({ name, fn });
const eq = (got, want, what) => { if (Array.isArray(got) || Array.isArray(want)) { if (JSON.stringify(got) !== JSON.stringify(want)) throw new Error(what + ': got ' + JSON.stringify(got) + ', want ' + JSON.stringify(want)); return; } if (got !== want) throw new Error(what + ': got ' + JSON.stringify(got) + ', want ' + JSON.stringify(want)); };
const ensure = (end) => { while (exports.memory.buffer.byteLength < end) exports.memory.grow(1); };
const put = (arr, off = 0) => { ensure(off + arr.length); new Uint8Array(exports.memory.buffer).set(arr, off); return arr.length; };
const putStr = (s) => put(enc.encode(s));
const out = (len) => dec.decode(new Uint8Array(exports.memory.buffer, 4096, len));
const outBytes = (len) => Array.from(new Uint8Array(exports.memory.buffer, 4096, len));
const add = (b, s) => { const n = putStr(s); return exports.t_add(b, 0, n); };
const append = (b, s) => { const n = putStr(s); return exports.t_append(b, 0, n); };
const appendRaw = (b, arr) => { const n = put(arr); return exports.t_append_bytes(b, 0, n); };
const text = (b) => { const r = exports.t_to_text(b); if (r < 0) throw new Error('to-text failed: ' + out(-r)); return out(r); };
const lossy = (b) => out(exports.t_to_text_lossy(b));
const line = (b, i) => { if (exports.t_line_tag(b, BigInt(i)) !== 0) throw new Error('line ' + i + ' failed: ' + out(exports.t_line_msg(b, BigInt(i)))); return out(exports.t_line_val(b, BigInt(i))); };
const set = (b, i, s) => { const n = putStr(s); if (exports.t_set_tag(b, BigInt(i), 0, n) !== 0) throw new Error('set-line ' + i + ' failed: ' + out(exports.t_set_msg(b, BigInt(i), 0, n))); return b; };
const detail = (b, i, key) => { const n = putStr(key); return out(exports.t_line_detail(b, BigInt(i), 0, n)); };
const trap = (fn) => { try { fn(); return 0; } catch (e) { return exports.zhex_last_error(); } };
const staged = () => dec.decode(new Uint8Array(exports.memory.buffer, 0, exports.zhex_msg_len()));

t('new is empty with zero lines and no marker', () => {
  fresh();
  const b = exports.t_new();
  eq(exports.t_byte_length(b), 0, 'bytes');
  eq(exports.t_line_count(b), 0, 'lines');
  eq(text(b), '', 'text');
  eq(lossy(b), '', 'lossy');
  eq(exports.t_to_bytes(b), 0, 'snapshot');
});

t('add-line join contract and empty-line marker', () => {
  fresh();
  let b = add(exports.t_new(), 'a');
  b = add(b, 'b');
  eq(text(b), 'a\nb', 'join');
  eq(exports.t_line_count(b), 2, 'count');
  b = add(b, '');
  eq(text(b), 'a\nb\n', 'empty after content');
  eq(exports.t_line_count(b), 3, 'count with trailing empty');
  eq(line(b, 2), '', 'trailing empty line');
  const marked = add(exports.t_new(), '');
  eq(exports.t_byte_length(marked), 0, 'marker bytes');
  eq(exports.t_line_count(marked), 1, 'marker line');
  eq(text(marked), '', 'marker text');
  eq(line(marked, 0), '', 'marker line value');
  eq(text(add(marked, 'x')), '\nx', 'add-line after marker');
  const twice = add(add(exports.t_new(), ''), '');
  eq(text(twice), '\n', 'two empty lines');
  eq(exports.t_line_count(twice), 2, 'two empty count');
});

t('append round-trips raw text and add-line after append', () => {
  fresh();
  for (const s of ['', 'a', 'line1\nline2', 'trailing\n', '\n', '\n\n', 'caf\u00e9 \u20ac \ud834\udd1e']) {
    const b = append(exports.t_new(), s);
    eq(text(b), s, 'round-trip ' + JSON.stringify(s));
    eq(lossy(b), s, 'lossy ' + JSON.stringify(s));
    eq(exports.t_byte_length(b), enc.encode(s).length, 'bytes ' + JSON.stringify(s));
  }
  const trailing = append(exports.t_new(), 'a\n');
  eq(exports.t_line_count(trailing), 2, 'trailing newline count');
  eq(line(trailing, 1), '', 'trailing empty segment');
  const joined = add(trailing, 'b');
  eq(text(joined), 'a\n\nb', 'add-line after append');
  eq(exports.t_line_count(joined), 3, 'add-line after append count');
  const none = append(exports.t_new(), '');
  eq(exports.t_line_count(none), 0, 'append empty leaves no marker');
  eq(text(add(none, 'a')), 'a', 'add-line after append empty');
});

t('append-bytes snapshot byte-length and clear', () => {
  fresh();
  let b = appendRaw(exports.t_new(), [0, 255, 65, 128, 10]);
  eq(exports.t_byte_length(b), 5, 'bytes');
  eq(exports.t_to_bytes(b), 5, 'snapshot length');
  eq(outBytes(5), [0, 255, 65, 128, 10], 'snapshot bytes');
  appendRaw(b, [1, 2]);
  append(b, 'tail');
  eq(outBytes(5), [0, 255, 65, 128, 10], 'snapshot unchanged after growth');
  eq(exports.t_byte_length(b), 11, 'grown bytes');
  exports.t_clear(b);
  eq(exports.t_byte_length(b), 0, 'clear bytes');
  eq(exports.t_line_count(b), 0, 'clear lines');
  eq(text(b), '', 'clear text');
  eq(exports.t_to_bytes(b), 0, 'clear snapshot');
  eq(text(add(b, 'again')), 'again', 'add-line after clear');
  b = add(exports.t_new(), '');
  exports.t_clear(b);
  eq(exports.t_line_count(b), 0, 'clear drops the marker');
  eq(exports.t_byte_length(append(exports.t_new(), 'caf\u00e9')), 5, 'utf8 byte length');
});

t('strict and lossy pinned vectors', () => {
  fresh();
  for (const [name, raw, want, valid] of [
    ['FF FE', [0xFF, 0xFE], fffd + fffd, false],
    ['61 C3', [0x61, 0xC3], 'a' + fffd, false],
    ['E2 82', [0xE2, 0x82], fffd, false],
    ['C0 AF', [0xC0, 0xAF], fffd + fffd, false],
    ['E0 80 AF', [0xE0, 0x80, 0xAF], fffd.repeat(3), false],
    ['F0 80 80 80', [0xF0, 0x80, 0x80, 0x80], fffd.repeat(4), false],
    ['ED A0 80', [0xED, 0xA0, 0x80], fffd.repeat(3), false],
    ['F4 90 80 80', [0xF4, 0x90, 0x80, 0x80], fffd.repeat(4), false],
    ['80', [0x80], fffd, false],
    ['BF', [0xBF], fffd, false],
    ['F0 9F 92', [0xF0, 0x9F, 0x92], fffd, false],
    ['cafe', Array.from(enc.encode('caf\u00e9')), 'caf\u00e9', true],
    ['euro', Array.from(enc.encode('\u20ac')), '\u20ac', true],
    ['clef', Array.from(enc.encode('\ud834\udd1e')), '\ud834\udd1e', true],
  ]) {
    const b = appendRaw(exports.t_new(), raw);
    eq(lossy(b), want, 'lossy ' + name);
    const r = exports.t_to_text(b);
    if (valid) { if (r < 0) throw new Error('strict rejected valid ' + name); eq(out(r), want, 'strict ' + name); }
    else { if (r >= 0) throw new Error('strict accepted invalid ' + name); eq(out(-r), 'buffer content is not valid UTF-8', 'strict message ' + name); }
  }
});

t('line views over raw bytes and set-line splices', () => {
  fresh();
  let b = append(exports.t_new(), 'alpha\nbeta\ngamma');
  eq(exports.t_line_count(b), 3, 'count');
  eq(line(b, 0), 'alpha', 'line 0');
  eq(line(b, 2), 'gamma', 'line 2');
  set(b, 1, 'BETA');
  eq(text(b), 'alpha\nBETA\ngamma', 'set-line 1');
  set(b, 0, 'one\ntwo');
  eq(text(b), 'one\ntwo\nBETA\ngamma', 'set-line with newline');
  eq(exports.t_line_count(b), 4, 'count after newline');
  eq(line(b, 1), 'two', 'line 1 after newline');
  set(b, 3, '');
  eq(text(b), 'one\ntwo\nBETA\n', 'set-line shrink');
  eq(exports.t_line_count(b), 4, 'count after shrink');
  const solo = add(exports.t_new(), 'only');
  set(solo, 0, '');
  eq(exports.t_byte_length(solo), 0, 'solo emptied bytes');
  eq(exports.t_line_count(solo), 1, 'solo emptied keeps one line');
  eq(line(solo, 0), '', 'solo emptied line');
  // growth through set-line crosses a reallocation
  b = append(exports.t_new(), 'a\nb\nc');
  set(b, 1, 'x'.repeat(5000));
  eq(exports.t_line_count(b), 3, 'count after big set-line');
  eq(exports.t_byte_length(b), 5004, 'bytes after big set-line');
  eq(line(b, 1).length, 5000, 'big line');
  eq(line(b, 2), 'c', 'tail preserved');
});

t('range failures carry the pinned message and details', () => {
  fresh();
  let b = append(exports.t_new(), 'a\nb\nc');
  eq(exports.t_line_tag(b, 3n), 1, 'line tag');
  eq(out(exports.t_line_msg(b, 3n)), 'buffer index 3 is outside 0..2', 'line message');
  eq(detail(b, 3n, 'index'), '3', 'index detail');
  eq(detail(b, 3n, 'line-count'), '3', 'line-count detail');
  eq(out(exports.t_line_msg(b, -1n)), 'buffer index -1 is outside 0..2', 'negative message');
  const n = putStr('x');
  eq(exports.t_set_tag(b, 9n, 0, n), 1, 'set tag');
  eq(out(exports.t_set_msg(b, 9n, 0, n)), 'buffer index 9 is outside 0..2', 'set message');
  const empty = exports.t_new();
  eq(out(exports.t_line_msg(empty, 0n)), 'buffer index 0 is outside 0..-1', 'empty message');
});

t('invalid UTF-8 fails buffer-utf8 before the bounds check', () => {
  fresh();
  const b = appendRaw(exports.t_new(), [111, 107, 255, 10, 120]);
  eq(trap(() => exports.t_checked_line_count(b)), 26, 'line-count trap code');
  eq(exports.t_line_tag(b, 0n), 1, 'line tag');
  eq(out(exports.t_line_msg(b, 0n)), 'buffer content is not valid UTF-8', 'line message');
  eq(exports.t_line_tag(b, 99n), 1, 'out-of-range line still utf8');
  eq(out(exports.t_line_msg(b, 99n)), 'buffer content is not valid UTF-8', 'out-of-range line message');
  eq(exports.t_to_text(b) < 0, true, 'to-text fails');
  eq(out(-exports.t_to_text(b)), 'buffer content is not valid UTF-8', 'to-text message');
  const n = putStr('x');
  eq(exports.t_set_tag(b, 0n, 0, n), 1, 'set tag');
  eq(out(exports.t_set_msg(b, 0n, 0, n)), 'buffer content is not valid UTF-8', 'set message');
  eq(exports.t_byte_length(b), 5, 'failed set-line left the bytes');
  eq(lossy(b), 'ok' + fffd + '\nx', 'lossy');
  exports.t_clear(b);
  append(b, 'a\nb');
  eq(exports.t_checked_line_count(b), 2, 'fixed count');
});

t('cap: growth traps 27 and leaves the buffer; set-line fails inside the Result', () => {
  fresh();
  const mib = 1024 * 1024;
  const chunk = new Uint8Array(mib).fill(97);
  put(chunk);
  let b = exports.t_new();
  for (let i = 0; i < 64; i++) b = exports.t_append_bytes(b, 0, mib);
  eq(exports.t_byte_length(b), 64 * mib, 'full buffer');
  eq(exports.t_capacity(b) <= 64 * mib, true, 'capacity never exceeds the cap');
  const n = putStr('x');
  eq(trap(() => exports.t_append(b, 0, n)), 27, 'append trap');
  eq(staged(), 'buffer exceeds 64 MiB limit', 'append staged message');
  eq(trap(() => exports.t_append_bytes(b, 0, 1)), 27, 'append-bytes trap');
  eq(trap(() => exports.t_add(b, 0, 0)), 27, 'add-line trap');
  eq(staged(), 'buffer exceeds 64 MiB limit', 'add-line staged message');
  eq(exports.t_byte_length(b), 64 * mib, 'buffer unchanged');
  eq(exports.t_reserve(b, 1), 0, 'reserve reports the cap');
  exports.t_clear(b);
  b = exports.t_new();
  b = append(b, 'abc\n');
  for (let i = 0; i < 63; i++) b = exports.t_append_bytes(b, 0, mib);
  b = exports.t_append_bytes(b, 0, mib - 4);
  eq(exports.t_byte_length(b), 64 * mib, 'full two-line buffer');
  const four = putStr('abcd');
  eq(exports.t_set_tag(b, 0n, 0, four), 1, 'set-line cap tag');
  eq(out(exports.t_set_msg(b, 0n, 0, four)), 'buffer exceeds 64 MiB limit', 'set-line cap message');
  eq(exports.t_byte_length(b), 64 * mib, 'set-line left the bytes');
  const three = putStr('xyz');
  eq(exports.t_set_tag(b, 0n, 0, three), 0, 'same-length set-line at the cap succeeds');
  eq(exports.t_byte_length(b), 64 * mib, 'same-length set-line keeps the cap');
});

t('100k chunk growth is linear', () => {
  fresh();
  const chunk = new Uint8Array(16).fill(65);
  put(chunk);
  const start = Date.now();
  eq(exports.t_grow(100000, 16), 1600000, 'grown bytes');
  const ms = Date.now() - start;
  if (ms > 5000) throw new Error('100k appends took ' + ms + 'ms: growth is not amortized');
});

t('aliasing: one buffer behind two references', () => {
  fresh();
  const b = append(exports.t_new(), 'one');
  const alias = b;
  append(alias, 'two');
  eq(exports.t_byte_length(b), 6, 'aliased bytes');
  eq(text(b), 'onetwo', 'aliased text');
});

let total = 0;
const failed = [];
for (const c of cases) {
  total++;
  try { c.fn(); } catch (e) { failed.push({ name: c.name, error: String(e && e.message || e) }); }
}
console.log(JSON.stringify({ total, failed }));
if (failed.length) process.exit(1);
`
