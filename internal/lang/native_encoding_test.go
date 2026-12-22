package lang

import (
	"strconv"
	"strings"
	"testing"
)

// TestNativeEncodingEmission pins the emitted Go for the encoding, hash,
// and random words (#336): every word compiles (no not-available-in-build
// fence) to its zhexrt body, and the Result-returning ones carry the word
// as the operation through zhexrt.WithOperation.
func TestNativeEncodingEmission(t *testing.T) {
	source := `let b = bytes.from-utf8("abc")
print(encoding.base64-encode(b))
print(encoding.base64-decode("Zg==") try)
print(encoding.base64url-encode(b))
print(encoding.base64url-decode("Zg") try)
print(encoding.hex-encode(b))
print(encoding.hex-decode("616263") try)
print(encoding.url-encode("a b"))
print(encoding.url-decode("a%20b") try)
print(encoding.form-encode("a b"))
print(encoding.form-decode("a+b") try)
print(hash.sha256(b))
print(hash.hmac-sha256(b, b))
print(random.secure-bytes(16) try)
print(random.secure-int(1, 9) try)
print(random.uuid() try)
`
	goSource, err := compileNative(t, source)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"zhexrt.Base64Encode(",
		"zhexrt.WithOperation(zhexrt.Base64Decode(",
		"zhexrt.Base64URLEncode(",
		"zhexrt.WithOperation(zhexrt.Base64URLDecode(",
		"zhexrt.HexEncode(",
		"zhexrt.WithOperation(zhexrt.HexDecode(",
		"zhexrt.URLEncode(",
		"zhexrt.WithOperation(zhexrt.URLDecode(",
		"zhexrt.FormEncode(",
		"zhexrt.WithOperation(zhexrt.FormDecode(",
		"zhexrt.SHA256(",
		"zhexrt.HMACSHA256(",
		"zhexrt.WithOperation(zhexrt.SecureBytes(",
		"zhexrt.WithOperation(zhexrt.SecureInt(",
		"zhexrt.WithOperation(zhexrt.UUID(",
	} {
		if !strings.Contains(goSource, want) {
			t.Fatalf("emitted Go misses %q:\n%s", want, goSource)
		}
	}
	// The operation is the word itself, so error.operation matches the
	// interpreter after a propagation.
	for _, word := range []string{"encoding.base64-decode", "encoding.base64url-decode", "encoding.hex-decode", "encoding.url-decode", "encoding.form-decode", "random.secure-bytes", "random.secure-int", "random.uuid"} {
		if !strings.Contains(goSource, "), "+strconv.Quote(word)+")") {
			t.Fatalf("emitted Go misses the %s operation wrapper:\n%s", word, goSource)
		}
	}
	// The total words carry no wrapper.
	for _, word := range []string{"Base64Encode", "Base64URLEncode", "HexEncode", "URLEncode", "FormEncode", "SHA256", "HMACSHA256"} {
		if strings.Contains(goSource, "zhexrt.WithOperation(zhexrt."+word+"(") {
			t.Fatalf("total word %s is wrapped:\n%s", word, goSource)
		}
	}
}

func quote(s string) string { return "\"" + s + "\"" }

// TestNativeEncodingPartials compiles decoder and hash partials to Go
// closures whose invocation keeps the Result shape.
func TestNativeEncodingPartials(t *testing.T) {
	source := `let hex = encoding.hex-encode _
let decode = encoding.base64-decode _
let mac = hash.hmac-sha256 _, bytes.from-utf8("data")
let sixteen = random.secure-bytes _
let die = random.secure-int _, 9
print(hex(bytes.from-utf8("ab")))
print(bytes.length(decode("Zg==") try))
print(bytes.length(mac(bytes.from-utf8("key"))))
print(bytes.length(sixteen(16) try))
print(die(0) try)
let bad = decode("Zg") catch problem
    print(error.code(problem))
    print(error.operation(problem))
    bytes.empty()
print(bad)
`
	goSource, err := compileNative(t, source)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"func(__a0 zhexrt.Bytes) string",
		"func(__a0 string) zhexrt.Result[zhexrt.Bytes]",
		"zhexrt.WithOperation(zhexrt.Base64Decode(",
		"zhexrt.WithOperation(zhexrt.SecureInt(",
	} {
		if !strings.Contains(goSource, want) {
			t.Fatalf("emitted Go misses %q:\n%s", want, goSource)
		}
	}
}
