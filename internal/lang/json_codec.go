package lang

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
	"zhex/internal/zhexrt"
)

type jsonField struct {
	name   string
	schema *jsonSchema
	// defExpr is the default the record's type declares for the field, nil
	// when it has none; decode evaluates it afresh for each record that
	// omits the field and has no defaults value of its own (#488).
	defExpr *expression
}
type jsonSchema struct {
	typ        valueType
	kind       string
	fields     []jsonField
	fieldIndex map[string]int
	element    *jsonSchema
}

func (s *jsonSchema) fieldIdx(name string) (int, bool) {
	if s.fieldIndex == nil {
		s.fieldIndex = make(map[string]int, len(s.fields))
		for i, f := range s.fields {
			s.fieldIndex[f.name] = i
		}
	}
	idx, ok := s.fieldIndex[name]
	return idx, ok
}

func (c *checker) makeJSONSchema(typ valueType, active map[valueType]bool, decoding bool) (*jsonSchema, error) {
	return c.buildJSONSchema(typ, active, make(map[valueType]*jsonSchema), decoding)
}
func (c *checker) buildJSONSchema(typ valueType, active map[valueType]bool, cache map[valueType]*jsonSchema, decoding bool) (*jsonSchema, error) {
	if active[typ] {
		return nil, fmt.Errorf("recursive type")
	}
	if schema := cache[typ]; schema != nil {
		return schema, nil
	}
	active[typ] = true
	defer delete(active, typ)
	s := &jsonSchema{typ: typ}
	cache[typ] = s
	if isInlineRecordType(typ) {
		return nil, fmt.Errorf("unsupported type")
	}
	switch typ {
	case intType:
		s.kind = "int"
		return s, nil
	case boolType:
		s.kind = "bool"
		return s, nil
	case stringType:
		s.kind = "string"
		return s, nil
	}
	if kind, inner, ok := collectionInner(typ); ok {
		if kind != "List" {
			return nil, fmt.Errorf("unsupported collection")
		}
		s.kind = "list"
		v, err := c.buildJSONSchema(inner, active, cache, decoding)
		s.element = v
		return s, err
	}
	if elem, args, ok := typeApplication(typ); ok && elem == "Set" && len(args) == 1 {
		// A set encodes as a JSON array in insertion order; there is no set
		// decode target in v1, so only the encode direction builds a schema.
		if decoding {
			return nil, fmt.Errorf("sets cannot be decoded")
		}
		s.kind = "set"
		v, err := c.buildJSONSchema(args[0], active, cache, decoding)
		s.element = v
		return s, err
	}
	if key, val, ok := mapTypes(typ); ok {
		if key != stringType {
			return nil, fmt.Errorf("non-string map key")
		}
		s.kind = "map"
		v, err := c.buildJSONSchema(val, active, cache, decoding)
		s.element = v
		return s, err
	}
	if base, args, ok := typeApplication(typ); ok && base == "Option" && len(args) == 1 {
		s.kind = "option"
		v, err := c.buildJSONSchema(args[0], active, cache, decoding)
		s.element = v
		if err == nil && v.kind == "option" {
			return nil, fmt.Errorf("nested Option cannot round-trip through JSON null")
		}
		return s, err
	}
	if record := c.types.all[string(typ)]; record != nil && !record.choice {
		s.kind = "record"
		s.fieldIndex = make(map[string]int, len(record.fields))
		for i, field := range record.fields {
			f, err := c.buildJSONSchema(field.typ, active, cache, decoding)
			if err != nil {
				return nil, err
			}
			s.fields = append(s.fields, jsonField{field.name, f, field.defaultExpr})
			s.fieldIndex[field.name] = i
		}
		return s, nil
	}
	return nil, fmt.Errorf("unsupported type")
}

type jsonMember struct {
	key string
	val *jsonNode
}
type jsonNode struct {
	kind    string
	text    string
	boolean bool
	array   []*jsonNode
	object  []jsonMember
}
type jsonFailure struct {
	path, message    string
	code             Code
	reason           string
	expected, actual string
	offset           int64
}

