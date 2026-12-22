package zhexrt

import (
	"encoding/base64"
	"encoding/hex"
	"strconv"
	"strings"
)

// The encoding words: deterministic codecs over Bytes and String, shared by
// the interpreter and the native target. Decoders return their failures
// inside the Result under the encoding-decode code, each carrying the word
// as its operation and a reason detail.

// decodeLimit is the decoded-size cap the three Bytes decoders check before
// allocating: the Bytes cap. A package variable so the boundary tests can
// lower it; production always leaves it at MaxBytes.
var decodeLimit = MaxBytes

const upperHexDigits = "0123456789ABCDEF"

// The stdlib decoders in strict mode: they reject the non-canonical trailing
// bits the pre-scan cannot see. The standard alphabet is padded, base64url
// decodes through its padded or raw form depending on the input.
var (
	strictBase64       = base64.StdEncoding.Strict()
	strictBase64URL    = base64.URLEncoding.Strict()
	rawStrictBase64URL = base64.RawURLEncoding.Strict()
)

// encodingFailure builds a decoder failure: the code is shared, the
// operation names the word, and the reason rides in the details.
func encodingFailure[T any](pos Pos, operation, reason, message string, details map[string]string) Result[T] {
	all := make(map[string]string, len(details)+1)
	for name, value := range details {
		all[name] = value
	}
	all["reason"] = reason
	return Result[T]{Err: &Error{Pos: pos, Code: "encoding-decode", Operation: operation, Message: message, Details: all}}
}

func offsetDetail(offset int) map[string]string {
	return map[string]string{"offset": strconv.Itoa(offset)}
}

func tooLarge[T any](pos Pos, operation string) Result[T] {
	return encodingFailure[T](pos, operation, "too-large", "decoded bytes exceed the 64 MiB limit",
		map[string]string{"limit": strconv.Itoa(decodeLimit)})
}

// Base64Encode is encoding.base64-encode: RFC 4648 §4, padded.
func Base64Encode(data Bytes) string {
	return base64.StdEncoding.EncodeToString(BytesData(data))
}

// Base64URLEncode is encoding.base64url-encode: RFC 4648 §5, unpadded (the
// OAuth/JWT shape).
func Base64URLEncode(data Bytes) string {
	return base64.RawURLEncoding.EncodeToString(BytesData(data))
}

// Base64Decode is encoding.base64-decode: strict standard base64 — padding
// required, no whitespace, no character outside the alphabet.
func Base64Decode(pos Pos, text string) Result[Bytes] {
	return base64Decode(pos, "encoding.base64-decode", "base64", text, false)
}

// Base64URLDecode is encoding.base64url-decode: strict base64url accepting
// unpadded and correctly padded input, rejecting the standard alphabet's
// + and / along with whitespace and any other character outside the
// alphabet.
func Base64URLDecode(pos Pos, text string) Result[Bytes] {
	return base64Decode(pos, "encoding.base64url-decode", "base64url", text, true)
}

// base64Value reads one six-bit value of the requested alphabet, or -1 for
// a character outside it.
func base64Value(c byte, url bool) int {
	switch {
	case c >= 'A' && c <= 'Z':
		return int(c - 'A')
	case c >= 'a' && c <= 'z':
		return int(c-'a') + 26
	case c >= '0' && c <= '9':
		return int(c-'0') + 52
	case c == '+' && !url, c == '-' && url:
		return 62
	case c == '/' && !url, c == '_' && url:
		return 63
	}
	return -1
}

// base64Decode is the strict decoder both alphabets share. The own pre-scan
// rejects whitespace and out-of-alphabet characters (Go's decoder ignores
// \r\n) and checks the padding shape; the stdlib Strict decoder then
// rejects non-canonical trailing bits. The standard alphabet requires
// padding; base64url accepts it or its absence. The decoded size is
// checked against the cap before anything is allocated.
func base64Decode(pos Pos, operation, name, text string, url bool) Result[Bytes] {
	data, pads := 0, 0
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c == '=' {
			// '=' may follow data only, end the input, and appear at most twice.
			if data == 0 || pads == 2 || (i+1 < len(text) && text[i+1] != '=') {
				return encodingFailure[Bytes](pos, operation, "bad-padding", name+" input has invalid padding", nil)
			}
			pads++
			continue
		}
		if pads > 0 {
			return encodingFailure[Bytes](pos, operation, "bad-padding", name+" input has invalid padding", nil)
		}
		if base64Value(c, url) < 0 {
			return encodingFailure[Bytes](pos, operation, "invalid-character",
				name+" input contains an invalid character at offset "+strconv.Itoa(i), offsetDetail(i))
		}
		data++
	}
	want := (4 - data%4) % 4
	if data%4 == 1 || (!url && pads != want) || (url && pads > 0 && pads != want) {
		return encodingFailure[Bytes](pos, operation, "bad-padding", name+" input has invalid padding", nil)
	}
	size := int64(data/4) * 3
	switch data % 4 {
	case 2:
		size++
	case 3:
		size += 2
	}
	if size > int64(decodeLimit) {
		return tooLarge[Bytes](pos, operation)
	}
	encoding := strictBase64URL
	if !url {
		encoding = strictBase64
	} else if pads == 0 {
		encoding = rawStrictBase64URL
	}
	out, err := encoding.DecodeString(text)
	if err != nil {
		if _, corrupt := err.(base64.CorruptInputError); corrupt {
			return encodingFailure[Bytes](pos, operation, "bad-padding", name+" input has invalid padding", nil)
		}
		return encodingFailure[Bytes](pos, operation, "other", name+" input could not be decoded", nil)
	}
	return Ok(Bytes{data: out})
}

