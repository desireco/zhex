package lang

import (
	"strings"
	"testing"
)

// TestWatEncodingHashRandomFence pins the #336 compiled-WebAssembly fence:
// the encoding, hash, and random words are not compiled to WebAssembly in
// v1, so every call — and a partial or flow step that names one — fails
// with not-available-in-build naming the word, in both the browser and
// WASI skins.
func TestWatEncodingHashRandomFence(t *testing.T) {
	words := []struct{ word, source string }{
		{"encoding.base64-encode", "print(encoding.base64-encode(bytes.empty()))\n"},
		{"encoding.base64-decode", "let b = encoding.base64-decode(\"Zg==\") try\nprint(b)\n"},
		{"encoding.base64url-encode", "print(encoding.base64url-encode(bytes.empty()))\n"},
		{"encoding.base64url-decode", "let b = encoding.base64url-decode(\"Zg\") try\nprint(b)\n"},
		{"encoding.hex-encode", "print(encoding.hex-encode(bytes.empty()))\n"},
		{"encoding.hex-decode", "let b = encoding.hex-decode(\"00\") try\nprint(b)\n"},
		{"encoding.url-encode", "print(encoding.url-encode(\"a b\"))\n"},
		{"encoding.url-decode", "print(encoding.url-decode(\"a%20b\") try)\n"},
		{"encoding.form-encode", "print(encoding.form-encode(\"a b\"))\n"},
		{"encoding.form-decode", "print(encoding.form-decode(\"a+b\") try)\n"},
		{"hash.sha256", "print(hash.sha256(bytes.empty()))\n"},
		{"hash.hmac-sha256", "print(hash.hmac-sha256(bytes.empty(), bytes.empty()))\n"},
		{"random.secure-bytes", "print(random.secure-bytes(16) try)\n"},
		{"random.secure-int", "print(random.secure-int(1, 9) try)\n"},
		{"random.uuid", "print(random.uuid() try)\n"},
	}
	fences := func(t *testing.T, word, source string, skin WatSkin) {
		t.Helper()
		_, err := CompileWat("main.zhex", source, nil, skin)
		if err == nil {
			t.Fatalf("%s compiled without a fence", word)
		}
		if !strings.Contains(err.Error(), word+" is not available in this build") {
			t.Fatalf("%s: fence does not name the word: %v", word, err)
		}
		if !strings.Contains(err.Error(), "this construct is not compiled by zhex compile yet; run it with zhex run instead") {
			t.Fatalf("%s: fence hint missing: %v", word, err)
		}
		report, ok := Report(err)
		if !ok || !strings.Contains(report, `"code":"not-available-in-build"`) {
			t.Fatalf("%s: fence code missing: %s", word, report)
		}
	}
	for _, build := range []struct {
		name string
		skin WatSkin
	}{{"browser", WatSkinBrowser}, {"wasi", WatSkinWASI}} {
		for _, tc := range words {
			t.Run(tc.word+" "+build.name, func(t *testing.T) {
				fences(t, tc.word, tc.source, build.skin)
			})
		}
	}
	t.Run("partial", func(t *testing.T) {
		fences(t, "encoding.hex-encode", "let hex = encoding.hex-encode _\nprint(hex(bytes.empty()))\n", WatSkinBrowser)
		fences(t, "encoding.base64-decode", "let decode = encoding.base64-decode _\nprint(decode(\"Zg==\") try)\n", WatSkinWASI)
	})
	t.Run("flow step", func(t *testing.T) {
		fences(t, "hash.sha256", "flow bytes.empty()\n    hash.sha256\n    print\n", WatSkinBrowser)
	})
}
