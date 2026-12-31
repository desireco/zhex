package lang

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestWasiListUniqueLinear verifies $zhex_list_unique_i64 and
// $zhex_list_unique_ref run in linear time via hash maps and preserve
// first-occurrence order.
func TestWasiListUniqueLinear(t *testing.T) {
	t.Parallel()
	source := `var ints: List<Int> = []
var strs: List<String> = []
for i in range(0, 12000)
    list.append(ints, i)
    list.append(strs, "k" + i)
list.append(ints, 0)
list.append(ints, 5000)
list.append(strs, "k0")
list.append(strs, "k5000")
let ui = list.unique(ints)
let us = list.unique(strs)
print(list.length(ui))
print(ui[0])
print(ui[-1])
print(list.length(us))
print(us[0])
print(us[-1])
`
	start := time.Now()
	stdout, stderr, code := compileAndRunWasi(t, source, t.TempDir(), nil)
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("list.unique on 12k elements took %s (expected linear time)", elapsed)
	}
	want := "12000\n0\n11999\n12000\nk0\nk11999\n"
	if code != 0 || stderr != "" || stdout != want {
		t.Fatalf("code=%d stderr=%q stdout=%q, want %q", code, stderr, stdout, want)
	}
}

// TestWasiValueShowLinear verifies value.show over large List, Map, Set, and
// Json values collects pieces via $zjson_sb in linear time and matches the
// interpreter byte-for-byte.
func TestWasiValueShowLinear(t *testing.T) {
	t.Parallel()
	source := `var xs: List<Int> = []
var m: Map<String, Int> = {}
var s: Set<Int> = set.new()
var jitems: List<Json> = []
for i in range(0, 2000)
    list.append(xs, i)
    map.put(m, "k" + i, i)
    set.add(s, i)
    list.append(jitems, Json.Number(int.to-string(i)))
let j = Json.List(jitems)
print(text.length(value.show(xs)))
print(text.length(value.show(m)))
print(text.length(value.show(s)))
print(text.length(value.show(j)))
`
	var interp bytes.Buffer
	if err := Run("show-linear.zhex", source, bytes.NewReader(nil), &interp); err != nil {
		t.Fatalf("interp: %v", err)
	}
	start := time.Now()
	stdout, stderr, code := compileAndRunWasi(t, source, t.TempDir(), nil)
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("value.show on 2k collections took %s (expected linear time)", elapsed)
	}
	if code != 0 || stderr != "" || stdout != interp.String() {
		t.Fatalf("code=%d stderr=%q stdout=%q, want %q", code, stderr, stdout, interp.String())
	}
}

// TestWasiEnvLoadUnicodeWhitespace verifies env.load trims Unicode whitespace
// (e.g. NBSP U+00A0, em-space U+2003) around lines, keys, and values, matching
// zhexrt.EnvLoad's strings.TrimSpace semantics.
func TestWasiEnvLoadUnicodeWhitespace(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	envContent := "\u00a0  # leading unicode space comment\n" +
		"\u00a0KEY_ONE\u2003=\u00a0hello\u2003\n" +
		"\u00a0\u2003\n" +
		"\u2003KEY_TWO = \u00a0\"quoted val\"\u00a0\n"
	if err := os.WriteFile(filepath.Join(root, "unicode.env"), []byte(envContent), 0o600); err != nil {
		t.Fatal(err)
	}
	source := `env.load("unicode.env") try
print(env.get("KEY_ONE") catch "missing")
print(env.get("KEY_TWO") catch "missing")
`
	stdout, stderr, code := compileAndRunWasi(t, source, root, nil)
	want := "hello\nquoted val\n"
	if code != 0 || stderr != "" || stdout != want {
		t.Fatalf("code=%d stderr=%q stdout=%q, want %q", code, stderr, stdout, want)
	}
}

// TestWasiDeferNamedAndDefaultArgs verifies defer evaluates out-of-order named
// arguments in source order and handles skipped and omitted trailing defaults
// identically to the interpreter.
func TestWasiDeferNamedAndDefaultArgs(t *testing.T) {
	t.Parallel()
	source := `word show-pair(a: Int = 1, b: Int = 2) -> Unit
    print(a)
    print(b)

word step(label: String, v: Int) -> Int
    print(label)
    v

word run() -> Unit
    defer show-pair(b: step("first", 20), a: step("second", 10))
    defer show-pair(b: 99)
    defer show-pair(7)
    print("body")

run()
`
	var interp bytes.Buffer
	if err := Run("defer-named.zhex", source, bytes.NewReader(nil), &interp); err != nil {
		t.Fatalf("interp: %v", err)
	}
	stdout, stderr, code := compileAndRunWasi(t, source, t.TempDir(), nil)
	if code != 0 || stderr != "" || stdout != interp.String() {
		t.Fatalf("code=%d stderr=%q stdout=%q, want %q", code, stderr, stdout, interp.String())
	}
}

