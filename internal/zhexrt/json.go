package zhexrt

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Json is the host-predeclared recursive tree type: Null, Bool(value),
// Text(value), Number(literal), List(values), Object(fields). Variants
// keep the declaration order (Null first), which match emission relies
// on.
type Json struct {
	Kind   int // 0 Null, 1 Bool, 2 Text, 3 Number, 4 List, 5 Object
	Bool   bool
	Text   string // Text's value, or Number's literal
	List   *List[*Json]
	Object *Map[string, *Json]
}

// jsonFailure mirrors the interpreter's internal parse failure, so tree
// mode reports the same messages, codes, and details.
type jsonFailure struct {
	path, message    string
	code             string
	reason           string
	expected, actual string
	offset           int64
	pathComplete     bool
}

func (e *jsonFailure) Error() string { return e.message }

func jsonPath(path, key string) string {
	return path + "/" + strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
}

func jsonScanFailure(raw string) *jsonFailure {
	if e := ScanJSON(raw); e != nil {
		return &jsonFailure{path: e.Path, message: e.Message, code: "json-syntax", offset: e.Offset, pathComplete: true}
	}
	return nil
}

func jsonSyntaxError(dec *json.Decoder, raw, path string, err error) error {
	if f := jsonScanFailure(raw); f != nil {
		return f
	}
	offset := dec.InputOffset()
	var syntax *json.SyntaxError
	if errors.As(err, &syntax) {
		offset = syntax.Offset
	}
	return &jsonFailure{path: path, message: "invalid JSON", code: "json-syntax", offset: offset}
}

func jsonTokenFailure(dec *json.Decoder, raw, path string) *jsonFailure {
	if f := jsonScanFailure(raw); f != nil {
		return f
	}
	return &jsonFailure{path: path, message: "invalid JSON", code: "json-syntax", offset: dec.InputOffset()}
}

func jsonTrailingFailure(dec *json.Decoder, raw string) *jsonFailure {
	if f := jsonScanFailure(raw); f != nil {
		return f
	}
	return &jsonFailure{path: "", message: "invalid JSON", code: "json-syntax", offset: dec.InputOffset()}
}

func jsonErr(pos Pos, op string, err error) *Error {
	f, ok := err.(*jsonFailure)
	if !ok {
		f = &jsonFailure{message: err.Error(), code: "json-syntax"}
	}
	details := map[string]string{"path": f.path}
	if f.reason != "" {
		details["reason"] = f.reason
	}
	if f.expected != "" {
		details["expected"] = f.expected
	}
	if f.actual != "" {
		details["actual"] = f.actual
	}
	if f.code == "json-syntax" {
		details["offset"] = strconv.FormatInt(f.offset, 10)
	}
	return &Error{Pos: pos, Code: f.code, Operation: op, Message: fmt.Sprintf("%s at %q", f.message, f.path), Details: details}
}

