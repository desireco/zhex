package zhexrt

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// JSONScanError is the first JSON syntax error a scan finds, with the
// wording, byte offset and JSON Pointer path Zhex reports for it.
type JSONScanError struct {
	Path    string
	Message string
	Offset  int64
}

// ScanJSON scans one JSON text and returns its first syntax error, or nil
// when it is one valid value. It matches Go 1.27's decoder wording, offsets
// and paths on every Go version; Go's decoder still does the decoding.
func ScanJSON(raw string) *JSONScanError {
	if !utf8.ValidString(raw) {
		return &JSONScanError{Message: "JSON is not valid UTF-8"}
	}
	sc := &jsonScanner{raw: raw, src: []rune(raw)}
	sc.off = make([]int, len(sc.src)+1)
	pos := 0
	for i, r := range sc.src {
		sc.off[i] = pos
		pos += utf8.RuneLen(r)
	}
	sc.off[len(sc.src)] = pos
	if !sc.parseValue("", 0) {
		return sc.failed
	}
	end := sc.i
	sc.skipWS()
	if sc.peek() != -1 {
		sc.trailing(end)
	}
	return sc.failed
}

type jsonScanner struct {
	raw    string
	src    []rune
	off    []int // byte offset of each rune index; one past the last at len(src)
	i      int
	tok    int
	colon  int
	failed *JSONScanError
}

func (s *jsonScanner) peek() rune {
	if s.i >= len(s.src) {
		return -1
	}
	return s.src[s.i]
}

func isJSONSpace(c rune) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

func (s *jsonScanner) skipWS() {
	for isJSONSpace(s.peek()) {
		s.i++
	}
}

func (s *jsonScanner) nextNonWSFrom(k int) rune {
	for k < len(s.src) && isJSONSpace(s.src[k]) {
		k++
	}
	if k >= len(s.src) {
		return -1
	}
	return s.src[k]
}

func (s *jsonScanner) byteOffset(k int) int64 {
	if k < 0 {
		k = 0
	}
	if k > len(s.src) {
		k = len(s.src)
	}
	return int64(s.off[k])
}

func (s *jsonScanner) failAt(path, message string, k int) bool {
	return s.failAtByte(path, message, s.byteOffset(k))
}

func (s *jsonScanner) failAtByte(path, message string, offset int64) bool {
	if s.failed == nil {
		s.failed = &JSONScanError{Path: path, Message: message, Offset: offset}
	}
	return false
}

func (s *jsonScanner) bad(path, message string) bool {
	return s.failAt(path, message, s.i+1)
}

func (s *jsonScanner) cut(path, message string) bool {
	return s.failAt(path, message, s.tok)
}

func (s *jsonScanner) endq(path, message string) bool {
	return s.failAt(path, message, len(s.src))
}

func jsonCharQuote(r rune) string {
	return strconv.QuoteRune(r)
}

func jsonHexVal(r rune) int {
	switch {
	case r >= '0' && r <= '9':
		return int(r - '0')
	case r >= 'a' && r <= 'f':
		return int(r-'a') + 10
	case r >= 'A' && r <= 'F':
		return int(r-'A') + 10
	}
	return -1
}

func jsonHex4(src []rune, at int) int {
	if at < 0 || at+4 > len(src) {
		return -1
	}
	v := 0
	for k := 0; k < 4; k++ {
		d := jsonHexVal(src[at+k])
		if d < 0 {
			return -1
		}
		v = v*16 + d
	}
	return v
}

func jsonEscCP(e rune) rune {
	switch e {
	case 'b':
		return '\b'
	case 'f':
		return '\f'
	case 'n':
		return '\n'
	case 'r':
		return '\r'
	case 't':
		return '\t'
	}
	return e
}