// TestWasiMapAndSetRemoveLinear verifies map.remove and set.remove use O(1)
// amortized tombstones, preserve insertion order across all map/set readers
// (keys, values, for-loops, equality, value.show, merge, json.encode), and
// compact cleanly across heavy delete/re-insert churn.
func TestWasiMapAndSetRemoveLinear(t *testing.T) {
	t.Parallel()
	source := `var ms: Map<String, Int> = {}
var mi: Map<Int, Int> = {}
var s: Set<Int> = set.new()
for i in range(0, 12000)
    map.put(ms, "k" + i, i)
    map.put(mi, i, i * 2)
    set.add(s, i)
for i in range(0, 11995)
    map.remove(ms, "k" + i)
    map.remove(mi, i)
    set.remove(s, i)
# Re-insert some previously deleted keys to exercise tombstone compaction.
for i in range(0, 50)
    map.put(ms, "k" + i, i + 100000)
    map.remove(ms, "k" + i)
map.put(ms, "k1", 1)
print(map.length(ms))
print(map.length(mi))
print(set.length(s))
print(value.show(map.keys(ms)))
print(value.show(map.values(ms)))
print(value.show(set.values(s)))
print(value.show(ms))
print(value.show(s))
print(json.encode(ms) try)
var ms2: Map<String, Int> = {"k11995": 11995, "k11996": 11996, "k11997": 11997, "k11998": 11998, "k11999": 11999, "k1": 1}
print(value.show(ms == ms2))
var sum = 0
for k, v in mi
    sum += k + v
print(sum)
let merged = map.merge(ms, {"extra": 7})
print(map.length(merged))
print(value.show(map.keys(merged)))
`
	var interp bytes.Buffer
	if err := Run("map-remove-linear.zhex", source, bytes.NewReader(nil), &interp); err != nil {
		t.Fatalf("interp: %v", err)
	}
	start := time.Now()
	stdout, stderr, code := compileAndRunWasi(t, source, t.TempDir(), nil)
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("map/set remove on 12k elements took %s (expected linear time)", elapsed)
	}
	if code != 0 || stderr != "" || stdout != interp.String() {
		t.Fatalf("code=%d stderr=%q stdout=%q, want %q", code, stderr, stdout, interp.String())
	}
}

// TestWasiArraySelectMutationIsolation verifies array.select copies kept rows
// from the source array rather than the mutable row list passed to the predicate.
func TestWasiArraySelectMutationIsolation(t *testing.T) {
	t.Parallel()
	source := `word keep-and-clobber(row: List<Int>) -> Bool
    let first = row[0]
    row[0] = 999
    list.append(row, 888)
    first % 2 == 0

let a = array.new([3, 2], 0)
a[0, 0] = 2
a[0, 1] = 3
a[1, 0] = 5
a[1, 1] = 6
a[2, 0] = 8
a[2, 1] = 9
let kept = array.select(a, keep-and-clobber)
print(value.show(kept))
print(value.show(a))
`
	want := "array[2 2][2, 3, 8, 9]\narray[3 2][2, 3, 5, 6, 8, 9]\n"
	stdout, stderr, code := compileAndRunWasi(t, source, t.TempDir(), nil)
	if code != 0 || stderr != "" || stdout != want {
		t.Fatalf("code=%d stderr=%q stdout=%q, want %q", code, stderr, stdout, want)
	}
}

// TestWasiListOpsParity verifies pre-allocated list ops (concat, reverse,
// map-indexed, zip-with), self-alias append-all, and remove-at on both Int and
// String lists match the interpreter.
func TestWasiListOpsParity(t *testing.T) {
	t.Parallel()
	source := `word label(i: Int, s: String) -> String
    int.to-string(i) + ":" + s

word pair-sum(a: Int, b: Int) -> Int
    a * 10 + b

let a = [1, 2, 3]
let b = [4, 5]
print(value.show(list.concat([a, b])))
print(value.show(list.concat([a, []])))
print(value.show(list.reverse(a)))
let empty: List<Int> = []
print(value.show(list.reverse(empty)))
var s: List<String> = ["x", "y"]
list.append-all(s, s)
print(value.show(s))
list.append-all(s, ["z"])
print(value.show(s))
print(value.show(list.remove-at(s, 1)))
print(value.show(s))
var nums = [10, 20, 30]
print(value.show(list.remove-at(nums, 0)))
print(value.show(nums))
print(value.show(list.map-indexed(s, label)))
print(value.show(list.zip-with([1, 2, 3], [4, 5], pair-sum)))
`
	var interp bytes.Buffer
	if err := Run("list-ops-parity.zhex", source, bytes.NewReader(nil), &interp); err != nil {
		t.Fatalf("interp: %v", err)
	}
	stdout, stderr, code := compileAndRunWasi(t, source, t.TempDir(), nil)
	if code != 0 || stderr != "" || stdout != interp.String() {
		t.Fatalf("code=%d stderr=%q stdout=%q, want %q", code, stderr, stdout, interp.String())
	}
}

