package lang

import (
	"bytes"
	"errors"
	"regexp"
	"strings"
	"testing"

	"zhex/internal/zhexrt"
)

// The encoding, hash, and random vocabulary (#336): RFC 4648 base64 and
// base64url, hex, the RFC 3986 versus form percent-encoding contracts,
// SHA-256 and HMAC-SHA256 vectors, and the OS CSPRNG words — in the
// interpreter, with the strict decoder reasons pinned through catch.

func TestEncodingVocabularyVectors(t *testing.T) {
	cases := []struct{ name, source, want string }{
		{"base64 rfc 4648 vectors", `
word enc(text: String) -> String
    encoding.base64-encode(bytes.from-utf8(text))
print(enc(""))
print(enc("f"))
print(enc("fo"))
print(enc("foo"))
print(enc("foob"))
print(enc("fooba"))
print(enc("foobar"))
print(enc("hello"))
print(enc("café"))
`, "\nZg==\nZm8=\nZm9v\nZm9vYg==\nZm9vYmE=\nZm9vYmFy\naGVsbG8=\nY2Fmw6k=\n"},
		{"base64 decode round trips", `
let a = encoding.base64-decode("Zm9vYmFy") try
print(bytes.to-utf8(a) try)
let b = encoding.base64-decode("Zg==") try
print(bytes.to-utf8(b) try)
let c = encoding.base64-decode("") try
print(c)
let d = encoding.base64-decode("AP9BgA==") try
print(encoding.hex-encode(d))
`, "foobar\nf\nbytes(0)\n00ff4180\n"},
		{"base64 alphabet symbols", `
print(encoding.base64-encode(bytes.from-list([251, 255, 254]) try))
print(encoding.hex-encode(encoding.base64-decode("+//+") try))
print(encoding.base64-encode(bytes.from-list([251, 191, 254]) try))
`, "+//+\nfbfffe\n+7/+\n"},
		{"base64url unpadded encode", `
word enc(text: String) -> String
    encoding.base64url-encode(bytes.from-utf8(text))
print(enc(""))
print(enc("f"))
print(enc("fo"))
print(enc("foo"))
print(enc("foob"))
print(enc("fooba"))
print(enc("foobar"))
print(enc("café"))
print(encoding.base64url-encode(bytes.from-list([251, 255, 254]) try))
`, "\nZg\nZm8\nZm9v\nZm9vYg\nZm9vYmE\nZm9vYmFy\nY2Fmw6k\n-__-\n"},
		{"base64url decode padded and unpadded", `
print(bytes.to-utf8(encoding.base64url-decode("Zg") try) try)
print(bytes.to-utf8(encoding.base64url-decode("Zm8") try) try)
print(bytes.to-utf8(encoding.base64url-decode("Zg==") try) try)
print(bytes.to-utf8(encoding.base64url-decode("Zm8=") try) try)
print(bytes.to-utf8(encoding.base64url-decode("Zm9vYg==") try) try)
print(encoding.hex-encode(encoding.base64url-decode("-__-") try))
`, "f\nfo\nf\nfo\nfoob\nfbfffe\n"},
		{"hex encode and decode", `
print(encoding.hex-encode(bytes.empty()))
print(encoding.hex-encode(bytes.from-list([0, 15, 165, 255]) try))
print(encoding.hex-encode(bytes.from-utf8("hello")))
print(encoding.hex-encode(encoding.hex-decode("000FA5FF") try))
print(encoding.hex-encode(encoding.hex-decode("000Fa5Ff") try))
print(encoding.hex-encode(encoding.hex-decode("68656c6c6f") try))
print(bytes.to-utf8(encoding.hex-decode("68656c6c6f") try) try)
print(encoding.hex-decode("") try)
`, "\n000fa5ff\n68656c6c6f\n000fa5ff\n000fa5ff\n68656c6c6f\nhello\nbytes(0)\n"},
		{"url encode", `
print(encoding.url-encode(""))
print(encoding.url-encode("AZaz09-._~"))
print(encoding.url-encode("a b"))
print(encoding.url-encode("a+b"))
print(encoding.url-encode("a*b"))
print(encoding.url-encode("café"))
print(encoding.url-encode("a b/c?d=e&f"))
print(encoding.url-encode("100%"))
print(encoding.url-encode("€ 𝄞"))
`, "\nAZaz09-._~\na%20b\na%2Bb\na%2Ab\ncaf%C3%A9\na%20b%2Fc%3Fd%3De%26f\n100%25\n%E2%82%AC%20%F0%9D%84%9E\n"},
		{"form encode", `
print(encoding.form-encode(""))
print(encoding.form-encode("AZaz09-._~"))
print(encoding.form-encode("a b"))
print(encoding.form-encode("a+b"))
print(encoding.form-encode("a*b"))
print(encoding.form-encode("café"))
print(encoding.form-encode("a b/c?d=e&f"))
print(encoding.form-encode("~!"))
`, "\nAZaz09-._%7E\na+b\na%2Bb\na*b\ncaf%C3%A9\na+b%2Fc%3Fd%3De%26f\n%7E%21\n"},
		{"url and form decode", `
print(encoding.url-decode("a%20b%2Fc%3Fd%3De%26f") try)
print(encoding.url-decode("caf%C3%A9") try)
print(encoding.url-decode("a+b") try)
print(encoding.url-decode("a%2Bb") try)
print(encoding.url-decode("a%2fb") try)
print(encoding.url-decode("") try)
print(encoding.form-decode("a+b%2Fc%3Fd%3De%26f") try)
print(encoding.form-decode("a+b") try)
print(encoding.form-decode("a%2Bb+c") try)
print(encoding.form-decode("%7E%21") try)
print(encoding.form-decode("") try)
`, "a b/c?d=e&f\ncafé\na+b\na+b\na/b\n\na b/c?d=e&f\na b\na+b c\n~!\n\n"},
		{"flow chaining", `
flow bytes.from-utf8("hello")
    encoding.base64-encode
    print
flow bytes.from-utf8("Zhex")
    encoding.hex-encode
    text.upper
    print
let hex = encoding.hex-encode _
print(hex(bytes.from-utf8("ab")))
let decode = encoding.url-decode _
let round = flow "a b"
    encoding.url-encode
    decode try
print(round)
`, "aGVsbG8=\n5A686578\n6162\na b\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := runFile(t, tc.source)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if out != tc.want {
				t.Fatalf("got %q, want %q", out, tc.want)
			}
		})
	}
}

