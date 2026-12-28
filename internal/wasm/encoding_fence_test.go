package wasm

import (
	"path/filepath"
	"strings"
	"testing"

	"zhex/internal/lang"
)

// TestEncodingHashRandomWasmFence pins the #336 gate: the encoding, hash,
// and random words are fenced out of compiled WebAssembly in v1, so a
// program using one fails with not-available-in-build naming the word
// before any tool runs — in the browser and WASI skins alike, for plain
// calls and partials.
func TestEncodingHashRandomWasmFence(t *testing.T) {
	t.Parallel()
	calls := []struct{ word, source string }{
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
		{"encoding.hex-encode", "let hex = encoding.hex-encode _\nprint(hex(bytes.empty()))\n"},
	}
	for _, tc := range calls {
		t.Run(tc.source, func(t *testing.T) {
			for _, skin := range []lang.WatSkin{lang.WatSkinBrowser, lang.WatSkinWASI} {
				err := Compile("fence.zhex", tc.source, filepath.Join(t.TempDir(), "out.wasm"), nil, skin)
				if err == nil {
					t.Fatalf("%s compiled without a fence", tc.word)
				}
				if !strings.Contains(err.Error(), tc.word+" is not available in this build") {
					t.Fatalf("%s: fence does not name the word: %v", tc.word, err)
				}
			}
		})
	}
}