// HexEncode is encoding.hex-encode: lowercase, two characters per byte.
func HexEncode(data Bytes) string {
	return hex.EncodeToString(BytesData(data))
}

// HexDecode is encoding.hex-decode: accepts upper and lower case, rejects
// any character outside the hex digits (a stray separator or prefix is the
// more actionable finding, so it is reported before the length) and odd
// length.
func HexDecode(pos Pos, text string) Result[Bytes] {
	const operation = "encoding.hex-decode"
	for i := 0; i < len(text); i++ {
		if hexDigit(text[i]) < 0 {
			return encodingFailure[Bytes](pos, operation, "invalid-character",
				"hex input contains an invalid character at offset "+strconv.Itoa(i), offsetDetail(i))
		}
	}
	if len(text)%2 == 1 {
		return encodingFailure[Bytes](pos, operation, "odd-length",
			"hex input has odd length "+strconv.Itoa(len(text)), map[string]string{"length": strconv.Itoa(len(text))})
	}
	if int64(len(text))/2 > int64(decodeLimit) {
		return tooLarge[Bytes](pos, operation)
	}
	out := make([]byte, len(text)/2)
	for i := range out {
		out[i] = byte(hexDigit(text[2*i])<<4 | hexDigit(text[2*i+1]))
	}
	return Ok(Bytes{data: out})
}

// hexDigit reads one hex digit (either case), or -1.
func hexDigit(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

// URLEncode is encoding.url-encode: RFC 3986 percent-encoding of the UTF-8
// bytes. Unreserved bytes (A-Z a-z 0-9 - . _ ~) stay literal, everything
// else becomes %XX with uppercase hex — space is %20 and + is literal.
func URLEncode(text string) string {
	return percentEncode(text, false)
}

// FormEncode is encoding.form-encode: application/x-www-form-urlencoded
// over the WHATWG serializer set — A-Z a-z 0-9 * - . _ stay literal, space
// becomes +, everything else becomes %XX with uppercase hex.
func FormEncode(text string) string {
	return percentEncode(text, true)
}

// URLDecode is encoding.url-decode: percent-decodes %XX (hex in either
// case) and keeps + literal; a malformed escape or non-UTF-8 output fails.
func URLDecode(pos Pos, text string) Result[string] {
	return percentDecode(pos, "encoding.url-decode", text, false)
}

// FormDecode is encoding.form-decode: turns every + into a space before
// percent-decoding; a malformed escape or non-UTF-8 output fails.
func FormDecode(pos Pos, text string) Result[string] {
	return percentDecode(pos, "encoding.form-decode", text, true)
}

// literalByte reports whether c is emitted as itself by the encoder.
func literalByte(c byte, form bool) bool {
	switch {
	case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9',
		c == '-', c == '.', c == '_':
		return true
	case form:
		return c == '*'
	}
	return c == '~'
}

// percentEncode sizes the output in one pass and writes it in a second, so
// the encoder allocates exactly once.
func percentEncode(text string, form bool) string {
	size := len(text)
	for i := 0; i < len(text); i++ {
		if !literalByte(text[i], form) {
			size += 2
		}
	}
	var b strings.Builder
	b.Grow(size)
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case literalByte(c, form):
			b.WriteByte(c)
		case c == ' ' && form:
			b.WriteByte('+')
		default:
			b.WriteByte('%')
			b.WriteByte(upperHexDigits[c>>4])
			b.WriteByte(upperHexDigits[c&15])
		}
	}
	return b.String()
}

// percentDecode decodes into one buffer sized to the input and validates
// it as UTF-8; an input with nothing to decode is already valid UTF-8 and
// returns unchanged.
func percentDecode(pos Pos, operation, text string, form bool) Result[string] {
	if !strings.ContainsRune(text, '%') && !(form && strings.ContainsRune(text, '+')) {
		return Ok(text)
	}
	out := make([]byte, 0, len(text))
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case c == '%':
			if i+2 >= len(text) || hexDigit(text[i+1]) < 0 || hexDigit(text[i+2]) < 0 {
				return encodingFailure[string](pos, operation, "invalid-escape",
					"percent-encoded input has an invalid escape at offset "+strconv.Itoa(i), offsetDetail(i))
			}
			out = append(out, byte(hexDigit(text[i+1])<<4|hexDigit(text[i+2])))
			i += 2
		case c == '+' && form:
			out = append(out, ' ')
		default:
			out = append(out, c)
		}
	}
	decoded, ok := UTF8DecodeStrict(out)
	if !ok {
		return encodingFailure[string](pos, operation, "invalid-utf8", "percent-decoded input is not valid UTF-8", nil)
	}
	return Ok(decoded)
}