func TestEncodingDecodeErrorsAndReasons(t *testing.T) {
	// caught runs one decoder through catch and prints its code, reason,
	// operation, and the pinned details, so every malformed input's reason
	// is observable from Zhex.
	caught := func(t *testing.T, call, fallback string) string {
		t.Helper()
		source := "let problem = " + call + ` catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    print(error.operation(problem))
    print(error.detail(problem, "offset"))
    print(error.detail(problem, "length"))
    print(error.detail(problem, "limit"))
    print(error.message(problem))
    ` + fallback + `
print(problem)
`
		out, err := runFile(t, source)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return out
	}
	for _, tc := range []struct{ name, call, reason, offset, length, message string }{
		// fallback: the catch handler's value takes the decoder's success
		// type — bytes.empty() for the Bytes decoders, "" for the two
		// String decoders — and prints as the trailing line.
		{"base64 whitespace", "encoding.base64-decode(\"Zm9v\\n\")", "invalid-character", "4", "", "base64 input contains an invalid character at offset 4"},
		{"base64 leading space", "encoding.base64-decode(\" Zm9v\")", "invalid-character", "0", "", "base64 input contains an invalid character at offset 0"},
		{"base64 bad char", "encoding.base64-decode(\"Zm9!\")", "invalid-character", "3", "", "base64 input contains an invalid character at offset 3"},
		{"base64 missing padding", "encoding.base64-decode(\"Zg\")", "bad-padding", "", "", "base64 input has invalid padding"},
		{"base64 bad padding", "encoding.base64-decode(\"Zg=\")", "bad-padding", "", "", "base64 input has invalid padding"},
		{"base64 length one", "encoding.base64-decode(\"A\")", "bad-padding", "", "", "base64 input has invalid padding"},
		{"base64 trailing bits", "encoding.base64-decode(\"Zh==\")", "bad-padding", "", "", "base64 input has invalid padding"},
		{"base64url whitespace", "encoding.base64url-decode(\"Zm9v\\t\")", "invalid-character", "4", "", "base64url input contains an invalid character at offset 4"},
		{"base64url standard alphabet", "encoding.base64url-decode(\"Zm+v\")", "invalid-character", "2", "", "base64url input contains an invalid character at offset 2"},
		{"base64url bad padding", "encoding.base64url-decode(\"Zg=\")", "bad-padding", "", "", "base64url input has invalid padding"},
		{"base64url length one", "encoding.base64url-decode(\"A\")", "bad-padding", "", "", "base64url input has invalid padding"},
		{"base64url trailing bits", "encoding.base64url-decode(\"Zh\")", "bad-padding", "", "", "base64url input has invalid padding"},
		{"hex odd length", "encoding.hex-decode(\"abc\")", "odd-length", "", "3", "hex input has odd length 3"},
		{"hex bad char", "encoding.hex-decode(\"0x41\")", "invalid-character", "1", "", "hex input contains an invalid character at offset 1"},
		{"hex separator", "encoding.hex-decode(\"41 42\")", "invalid-character", "2", "", "hex input contains an invalid character at offset 2"},
		{"url escape at end", "encoding.url-decode(\"a%\")", "invalid-escape", "1", "", "percent-encoded input has an invalid escape at offset 1"},
		{"url short escape", "encoding.url-decode(\"%2\")", "invalid-escape", "0", "", "percent-encoded input has an invalid escape at offset 0"},
		{"url bad hex", "encoding.url-decode(\"a%GG\")", "invalid-escape", "1", "", "percent-encoded input has an invalid escape at offset 1"},
		{"url invalid utf8", "encoding.url-decode(\"%FF\")", "invalid-utf8", "", "", "percent-decoded input is not valid UTF-8"},
		{"url split sequence", "encoding.url-decode(\"%C3%28\")", "invalid-utf8", "", "", "percent-decoded input is not valid UTF-8"},
		{"form escape", "encoding.form-decode(\"a+b%\")", "invalid-escape", "3", "", "percent-encoded input has an invalid escape at offset 3"},
		{"form invalid utf8", "encoding.form-decode(\"%80\")", "invalid-utf8", "", "", "percent-decoded input is not valid UTF-8"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fallback, last := `bytes.empty()`, "bytes(0)"
			if strings.Contains(tc.call, "encoding.url-decode") || strings.Contains(tc.call, "encoding.form-decode") {
				fallback, last = `""`, ""
			}
			got := caught(t, tc.call, fallback)
			want := "encoding-decode\n" + tc.reason + "\n" + tc.call[:strings.Index(tc.call, "(")] + "\n" + tc.offset + "\n" + tc.length + "\n\n" + tc.message + "\n" + last + "\n"
			if got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
	// The 64 MiB cap fails inside the Result before allocation.
	out, err := runFile(t, `let big = text.repeat("AAAA", 22369622)
let decoded = encoding.base64-decode(big) catch problem
    print(error.code(problem))
    print(error.detail(problem, "reason"))
    print(error.detail(problem, "limit"))
    print(error.message(problem))
    bytes.empty()
print(decoded)
`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "encoding-decode\ntoo-large\n67108864\ndecoded bytes exceed the 64 MiB limit\nbytes(0)\n" {
		t.Fatalf("too-large: %q", out)
	}
	// An unhandled decoder failure propagates as a top-level try with the
	// code and the learn URL.
	_, err = runFile(t, "let b = encoding.hex-decode(\"zz\") try\nprint(b)\n")
	code, message := codeOf(t, err)
	if code != "encoding-decode" || message != "hex input contains an invalid character at offset 0" {
		t.Fatalf("unhandled: code %s message %q", code, message)
	}
	if !strings.Contains(err.Error(), "learn: https://desireco.github.io/zhex/errors.html#encoding-decode") {
		t.Fatalf("missing learn line: %v", err)
	}
}

func TestEncodingLargeRoundTrip(t *testing.T) {
	out, err := runFile(t, `let text = text.repeat("ab", 600000)
let raw = bytes.from-utf8(text)
print(bytes.length(raw))
let encoded = encoding.base64-encode(raw)
print(text.length(encoded))
print(encoding.base64-encode(encoding.base64-decode(encoded) try) == encoded)
let hexed = encoding.hex-encode(raw)
print(text.length(hexed))
print(encoding.hex-encode(encoding.hex-decode(hexed) try) == hexed)
let urled = encoding.base64url-encode(raw)
print(text.length(urled))
print(encoding.base64url-encode(encoding.base64url-decode(urled) try) == urled)
print(bytes.at(raw, 1199999))
print(bytes.at(encoding.base64-decode(encoded) try, 1199999))
`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "1200000\n1600000\ntrue\n2400000\ntrue\n1600000\ntrue\n98\n98\n" {
		t.Fatalf("got %q", out)
	}
}

func TestHashVocabularyVectors(t *testing.T) {
	out, err := runFile(t, `word hex(data: Bytes) -> String
    encoding.hex-encode(data)
print(hex(hash.sha256(bytes.from-utf8(""))))
print(hex(hash.sha256(bytes.from-utf8("abc"))))
print(hex(hash.sha256(bytes.from-utf8("abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq"))))
print(hex(hash.sha256(bytes.from-utf8("abcdefghbcdefghicdefghijdefghijkefghijklfghijklmghijklmnhijklmnoijklmnopjklmnopqklmnopqrlmnopqrsmnopqrstnopqrstu"))))
print(hex(hash.sha256(bytes.from-utf8(text.repeat("a", 1000000)))))
print(bytes.length(hash.sha256(bytes.empty())))
print(bytes.length(hash.hmac-sha256(bytes.empty(), bytes.empty())))
print(encoding.base64url-encode(hash.sha256(bytes.from-utf8("abc"))))
print(encoding.base64url-encode(hash.sha256(bytes.from-utf8(""))))
`)
	if err != nil {
		t.Fatal(err)
	}
	want := "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855\n" +
		"ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad\n" +
		"248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1\n" +
		"cf5b16a778af8380036ce59e7b0492370b249b11e8f07a51afac45037afee9d1\n" +
		"cdc76e5c9914fb9281a1c7e284d73e67f1809a48a497200e046d39ccc7112cd0\n" +
		"32\n32\nungWv48Bz-pBQUDeXa4iI7ADYaOWF3qctBD_YfIAFa0\n47DEQpj8HBSa-_TImW-5JCeuQeRkm5NMpJWZG3hSuFU\n"
	if out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
	// RFC 4231 cases 1-4 use keys and data that are not all UTF-8 text, so
	// they arrive through bytes.from-list.
	out, err = runFile(t, `word hex(data: Bytes) -> String
    encoding.hex-encode(data)
word repeat(value: Int, count: Int) -> Bytes
    var xs: List<Int> = []
    for i in range(0, count)
        xs = list.append(xs, value)
    bytes.from-list(xs) try
print(hex(hash.hmac-sha256(repeat(11, 20) try, bytes.from-utf8("Hi There"))))
print(hex(hash.hmac-sha256(bytes.from-utf8("Jefe"), bytes.from-utf8("what do ya want for nothing?"))))
print(hex(hash.hmac-sha256(repeat(170, 20) try, repeat(221, 50) try)))
print(hex(hash.hmac-sha256(bytes.from-list([1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25]) try, repeat(205, 50) try)))
print(hex(hash.hmac-sha256(repeat(170, 131) try, bytes.from-utf8("Test Using Larger Than Block-Size Key - Hash Key First"))))
print(hex(hash.hmac-sha256(bytes.from-utf8("key"), bytes.from-utf8("data"))))
print(hash.sha256(bytes.from-utf8("a")) == hash.sha256(bytes.from-utf8("a")))
print(hash.sha256(bytes.from-utf8("a")) == hash.sha256(bytes.from-utf8("b")))
print(hash.hmac-sha256(bytes.from-utf8("key"), bytes.from-utf8("data")) == hash.hmac-sha256(bytes.from-utf8("data"), bytes.from-utf8("key")))
flow bytes.from-utf8("abc")
    hash.sha256
    encoding.hex-encode
    print
`)
	if err != nil {
		t.Fatal(err)
	}
	want = "b0344c61d8db38535ca8afceaf0bf12b881dc200c9833da726e9376c2e32cff7\n" +
		"5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843\n" +
		"773ea91e36800e46854db8ebd09181a72959098b3ef8c122d9635514ced565fe\n" +
		"82558a389a443c0ea4cc819899f2083a85f0faa3e578f8077a2e3ff46729665b\n" +
		"60e431591ee0b67f0d8a26aacbf5b77f8e0bc6213728c5140546040f0ee37f54\n" +
		"5031fe3d989c6d1537a013fa6e739da23463fdaec3b70137d828e36ace221bd0\n" +
		"true\nfalse\nfalse\nba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad\n"
	if out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
}

var uuidShape = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestRandomVocabulary(t *testing.T) {
	out, err := runFile(t, `print(random.secure-bytes(0) try)
print(bytes.length(random.secure-bytes(1) try))
print(bytes.length(random.secure-bytes(64) try))
print(bytes.length(random.secure-bytes(1048576) try))
print(random.secure-int(5, 5) try)
print(random.secure-int(-7, -7) try)
for i in range(0, 200)
    let n = random.secure-int(-10, -1) try
    if n < -10 or n > -1
        console.fail("out of range")
    let m = random.secure-int(-5, 5) try
    if m < -5 or m > 5
        console.fail("out of range")
    let w = random.secure-int(-170141183460469231731687303715884105728, 170141183460469231731687303715884105727) try
    if w < -170141183460469231731687303715884105728 or w > 170141183460469231731687303715884105727
        console.fail("out of range")
print(random.secure-int(170141183460469231731687303715884105727, 170141183460469231731687303715884105727) try)
print(random.secure-int(-170141183460469231731687303715884105728, -170141183460469231731687303715884105728) try)
var seen = [0, 0, 0, 0, 0, 0, 0, 0, 0, 0]
for i in range(0, 2000)
    let d = random.secure-int(0, 9) try
    seen[d] = seen[d] + 1
var all = true
for count in seen
    if count == 0
        all = false
print(all)
let id = random.uuid() try
print(text.length(id))
print(text.code-at(id, 8) == 45 and text.code-at(id, 13) == 45 and text.code-at(id, 18) == 45 and text.code-at(id, 23) == 45)
print(text.slice(id, 14, 15) == "4")
let variant = text.slice(id, 19, 20)
print(variant == "8" or variant == "9" or variant == "a" or variant == "b")
print(text.lower(id) == id)
let again = random.uuid() try
print(id == again)
let raw = random.secure-bytes(32) try
print(encoding.base64url-encode(raw) |> text.length)
print(encoding.base64url-encode(hash.sha256(bytes.from-utf8("verifier"))) |> text.length)
`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "bytes(0)\n1\n64\n1048576\n5\n-7\n170141183460469231731687303715884105727\n-170141183460469231731687303715884105728\ntrue\n36\ntrue\ntrue\ntrue\ntrue\nfalse\n43\n43\n" {
		t.Fatalf("got %q", out)
	}
	// Invalid arguments fail inside the Result with the word as operation.
	out, err = runFile(t, `let a = random.secure-bytes(-1) catch p
    print(error.code(p))
    print(error.detail(p, "reason"))
    print(error.detail(p, "limit"))
    print(error.operation(p))
    print(error.message(p))
    bytes.empty()
print(a)
let b = random.secure-bytes(1048577) catch p
    print(error.message(p))
    bytes.empty()
print(b)
let c = random.secure-bytes(170141183460469231731687303715884105727) catch p
    print(error.message(p))
    bytes.empty()
print(c)
let d = random.secure-int(1, 0) catch p
    print(error.code(p))
    print(error.detail(p, "reason"))
    print(error.detail(p, "limit"))
    print(error.operation(p))
    print(error.message(p))
    0
print(d)
let e = random.secure-int(170141183460469231731687303715884105727, -170141183460469231731687303715884105728) catch p
    print(error.message(p))
    0
print(e)
`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "random-error\ninvalid-argument\n1048576\nrandom.secure-bytes\nrandom.secure-bytes count must be between 0 and 1048576, found -1\nbytes(0)\nrandom.secure-bytes count must be between 0 and 1048576, found 1048577\nbytes(0)\nrandom.secure-bytes count must be between 0 and 1048576, found 170141183460469231731687303715884105727\nbytes(0)\nrandom-error\ninvalid-argument\n\nrandom.secure-int\nrandom.secure-int requires min <= max\n0\nrandom.secure-int requires min <= max\n0\n" {
		t.Fatalf("got %q", out)
	}
	// A live UUID matches the version 4 shape.
	out, err = runFile(t, "print(random.uuid() try)\n")
	if err != nil {
		t.Fatal(err)
	}
	if !uuidShape.MatchString(strings.TrimSpace(out)) {
		t.Fatalf("uuid %q is not a lowercase v4 string", out)
	}
	// An unhandled failure carries the code and the learn URL.
	_, err = runFile(t, "let b = random.secure-bytes(-1) try\nprint(b)\n")
	code, message := codeOf(t, err)
	if code != "random-error" || message != "random.secure-bytes count must be between 0 and 1048576, found -1" {
		t.Fatalf("unhandled: code %s message %q", code, message)
	}
	if !strings.Contains(err.Error(), "learn: https://desireco.github.io/zhex/errors.html#random-error") {
		t.Fatalf("missing learn line: %v", err)
	}
	// An entropy failure lives inside the Result for all three words, and
	// the degenerate calls never touch the source.
	saved := zhexrt.RandomReader
	zhexrt.RandomReader = failingEntropy{}
	t.Cleanup(func() { zhexrt.RandomReader = saved })
	out, err = runFile(t, `let a = random.secure-bytes(16) catch p
    print(error.code(p))
    print(error.detail(p, "reason"))
    print(error.message(p))
    bytes.empty()
print(a)
let b = random.secure-int(1, 10) catch p
    print(error.detail(p, "reason"))
    print(error.message(p))
    0
print(b)
let c = random.uuid() catch p
    print(error.detail(p, "reason"))
    print(error.message(p))
    ""
print(c)
print(random.secure-int(7, 7) try)
print(random.secure-bytes(0) try)
`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "random-error\nentropy\nrandom.secure-bytes could not read OS entropy\nbytes(0)\nentropy\nrandom.secure-int could not read OS entropy\n0\nentropy\nrandom.uuid could not read OS entropy\n\n7\nbytes(0)\n" {
		t.Fatalf("entropy: %q", out)
	}
}

type failingEntropy struct{}

func (failingEntropy) Read([]byte) (int, error) { return 0, errors.New("entropy source unavailable") }

func TestEncodingHashRandomPartialsAndInference(t *testing.T) {
	out, err := runFile(t, `let hex = encoding.hex-encode _
print(hex(bytes.from-utf8("ab")))
let decode = encoding.base64-decode _
print(bytes.to-utf8(decode("aGVsbG8=") try) try)
let b64 = encoding.base64-encode _
print(b64(bytes.from-list([0, 0, 0]) try))
let b64url = encoding.base64url-encode _
print(b64url(bytes.from-list([251, 255, 254]) try))
let url = encoding.url-encode _
print(url("a b"))
let form = encoding.form-encode _
print(form("a b"))
let sha = hash.sha256 _
print(bytes.length(sha(bytes.empty())))
let mac = hash.hmac-sha256 _, bytes.from-utf8("data")
print(encoding.hex-encode(mac(bytes.from-utf8("key"))))
let mac2 = hash.hmac-sha256 bytes.from-utf8("Jefe"), _
print(encoding.hex-encode(mac2(bytes.from-utf8("what do ya want for nothing?"))))
let sixteen = random.secure-bytes _
print(bytes.length(sixteen(16) try))
let die = random.secure-int _, 9
let roll = die(0) try
print(roll >= 0 and roll <= 9)
let decodeurl = encoding.url-decode _
print(decodeurl("a%20b") try)
let decodeform = encoding.form-decode _
print(decodeform("a+b") try)
let hexdecode = encoding.hex-decode _
print(encoding.hex-encode(hexdecode("00ff") try))
let b64decode = encoding.base64url-decode _
print(encoding.hex-encode(b64decode("-__-") try))
let round = flow "a b"
    encoding.url-encode
    decodeurl try
print(round)
flow bytes.from-utf8("abc")
    hash.sha256
    encoding.hex-encode
    text.upper
    print
`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "6162\nhello\nAAAA\n-__-\na%20b\na+b\n32\n5031fe3d989c6d1537a013fa6e739da23463fdaec3b70137d828e36ace221bd0\n5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843\n16\ntrue\na b\na b\n00ff\nfbfffe\na b\nBA7816BF8F01CFEA414140DE5DAE2223B00361A396177A9CB410FF61F20015AD\n" {
		t.Fatalf("got %q", out)
	}
	// A try that can escape infers the effective Result signature, and the
	// total words keep their plain success types.
	source := `word decode64(text: String) -> Bytes
    encoding.base64-decode(text) try
word digest(text: String) -> String
    encoding.hex-encode(hash.sha256(bytes.from-utf8(text)))
word nonce() -> Bytes
    random.secure-bytes(16) try
word id() -> String
    random.uuid() try
word unescape(text: String) -> String
    encoding.url-decode(text) try
word draw-in(min: Int, max: Int) -> Int
    random.secure-int(min, max) try
`
	out, err = runFile(t, source+"print(bytes.to-utf8(decode64(\"aGVsbG8=\") try) try)\nprint(digest(\"abc\"))\nprint(bytes.length(nonce() try))\nprint(text.length(id() try))\nprint(unescape(\"a%20b\") try)\nprint(draw-in(7, 7) try)\n")
	if err != nil {
		t.Fatal(err)
	}
	if out != "hello\nba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad\n16\n36\na b\n7\n" {
		t.Fatalf("got %q", out)
	}
	p, err := Compile("file.zhex", source)
	if err != nil {
		t.Fatal(err)
	}
	signatures := map[string]string{}
	for _, w := range p.words {
		signatures[w.name] = string(w.result)
	}
	for name, want := range map[string]string{"decode64": "Result<Bytes, Error>", "digest": "String", "nonce": "Result<Bytes, Error>", "id": "Result<String, Error>", "unescape": "Result<String, Error>", "draw-in": "Result<Int, Error>"} {
		if signatures[name] != want {
			t.Errorf("%s infers %q, want %q", name, signatures[name], want)
		}
	}
}

func TestEncodingDiagnosticsAndReserved(t *testing.T) {
	cases := []struct{ name, source, code, contains string }{
		{"base64 encode wrong type", "print(encoding.base64-encode(\"x\"))\n", "argument-type", "argument 1 of encoding.base64-encode requires type Bytes, found String"},
		{"hex decode wrong type", "print(encoding.hex-decode(1) try)\n", "argument-type", "argument 1 of encoding.hex-decode requires type String, found Int"},
		{"url encode wrong type", "print(encoding.url-encode(true))\n", "argument-type", "argument 1 of encoding.url-encode requires type String, found Bool"},
		{"sha wrong type", "print(hash.sha256(\"x\"))\n", "argument-type", "argument 1 of hash.sha256 requires type Bytes, found String"},
		{"hmac arity", "print(hash.hmac-sha256(bytes.empty()))\n", "argument-count", "argument-count"},
		{"hmac argument order", "print(hash.hmac-sha256(bytes.empty(), \"data\"))\n", "argument-type", "argument 2 of hash.hmac-sha256 requires type Bytes, found String"},
		{"secure bytes wrong type", "print(random.secure-bytes(\"4\") try)\n", "argument-type", "argument 1 of random.secure-bytes requires type Int, found String"},
		{"secure int arity", "print(random.secure-int(1) try)\n", "argument-count", "argument-count"},
		{"uuid arity", "print(random.uuid(1) try)\n", "argument-count", "argument-count"},
		{"try on total encoder", "print(encoding.hex-encode(bytes.empty()) try)\n", "try-input", "try requires a Result"},
		{"try on sha", "print(hash.sha256(bytes.empty()) try)\n", "try-input", "try requires a Result"},
		{"try on url encode", "print(encoding.url-encode(\"a\") try)\n", "try-input", "try requires a Result"},
		{"print rejects result", "print(encoding.hex-decode(\"00\"))\n", "print-type", "print does not support type Result<Bytes, Error>"},
		{"unhandled decoder result", "let b = encoding.hex-decode(\"00\")\nprint(b)\n", "unhandled-result", "unhandled-result"},
		{"use encoding reserved", "use encoding\n", "use-reserved", "encoding"},
		{"use hash reserved", "use hash\n", "use-reserved", "hash"},
		{"use random reserved", "use random\n", "use-reserved", "random"},
		{"use std encoding reserved", "use std/encoding\n", "use-reserved", "encoding"},
		{"use std hash reserved", "use std/hash\n", "use-reserved", "hash"},
		{"use std random reserved", "use std/random\n", "use-reserved", "random"},
		{"typo suggests hex-encode", "print(encoding.hex-encod(bytes.empty()))\n", "unknown-word", "encoding.hex-encode"},
		{"typo suggests sha256", "print(hash.sha25(bytes.empty()))\n", "unknown-word", "hash.sha256"},
		{"typo suggests uuid", "print(random.uud() try)\n", "unknown-word", "random.uuid"},
		{"partial one hole short", "let f = random.secure-int _\nprint(1)\n", "argument-count", "argument-count"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := runFile(t, tc.source)
			if err == nil {
				t.Fatalf("unexpected success: %q", out)
			}
			code, _ := codeOf(t, err)
			if code != tc.code || !strings.Contains(err.Error(), tc.contains) {
				t.Fatalf("got code %s, error %v; want %s containing %q", code, err, tc.code, tc.contains)
			}
		})
	}
}

func TestReplEncodingVocabulary(t *testing.T) {
	found := map[string]bool{}
	for _, w := range HostWords() {
		found[w] = true
	}
	for _, w := range []string{"encoding.base64-encode", "encoding.base64-decode", "encoding.base64url-encode", "encoding.base64url-decode", "encoding.hex-encode", "encoding.hex-decode", "encoding.url-encode", "encoding.url-decode", "encoding.form-encode", "encoding.form-decode", "hash.sha256", "hash.hmac-sha256", "random.secure-bytes", "random.secure-int", "random.uuid"} {
		if !found[w] {
			t.Errorf("HostWords missing %s", w)
		}
	}
	var out bytes.Buffer
	s := NewSession(strings.NewReader(""), &out, nil, nil)
	echo, err := s.Enter("let h = hash.sha256(bytes.from-utf8(\"abc\"))\n")
	if err != nil || echo != "" {
		t.Fatalf("let echo = %q, err = %v", echo, err)
	}
	echo, err = s.Enter("h\n")
	if err != nil || echo != "bytes(32)" {
		t.Fatalf("hash echo = %q, err = %v", echo, err)
	}
	echo, err = s.Enter("encoding.hex-encode(h)\n")
	if err != nil || echo != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("hex echo = %q, err = %v", echo, err)
	}
	out.Reset()
	echo, err = s.Enter(`let outcome = encoding.url-decode("a%") catch problem
    print(error.detail(problem, "reason"))
    print(error.message(problem))
    error.code(problem)
`)
	if err != nil || echo != "" || out.String() != "invalid-escape\npercent-encoded input has an invalid escape at offset 1\n" {
		t.Fatalf("caught entry: echo = %q, output = %q, err = %v", echo, out.String(), err)
	}
	echo, err = s.Enter("outcome\n")
	if err != nil || echo != "encoding-decode" {
		t.Fatalf("outcome echo = %q, err = %v", echo, err)
	}
	echo, err = s.Enter("random.secure-int(3, 3) try\n")
	if err != nil || echo != "3" {
		t.Fatalf("secure-int echo = %q, err = %v", echo, err)
	}
}

// TestInspectEncodingHashRandomCompletionsAndHover pins the tooling side of
// the vocabulary: namespace completions come from hostWords and hover
// renders the checker's signature for the new words.
func TestInspectEncodingHashRandomCompletionsAndHover(t *testing.T) {
	source := `let digest = hash.sha256(bytes.from-utf8("a"))
let id = random.uuid() try
print(encoding.base64url-encode(digest))
`
	info, err := Inspect("/proj/main.zhex", source, func(string) (ModuleSource, bool) { return ModuleSource{}, false })
	if err != nil {
		t.Fatalf("Inspect failed: %v", err)
	}
	for ns, members := range map[string][]string{
		"encoding.": {"base64-encode", "base64-decode", "base64url-encode", "base64url-decode", "hex-encode", "hex-decode", "url-encode", "url-decode", "form-encode", "form-decode"},
		"hash.":     {"sha256", "hmac-sha256"},
		"random.":   {"secure-bytes", "secure-int", "uuid"},
	} {
		items := info.CompletionsAt(1, 1, ns)
		labels := make(map[string]bool, len(items))
		for _, item := range items {
			labels[item.Label] = true
		}
		for _, want := range members {
			if !labels[want] {
				t.Errorf("%s completions missing %q: %+v", ns, want, items)
			}
		}
		if len(labels) != len(members) {
			t.Errorf("%s completions = %d items, want exactly the %d namespace words", ns, len(labels), len(members))
		}
	}
	for _, tc := range []struct {
		line, col int
		want      string
	}{
		{1, 14, "(built-in) hash.sha256 -> Bytes"},
		{2, 10, "(built-in) random.uuid -> Result<String, Error>"},
		{3, 7, "(built-in) encoding.base64url-encode -> String"},
	} {
		if h, ok := info.HoverAt(tc.line, tc.col); !ok || !strings.Contains(h.Contents, tc.want) {
			t.Errorf("hover at %d:%d = %q, want %q", tc.line, tc.col, h.Contents, tc.want)
		}
	}
}
