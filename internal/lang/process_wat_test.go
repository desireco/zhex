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
