package lang

import (
	"strings"
	"testing"
)

// TestWatFencesProcWordsAndEnvAll pins the compiled-WebAssembly fence for
// #333: proc.run, proc.open-url, and env.all are host seams with no wasm
// implementation, so every call, partial, and flow step fences with
// not-available-in-build naming the word on both skins.
func TestWatFencesProcWordsAndEnvAll(t *testing.T) {
	words := []struct{ word, source string }{
		{"env.all", "let m = env.all()\nprint(map.length(m))\n"},
		{"proc.open-url", "let u = proc.open-url(\"https://example.com\") try\nprint(\"x\")\n"},
		{"proc.run", "let m: Map<String, String> = {}\nlet r = proc.run([\"true\"], \".\", 1000, \"\", 1000, false, true, m) try\nprint(\"x\")\n"},
		// #352: the streaming child-process words fence on both skins too;
		// no Proc value can exist in this build, so the words that take one
		// are pinned through a word's Proc-typed parameter (the annotation
		// alone validates, sharing the File ref repr).
		{"proc.spawn", "let child = proc.spawn([\"true\"], \".\", true, {\"A\": \"1\"}, \"discard\") try\nprint(\"x\")\n"},
		{"proc.write-line", "word send(child: Proc) -> Unit\n    proc.write-line(child, \"x\") try\n\nlet n = 1\nprint(\"x\")\n"},
		{"proc.write-bytes", "word send(child: Proc) -> Unit\n    proc.write-bytes(child, bytes.from-list([1]) try) try\n\nlet n = 1\nprint(\"x\")\n"},
		{"proc.close-stdin", "word finish(child: Proc) -> Unit\n    proc.close-stdin(child)\n\nlet n = 1\nprint(\"x\")\n"},
		{"proc.read-line", "word read(child: Proc) -> Int\n    let v = proc.read-line(child) try\n    1\n\nprint(\"x\")\n"},
		{"proc.wait", "word join(child: Proc) -> Int\n    let v = proc.wait(child) try\n    1\n\nprint(\"x\")\n"},
		{"proc.ended", "word check(child: Proc) -> Int\n    match proc.ended(child)\n        case Option.Some(n)\n            n\n        case Option.None\n            0\n\nprint(\"x\")\n"},
		{"proc.kill", "word stop(child: Proc) -> Unit\n    proc.kill(child)\n\nlet n = 1\nprint(\"x\")\n"},
	}
	for _, skin := range []struct {
		name string
		skin WatSkin
	}{{"browser", WatSkinBrowser}, {"wasi", WatSkinWASI}} {
		for _, tc := range words {
			t.Run(tc.word+" "+skin.name, func(t *testing.T) {
				_, err := CompileWat("main.zhex", tc.source, nil, skin.skin)
				if err == nil {
					t.Fatalf("%s compiled without a fence", tc.word)
				}
				if !strings.Contains(err.Error(), tc.word+" is not available in this build") {
					t.Fatalf("%s: fence does not name the word: %v", tc.word, err)
				}
				if !strings.Contains(err.Error(), "this construct is not compiled by zhex compile yet; run it with zhex run instead") {
					t.Fatalf("%s: fence hint missing: %v", tc.word, err)
				}
				report, ok := Report(err)
				if !ok || !strings.Contains(report, `"code":"not-available-in-build"`) {
					t.Fatalf("%s: fence code missing: %s", tc.word, report)
				}
			})
		}
	}
	t.Run("partial", func(t *testing.T) {
		for _, tc := range []struct{ word, source string }{
			{"env.all", "let f = env.all _\nprint(\"x\")\n"},
			{"proc.open-url", "let f = proc.open-url _\nprint(\"x\")\n"},
			{"proc.run", "let f = proc.run _, _, _, _, _, _, _, _\nprint(\"x\")\n"},
			{"proc.spawn", "let f = proc.spawn _, _, _, _, _\nprint(\"x\")\n"},
			{"proc.read-line", "let f = proc.read-line _, 100\nprint(\"x\")\n"},
			{"proc.wait", "let f = proc.wait _, 100\nprint(\"x\")\n"},
			{"proc.ended", "let f = proc.ended _\nprint(\"x\")\n"},
			{"proc.kill", "let f = proc.kill _\nprint(\"x\")\n"},
		} {
			_, err := CompileWat("main.zhex", tc.source, nil, WatSkinBrowser)
			if err == nil || !strings.Contains(err.Error(), tc.word) {
				t.Fatalf("partial %s fence = %v", tc.word, err)
			}
		}
	})
	t.Run("flow step", func(t *testing.T) {
		_, err := CompileWat("main.zhex", "flow \"https://example.com\"\n    proc.open-url try\n", nil, WatSkinBrowser)
		if err == nil || !strings.Contains(err.Error(), "proc.open-url is not available in this build") {
			t.Fatalf("flow step fence = %v", err)
		}
	})
}

// TestWatStdProcessFencesThroughModule pins how compiled WebAssembly sees
// #345's std/process: the module itself compiles (module words are dead
// until referenced), calls through the wrapper fence at the proc.* words,
// and defaulted options hit the existing general default-expansion fences
// first — no new std/process fence exists.
func TestWatStdProcessFencesThroughModule(t *testing.T) {
	t.Run("module compiles unused", func(t *testing.T) {
		wat, err := CompileWat("main.zhex", "use std/process\nprint(1)\n", nil, WatSkinBrowser)
		if err != nil {
			t.Fatalf("use std/process alone must compile: %v", err)
		}
		if wat == "" {
			t.Fatal("empty WAT")
		}
	})
	for _, skin := range []struct {
		name string
		skin WatSkin
	}{{"browser", WatSkinBrowser}, {"wasi", WatSkinWASI}} {
		t.Run("open-url fences at proc "+skin.name, func(t *testing.T) {
			_, err := CompileWat("main.zhex", `use std/process
let u = process.open-url("https://example.com") try
print("x")
`, nil, skin.skin)
			if err == nil || !strings.Contains(err.Error(), "proc.open-url is not available in this build") {
				t.Fatalf("open-url fence = %v", err)
			}
		})
	}
	t.Run("run fences at proc", func(t *testing.T) {
		_, err := CompileWat("main.zhex", `use std/process
let opts = process.ProcessOptions(workdir: ".", timeout-ms: 1000, stdin: "", max-bytes: 100, merge-stderr: false, inherit-env: false, env: {})
let r = process.run(["true"], opts) try
print("x")
`, nil, WatSkinBrowser)
		if err == nil || !strings.Contains(err.Error(), "proc.run is not available in this build") {
			t.Fatalf("run fence = %v", err)
		}
	})
	t.Run("defaulted run hits the default-expansion fence", func(t *testing.T) {
		_, err := CompileWat("main.zhex", `use std/process
let r = process.run(["true"]) try
print("x")
`, nil, WatSkinBrowser)
		if err == nil || !strings.Contains(err.Error(), "std/process.ProcessOptions is not available in this build") {
			t.Fatalf("defaulted run fence = %v", err)
		}
	})
	t.Run("omitted record fields still reach the proc.run fence", func(t *testing.T) {
		_, err := CompileWat("main.zhex", `use std/process
let opts = process.ProcessOptions(workdir: ".")
let r = process.run(["true"], opts) try
print("x")
`, nil, WatSkinBrowser)
		if err == nil || !strings.Contains(err.Error(), "proc.run is not available in this build") {
			t.Fatalf("omitted-field run fence = %v", err)
		}
	})
}
