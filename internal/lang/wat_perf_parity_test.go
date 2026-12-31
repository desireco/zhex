package lang

import (
	"bytes"
	"os"
	"path/filepath"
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
