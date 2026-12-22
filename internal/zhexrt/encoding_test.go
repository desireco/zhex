package zhexrt

import (
	"strings"
	"testing"
)

// failing is one malformed decoder input: the word family, the input, the
// pinned reason, message, and extra details.
type failing struct {
	op, input, reason, message string
	details                    map[string]string
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

func assertEncodingFailure[T any](t *testing.T, res Result[T], op, reason, message string, details map[string]string) {
	t.Helper()
	if res.Err == nil {
		t.Fatalf("wanted a failed Result for %s (%s)", op, reason)
	}
	if res.Err.Code != "encoding-decode" {
		t.Errorf("code = %q, want encoding-decode", res.Err.Code)
	}
	if res.Err.Operation != op {
		t.Errorf("operation = %q, want %q", res.Err.Operation, op)
	}
	if res.Err.Message != message {
		t.Errorf("message = %q, want %q", res.Err.Message, message)
	}
	if res.Err.Details["reason"] != reason {
		t.Errorf("reason = %q, want %q (details %v)", res.Err.Details["reason"], reason, res.Err.Details)
	}
	for name, want := range details {
		if res.Err.Details[name] != want {
			t.Errorf("detail %q = %q, want %q", name, res.Err.Details[name], want)
		}
	}
}

func TestBase64RFC4648Vectors(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	for _, tc := range []struct {
		name string
		text string
		want string
	}{
		{"empty", "", ""},
		{"f", "f", "Zg=="},
		{"fo", "fo", "Zm8="},
		{"foo", "foo", "Zm9v"},
		{"foob", "foob", "Zm9vYg=="},
		{"fooba", "fooba", "Zm9vYmE="},
		{"foobar", "foobar", "Zm9vYmFy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := BytesFromUTF8(pos, tc.text)
			if got := Base64Encode(data); got != tc.want {
				t.Fatalf("Base64Encode(%q) = %q, want %q", tc.text, got, tc.want)
			}
			res := Base64Decode(pos, tc.want)
			if res.Err != nil || string(BytesData(res.Value)) != tc.text {
				t.Fatalf("Base64Decode(%q) = % x, %v; want %q", tc.want, BytesData(res.Value), res.Err, tc.text)
			}
		})
	}
	// The standard alphabet carries + and / where the URL alphabet does not.
	raw := BytesFromList(pos, &List[Int]{Items: []Int{I64(0xfb), I64(0xff), I64(0xfe)}}).Value
	if got := Base64Encode(raw); got != "+//+" {
		t.Fatalf("fb ff fe encodes to %q, want +//+", got)
	}
	if res := Base64Decode(pos, "+//+"); res.Err != nil || !BytesEqual(res.Value, raw) {
		t.Fatalf("Base64Decode(+//+) = % x, %v", BytesData(res.Value), res.Err)
	}
}

// padded completes an unpadded base64url string the RFC 4648 way: two data
// characters take two pads, three take one, four take none.
func padded(text string) string {
	switch len(text) % 4 {
	case 2:
		return text + "=="
	case 3:
		return text + "="
	}
	return text
}

func TestBase64URLRFC4648Vectors(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	for _, tc := range []struct {
		name string
		text string
		want string
	}{
		{"empty", "", ""},
		{"f", "f", "Zg"},
		{"fo", "fo", "Zm8"},
		{"foo", "foo", "Zm9v"},
		{"foob", "foob", "Zm9vYg"},
		{"fooba", "fooba", "Zm9vYmE"},
		{"foobar", "foobar", "Zm9vYmFy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := BytesFromUTF8(pos, tc.text)
			if got := Base64URLEncode(data); got != tc.want {
				t.Fatalf("Base64URLEncode(%q) = %q, want %q", tc.text, got, tc.want)
			}
			for _, input := range []string{tc.want, padded(tc.want)} {
				res := Base64URLDecode(pos, input)
				if res.Err != nil || string(BytesData(res.Value)) != tc.text {
					t.Fatalf("Base64URLDecode(%q) = % x, %v; want %q", input, BytesData(res.Value), res.Err, tc.text)
				}
			}
		})
	}
	raw := BytesFromList(pos, &List[Int]{Items: []Int{I64(0xfb), I64(0xff), I64(0xfe)}}).Value
	if got := Base64URLEncode(raw); got != "-__-" {
		t.Fatalf("fb ff fe encodes to %q, want -__-", got)
	}
	if res := Base64URLDecode(pos, "-__-"); res.Err != nil || !BytesEqual(res.Value, raw) {
		t.Fatalf("Base64URLDecode(-__-) = % x, %v", BytesData(res.Value), res.Err)
	}
}