func (e *jsonFailure) Error() string { return e.message }
func jsonPath(path, key string) string {
	return path + "/" + strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
}
func jsonScanFailure(raw string) *jsonFailure {
	if e := zhexrt.ScanJSON(raw); e != nil {
		return &jsonFailure{path: e.Path, message: e.Message, code: CodeJSONSyntax, offset: e.Offset}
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
	return &jsonFailure{path: path, message: "invalid JSON", code: CodeJSONSyntax, offset: offset}
}
func jsonTokenFailure(dec *json.Decoder, raw, path string) *jsonFailure {
	if f := jsonScanFailure(raw); f != nil {
		return f
	}
	return &jsonFailure{path: path, message: "invalid JSON", code: CodeJSONSyntax, offset: dec.InputOffset()}
}
func jsonTrailingFailure(dec *json.Decoder, raw string) *jsonFailure {
	if f := jsonScanFailure(raw); f != nil {
		return f
	}
	return &jsonFailure{path: "", message: "invalid JSON", code: CodeJSONSyntax, offset: dec.InputOffset()}
}
func parseJSON(dec *json.Decoder, raw, path string, depth int) (*jsonNode, error) {
	if depth > 256 {
		return nil, &jsonFailure{path: path, message: "JSON nesting limit exceeded", code: CodeJSONDepth}
	}
	token, err := dec.Token()
	if err != nil {
		return nil, jsonSyntaxError(dec, raw, path, err)
	}
	switch v := token.(type) {
	case nil:
		return &jsonNode{kind: "null"}, nil
	case bool:
		return &jsonNode{kind: "bool", boolean: v}, nil
	case string:
		return &jsonNode{kind: "string", text: v}, nil
	case json.Number:
		return &jsonNode{kind: "number", text: string(v)}, nil
	case json.Delim:
		if v == '[' {
			n := &jsonNode{kind: "array"}
			for dec.More() {
				child, err := parseJSON(dec, raw, fmt.Sprintf("%s/%d", path, len(n.array)), depth+1)
				if err != nil {
					return nil, err
				}
				n.array = append(n.array, child)
			}
			if _, err := dec.Token(); err != nil {
				return nil, jsonSyntaxError(dec, raw, path, err)
			}
			return n, nil
		}
		if v == '{' {
			n := &jsonNode{kind: "object"}
			seen := map[string]bool{}
			for dec.More() {
				key, err := dec.Token()
				if err != nil {
					return nil, jsonSyntaxError(dec, raw, path, err)
				}
				name, ok := key.(string)
				if !ok {
					return nil, jsonTokenFailure(dec, raw, path)
				}
				p := jsonPath(path, name)
				if seen[name] {
					return nil, &jsonFailure{path: p, message: "duplicate object key", code: CodeJSONField, reason: "duplicate"}
				}
				seen[name] = true
				child, err := parseJSON(dec, raw, p, depth+1)
				if err != nil {
					return nil, err
				}
				n.object = append(n.object, jsonMember{name, child})
			}
			if _, err := dec.Token(); err != nil {
				return nil, jsonSyntaxError(dec, raw, path, err)
			}
			return n, nil
		}
	}
	return nil, jsonTokenFailure(dec, raw, path)
}

// exactJSONInt accepts only integer-form JSON tokens in the signed 128-bit range.
func exactJSONInt(text string) (i128, bool) {
	if strings.ContainsAny(text, ".eE") {
		return zhexrt.Int{}, false
	}
	return zhexrt.Parse(text)
}

type jsonClone struct {
	lists   map[*listValue]*listValue
	maps    map[*mapValue]*mapValue
	records map[*recordValue]*recordValue
	choices map[*choiceValue]*choiceValue
}

func newJSONClone() *jsonClone {
	return &jsonClone{lists: map[*listValue]*listValue{}, maps: map[*mapValue]*mapValue{}, records: map[*recordValue]*recordValue{}, choices: map[*choiceValue]*choiceValue{}}
}
func (m *jsonClone) clone(v value) value {
	if v.list != nil {
		if old := m.lists[v.list]; old != nil {
			v.list = old
			return v
		}
		src := v.list
		dst := &listValue{items: make([]value, len(src.items))}
		m.lists[src] = dst
		v.list = dst
		for i, item := range src.items {
			dst.items[i] = m.clone(item)
		}
		return v
	}
	if v.mapping != nil {
		if old := m.maps[v.mapping]; old != nil {
			v.mapping = old
			return v
		}
		src := v.mapping
		rows := src.rows()
		dst := &mapValue{keyType: src.keyType, index: make(map[mapKey]int), entries: make([]mapEntry, len(rows))}
		m.maps[src] = dst
		v.mapping = dst
		for i, e := range rows {
			dst.entries[i] = mapEntry{key: e.key, value: m.clone(e.value)}
			dst.index[e.key] = i
		}
		return v
	}
	if v.record != nil {
		if old := m.records[v.record]; old != nil {
			v.record = old
			return v
		}
		src := v.record
		dst := &recordValue{name: src.name, fields: make([]value, len(src.fields))}
		m.records[src] = dst
		v.record = dst
		for i, item := range src.fields {
			dst.fields[i] = m.clone(item)
		}
		return v
	}
	if v.choice != nil {
		if old := m.choices[v.choice]; old != nil {
			v.choice = old
			return v
		}
		src := v.choice
		dst := &choiceValue{name: src.name, variant: src.variant, fields: make([]value, len(src.fields))}
		m.choices[src] = dst
		v.choice = dst
		for i, item := range src.fields {
			dst.fields[i] = m.clone(item)
		}
		return v
	}
	return v
}

// jsonDefaultEval evaluates a record type's field default at decode time,
// afresh per fill, the way a constructor evaluates its omitted defaults.
type jsonDefaultEval func(*expression) (value, error)

func decodeJSONValue(n *jsonNode, s *jsonSchema, def *value, memo *jsonClone, path string, eval jsonDefaultEval) (value, error) {
	fail := func(msg string) (value, error) {
		return value{}, &jsonFailure{path: path, message: msg, code: CodeJSONType, expected: string(s.typ), actual: n.kind}
	}
	if s.kind == "option" {
		if n.kind == "null" {
			return value{choice: &choiceValue{name: "Option.None", variant: 0}}, nil
		}
		var inner *value
		if def != nil && def.choice != nil && def.choice.variant == 1 {
			inner = &def.choice.fields[0]
		}
		v, err := decodeJSONValue(n, s.element, inner, memo, path, eval)
		if err != nil {
			return value{}, err
		}
		return value{choice: &choiceValue{name: "Option.Some", variant: 1, fields: []value{v}}}, nil
	}
	switch s.kind {
	case "int":
		if n.kind != "number" {
			return fail("expected Int")
		}
		v, ok := exactJSONInt(n.text)
		if !ok {
			return value{}, &jsonFailure{path: path, message: "expected an integer-form signed 128-bit number", code: CodeJSONRange, expected: "Int", actual: "number"}
		}
		return value{number: v}, nil
	case "bool":
		if n.kind != "bool" {
			return fail("expected Bool")
		}
		return value{boolean: n.boolean}, nil
	case "string":
		if n.kind != "string" {
			return fail("expected String")
		}
		return value{text: n.text}, nil
	case "list":
		if n.kind != "array" {
			return fail("expected array")
		}
		if len(n.array) > maxCollectionElements {
			return value{}, &jsonFailure{path: path, message: "list exceeds element limit", code: CodeJSONRange, reason: "list-limit"}
		}
		items := make([]value, len(n.array))
		for i, item := range n.array {
			v, err := decodeJSONValue(item, s.element, nil, memo, fmt.Sprintf("%s/%d", path, i), eval)
			if err != nil {
				return value{}, err
			}
			items[i] = v
		}
		return value{list: &listValue{items: items}}, nil
	case "map":
		if n.kind != "object" {
			return fail("expected object")
		}
		if len(n.object) > maxCollectionElements {
			return value{}, &jsonFailure{path: path, message: "map exceeds element limit", code: CodeJSONRange, reason: "map-limit"}
		}
		m := &mapValue{keyType: stringType, index: map[mapKey]int{}}
		for _, item := range n.object {
			v, err := decodeJSONValue(item.val, s.element, nil, memo, jsonPath(path, item.key), eval)
			if err != nil {
				return value{}, err
			}
			m.put(value{text: item.key}, v)
		}
		return value{mapping: m}, nil
	case "record":
		if n.kind != "object" {
			return fail("expected object")
		}
		lookup := map[string]*jsonNode{}
		for _, item := range n.object {
			if _, ok := s.fieldIdx(item.key); !ok {
				return value{}, &jsonFailure{path: jsonPath(path, item.key), message: "unknown field", code: CodeJSONField, reason: "unknown"}
			}
			lookup[item.key] = item.val
		}
		out := &recordValue{name: string(s.typ), fields: make([]value, len(s.fields))}
		for i, f := range s.fields {
			node, present := lookup[f.name]
			var fallback *value
			if def != nil && def.record != nil {
				fallback = &def.record.fields[i]
			}
			if !present {
				if fallback == nil {
					if f.defExpr != nil && eval != nil {
						v, err := eval(f.defExpr)
						if err != nil {
							return value{}, err
						}
						out.fields[i] = v
						continue
					}
					return value{}, &jsonFailure{path: jsonPath(path, f.name), message: "missing required field", code: CodeJSONField, reason: "missing"}
				}
				out.fields[i] = memo.clone(*fallback)
				continue
			}
			v, err := decodeJSONValue(node, f.schema, fallback, memo, jsonPath(path, f.name), eval)
			if err != nil {
				return value{}, err
			}
			out.fields[i] = v
		}
		return value{record: out}, nil
	}
	return fail("unsupported JSON type")
}
func jsonError(pos position, op string, err error) value {
	f, ok := err.(*jsonFailure)
	if !ok {
		f = &jsonFailure{message: err.Error(), code: CodeJSONSyntax}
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
	if f.code == CodeJSONSyntax {
		details["offset"] = strconv.FormatInt(f.offset, 10)
	}
	return failedCollection(pos, f.code, op, fmt.Sprintf("%s at %q", f.message, f.path), details)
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
		if first >= 0xDC00 && first <= 0xDFFF {
			return &jsonFailure{message: "unpaired UTF-16 surrogate", code: CodeJSONSyntax, offset: int64(i + 1)}
		}
		if first >= 0xD800 && first <= 0xDBFF {
			if i+12 > len(raw) || raw[i+6] != '\\' || raw[i+7] != 'u' {
				return &jsonFailure{message: "unpaired UTF-16 surrogate", code: CodeJSONSyntax, offset: int64(i + 1)}
			}
			second, err := strconv.ParseUint(raw[i+8:i+12], 16, 16)
			if err != nil || second < 0xDC00 || second > 0xDFFF {
				return &jsonFailure{message: "unpaired UTF-16 surrogate", code: CodeJSONSyntax, offset: int64(i + 1)}
			}
			i += 11
			continue
		}
		i += 5
	}
	return nil
}

// parseJSONRoot runs the strictness preamble decode and tree parse share:
// UTF-8 and surrogate validation, the parse itself, and the single
// top-level value check.
func parseJSONRoot(pos position, op, raw string) (*jsonNode, value, bool) {
	if !utf8.ValidString(raw) {
		return nil, jsonError(pos, op, &jsonFailure{message: "JSON is not valid UTF-8", code: CodeJSONSyntax}), false
	}
	if err := validateJSONSurrogates(raw); err != nil {
		return nil, jsonError(pos, op, err), false
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	node, err := parseJSON(dec, raw, "", 0)
	if err != nil {
		return nil, jsonError(pos, op, err), false
	}
	if _, err = dec.Token(); err != io.EOF {
		return nil, jsonError(pos, op, jsonTrailingFailure(dec, raw)), false
	}
	return node, value{}, true
}

// decodeJSON decodes raw into the schema's type. A record with no defaults
// value of its own fills an omitted field from its type's declared default,
// evaluated afresh by eval (#488); a non-jsonFailure error from eval is a
// runtime error, not a Result.
func decodeJSON(pos position, raw string, defaults value, s *jsonSchema, eval jsonDefaultEval) (value, error) {
	node, failed, ok := parseJSONRoot(pos, "json.decode", raw)
	if !ok {
		return failed, nil
	}
	v, err := decodeJSONValue(node, s, &defaults, newJSONClone(), "", eval)
	if err != nil {
		if _, ok := err.(*jsonFailure); !ok {
			return value{}, err
		}
		return jsonError(pos, "json.decode", err), nil
	}
	return value{result: &inputResult{value: v}}, nil
}

// jsonTreeValue converts one parsed node into a Json choice value; the list
// and map element caps apply to tree mode exactly as they do to typed decode.
func jsonTreeValue(n *jsonNode, path string) (value, error) {
	switch n.kind {
	case "null":
		return value{choice: &choiceValue{name: "Json.Null"}}, nil
	case "bool":
		return value{choice: &choiceValue{name: "Json.Bool", variant: 1, fields: []value{{boolean: n.boolean}}}}, nil
	case "string":
		return value{choice: &choiceValue{name: "Json.Text", variant: 2, fields: []value{{text: n.text}}}}, nil
	case "number":
		return value{choice: &choiceValue{name: "Json.Number", variant: 3, fields: []value{{text: n.text}}}}, nil
	case "array":
		if len(n.array) > maxCollectionElements {
			return value{}, &jsonFailure{path: path, message: "list exceeds element limit", code: CodeJSONRange, reason: "list-limit"}
		}
		items := make([]value, len(n.array))
		for i, item := range n.array {
			v, err := jsonTreeValue(item, fmt.Sprintf("%s/%d", path, i))
			if err != nil {
				return value{}, err
			}
			items[i] = v
		}
		return value{choice: &choiceValue{name: "Json.List", variant: 4, fields: []value{{list: &listValue{items: items}}}}}, nil
	default:
		if len(n.object) > maxCollectionElements {
			return value{}, &jsonFailure{path: path, message: "map exceeds element limit", code: CodeJSONRange, reason: "map-limit"}
		}
		m := &mapValue{keyType: stringType, index: map[mapKey]int{}}
		for _, item := range n.object {
			v, err := jsonTreeValue(item.val, jsonPath(path, item.key))
			if err != nil {
				return value{}, err
			}
			m.put(value{text: item.key}, v)
		}
		return value{choice: &choiceValue{name: "Json.Object", variant: 5, fields: []value{{mapping: m}}}}, nil
	}
}

func parseJSONTree(pos position, raw string) value {
	node, failed, ok := parseJSONRoot(pos, "json.parse", raw)
	if !ok {
		return failed
	}
	v, err := jsonTreeValue(node, "")
	if err != nil {
		return jsonError(pos, "json.parse", err)
	}
	return value{result: &inputResult{value: v}}
}

// appendJSONString writes text as a JSON string byte-identical to json.Marshal
// (including HTML escaping of <, >, &), avoiding reflection for plain ASCII.
func appendJSONString(out *bytes.Buffer, text string) {
	for i := 0; i < len(text); i++ {
		b := text[i]
		if b < 0x20 || b >= utf8.RuneSelf || b == '"' || b == '\\' || b == '<' || b == '>' || b == '&' {
			encoded, _ := json.Marshal(text)
			out.Write(encoded)
			return
		}
	}
	out.WriteByte('"')
	out.WriteString(text)
	out.WriteByte('"')
}

func appendJSONValidString(out *bytes.Buffer, text, path, label string) error {
	for i := 0; i < len(text); i++ {
		b := text[i]
		if b < 0x20 || b >= utf8.RuneSelf || b == '"' || b == '\\' || b == '<' || b == '>' || b == '&' {
			if !utf8.ValidString(text) {
				return &jsonFailure{path: path, message: label + " is not valid UTF-8", code: CodeJSONType, expected: "String", actual: "invalid UTF-8"}
			}
			encoded, _ := json.Marshal(text)
			out.Write(encoded)
			return nil
		}
	}
	out.WriteByte('"')
	out.WriteString(text)
	out.WriteByte('"')
	return nil
}

func appendJSON(out *bytes.Buffer, v value, s *jsonSchema, path string, depth int) error {
	if depth > 256 {
		return &jsonFailure{path: path, message: "JSON nesting limit exceeded", code: CodeJSONDepth}
	}
	switch s.kind {
	case "int":
		out.WriteString(zhexrt.Str(v.number))
	case "bool":
		out.WriteString(strconv.FormatBool(v.boolean))
	case "string":
		return appendJSONValidString(out, v.text, path, "string")
	case "option":
		if v.choice.variant == 0 {
			out.WriteString("null")
		} else {
			return appendJSON(out, v.choice.fields[0], s.element, path, depth)
		}
	case "list":
		out.WriteByte('[')
		for i, item := range v.list.items {
			if i > 0 {
				out.WriteByte(',')
			}
			if err := appendJSON(out, item, s.element, fmt.Sprintf("%s/%d", path, i), depth+1); err != nil {
				return err
			}
		}
		out.WriteByte(']')
	case "set":
		out.WriteByte('[')
		for i, k := range v.set.rows() {
			if i > 0 {
				out.WriteByte(',')
			}
			if err := appendJSON(out, v.set.keyValue(k), s.element, fmt.Sprintf("%s/%d", path, i), depth+1); err != nil {
				return err
			}
		}
		out.WriteByte(']')
	case "map":
		out.WriteByte('{')
		for i, item := range v.mapping.rows() {
			if i > 0 {
				out.WriteByte(',')
			}
			if err := appendJSONValidString(out, item.key.text, path, "map key"); err != nil {
				return err
			}
			out.WriteByte(':')
			if err := appendJSON(out, item.value, s.element, jsonPath(path, item.key.text), depth+1); err != nil {
				return err
			}
		}
		out.WriteByte('}')
	case "record":
		out.WriteByte('{')
		for i, f := range s.fields {
			if i > 0 {
				out.WriteByte(',')
			}
			appendJSONString(out, f.name)
			out.WriteByte(':')
			if err := appendJSON(out, v.record.fields[i], f.schema, jsonPath(path, f.name), depth+1); err != nil {
				return err
			}
		}
		out.WriteByte('}')
	default:
		return &jsonFailure{path: path, message: "unsupported JSON type", code: CodeJSONType}
	}
	return nil
}
func encodeJSON(pos position, v value, s *jsonSchema) value {
	var out bytes.Buffer
	if err := appendJSON(&out, v, s, "", 0); err != nil {
		return jsonError(pos, "json.encode", err)
	}
	return value{result: &inputResult{value: value{text: out.String()}}}
}

// jsonNumberLiteral reports whether text matches the JSON number grammar:
// -?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?.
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

// appendJSONTree encodes a Json tree; the Number payload is a String, so its
// literal is validated against the JSON number grammar at this boundary.
func appendJSONTree(out *bytes.Buffer, v value, path string, depth int) error {
	if depth > 256 {
		return &jsonFailure{path: path, message: "JSON nesting limit exceeded", code: CodeJSONDepth}
	}
	choice := v.choice
	switch choice.variant {
	case 0:
		out.WriteString("null")
	case 1:
		out.WriteString(strconv.FormatBool(choice.fields[0].boolean))
	case 2:
		return appendJSONValidString(out, choice.fields[0].text, path, "string")
	case 3:
		literal := choice.fields[0].text
		if !jsonNumberLiteral(literal) {
			return &jsonFailure{path: path, message: fmt.Sprintf("number literal %q is not valid JSON", literal), code: CodeJSONType, expected: "number", actual: literal}
		}
		out.WriteString(literal)
	case 4:
		out.WriteByte('[')
		for i, item := range choice.fields[0].list.items {
			if i > 0 {
				out.WriteByte(',')
			}
			if err := appendJSONTree(out, item, fmt.Sprintf("%s/%d", path, i), depth+1); err != nil {
				return err
			}
		}
		out.WriteByte(']')
	default:
		out.WriteByte('{')
		for i, item := range choice.fields[0].mapping.rows() {
			if i > 0 {
				out.WriteByte(',')
			}
			if err := appendJSONValidString(out, item.key.text, path, "map key"); err != nil {
				return err
			}
			out.WriteByte(':')
			if err := appendJSONTree(out, item.value, jsonPath(path, item.key.text), depth+1); err != nil {
				return err
			}
		}
		out.WriteByte('}')
	}
	return nil
}

func encodeJSONTree(pos position, v value) value {
	var out bytes.Buffer
	if err := appendJSONTree(&out, v, "", 0); err != nil {
		return jsonError(pos, "json.encode", err)
	}
	return value{result: &inputResult{value: value{text: out.String()}}}
}
