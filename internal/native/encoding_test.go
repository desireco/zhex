package native

import "testing"

// The encoding, hash, and random words (#336) compile to the shared
// zhexrt bodies: every deterministic vector and caught decoder error must
// match the interpreter byte-for-byte, and the random words print only
// deterministic properties (shapes, ranges, caught errors) so the
// differential rows never compare entropy.

func TestNativeEncodingHashVectors(t *testing.T) {
	t.Parallel()
	diffCase(t, "encoding-vectors", `word hex(data: Bytes) -> String
    encoding.hex-encode(data)
print(encoding.base64-encode(bytes.from-utf8("")))
print(encoding.base64-encode(bytes.from-utf8("f")))
print(encoding.base64-encode(bytes.from-utf8("fo")))
print(encoding.base64-encode(bytes.from-utf8("foo")))
print(encoding.base64-encode(bytes.from-utf8("foob")))
print(encoding.base64-encode(bytes.from-utf8("fooba")))
print(encoding.base64-encode(bytes.from-utf8("foobar")))
print(encoding.base64-encode(bytes.from-list([251, 255, 254]) try))
print(encoding.base64url-encode(bytes.from-utf8("")))
print(encoding.base64url-encode(bytes.from-utf8("f")))
print(encoding.base64url-encode(bytes.from-utf8("fo")))
print(encoding.base64url-encode(bytes.from-utf8("foo")))
print(encoding.base64url-encode(bytes.from-utf8("foob")))
print(encoding.base64url-encode(bytes.from-utf8("fooba")))
print(encoding.base64url-encode(bytes.from-utf8("foobar")))
print(encoding.base64url-encode(bytes.from-list([251, 255, 254]) try))
print(bytes.to-utf8(encoding.base64-decode("Zm9vYmFy") try) try)
print(bytes.to-utf8(encoding.base64-decode("Zg==") try) try)
print(encoding.base64-decode("") try)
print(hex(encoding.base64-decode("AP9BgA==") try))
print(hex(encoding.base64-decode("+//+") try))
print(bytes.to-utf8(encoding.base64url-decode("Zg") try) try)
print(bytes.to-utf8(encoding.base64url-decode("Zm8") try) try)
print(bytes.to-utf8(encoding.base64url-decode("Zg==") try) try)
print(bytes.to-utf8(encoding.base64url-decode("Zm8=") try) try)
print(bytes.to-utf8(encoding.base64url-decode("Zm9vYg==") try) try)
print(hex(encoding.base64url-decode("-__-") try))
print(encoding.hex-encode(bytes.empty()))
print(encoding.hex-encode(bytes.from-list([0, 15, 165, 255]) try))
print(encoding.hex-encode(bytes.from-utf8("hello")))
print(hex(encoding.hex-decode("000FA5FF") try))
print(hex(encoding.hex-decode("000Fa5Ff") try))
print(bytes.to-utf8(encoding.hex-decode("68656c6c6f") try) try)
print(encoding.hex-decode("") try)
print(encoding.url-encode(""))
print(encoding.url-encode("AZaz09-._~"))
print(encoding.url-encode("a b"))
print(encoding.url-encode("a+b"))
print(encoding.url-encode("a*b"))
print(encoding.url-encode("café"))
print(encoding.url-encode("a b/c?d=e&f"))
print(encoding.form-encode(""))
print(encoding.form-encode("AZaz09-._~"))
print(encoding.form-encode("a b"))
print(encoding.form-encode("a+b"))
print(encoding.form-encode("a*b"))
print(encoding.form-encode("~!"))
print(encoding.url-decode("a%20b%2Fc%3Fd%3De%26f") try)
print(encoding.url-decode("caf%C3%A9") try)
print(encoding.url-decode("a+b") try)
print(encoding.url-decode("a%2fb") try)
print(encoding.form-decode("a+b%2Fc%3Fd%3De%26f") try)
print(encoding.form-decode("a+b") try)
print(encoding.form-decode("a%2Bb+c") try)
flow bytes.from-utf8("hello")
    encoding.base64-encode
    print
flow bytes.from-utf8("abc")
    hash.sha256
    encoding.hex-encode
    print
`, "")
	diffCase(t, "encoding-decode-reasons", `let a = encoding.base64-decode("Zm9v\n") catch p
    print(error.detail(p, "reason") + " " + error.detail(p, "offset"))
    bytes.empty()
print(a)
let b = encoding.base64-decode("Zg") catch p
    print(error.detail(p, "reason"))
    bytes.empty()
print(b)
let c = encoding.base64-decode("Zh==") catch p
    print(error.detail(p, "reason"))
    bytes.empty()
print(c)
let d = encoding.base64url-decode("Zm+v") catch p
    print(error.detail(p, "reason") + " " + error.detail(p, "offset"))
    bytes.empty()
print(d)
let e = encoding.base64url-decode("Zh") catch p
    print(error.detail(p, "reason"))
    bytes.empty()
print(e)
let f = encoding.hex-decode("abc") catch p
    print(error.detail(p, "reason") + " " + error.detail(p, "length"))
    bytes.empty()
print(f)
let g = encoding.hex-decode("0x41") catch p
    print(error.detail(p, "reason") + " " + error.detail(p, "offset"))
    bytes.empty()
print(g)
let h = encoding.url-decode("a%") catch p
    print(error.code(p) + " " + error.detail(p, "reason") + " " + error.detail(p, "offset"))
    ""
print(h)
let i = encoding.url-decode("%FF") catch p
    print(error.detail(p, "reason"))
    ""
print(i)
let j = encoding.form-decode("a+b%") catch p
    print(error.detail(p, "reason") + " " + error.detail(p, "offset"))
    ""
print(j)
let k = encoding.form-decode("%80") catch p
    print(error.detail(p, "reason"))
    ""
print(k)
let l = encoding.hex-decode("zz") try
print(l)
`, "")
	diffCase(t, "encoding-decode-too-large", `let big = text.repeat("AAAA", 22369622)
let decoded = encoding.base64-decode(big) catch p
    print(error.code(p))
    print(error.detail(p, "reason"))
    print(error.detail(p, "limit"))
    print(error.message(p))
    bytes.empty()
print(decoded)
`, "")
	diffCase(t, "encoding-large-round-trip", `let text = text.repeat("ab", 600000)
let raw = bytes.from-utf8(text)
let encoded = encoding.base64-encode(raw)
print(text.length(encoded))
print(encoding.base64-encode(encoding.base64-decode(encoded) try) == encoded)
let hexed = encoding.hex-encode(raw)
print(text.length(hexed))
print(encoding.hex-encode(encoding.hex-decode(hexed) try) == hexed)
let urled = encoding.base64url-encode(raw)
print(text.length(urled))
print(encoding.base64url-encode(encoding.base64url-decode(urled) try) == urled)
`, "")
	diffCase(t, "hash-vectors", `word hex(data: Bytes) -> String
    encoding.hex-encode(data)
print(hex(hash.sha256(bytes.from-utf8(""))))
print(hex(hash.sha256(bytes.from-utf8("abc"))))
print(hex(hash.sha256(bytes.from-utf8("abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq"))))
print(hex(hash.sha256(bytes.from-utf8(text.repeat("a", 1000000)))))
print(bytes.length(hash.sha256(bytes.empty())))
print(encoding.base64url-encode(hash.sha256(bytes.from-utf8("abc"))))
print(hex(hash.hmac-sha256(bytes.from-list([11, 11, 11, 11, 11, 11, 11, 11, 11, 11, 11, 11, 11, 11, 11, 11, 11, 11, 11, 11]) try, bytes.from-utf8("Hi There"))))
print(hex(hash.hmac-sha256(bytes.from-utf8("Jefe"), bytes.from-utf8("what do ya want for nothing?"))))
print(hex(hash.hmac-sha256(bytes.from-list([1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25]) try, bytes.from-list([205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205, 205]) try)))
print(hash.hmac-sha256(bytes.from-utf8("key"), bytes.from-utf8("data")) == hash.hmac-sha256(bytes.from-utf8("data"), bytes.from-utf8("key")))
`, "")
}