func TestBase64DecodeStrictRejectsMalformed(t *testing.T) {
	pos := At("t.zhex", 3, 7)
	invalidChar := func(op, input string, offset int) failing {
		return failing{op, input, "invalid-character",
			op + " input contains an invalid character at offset " + itoa(offset),
			map[string]string{"offset": itoa(offset)}}
	}
	badPadding := func(op, input string) failing {
		return failing{op, input, "bad-padding", op + " input has invalid padding", nil}
	}
	cases := []failing{
		invalidChar("base64", " Zm9v", 0),
		invalidChar("base64", "Zm9v\n", 4),
		invalidChar("base64", "Zm 9v", 2),
		invalidChar("base64", "Zm9v\r\n", 4),
		invalidChar("base64", "Zm9!", 3),
		invalidChar("base64", "Zg$=", 2),
		invalidChar("base64", "Zg-_=", 2),
		badPadding("base64", "Zg"),
		badPadding("base64", "Zm8"),
		badPadding("base64", "Zm9vYg"),
		badPadding("base64", "Zg="),
		badPadding("base64", "Zg==="),
		badPadding("base64", "=Zg="),
		badPadding("base64", "Zm=v"),
		badPadding("base64", "Zg==Zg=="),
		badPadding("base64", "A"),
		badPadding("base64", "AAAAA"),
		badPadding("base64", "Zh=="),
		invalidChar("base64url", " Zm9v", 0),
		invalidChar("base64url", "Zm9v\t", 4),
		invalidChar("base64url", "Zm9!", 3),
		invalidChar("base64url", "Zm+v", 2),
		invalidChar("base64url", "Zm/v", 2),
		badPadding("base64url", "A"),
		badPadding("base64url", "AAAAA"),
		badPadding("base64url", "Zg="),
		badPadding("base64url", "Zg==="),
		badPadding("base64url", "=Zg="),
		badPadding("base64url", "Zm=v"),
		badPadding("base64url", "Zh"),
		badPadding("base64url", "Zh=="),
	}
	for _, tc := range cases {
		t.Run(tc.op+" "+tc.input, func(t *testing.T) {
			var res Result[Bytes]
			if tc.op == "base64" {
				res = Base64Decode(pos, tc.input)
			} else {
				res = Base64URLDecode(pos, tc.input)
			}
			assertEncodingFailure(t, res, "encoding."+tc.op+"-decode", tc.reason, tc.message, tc.details)
			if res.Err.Pos != pos {
				t.Errorf("position = %v, want %v", res.Err.Pos, pos)
			}
		})
	}
}

func TestHexEncodeDecodeVectors(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	if got := HexEncode(BytesEmpty()); got != "" {
		t.Fatalf("empty hex = %q", got)
	}
	raw := BytesFromList(pos, &List[Int]{Items: []Int{I64(0x00), I64(0x0f), I64(0xa5), I64(0xff)}}).Value
	if got := HexEncode(raw); got != "000fa5ff" {
		t.Fatalf("HexEncode = %q, want 000fa5ff", got)
	}
	for _, input := range []string{"000fa5ff", "000FA5FF", "000Fa5Ff"} {
		res := HexDecode(pos, input)
		if res.Err != nil || !BytesEqual(res.Value, raw) {
			t.Fatalf("HexDecode(%q) = % x, %v", input, BytesData(res.Value), res.Err)
		}
	}
	if res := HexDecode(pos, ""); res.Err != nil || len(BytesData(res.Value)) != 0 {
		t.Fatalf("HexDecode(\"\") = %v, %v", res.Value, res.Err)
	}
	hello := HexDecode(pos, "68656c6c6f")
	if hello.Err != nil || string(BytesData(hello.Value)) != "hello" || HexEncode(hello.Value) != "68656c6c6f" {
		t.Fatalf("hello round trip = %q, %v", BytesData(hello.Value), hello.Err)
	}
	for _, tc := range []failing{
		{"hex", "f", "odd-length", "hex input has odd length 1", map[string]string{"length": "1"}},
		{"hex", "abc", "odd-length", "hex input has odd length 3", map[string]string{"length": "3"}},
		{"hex", "zz", "invalid-character", "hex input contains an invalid character at offset 0", map[string]string{"offset": "0"}},
		{"hex", "0g", "invalid-character", "hex input contains an invalid character at offset 1", map[string]string{"offset": "1"}},
		{"hex", "0x41", "invalid-character", "hex input contains an invalid character at offset 1", map[string]string{"offset": "1"}},
		{"hex", "41 42", "invalid-character", "hex input contains an invalid character at offset 2", map[string]string{"offset": "2"}},
		{"hex", "41\n", "invalid-character", "hex input contains an invalid character at offset 2", map[string]string{"offset": "2"}},
	} {
		t.Run(tc.input, func(t *testing.T) {
			assertEncodingFailure(t, HexDecode(pos, tc.input), "encoding.hex-decode", tc.reason, tc.message, tc.details)
		})
	}
}