// extractWatFunc returns one top-level (func $name ...) form from WAT text.
func extractWatFunc(t *testing.T, wat, name string) string {
	t.Helper()
	anchor := "(func " + name + " "
	i := strings.Index(wat, anchor)
	if i < 0 {
		t.Fatalf("missing %q in WAT", anchor)
	}
	depth := 0
	for j := i; j < len(wat); j++ {
		switch wat[j] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return wat[i : j+1]
			}
		}
	}
	t.Fatalf("unbalanced parens for %q", anchor)
	return ""
}

// TestWatPreludeHotLoopForms pins the structural WasmGC hot-loop optimizations
// in the prelude: array.copy in concat/list-append/map-put, i32 fast path in
// mul, ref.eq short-circuit in str_eq, and < 128 ASCII fast path in case ops.
func TestWatPreludeHotLoopForms(t *testing.T) {
	m1 := watPrelude
	m2 := watPreludeM2()
	if body := extractWatFunc(t, m1, "$zhex_str_concat"); !strings.Contains(body, "(array.copy $zhex_string $zhex_string") {
		t.Errorf("$zhex_str_concat must use array.copy:\n%s", body)
	}
	for _, fn := range []string{"$zhex_list_append_i64", "$zhex_list_append_i32", "$zhex_list_append_ref"} {
		if body := extractWatFunc(t, m1, fn); !strings.Contains(body, "(array.copy ") {
			t.Errorf("%s must use array.copy:\n%s", fn, body)
		}
	}
	if body := extractWatFunc(t, m2, "$zhex_map_put_str_i64"); !strings.Contains(body, "(array.copy ") {
		t.Errorf("$zhex_map_put_str_i64 must use array.copy:\n%s", body)
	}
	if body := extractWatFunc(t, m1, "$zhex_mul"); !strings.Contains(body, "i64.extend32_s") {
		t.Errorf("$zhex_mul must include signed i32 fast path:\n%s", body)
	}
	if body := extractWatFunc(t, m1, "$zhex_str_eq"); !strings.Contains(body, "(ref.eq (local.get $a) (local.get $b))") {
		t.Errorf("$zhex_str_eq must include ref.eq short-circuit:\n%s", body)
	}
	for _, fn := range []string{"$zhex_case_apply", "$zhex_text_upper", "$zhex_text_lower"} {
		if body := extractWatFunc(t, m2, fn); !strings.Contains(body, "(i32.const 128)") {
			t.Errorf("%s must include < 128 ASCII fast path:\n%s", fn, body)
		}
	}
}

// TestWasiPreludeHotLoopParity checks runtime parity with the interpreter for
// the prelude hot-loop micro-optimizations across boundary inputs.
func TestWasiPreludeHotLoopParity(t *testing.T) {
	t.Parallel()
	source := `print(0 * 0)
print(1 * -1)
print(2147483647 * 2147483647)
print(-2147483648 * -2147483648)
print(-2147483648 * 2147483647)
print(2147483648 * 2)
print(-2147483649 * -2)
print(0 * -9223372036854775808)
print(-9223372036854775808 * 0)
print(1 * -9223372036854775808)
let s = "hello-world"
let s2 = "hello-" + "world"
print(s == s)
print(s == s2)
print("" + "")
print("" + "abc")
print("abc" + "")
print("hé" + "☃")
var ints: List<Int> = []
var bools: List<Bool> = []
var strs: List<String> = []
var mp: Map<String, Int> = {}
for i in range(0, 40)
    list.append(ints, i * i)
    list.append(bools, i % 2 == 0)
    list.append(strs, "s" + i)
    map.put(mp, "k" + i, i * 3)
print(list.length(ints))
print(ints[0])
print(ints[39])
print(list.length(bools))
print(bools[0])
print(bools[39])
print(list.length(strs))
print(strs[0])
print(strs[39])
print(map.length(mp))
print(mp["k0"] catch -1)
print(mp["k39"] catch -1)
let sample = "@AZ[` + "`" + `az{ 09!~ éÉßΩωµ😀"
print(text.upper(sample))
print(text.lower(sample))
`
	var interp bytes.Buffer
	if err := Run("prelude-hot-loop.zhex", source, bytes.NewReader(nil), &interp); err != nil {
		t.Fatalf("interp: %v", err)
	}
	stdout, stderr, code := compileAndRunWasi(t, source, t.TempDir(), nil)
	if code != 0 || stderr != "" || stdout != interp.String() {
		t.Fatalf("code=%d stderr=%q stdout=%q, want %q", code, stderr, stdout, interp.String())
	}

	// Verify overflow still traps cleanly on products outside signed i32.
	for _, tc := range []struct {
		name string
		src  string
	}{
		{"mul-ovf-pos", "print(2147483648 * 4294967296)\n"},
		{"mul-ovf-min", "print(-1 * -9223372036854775808)\n"},
		{"mul-ovf-min-comm", "print(-9223372036854775808 * -1)\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, stderr, code := compileAndRunWasi(t, tc.src, t.TempDir(), nil)
			if code == 0 || !strings.Contains(stderr, "overflow") {
				t.Fatalf("%s: code=%d stderr=%q, want overflow failure", tc.name, code, stderr)
			}
		})
	}
}