// decodeJSONDocument runs the shared UTF-8, surrogate, streaming-decoder, and
// trailing-token checks before handing the root value to parse.
func decodeJSONDocument[T any](raw string, parse func(*json.Decoder) (T, error)) (T, error) {
	var zero T
	if !utf8.ValidString(raw) {
		return zero, &jsonFailure{message: "JSON is not valid UTF-8", code: "json-syntax"}
	}
	if err := validateJSONSurrogates(raw); err != nil {
		return zero, err
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	value, err := parse(dec)
	if err != nil {
		return zero, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return zero, jsonTrailingFailure(dec, raw)
	}
	return value, nil
}

// JsonParse is json.parse: one JSON value as a Json tree.
func JsonParse(pos Pos, raw string) Result[*Json] {
	tree, err := decodeJSONDocument(raw, func(dec *json.Decoder) (*Json, error) {
		v, failed := parseJSONTree(dec, raw, 0)
		if failed != nil {
			return nil, failed
		}
		return v, nil
	})
	if err != nil {
		return Result[*Json]{Err: jsonErr(pos, "json.parse", err)}
	}
	return Ok(tree)
}

func parseJSONTree(dec *json.Decoder, raw string, depth int) (*Json, *jsonFailure) {
	if depth > jsonDepthLimit {
		return nil, &jsonFailure{message: "JSON nesting limit exceeded", code: "json-depth"}
	}
	token, err := dec.Token()
	if err != nil {
		return nil, jsonSyntaxError(dec, raw, "", err).(*jsonFailure)
	}
	switch v := token.(type) {
	case nil:
		return &Json{Kind: 0}, nil
	case bool:
		return &Json{Kind: 1, Bool: v}, nil
	case string:
		return &Json{Kind: 2, Text: v}, nil
	case json.Number:
		return &Json{Kind: 3, Text: string(v)}, nil
	case json.Delim:
		if v == '[' {
			n := &Json{Kind: 4, List: &List[*Json]{}}
			for dec.More() {
				if len(n.List.Items) >= MaxElements {
					return nil, &jsonFailure{message: "list exceeds element limit", code: "json-range", reason: "list-limit"}
				}
				child, failed := parseJSONTree(dec, raw, depth+1)
				if failed != nil {
					return nil, failed.under(jsonSegment{index: len(n.List.Items), indexed: true})
				}
				n.List.Items = append(n.List.Items, child)
			}
			if _, err := dec.Token(); err != nil {
				return nil, jsonSyntaxError(dec, raw, "", err).(*jsonFailure)
			}
			return n, nil
		}
		if v == '{' {
			n := &Json{Kind: 5, Object: NewMap[string, *Json]()}
			for dec.More() {
				if len(n.Object.Entries) >= MaxElements {
					return nil, &jsonFailure{message: "map exceeds element limit", code: "json-range", reason: "map-limit"}
				}
				key, err := dec.Token()
				if err != nil {
					return nil, jsonSyntaxError(dec, raw, "", err).(*jsonFailure)
				}
				name, ok := key.(string)
				if !ok {
					return nil, jsonTokenFailure(dec, raw, "")
				}
				if _, dup := n.Object.index[name]; dup {
					f := &jsonFailure{message: "duplicate object key", code: "json-field", reason: "duplicate"}
					return nil, f.under(jsonSegment{key: name})
				}
				child, failed := parseJSONTree(dec, raw, depth+1)
				if failed != nil {
					return nil, failed.under(jsonSegment{key: name})
				}
				n.Object.put(name, child)
			}
			if _, err := dec.Token(); err != nil {
				return nil, jsonSyntaxError(dec, raw, "", err).(*jsonFailure)
			}
			return n, nil
		}
	}
	return nil, jsonTokenFailure(dec, raw, "")
}

// JsonEncode is json.encode over a tree: compact, key order and number
// literals preserved byte-for-byte.
// JsonEqual is == on the Json tree: the same variant with equal parts. Two
// objects are equal when they hold the same keys and values, whatever their
// order; two numbers when their literals are the same text.
func JsonEqual(a, b *Json) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil || a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case 0: // Null
		return true
	case 1: // Bool
		return a.Bool == b.Bool
	case 2, 3: // Text, Number(literal)
		return a.Text == b.Text
	case 4: // List
		return ListEqual(a.List, b.List, JsonEqual)
	case 5: // Object
		return MapEqual(a.Object, b.Object, JsonEqual)
	}
	return false
}

func JsonEncode(pos Pos, v *Json) Result[string] {
	var out strings.Builder
	if err := appendJSONTree(&out, v, 0); err != nil {
		return Result[string]{Err: jsonErr(pos, "json.encode", err)}
	}
	return Ok(out.String())
}

const jsonHex = "0123456789abcdef"

// writeJSONString writes s as a JSON string literal byte-identical to
// encoding/json.Marshal (including HTML escaping of <, >, & and U+2028/U+2029).
func writeJSONString(out *strings.Builder, s string) {
	out.WriteByte('"')
	start := 0
	for i := 0; i < len(s); {
		if b := s[i]; b < utf8.RuneSelf {
			if b >= 0x20 && b != '"' && b != '\\' && b != '<' && b != '>' && b != '&' {
				i++
				continue
			}
			out.WriteString(s[start:i])
			switch b {
			case '\\', '"':
				out.WriteByte('\\')
				out.WriteByte(b)
			case '\b':
				out.WriteString(`\b`)
			case '\f':
				out.WriteString(`\f`)
			case '\n':
				out.WriteString(`\n`)
			case '\r':
				out.WriteString(`\r`)
			case '\t':
				out.WriteString(`\t`)
			default:
				out.WriteString(`\u00`)
				out.WriteByte(jsonHex[b>>4])
				out.WriteByte(jsonHex[b&0xF])
			}
			i++
			start = i
			continue
		}
		c, size := utf8.DecodeRuneInString(s[i:])
		if c == utf8.RuneError && size == 1 {
			out.WriteString(s[start:i])
			out.WriteString(`\ufffd`)
			i += size
			start = i
			continue
		}
		if c == '\u2028' {
			out.WriteString(s[start:i])
			out.WriteString(`\u2028`)
			i += size
			start = i
			continue
		}
		if c == '\u2029' {
			out.WriteString(s[start:i])
			out.WriteString(`\u2029`)
			i += size
			start = i
			continue
		}
		i += size
	}
	out.WriteString(s[start:])
	out.WriteByte('"')
}