func TestNativeRandomShapesAndErrors(t *testing.T) {
	t.Parallel()
	diffCase(t, "random-shapes", `print(random.secure-bytes(0) try)
print(bytes.length(random.secure-bytes(16) try))
print(bytes.length(random.secure-bytes(1048576) try))
print(random.secure-int(5, 5) try)
print(random.secure-int(-10, -1) try >= -10)
print(random.secure-int(-10, -1) try <= -1)
print(random.secure-int(0, 9) try >= 0)
print(random.secure-int(0, 9) try <= 9)
print(random.secure-int(170141183460469231731687303715884105727, 170141183460469231731687303715884105727) try)
let id = random.uuid() try
print(text.length(id))
print(text.code-at(id, 8) == 45 and text.code-at(id, 13) == 45 and text.code-at(id, 18) == 45 and text.code-at(id, 23) == 45)
print(text.slice(id, 14, 15) == "4")
let variant = text.slice(id, 19, 20)
print(variant == "8" or variant == "9" or variant == "a" or variant == "b")
print(text.lower(id) == id)
`, "")
	diffCase(t, "random-errors", `let a = random.secure-bytes(-1) catch p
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
let c = random.secure-int(1, 0) catch p
    print(error.code(p))
    print(error.detail(p, "reason"))
    print(error.detail(p, "limit"))
    print(error.operation(p))
    print(error.message(p))
    0
print(c)
`, "")
	diffCase(t, "random-unhandled", "let b = random.secure-bytes(-1) try\nprint(b)\n", "")
	diffCase(t, "random-partials", `let sixteen = random.secure-bytes _
print(bytes.length(sixteen(16) try))
let die = random.secure-int _, 9
let roll = die(0) try
print(roll >= 0 and roll <= 9)
word nonce() -> Bytes
    random.secure-bytes(32) try
print(bytes.length(nonce() try))
`, "")
}