func TestURLAndFormEncodeDecode(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	for _, tc := range []struct{ name, text, url, form string }{
		{"empty", "", "", ""},
		{"unreserved rfc3986", "AZaz09-._~", "AZaz09-._~", "AZaz09-._%7E"},
		{"space", "a b", "a%20b", "a+b"},
		{"plus", "a+b", "a%2Bb", "a%2Bb"},
		{"star", "a*b", "a%2Ab", "a*b"},
		{"cafe", "café", "caf%C3%A9", "caf%C3%A9"},
		{"path and query", "a b/c?d=e&f", "a%20b%2Fc%3Fd%3De%26f", "a+b%2Fc%3Fd%3De%26f"},
		{"tilde and bang", "~!", "~%21", "%7E%21"},
		{"percent", "100%", "100%25", "100%25"},
		{"unicode", "€ 𝄞", "%E2%82%AC%20%F0%9D%84%9E", "%E2%82%AC+%F0%9D%84%9E"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := URLEncode(tc.text); got != tc.url {
				t.Errorf("URLEncode(%q) = %q, want %q", tc.text, got, tc.url)
			}
			if got := FormEncode(tc.text); got != tc.form {
				t.Errorf("FormEncode(%q) = %q, want %q", tc.text, got, tc.form)
			}
			if res := URLDecode(pos, tc.url); res.Err != nil || res.Value != tc.text {
				t.Errorf("URLDecode(%q) = %q, %v; want %q", tc.url, res.Value, res.Err, tc.text)
			}
			if res := FormDecode(pos, tc.form); res.Err != nil || res.Value != tc.text {
				t.Errorf("FormDecode(%q) = %q, %v; want %q", tc.form, res.Value, res.Err, tc.text)
			}
		})
	}
	// The two contracts differ exactly at space and plus.
	if res := URLDecode(pos, "a+b"); res.Err != nil || res.Value != "a+b" {
		t.Fatalf("URLDecode keeps + literal: %q, %v", res.Value, res.Err)
	}
	if res := FormDecode(pos, "a+b"); res.Err != nil || res.Value != "a b" {
		t.Fatalf("FormDecode turns + into space: %q, %v", res.Value, res.Err)
	}
	if res := URLDecode(pos, "a%2Bb"); res.Err != nil || res.Value != "a+b" {
		t.Fatalf("URLDecode %%2B: %q, %v", res.Value, res.Err)
	}
	if res := URLDecode(pos, "a%2fb"); res.Err != nil || res.Value != "a/b" {
		t.Fatalf("URLDecode lowercase hex: %q, %v", res.Value, res.Err)
	}
	// + becomes a space before percent-decoding, so %2B stays a plus sign.
	if res := FormDecode(pos, "a%2Bb+c"); res.Err != nil || res.Value != "a+b c" {
		t.Fatalf("FormDecode(a%%2Bb+c) = %q, %v; want a+b c", res.Value, res.Err)
	}
	for _, tc := range []failing{
		{"url", "%", "invalid-escape", "percent-encoded input has an invalid escape at offset 0", map[string]string{"offset": "0"}},
		{"url", "%2", "invalid-escape", "percent-encoded input has an invalid escape at offset 0", map[string]string{"offset": "0"}},
		{"url", "%GG", "invalid-escape", "percent-encoded input has an invalid escape at offset 0", map[string]string{"offset": "0"}},
		{"url", "a%2", "invalid-escape", "percent-encoded input has an invalid escape at offset 1", map[string]string{"offset": "1"}},
		{"url", "a%ZZ", "invalid-escape", "percent-encoded input has an invalid escape at offset 1", map[string]string{"offset": "1"}},
		{"url", "ab%0", "invalid-escape", "percent-encoded input has an invalid escape at offset 2", map[string]string{"offset": "2"}},
		{"form", "%", "invalid-escape", "percent-encoded input has an invalid escape at offset 0", map[string]string{"offset": "0"}},
		{"form", "a+b%", "invalid-escape", "percent-encoded input has an invalid escape at offset 3", map[string]string{"offset": "3"}},
		{"form", "a%GG", "invalid-escape", "percent-encoded input has an invalid escape at offset 1", map[string]string{"offset": "1"}},
		{"url", "%FF", "invalid-utf8", "percent-decoded input is not valid UTF-8", nil},
		{"url", "%C3%28", "invalid-utf8", "percent-decoded input is not valid UTF-8", nil},
		{"url", "%80", "invalid-utf8", "percent-decoded input is not valid UTF-8", nil},
		{"form", "%FF", "invalid-utf8", "percent-decoded input is not valid UTF-8", nil},
		{"form", "%ED%A0%80", "invalid-utf8", "percent-decoded input is not valid UTF-8", nil},
	} {
		t.Run(tc.op+" "+tc.input, func(t *testing.T) {
			if tc.op == "url" {
				assertEncodingFailure(t, URLDecode(pos, tc.input), "encoding.url-decode", tc.reason, tc.message, tc.details)
			} else {
				assertEncodingFailure(t, FormDecode(pos, tc.input), "encoding.form-decode", tc.reason, tc.message, tc.details)
			}
		})
	}
}