func appendJSONTree(out *strings.Builder, v *Json, depth int) *jsonFailure {
	if depth > jsonDepthLimit {
		return &jsonFailure{message: "JSON nesting limit exceeded", code: "json-depth"}
	}
	switch v.Kind {
	case 0:
		out.WriteString("null")
	case 1:
		if v.Bool {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
	case 2:
		if !utf8.ValidString(v.Text) {
			return &jsonFailure{message: "string is not valid UTF-8", code: "json-type", expected: "String", actual: "invalid UTF-8"}
		}
		writeJSONString(out, v.Text)
	case 3:
		literal := v.Text
		if !jsonNumberLiteral(literal) {
			return &jsonFailure{message: fmt.Sprintf("number literal %q is not valid JSON", literal), code: "json-type", expected: "number", actual: literal}
		}
		out.WriteString(literal)
	case 4:
		out.WriteByte('[')
		for i, item := range v.List.Items {
			if i > 0 {
				out.WriteByte(',')
			}
			if err := appendJSONTree(out, item, depth+1); err != nil {
				return err.under(jsonSegment{index: i, indexed: true})
			}
		}
		out.WriteByte(']')
	default:
		out.WriteByte('{')
		for i, item := range v.Object.Rows() {
			if i > 0 {
				out.WriteByte(',')
			}
			if !utf8.ValidString(item.Key) {
				return &jsonFailure{message: "map key is not valid UTF-8", code: "json-type", expected: "String", actual: "invalid UTF-8"}
			}
			writeJSONString(out, item.Key)
			out.WriteByte(':')
			if err := appendJSONTree(out, item.Value, depth+1); err != nil {
				return err.under(jsonSegment{key: item.Key})
			}
		}
		out.WriteByte('}')
	}
	return nil
}

// jsonNumberLiteral validates against the JSON number grammar, moved
// from the interpreter.
func jsonNumberLiteral(text string) bool {
	i := 0
	digits := func() bool {
		start := i
		for i < len(text) && text[i] >= '0' && text[i] <= '9' {
			i++
		}
		return i > start
	}
	integer := func() bool {
		start := i
		if !digits() {
			return false
		}
		leadingZero := text[start] == '0' && i-start > 1
		return !leadingZero
	}
	if i < len(text) && text[i] == '-' {
		i++
	}
	if !integer() {
		return false
	}
	if i < len(text) && text[i] == '.' {
		i++
		if !digits() {
			return false
		}
	}
	if i < len(text) && (text[i] == 'e' || text[i] == 'E') {
		i++
		if i < len(text) && (text[i] == '+' || text[i] == '-') {
			i++
		}
		if !digits() {
			return false
		}
	}
	return i == len(text)
}

func validateJSONSurrogates(raw string) error {
	inString := false
	for i := 0; i < len(raw); i++ {
		if !inString {
			if raw[i] == '"' {
				inString = true
			}
			continue
		}
		if raw[i] == '"' {
			inString = false
			continue
		}
		if raw[i] != '\\' {
			continue
		}
		if i+1 >= len(raw) {
			break
		}
		if raw[i+1] != 'u' {
			i++
			continue
		}
		if i+6 > len(raw) {
			break
		}
		first, err := strconv.ParseUint(raw[i+2:i+6], 16, 16)
		if err != nil {
			break
		}
		second, paired := uint64(0), false
		if i+12 <= len(raw) && raw[i+6:i+8] == "\\u" {
			second, err = strconv.ParseUint(raw[i+8:i+12], 16, 16)
			paired = err == nil
		}
		low := first >= 0xDC00 && first <= 0xDFFF
		high := first >= 0xD800 && first <= 0xDBFF
		if low || high && !(paired && second >= 0xDC00 && second <= 0xDFFF) {
			// The interpreter's message and offset: the escape's own byte,
			// counted from one.
			return &jsonFailure{message: "unpaired UTF-16 surrogate", code: "json-syntax", offset: int64(i + 1)}
		}
		if high {
			i += 11
		} else {
			i += 5
		}
	}
	return nil
}
