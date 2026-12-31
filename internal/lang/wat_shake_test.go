package lang

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWatShakeParserAndClosure(t *testing.T) {
	prelude := `
;; comment with unmatched ( and $ignored_comment
(; nested (; block comment with ) and $ignored_block ;) ;)
(memory $mem 1)
(type $used_type (struct (field $x i32)))
(type $dead_type (struct (field $y i64)))
(rec
  (type $rec_a (struct (field $b (ref null $rec_b))))
  (type $rec_b (struct (field $a (ref null $rec_a)) (field $u (ref null $used_type)))))
(rec
  (type $dead_rec_a (struct (field $b (ref null $dead_rec_b))))
  (type $dead_rec_b (struct (field $a (ref null $dead_rec_a)))))
(global $used_glob i32 (i32.const 7))
(global $dead_glob i32 (i32.const 9))
(data $used_data "hello ($not_an_ident) \"quote\"")
(data $dead_data "unused")
(data (i32.const 0) "active-pinned")
(func $pinned_export (export "pin") (result i32)
  (global.get $used_glob))
(func $helper (param $p (ref $rec_b)) (result i32)
  (i32.const 1))
(func $entry_dep (result i32)
  (drop (array.new_data $used_type $used_data (i32.const 0) (i32.const 1)))
  (call $helper (ref.null $rec_b)))
(func $dead_func (result i32)
  (global.get $dead_glob))
`
	idx := buildWatPreludeIndex(prelude)

	var out strings.Builder
	idx.shake(&out, `(func $user (call $entry_dep))`)
	shaken := out.String()

	for _, want := range []string{
		"(memory $mem 1)",
		"(type $used_type ",
		"(type $rec_a ",
		"(type $rec_b ",
		"(global $used_glob ",
		"(data $used_data ",
		`(data (i32.const 0) "active-pinned")`,
		"(func $pinned_export ",
		"(func $helper ",
		"(func $entry_dep ",
	} {
		if !strings.Contains(shaken, want) {
			t.Errorf("shaken WAT missing reachable/pinned %q:\n%s", want, shaken)
		}
	}
	for _, unwanted := range []string{
		"$dead_type",
		"$dead_rec_a",
		"$dead_rec_b",
		"$dead_glob",
		"$dead_data",
		"$dead_func",
	} {
		if strings.Contains(shaken, unwanted) {
			t.Errorf("shaken WAT retained unreachable %q:\n%s", unwanted, shaken)
		}
	}
}

func TestWatShakeHelloShrinksAndValidates(t *testing.T) {
	helloPath := filepath.Join("..", "..", "examples", "hello.zhex")
	raw, err := os.ReadFile(helloPath)
	if err != nil {
		t.Fatalf("read hello.zhex: %v", err)
	}
	source := string(raw)

	for _, tc := range []struct {
		name string
		skin WatSkin
	}{
		{"browser", WatSkinBrowser},
		{"wasi", WatSkinWASI},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wat, err := CompileWat(helloPath, source, nil, tc.skin)
			if err != nil {
				t.Fatalf("CompileWat(%s): %v", tc.name, err)
			}
			// Unused subsystems must be shaken out of hello.zhex.
			for _, unwanted := range []string{
				"(func $zhex_json_parse ",
				"(func $zxml_parse ",
				"(func $zhex_buffer_new ",
				"(global $zhex_case_upper ",
				"(global $zhex_case_lower ",
				"(func $zhex_duration_parse ",
			} {
				if strings.Contains(wat, unwanted) {
					t.Errorf("%s hello.zhex WAT still contains unreachable %q", tc.name, unwanted)
				}
			}
			// Pinned exports and required helpers must remain.
			for _, want := range []string{
				"(memory $zhex_mem 1)",
				`(export "zhex_msg_len")`,
				`(export "zhex_main" (func $zhex_main))`,
				`(export "zhex_last_error" (func $zhex_last_error))`,
			} {
				if !strings.Contains(wat, want) {
					t.Errorf("%s hello.zhex WAT missing %q", tc.name, want)
				}
			}
			if tc.skin == WatSkinWASI && !strings.Contains(wat, `(export "_start")`) {
				t.Errorf("wasi hello.zhex WAT missing _start export")
			}

			wasmTools, err := exec.LookPath("wasm-tools")
			if err != nil {
				return
			}
			dir := t.TempDir()
			watPath := filepath.Join(dir, "hello.wat")
			wasmPath := filepath.Join(dir, "hello.wasm")
			if err := os.WriteFile(watPath, []byte("(module\n"+wat+"\n)\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command(wasmTools, "parse", watPath, "-o", wasmPath).CombinedOutput(); err != nil {
				t.Fatalf("wasm-tools parse (%s): %v\n%s", tc.name, err, out)
			}
			if out, err := exec.Command(wasmTools, "validate", wasmPath).CombinedOutput(); err != nil {
				t.Fatalf("wasm-tools validate (%s): %v\n%s", tc.name, err, out)
			}
			info, err := os.Stat(wasmPath)
			if err != nil {
				t.Fatal(err)
			}
			// Unshaken hello.zhex was ~170 KiB (browser) / ~180 KiB (wasi);
			// tree-shaking should drop it far below 50 KiB.
			if info.Size() >= 50_000 {
				t.Errorf("%s hello.wasm size = %d bytes, expected < 50000 after tree-shaking", tc.name, info.Size())
			}
			t.Logf("%s hello.wasm size = %d bytes (WAT = %d bytes)", tc.name, info.Size(), len(wat))
		})
	}
}
