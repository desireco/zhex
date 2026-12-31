package lang

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestWatNamesM7PinnedNames pins the M7 shared surface on tool-less CI:
// the packed i8 array type, every helper name, and the three new fail codes
// across the prelude, the WASI table, and the browser runner.
func TestWatNamesM7PinnedNames(t *testing.T) {
	for _, want := range []string{
		"(type " + watTypeBytes + " (array (mut i8)))",
		"(func " + watBytesEmpty + " (result (ref " + watTypeBytes + "))",
		"(func " + watBytesLength + " (param $b (ref " + watTypeBytes + ")) (result i64)",
		"(func " + watBytesEq + " ",
		"(func " + watBytesSummary + " ",
		"(func " + watBytesAtPlain + " ",
		"(func " + watBytesAtChecked + " ",
		"(func " + watBytesSlice + " ",
		"(func " + watBytesFromList + " ",
		"(func " + watBytesToList + " ",
		"(func " + watBytesConcatPlain + " ",
		"(func " + watBytesConcatChecked + " ",
		"(func " + watBytesFromUTF8 + " ",
		"(func " + watBytesToUTF8 + " ",
		"(func " + watBytesToUTF8Lossy + " ",
		"(func " + watUTF8Lead + " ",
		"(func " + watUTF8Lossy + " (param $b (ref " + watTypeBytes + ")) (param $from i32) (param $to i32) (result (ref $zhex_string))",
		"(func " + watUTF8Valid + " ",
		"(func " + watUTF8Measure + " ",
		"(func " + watUTF8Store + " ",
		"(func " + watBytesUTF8Valid + " ",
		"(func " + watStageBytesAt + " ",
		"(func " + watFileWriteBytes + " ",
		"call $zhex_fail (i32.const 22)",
		"call $zhex_fail (i32.const 23)",
		"call $zhex_fail (i32.const 24)",
	} {
		if !strings.Contains(watPreludeM7(), want) {
			t.Errorf("M7 prelude is missing pinned text: %q", want)
		}
	}
	if watFailBytesRange != 22 || watFailBytesToList != 23 || watFailBytesLimit != 24 {
		t.Fatalf("M7 fail codes renumbered: %d %d %d", watFailBytesRange, watFailBytesToList, watFailBytesLimit)
	}
	for code, text := range map[int]string{
		22: "byte index is out of range",
		23: "bytes.to-list exceeds element limit",
		24: "bytes exceeds 64 MiB limit",
	} {
		if watWasiFailTextsMap[code] != text {
			t.Errorf("WASI fail text %d = %q, want %q", code, watWasiFailTextsMap[code], text)
		}
		runBytes, err := os.ReadFile(filepath.Join("..", "wasm", "testdata", "run.mjs"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(runBytes), strconv.Itoa(code)+": \""+text+"\"") {
			t.Errorf("run.mjs missing fixed fail code %d text", code)
		}
		siteBytes, err := os.ReadFile(filepath.Join("..", "..", "site", "src", "scripts", "zhex-run.mjs"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(siteBytes), strconv.Itoa(code)+": \""+text+"\"") {
			t.Errorf("site zhex-run.mjs missing fixed fail code %d text", code)
		}
	}
}

// TestWatPreludeM7 assembles the production shape (browser and WASI) and
// Node-drives the M7 helpers: pinned lossy vectors, strict UTF-8, from-list
// range messages, to-list limit, at plain/checked, slice clamping, concat
// large and cap, summary, equality, and file.write-bytes staging.
func TestWatPreludeM7(t *testing.T) {
	wasmTools, err := exec.LookPath("wasm-tools")
	if err != nil {
		t.Skipf("wasm-tools not installed: %v", err)
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skipf("node not installed: %v", err)
	}
	dir := t.TempDir()
	prelude := watPrelude + watPreludeM2() + watPreludeM3() + watPreludeM4() + watPreludeDefer + watPreludeM7()
	wat := "(module\n" + watHostImports(WatSkinBrowser) +
		watStripSeamDefs(prelude) +
		watHostFuncs(WatSkinBrowser) + watPreludeM7TestExports + "\n)\n"
	wasiWat := "(module\n" + watHostImports(WatSkinWASI) +
		watStripSeamDefs(prelude) +
		watHostFuncs(WatSkinWASI) + "(func $zhex_main)\n)\n"
	for name, text := range map[string]string{"m7-browser.wat": wat, "m7-wasi.wat": wasiWat} {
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
	wasmPath := filepath.Join(dir, "m7-browser.wasm")
	mjsPath := filepath.Join(dir, "run.mjs")
	if err := os.WriteFile(mjsPath, []byte(watPreludeM7Runner), 0o644); err != nil {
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
	if report.Total < 20 {
		t.Errorf("runner executed only %d cases; the suite shrank", report.Total)
	}
	for _, f := range report.Failed {
		t.Errorf("case %v failed: %v", f["name"], f["error"])
	}
}

const watPreludeM7TestExports = `
(export "memory" (memory $zhex_mem))
(export "zhex_last_error" (func $zhex_last_error))

(func $t_read (param $off i32) (param $len i32) (result (ref $zhex_bytes))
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

(func (export "t_lossy") (param $len i32) (result i32)
  (call $zhex_stage_utf8_at
    (call $zhex_utf8_lossy (call $t_read (i32.const 0) (local.get $len)) (i32.const 0) (local.get $len))
    (i32.const 4096)))

(func (export "t_to_utf8") (param $len i32) (result i32)
  (local $r (ref $zhex_result)) (local $n i32)
  (local.set $r (call $zhex_bytes_to_utf8 (call $t_read (i32.const 0) (local.get $len))))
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

(func (export "t_from_list") (param $len i32) (result i32)
  (local $i i32) (local $list (ref $zhex_list_i64)) (local $r (ref $zhex_result)) (local $n i32)
  (local.set $list (call $zhex_list_new_i64))
  (block $done
    (loop $copy
      (br_if $done (i32.ge_u (local.get $i) (local.get $len)))
      (local.set $list (call $zhex_list_append_i64 (local.get $list)
        (i64.load (i32.add (i32.const 0) (i32.mul (local.get $i) (i32.const 8))))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $copy)))
  (local.set $r (call $zhex_bytes_from_list (local.get $list)))
  (if (struct.get $zhex_result $tag (local.get $r))
    (then
      (local.set $n (call $zhex_stage_utf8_at
        (ref.as_non_null
          (struct.get $zhex_err $message
            (ref.cast (ref $zhex_err) (struct.get $zhex_result $payload (local.get $r)))))
        (i32.const 4096)))
      (return (i32.sub (i32.const 0) (local.get $n)))))
  (call $zhex_stage_bytes_at
    (ref.cast (ref $zhex_bytes) (struct.get $zhex_result $payload (local.get $r)))
    (i32.const 4096)))

(func (export "t_to_list_len") (param $len i32) (result i32)
  (struct.get $zhex_list_i64 $len
    (call $zhex_bytes_to_list (call $t_read (i32.const 0) (local.get $len)))))

(func (export "t_to_list_limit") (result i32)
  (local $b (ref null $zhex_bytes))
  (local.set $b (array.new_default $zhex_bytes (i32.const 1000001)))
  (struct.get $zhex_list_i64 $len
    (call $zhex_bytes_to_list (ref.as_non_null (local.get $b)))))

(func (export "t_at_plain") (param $len i32) (param $index i64) (result i64)
  (call $zhex_bytes_at_plain (call $t_read (i32.const 0) (local.get $len)) (local.get $index)))

(func (export "t_at_oob") (result i32)
  (local $b (ref null $zhex_bytes))
  (local.set $b (array.new_default $zhex_bytes (i32.const 2)))
  (i32.wrap_i64 (call $zhex_bytes_at_plain (ref.as_non_null (local.get $b)) (i64.const 5))))

(func (export "t_at_checked") (param $len i32) (param $index i64) (result i32)
  (local $r (ref $zhex_result)) (local $n i32)
  (local.set $r (call $zhex_bytes_at_checked (call $t_read (i32.const 0) (local.get $len)) (local.get $index)))
  (if (struct.get $zhex_result $tag (local.get $r))
    (then
      (local.set $n (call $zhex_stage_utf8_at
        (ref.as_non_null
          (struct.get $zhex_err $message
            (ref.cast (ref $zhex_err) (struct.get $zhex_result $payload (local.get $r)))))
        (i32.const 4096)))
      (return (i32.sub (i32.const 0) (local.get $n)))))
  (i32.wrap_i64
    (struct.get $zhex_some_i64 $value
      (ref.cast (ref $zhex_some_i64) (struct.get $zhex_result $payload (local.get $r))))))

(func (export "t_slice") (param $len i32) (param $start i64) (param $end i64) (result i32)
  (call $zhex_stage_bytes_at
    (call $zhex_bytes_slice (call $t_read (i32.const 0) (local.get $len)) (local.get $start) (local.get $end))
    (i32.const 4096)))

(func (export "t_summary") (param $len i32) (result i32)
  (call $zhex_stage_utf8_at
    (call $zhex_bytes_summary (call $t_read (i32.const 0) (local.get $len)))
    (i32.const 4096)))

(func (export "t_eq") (param $len i32) (result i32)
  (call $zhex_bytes_eq
    (call $t_read (i32.const 0) (local.get $len))
    (call $t_read (i32.const 4096) (local.get $len))))

(func (export "t_concat_large") (result i32)
  (local $b (ref null $zhex_bytes)) (local $list (ref $zhex_list_ref)) (local $r (ref $zhex_result))
  (local.set $b (array.new_default $zhex_bytes (i32.const 600000)))
  (local.set $list (call $zhex_list_new_ref))
  (local.set $list (call $zhex_list_append_ref (local.get $list) (local.get $b)))
  (local.set $list (call $zhex_list_append_ref (local.get $list) (local.get $b)))
  (local.set $r (call $zhex_bytes_concat_checked (local.get $list)))
  (if (struct.get $zhex_result $tag (local.get $r))
    (then (return (i32.const -1))))
  (array.len (ref.cast (ref $zhex_bytes) (struct.get $zhex_result $payload (local.get $r)))))

(func (export "t_concat_cap") (result i32)
  (local $b (ref null $zhex_bytes)) (local $list (ref $zhex_list_ref)) (local $r (ref $zhex_result)) (local $n i32)
  (local.set $b (array.new_default $zhex_bytes (i32.const 33554433)))
  (local.set $list (call $zhex_list_new_ref))
  (local.set $list (call $zhex_list_append_ref (local.get $list) (local.get $b)))
  (local.set $list (call $zhex_list_append_ref (local.get $list) (local.get $b)))
  (local.set $r (call $zhex_bytes_concat_checked (local.get $list)))
  (if (i32.eqz (struct.get $zhex_result $tag (local.get $r)))
    (then (return (i32.const -1))))
  (local.set $n (call $zhex_stage_utf8_at
    (ref.as_non_null
      (struct.get $zhex_err $message
        (ref.cast (ref $zhex_err) (struct.get $zhex_result $payload (local.get $r)))))
    (i32.const 4096)))
  (i32.sub (i32.const 0) (local.get $n)))

(func (export "t_file_write") (param $plen i32) (param $dlen i32) (result i32)
  (local $path (ref $zhex_string)) (local $data (ref $zhex_bytes))
  (local $r (ref $zhex_result)) (local $n i32)
  (local.set $path (call $zhex_bytes_to_string (i32.const 0) (local.get $plen)))
  (local.set $data (call $t_read (i32.const 4096) (local.get $dlen)))
  (local.set $r (call $zhex_file_write_bytes (local.get $data) (local.get $path) (i32.const 0)))
  (if (struct.get $zhex_result $tag (local.get $r))
    (then
      (local.set $n (call $zhex_stage_utf8_at
        (ref.as_non_null
          (struct.get $zhex_err $message
            (ref.cast (ref $zhex_err) (struct.get $zhex_result $payload (local.get $r)))))
        (i32.const 4096)))
      (return (i32.sub (i32.const 0) (local.get $n)))))
  (local.set $r (call $zhex_file_size (local.get $path)))
  (if (struct.get $zhex_result $tag (local.get $r))
    (then (return (i32.const -999))))
  (i32.wrap_i64
    (struct.get $zhex_some_i64 $value
      (ref.cast (ref $zhex_some_i64) (struct.get $zhex_result $payload (local.get $r))))))
`

const watPreludeM7Runner = `
import { readFileSync } from 'node:fs';
const bytes = readFileSync(process.argv[2]);
const mod = new WebAssembly.Module(bytes);
let exports = null;
const enc = new TextEncoder();
const files = new Map();
const strAt = (ptr, len) => new TextDecoder().decode(new Uint8Array(exports.memory.buffer, ptr, len));
function fresh() {
  files.clear();
  exports = new WebAssembly.Instance(mod, { env: {
    print() {}, stdin_read: () => 0, fs_read_file: () => 44,
    fs_write_file(pptr, plen, dptr, dlen, append) {
      const path = strAt(pptr, plen);
      const data = new Uint8Array(exports.memory.buffer.slice(dptr, dptr + dlen));
      files.set(path, append ? Uint8Array.of(...(files.get(path) ?? []), ...data) : data);
      return 0;
    },
    fs_open_read: () => -44, fs_read_line: () => 0, fs_close: () => 0,
    fs_stat(pptr, plen) {
      const path = strAt(pptr, plen);
      const data = files.get(path);
      if (!data) return 44;
      const view = new DataView(exports.memory.buffer);
      view.setUint32(4, 0, true);
      view.setBigInt64(8, BigInt(data.length), true);
      return 0;
    },
    fs_list: () => -44, fs_make_folder: () => 28, fs_delete: () => -44,
    fs_delete_tree: () => -44, fs_move: () => -44, env_get: () => 0, env_environ: () => 0,
  } }).exports;
}
const cases = [];
const t = (name, fn) => cases.push({ name, fn });
const eq = (got, want, what) => { if (Array.isArray(got) || Array.isArray(want)) { if (JSON.stringify(got) !== JSON.stringify(want)) throw new Error(what + ': got ' + JSON.stringify(got) + ', want ' + JSON.stringify(want)); return; } if (got !== want) throw new Error(what + ': got ' + JSON.stringify(got) + ', want ' + JSON.stringify(want)); };
const put = (arr, off = 0) => { new Uint8Array(exports.memory.buffer).set(arr, off); return arr.length; };
const out = (len) => new TextDecoder().decode(new Uint8Array(exports.memory.buffer, 4096, len));
const putStr = (s) => put(enc.encode(s));
const putI64s = (xs) => {
  const view = new DataView(exports.memory.buffer);
  xs.forEach((v, i) => view.setBigInt64(i * 8, BigInt(v), true));
  return xs.length;
};

const fffd = '\ufffd';
for (const [name, raw, want, valid] of [
  ['FF FE', [0xFF, 0xFE], fffd + fffd, false],
  ['a C3', [0x61, 0xC3], 'a' + fffd, false],
  ['E2 82', [0xE2, 0x82], fffd, false],
  ['C0 AF', [0xC0, 0xAF], fffd + fffd, false],
  ['E0 80 AF', [0xE0, 0x80, 0xAF], fffd + fffd + fffd, false],
  ['F0 80 80 80', [0xF0, 0x80, 0x80, 0x80], fffd.repeat(4), false],
  ['ED A0 80', [0xED, 0xA0, 0x80], fffd.repeat(3), false],
  ['F4 90 80 80', [0xF4, 0x90, 0x80, 0x80], fffd.repeat(4), false],
  ['80', [0x80], fffd, false],
  ['BF', [0xBF], fffd, false],
  ['F0 9F 92', [0xF0, 0x9F, 0x92], fffd, false],
  ['cafe', Array.from(enc.encode('café')), 'café', true],
  ['euro', Array.from(enc.encode('€')), '€', true],
  ['clef', Array.from(enc.encode('𝄞')), '𝄞', true],
]) {
  t('lossy ' + name, () => {
    fresh();
    const n = put(new Uint8Array(raw));
    eq(out(exports.t_lossy(n)), want, 'lossy');
    const r = exports.t_to_utf8(n);
    if (valid) {
      if (r < 0) throw new Error('strict rejected valid input');
      eq(out(r), want, 'strict');
    } else {
      if (r >= 0) throw new Error('strict accepted invalid input');
      eq(out(-r), 'bytes.to-utf8 input is not valid UTF-8', 'strict msg');
    }
  });
}

t('from-list valid and first offender message', () => {
  fresh();
  putI64s([0, 255, 65]);
  const n = exports.t_from_list(3);
  eq(n, 3, 'byte count');
  eq(Array.from(new Uint8Array(exports.memory.buffer, 4096, 3)), [0, 255, 65], 'bytes');
  putI64s([65, -1, 256]);
  const bad = exports.t_from_list(3);
  if (bad >= 0) throw new Error('invalid list accepted');
  eq(out(-bad), 'bytes.from-list byte -1 is outside 0..255', 'range message');
});

t('to-list roundtrip and limit trap', () => {
  fresh();
  const n = put(new Uint8Array([0, 255, 7]));
  eq(exports.t_to_list_len(n), 3, 'len');
  let code = 0;
  try { exports.t_to_list_limit(); } catch (e) { code = exports.zhex_last_error(); }
  eq(code, 23, 'to-list limit code');
});

t('at plain checked and oob', () => {
  fresh();
  const n = put(new Uint8Array([10, 20, 30]));
  eq(exports.t_at_plain(n, 0n), 10n, 'plain 0');
  eq(exports.t_at_plain(n, -1n), 30n, 'plain -1');
  eq(exports.t_at_checked(n, 1n), 20, 'checked 1');
  const bad = exports.t_at_checked(n, 9n);
  if (bad >= 0) throw new Error('checked oob accepted');
  eq(out(-bad), 'byte index is out of range', 'checked msg');
  let code = 0;
  try { exports.t_at_oob(); } catch (e) { code = exports.zhex_last_error(); }
  eq(code, 22, 'plain oob code');
});

t('slice clamping summary equality', () => {
  fresh();
  const n = put(new Uint8Array([1, 2, 3, 4]));
  eq(exports.t_slice(n, 1n, 3n), 2, 'slice len');
  eq(Array.from(new Uint8Array(exports.memory.buffer, 4096, 2)), [2, 3], 'slice bytes');
  eq(exports.t_slice(n, -2n, 99n), 2, 'neg slice len');
  eq(Array.from(new Uint8Array(exports.memory.buffer, 4096, 2)), [3, 4], 'neg slice bytes');
  eq(exports.t_slice(n, 3n, 1n), 0, 'inverted slice len');
  eq(out(exports.t_summary(n)), 'bytes(4)', 'summary');
  put(new Uint8Array([1, 2, 3, 4]), 4096);
  eq(exports.t_eq(n), 1, 'eq true');
  put(new Uint8Array([1, 2, 3, 5]), 4096);
  eq(exports.t_eq(n), 0, 'eq false');
});

t('concat large and cap', () => {
  fresh();
  eq(exports.t_concat_large(), 1200000, 'large concat');
  const bad = exports.t_concat_cap();
  if (bad >= 0) throw new Error('concat cap accepted');
  eq(out(-bad), 'bytes exceeds 64 MiB limit', 'cap message');
});

t('file write bytes staging', () => {
  fresh();
  const plen = putStr('out.bin');
  const data = [0, 255, 65, 128];
  put(new Uint8Array(data), 4096);
  eq(exports.t_file_write(plen, data.length), data.length, 'written size');
  const stored = files.get('out.bin');
  eq(Array.from(stored), data, 'staged bytes');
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