func TestEncodingDecodeTooLarge(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	saved := decodeLimit
	t.Cleanup(func() { decodeLimit = saved })
	const limit = 3
	decodeLimit = limit
	tooLarge := func(t *testing.T, res Result[Bytes], op string, limit int) {
		t.Helper()
		assertEncodingFailure(t, res, op, "too-large", "decoded bytes exceed the 64 MiB limit", map[string]string{"limit": itoa(limit)})
	}
	for _, tc := range []struct {
		name   string
		op     string
		decode func(Pos, string) Result[Bytes]
		input  string
		want   int // -1 for too-large, otherwise the decoded length
	}{
		{"base64 under", "encoding.base64-decode", Base64Decode, "AAAA", 3},
		{"base64 over", "encoding.base64-decode", Base64Decode, "AAAAAAAA", -1},
		{"base64 padded under", "encoding.base64-decode", Base64Decode, "AA==", 1},
		{"base64 padded over", "encoding.base64-decode", Base64Decode, "AAAAAA==", -1},
		{"base64url under", "encoding.base64url-decode", Base64URLDecode, "AAAA", 3},
		{"base64url over", "encoding.base64url-decode", Base64URLDecode, "AAAAAAA", -1},
		{"base64url padded over", "encoding.base64url-decode", Base64URLDecode, "AAAAAA==", -1},
		{"hex under", "encoding.hex-decode", HexDecode, "000000", 3},
		{"hex over", "encoding.hex-decode", HexDecode, "00000000", -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := tc.decode(pos, tc.input)
			if tc.want < 0 {
				tooLarge(t, res, tc.op, limit)
				return
			}
			if res.Err != nil || len(BytesData(res.Value)) != tc.want {
				t.Fatalf("decoded %d bytes, %v; want %d", len(BytesData(res.Value)), res.Err, tc.want)
			}
		})
	}
	// The limit itself is allowed (limit, not limit-1).
	decodeLimit = 1
	if res := HexDecode(pos, "00"); res.Err != nil || len(BytesData(res.Value)) != 1 {
		t.Fatalf("one byte at limit 1 = %v, %v", res.Value, res.Err)
	}
	if res := Base64URLDecode(pos, "AA"); res.Err != nil || len(BytesData(res.Value)) != 1 {
		t.Fatalf("base64url one byte at limit 1 = %v, %v", res.Value, res.Err)
	}
	// The real cap: 22,369,621 full groups plus one padded byte decode to
	// exactly 64 MiB and pass; two more bytes fail before any allocation.
	decodeLimit = saved
	full := strings.Repeat("AAAA", 22_369_621)
	if res := Base64Decode(pos, full+"AA=="); res.Err != nil || len(BytesData(res.Value)) != MaxBytes {
		t.Fatalf("exactly 64 MiB decodes: %d bytes, %v", len(BytesData(res.Value)), res.Err)
	}
	tooLarge(t, Base64Decode(pos, full+"AAAA"), "encoding.base64-decode", MaxBytes)
	tooLarge(t, Base64URLDecode(pos, full+"AAAA"), "encoding.base64url-decode", MaxBytes)
}

func TestBase64LargeRoundTrip(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	data := make([]byte, 2_000_000)
	for i := range data {
		data[i] = byte(i*7 + i/251)
	}
	big := BytesFromBytes(data)
	encoded := Base64Encode(big)
	if len(encoded) != (len(data)+2)/3*4 {
		t.Fatalf("base64 length = %d, want %d", len(encoded), (len(data)+2)/3*4)
	}
	if res := Base64Decode(pos, encoded); res.Err != nil || !BytesEqual(res.Value, big) {
		t.Fatalf("base64 round trip failed: %v", res.Err)
	}
	raw := Base64URLEncode(big)
	if len(raw) != (len(data)*8+5)/6 {
		t.Fatalf("base64url length = %d, want %d", len(raw), (len(data)*8+5)/6)
	}
	if res := Base64URLDecode(pos, raw); res.Err != nil || !BytesEqual(res.Value, big) {
		t.Fatalf("base64url round trip failed: %v", res.Err)
	}
	hexed := HexEncode(big)
	if len(hexed) != 2*len(data) {
		t.Fatalf("hex length = %d, want %d", len(hexed), 2*len(data))
	}
	if res := HexDecode(pos, hexed); res.Err != nil || !BytesEqual(res.Value, big) {
		t.Fatalf("hex round trip failed: %v", res.Err)
	}
}
