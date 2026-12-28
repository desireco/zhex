package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"zhex/internal/lang"
)

// TestEngineEncodingHashRandom pins #336 in the browser engine: the
// interpreter-backed engine carries the encoding and hash vectors and the
// random words (crypto/rand reads Web Crypto under GOOS=js), with caught
// decoder and argument errors reporting the same codes, reasons, and
// operations as the interpreter.
func TestEngineEncodingHashRandom(t *testing.T) {
	t.Parallel()
	engineModule(t)
	deterministic := `word hex(data: Bytes) -> String
    encoding.hex-encode(data)
print(encoding.base64-encode(bytes.from-utf8("foobar")))
print(encoding.base64url-encode(bytes.from-utf8("foobar")))
print(bytes.to-utf8(encoding.base64-decode("Zm9vYmFy") try) try)
print(bytes.to-utf8(encoding.base64url-decode("Zg==") try) try)
print(encoding.hex-encode(bytes.from-list([0, 255, 65]) try))
print(encoding.hex-encode(encoding.hex-decode("000FA5FF") try))
print(encoding.url-encode("a b/c?d=e&f"))
print(encoding.form-encode("a b/c?d=e&f"))
print(encoding.url-decode("a%20b%2Fc%3Fd%3De%26f") try)
print(encoding.form-decode("a+b%2Fc%3Fd%3De%26f") try)
print(hex(hash.sha256(bytes.from-utf8("abc"))))
print(hex(hash.hmac-sha256(bytes.from-utf8("Jefe"), bytes.from-utf8("what do ya want for nothing?"))))
let a = encoding.base64-decode("Zg") catch p
    print(error.code(p) + " " + error.detail(p, "reason") + " " + error.operation(p))
    bytes.empty()
print(a)
let b = encoding.hex-decode("0x41") catch p
    print(error.detail(p, "reason") + " " + error.detail(p, "offset"))
    bytes.empty()
print(b)
let c = encoding.url-decode("%FF") catch p
    print(error.detail(p, "reason"))
    ""
print(c)
`
	shapes := `print(random.secure-bytes(0) try)
print(bytes.length(random.secure-bytes(16) try))
print(random.secure-int(5, 5) try)
print(random.secure-int(-10, -1) try >= -10)
print(random.secure-int(0, 9) try <= 9)
let id = random.uuid() try
print(text.length(id))
print(text.slice(id, 14, 15) == "4")
print(text.code-at(id, 8) == 45 and text.code-at(id, 13) == 45 and text.code-at(id, 18) == 45 and text.code-at(id, 23) == 45)
let a = random.secure-bytes(-1) catch p
    print(error.code(p) + " " + error.detail(p, "reason") + " " + error.detail(p, "limit"))
    print(error.message(p))
    bytes.empty()
print(a)
let b = random.secure-int(1, 0) catch p
    print(error.detail(p, "reason") + " " + error.operation(p))
    0
print(b)
`
	for _, tc := range []struct{ name, source string }{{"vectors", deterministic}, {"random shapes", shapes}} {
		t.Run(tc.name, func(t *testing.T) {
			var interpreted bytes.Buffer
			if err := lang.Run("probe.zhex", tc.source, strings.NewReader(""), &interpreted); err != nil {
				t.Fatalf("interpreter run: %v", err)
			}
			result := runProbe(t, tc.source, "")
			if result.Output != interpreted.String() {
				t.Fatalf("engine output %q, want interpreter %q", result.Output, interpreted.String())
			}
			if result.Exit != 0 {
				t.Fatalf("engine exit %d, want 0; diagnostics %q", result.Exit, result.Diagnostics)
			}
		})
	}
	t.Run("unhandled random error report", func(t *testing.T) {
		result := runProbe(t, "let b = random.secure-bytes(-1) try\nprint(b)\n", "")
		if result.Exit != 1 || result.Output != "" {
			t.Fatalf("engine exit %d output %q, want a failed run", result.Exit, result.Output)
		}
		var report struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			URL     string `json:"url"`
		}
		if err := json.Unmarshal([]byte(result.Report), &report); err != nil {
			t.Fatalf("report %q: %v", result.Report, err)
		}
		if report.Code != "random-error" || report.Message != "random.secure-bytes count must be between 0 and 1048576, found -1" || report.URL != "https://desireco.github.io/zhex/errors.html#random-error" {
			t.Fatalf("report %q", result.Report)
		}
	})
}