func jsonHexByte(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func jsonEscapedPrefix(b string) bool {
	for k := 0; k < len(b); k++ {
		c := b[k]
		if k == 0 && c != '\\' {
			return false
		}
		if k == 1 && c != 'u' {
			return false
		}
		if k >= 2 && k < 6 && !jsonHexByte(c) {
			return false
		}
	}
	return true
}

func jsonQuoteRuneBytes(b []byte) string {
	r, n := utf8.DecodeRune(b)
	if r == utf8.RuneError && n == 1 {
		return `'\x` + strconv.FormatUint(uint64(b[0]), 16) + `'`
	}
	return strconv.QuoteRune(r)
}

func jsonInvalidText(label string, what []byte) string {
	text := string(what)
	needEscape := strings.ContainsFunc(text, func(r rune) bool {
		return r == '`' || r == utf8.RuneError || unicode.IsSpace(r) || !unicode.IsPrint(r)
	})
	var shown string
	switch {
	case utf8.RuneCount(what) == 1:
		shown = jsonQuoteRuneBytes(what)
	case needEscape:
		shown = strconv.Quote(text)
	default:
		shown = "`" + text + "`"
	}
	return "invalid " + label + " " + shown + " in string"
}

func jsonParseHex4Bytes(b []byte) int {
	v := 0
	for _, c := range b {
		d := jsonHexVal(rune(c))
		if d < 0 {
			return -1
		}
		v = v*16 + d
	}
	return v
}

func (s *jsonScanner) scanString(path string) (string, bool) {
	n := len(s.src)
	i := s.i
	var out strings.Builder
	for {
		if i >= n {
			s.cut(path, "invalid JSON: unexpected EOF")
			return "", false
		}
		c := s.src[i]
		if c == '"' {
			s.i = i + 1
			return out.String(), true
		}
		if c == '\\' {
			bs := s.off[i]
			if len(s.raw)-bs < 2 {
				s.cut(path, "invalid JSON: unexpected EOF")
				return "", false
			}
			e := s.src[i+1]
			if e == 'u' {
				if len(s.raw)-bs < 6 {
					rest := s.raw[bs:]
					if jsonEscapedPrefix(rest) {
						s.cut(path, "invalid JSON: unexpected EOF")
						return "", false
					}
					s.failAtByte(path, "invalid JSON: "+jsonInvalidText("escape sequence", []byte(rest)), int64(bs+len(rest)))
					return "", false
				}
				seq := s.raw[bs : bs+6]
				if !jsonHexByte(seq[2]) || !jsonHexByte(seq[3]) || !jsonHexByte(seq[4]) || !jsonHexByte(seq[5]) {
					s.failAtByte(path, "invalid JSON: "+jsonInvalidText("escape sequence", []byte(seq)), int64(bs+6))
					return "", false
				}
				h := jsonParseHex4Bytes([]byte(seq[2:6]))
				i += 6
				if h >= 0xD800 && h <= 0xDBFF && i+6 <= n && s.src[i] == '\\' && s.src[i+1] == 'u' {
					if h2 := jsonHex4(s.src, i+2); h2 >= 0xDC00 && h2 <= 0xDFFF {
						out.WriteRune(rune(0x10000 + (h-0xD800)*0x400 + (h2 - 0xDC00)))
						i += 6
						continue
					}
				}
				if h >= 0xD800 && h <= 0xDFFF {
					out.WriteRune(utf8.RuneError)
				} else {
					out.WriteRune(rune(h))
				}
				continue
			}
			switch e {
			case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
				out.WriteRune(jsonEscCP(e))
				i += 2
				continue
			default:
				s.failAtByte(path, "invalid JSON: "+jsonInvalidText("escape sequence", []byte(s.raw[bs:bs+2])), int64(bs+2))
				return "", false
			}
		}
		if c < 0x20 {
			bs := s.off[i]
			s.failAtByte(path, "invalid JSON: "+jsonInvalidText("character", []byte(s.raw[bs:bs+1])), int64(bs+1))
			return "", false
		}
		out.WriteRune(c)
		i++
	}
}

func (s *jsonScanner) parseLiteral(path, word string) bool {
	for _, want := range []rune(word)[1:] {
		c := s.peek()
		if c == -1 {
			return s.cut(path, "invalid JSON: unexpected EOF")
		}
		if c != want {
			return s.bad(path, "invalid JSON: invalid character "+jsonCharQuote(c)+" in literal "+word+" (expecting "+jsonCharQuote(want)+")")
		}
		s.i++
	}
	return true
}

func (s *jsonScanner) parseNumber(path string) bool {
	if s.peek() == '-' {
		s.i++
	}
	c := s.peek()
	if c == -1 {
		return s.cut(path, "invalid JSON: unexpected EOF")
	}
	if c == '0' {
		s.i++
	} else if c >= '1' && c <= '9' {
		for c = s.peek(); c >= '0' && c <= '9'; c = s.peek() {
			s.i++
		}
	} else {
		return s.bad(path, "invalid JSON: invalid character "+jsonCharQuote(c)+" in numeric literal")
	}
	if s.peek() == '.' {
		s.i++
		c = s.peek()
		if c == -1 {
			return s.cut(path, "invalid JSON: unexpected EOF")
		}
		if c < '0' || c > '9' {
			return s.bad(path, "invalid JSON: invalid character "+jsonCharQuote(c)+" in numeric literal")
		}
		for c = s.peek(); c >= '0' && c <= '9'; c = s.peek() {
			s.i++
		}
	}
	c = s.peek()
	if c == 'e' || c == 'E' {
		s.i++
		c = s.peek()
		if c == '+' || c == '-' {
			s.i++
		}
		c = s.peek()
		if c == -1 {
			return s.cut(path, "invalid JSON: unexpected EOF")
		}
		if c < '0' || c > '9' {
			return s.bad(path, "invalid JSON: invalid character "+jsonCharQuote(c)+" in numeric literal")
		}
		for c = s.peek(); c >= '0' && c <= '9'; c = s.peek() {
			s.i++
		}
	}
	return true
}

func jsonPathIndex(path string, index int) string {
	return path + "/" + strconv.Itoa(index)
}

func (s *jsonScanner) parseValue(path string, ctx int) bool {
	s.skipWS()
	c := s.peek()
	if c == -1 {
		if ctx == 1 {
			return s.endq(path, "invalid JSON: unexpected end of JSON input")
		}
		at := 0
		if ctx == 2 {
			at = s.colon
		}
		return s.failAt(path, "invalid JSON: EOF", at)
	}
	switch c {
	case '{':
		s.i++
		s.tok = s.i
		return s.parseObject(path)
	case '[':
		s.i++
		s.tok = s.i
		return s.parseArray(path)
	case '"':
		s.i++
		_, ok := s.scanString(path)
		return ok
	case 't':
		s.i++
		return s.parseLiteral(path, "true")
	case 'f':
		s.i++
		return s.parseLiteral(path, "false")
	case 'n':
		s.i++
		return s.parseLiteral(path, "null")
	case '-':
		return s.parseNumber(path)
	default:
		if c >= '0' && c <= '9' {
			return s.parseNumber(path)
		}
		return s.bad(path, "invalid JSON: invalid character "+jsonCharQuote(c)+" looking for beginning of value")
	}
}

func (s *jsonScanner) parseArray(path string) bool {
	first := true
	count := 0
	comma := 0
	for {
		s.skipWS()
		c := s.peek()
		tok := s.i
		if first {
			if c == ']' {
				s.i++
				return true
			}
			if c == '}' {
				return s.bad(path, "invalid JSON: invalid character '}' looking for beginning of value")
			}
			if c == -1 {
				return s.endq(jsonPathIndex(path, count), "invalid JSON: unexpected end of JSON input")
			}
		} else {
			if c == ',' {
				comma = s.i
				tok = comma
				s.i++
				s.skipWS()
				c = s.peek()
				if c == ']' || c == '}' {
					return s.failAt(jsonPathIndex(path, count), "invalid JSON: invalid character ',' looking for beginning of value", comma+1)
				}
				if c == -1 {
					return s.endq(jsonPathIndex(path, count), "invalid JSON: unexpected end of JSON input")
				}
			} else {
				if c == ']' {
					s.i++
					return true
				}
				if c == -1 {
					return s.endq(jsonPathIndex(path, count), "invalid JSON: unexpected end of JSON input")
				}
				failPath := jsonPathIndex(path, count)
				if c == '}' {
					failPath = path
				}
				if c == ':' {
					if next := s.nextNonWSFrom(s.i + 1); next == ']' || next == '}' {
						return s.bad(failPath, "invalid JSON: invalid character ':' looking for beginning of value")
					}
				}
				return s.bad(failPath, "invalid JSON: invalid character "+jsonCharQuote(c)+" after array element")
			}
		}
		childPath := jsonPathIndex(path, count)
		s.tok = tok
		if !s.parseValue(childPath, 1) {
			return false
		}
		s.tok = s.i
		first = false
		count++
	}
}

func (s *jsonScanner) keyFail(path string) bool {
	c := s.peek()
	start := s.i
	if c == '{' || c == '[' {
		return s.failAt(path, "invalid JSON: object member name must be a string", start+1)
	}
	if c == 't' || c == 'f' || c == 'n' || c == '-' || (c >= '0' && c <= '9') {
		if !s.parseValue(path, 0) {
			return false
		}
		return s.failAt(path, "invalid JSON: object member name must be a string", start+1)
	}
	return s.bad(path, "invalid JSON: invalid character "+jsonCharQuote(c)+" looking for beginning of value")
}

func (s *jsonScanner) parseObject(path string) bool {
	first := true
	comma := 0
	for {
		s.skipWS()
		c := s.peek()
		if first {
			s.tok = s.i
		}
		if c == '}' {
			if first {
				s.i++
				return true
			}
			return s.failAt(path, "invalid JSON: invalid character ',' looking for beginning of value", comma+1)
		}
		if c == -1 {
			return s.endq(path, "invalid JSON: unexpected end of JSON input")
		}
		var key string
		if c == '"' {
			s.i++
			k, ok := s.scanString(path)
			if !ok {
				return false
			}
			key = k
		} else {
			if c == ',' {
				return s.bad(path, "invalid JSON: invalid character ',' looking for beginning of value")
			}
			return s.keyFail(path)
		}
		s.tok = s.i
		s.skipWS()
		c = s.peek()
		keyPath := jsonPath(path, key)
		if c == -1 {
			return s.failAt(keyPath, "invalid JSON: EOF", s.tok)
		}
		if c != ':' {
			return s.bad(keyPath, "invalid JSON: invalid character "+jsonCharQuote(c)+" after object key")
		}
		s.i++
		s.colon = s.i
		s.skipWS()
		c = s.peek()
		if c == '}' {
			return s.bad(keyPath, "invalid JSON: missing value after object key")
		}
		if c == ']' {
			return s.bad(keyPath, "invalid JSON: invalid character ']' after object key:value pair")
		}
		s.i = s.colon
		if !s.parseValue(keyPath, 2) {
			return false
		}
		s.tok = s.i
		first = false
		s.skipWS()
		c = s.peek()
		if c == '}' {
			s.i++
			return true
		}
		if c == -1 {
			return s.endq(path, "invalid JSON: unexpected end of JSON input")
		}
		if c != ',' {
			if c == ':' {
				if next := s.nextNonWSFrom(s.i + 1); next == ']' || next == '}' {
					return s.bad(path, "invalid JSON: invalid character ':' looking for beginning of value")
				}
			}
			return s.bad(path, "invalid JSON: invalid character "+jsonCharQuote(c)+" after object key:value pair")
		}
		comma = s.i
		s.tok = comma
		s.i++
		s.skipWS()
		c = s.peek()
		if c == -1 {
			return s.endq(path, "invalid JSON: unexpected end of JSON input")
		}
		if c != '"' {
			if c == '}' || c == ']' {
				return s.failAt(path, "invalid JSON: invalid character ',' looking for beginning of value", comma+1)
			}
			return s.keyFail(path)
		}
	}
}

func (s *jsonScanner) trailing(end int) {
	c := s.peek()
	if c == '{' || c == '[' {
		s.failAt("", "multiple JSON values", s.i+1)
		return
	}
	s.tok = end
	if s.parseValue("", 0) {
		s.failAt("", "multiple JSON values", s.i)
		return
	}
	msg := s.failed.Message
	if strings.HasPrefix(msg, "invalid JSON: ") {
		msg = strings.TrimPrefix(msg, "invalid JSON: ")
	}
	s.failed = &JSONScanError{Path: "", Message: msg, Offset: s.byteOffset(end)}
}
